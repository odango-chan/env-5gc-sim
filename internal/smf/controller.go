package smf

import (
	"context"
	"fmt"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type TerminalKind string

const (
	TerminalCompleted TerminalKind = "COMPLETED"
	TerminalRejected  TerminalKind = "REJECTED"
)

type TerminalEvent struct {
	BackendOperationRef string
	Kind                TerminalKind
	ReasonCode          string
	TransactionRef      string
}

type TerminalSink interface{ ObserveTerminal(TerminalEvent) }

type Controller struct {
	store       *world.Store
	fabric      endpoint.FabricPort
	sink        TerminalSink
	endpointRef string
	upfRef      string
	logger      observability.Logger
}

func NewController(store *world.Store, fabric endpoint.FabricPort, sink TerminalSink, endpointRef, upfRef string, loggers ...observability.Logger) *Controller {
	var logger observability.Logger = observability.NopLogger{}
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &Controller{store: store, fabric: fabric, sink: sink, endpointRef: endpointRef, upfRef: upfRef, logger: logger}
}

func hasQoSFlow(flows []world.QoSFlowState, fiveQI int) bool {
	for _, f := range flows {
		if f.FiveQI == fiveQI {
			return true
		}
	}
	return false
}

func (c *Controller) StartCreate(ctx context.Context, req pfcp.SessionEstablishmentRequest) error {
	observability.PFCPEvent(c.logger, req, observability.Egress, c.endpointRef+"->"+c.upfRef)
	return c.fabric.Send(ctx, endpoint.MessageCandidate{SourceRef: c.endpointRef, DestinationRef: c.upfRef, Message: req})
}
func (c *Controller) StartDelete(ctx context.Context, req pfcp.SessionDeletionRequest) error {
	observability.PFCPEvent(c.logger, req, observability.Egress, c.endpointRef+"->"+c.upfRef)
	return c.fabric.Send(ctx, endpoint.MessageCandidate{SourceRef: c.endpointRef, DestinationRef: c.upfRef, Message: req})
}

// WaitOperation uses a bounded response deadline when the configured transport
// is a real PFCP process endpoint. Component transports keep logical scheduler
// waits and deterministic delivery semantics.
func (c *Controller) WaitOperation(ctx context.Context, backend, duration string) (bool, error, bool) {
	waiter, ok := c.fabric.(endpoint.OperationWaiter)
	if !ok {
		return false, nil, false
	}
	terminal, err := waiter.WaitOperation(ctx, backend, duration)
	return terminal, err, true
}

// ValidateOperationWait checks process transport wait settings before an
// operation mutates owner state or dispatches a protocol request.
func (c *Controller) ValidateOperationWait(duration string) error {
	validator, ok := c.fabric.(endpoint.OperationWaitValidator)
	if !ok {
		return nil
	}
	return validator.ValidateOperationWait(duration)
}

func (c *Controller) ProtocolTransactions(backend string) []endpoint.ProtocolTransaction {
	reporter, ok := c.fabric.(endpoint.ProtocolTransactionReporter)
	if !ok {
		return nil
	}
	return reporter.ProtocolTransactions(backend)
}

func (c *Controller) Handle(ctx context.Context, msg pfcp.Message) error {
	switch m := msg.(type) {
	case pfcp.SessionEstablishmentResponse:
		return c.handleEstablishmentResponse(ctx, m)
	case pfcp.SessionDeletionResponse:
		if m.Accepted && m.RemoveSessionOnSuccess {
			key := world.SessionKey{SUPI: m.SUPI, PDUSessionID: m.PDUSessionID}
			if _, err := c.store.Commit(ctx, m.Fence, nil, func(st *world.State) error {
				delete(st.Sessions, key)
				delete(st.SessionActivities, world.SessionActivityKey{SUPI: key.SUPI, PDUSessionID: key.PDUSessionID})
				return nil
			}); err != nil {
				return err
			}
		}
		if c.sink != nil {
			kind := TerminalCompleted
			if !m.Accepted {
				kind = TerminalRejected
			}
			c.sink.ObserveTerminal(TerminalEvent{BackendOperationRef: m.BackendOperationRef, Kind: kind, ReasonCode: m.ReasonCode, TransactionRef: m.TransactionRef})
		}
		return nil
	default:
		return fmt.Errorf("smf unsupported PFCP message %T", msg)
	}
}

func (c *Controller) handleEstablishmentResponse(ctx context.Context, m pfcp.SessionEstablishmentResponse) error {
	key := world.SessionKey{SUPI: m.SUPI, PDUSessionID: m.PDUSessionID}
	_, err := c.store.Commit(ctx, m.Fence, nil, func(st *world.State) error {
		s, ok := st.Sessions[key]
		if !ok {
			return fmt.Errorf("session missing for response")
		}
		if m.Accepted {
			s.Lifecycle = world.SessionEstablished
			s.UPConnectionState = world.UPConnectionActivated
			// A successful N4 establishment installs the session's default
			// QoS flow when the session models a required 5QI. The simulator
			// intentionally models one default flow (QFI 1); no full QoS rule
			// set is reproduced.
			if s.RequiredFiveQI > 0 && !hasQoSFlow(s.QoSFlows, s.RequiredFiveQI) {
				s.QoSFlows = append(s.QoSFlows, world.QoSFlowState{QFI: world.DefaultQoSFlowQFI, FiveQI: s.RequiredFiveQI})
			}
		} else {
			s.Lifecycle = world.SessionFailedOrRecovery
		}
		st.Sessions[key] = s
		return nil
	})
	if err != nil {
		return err
	}
	if c.sink != nil {
		kind := TerminalCompleted
		if !m.Accepted {
			kind = TerminalRejected
		}
		c.sink.ObserveTerminal(TerminalEvent{BackendOperationRef: m.BackendOperationRef, Kind: kind, ReasonCode: m.ReasonCode, TransactionRef: m.TransactionRef})
	}
	return nil
}
