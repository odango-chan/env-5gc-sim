package upf

import (
	"context"
	"fmt"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type EstablishMode string

const (
	EstablishAccept EstablishMode = "ACCEPT"
	EstablishReject EstablishMode = "REJECT"
)

type Behavior struct {
	Establish          EstablishMode
	RejectReason       string
	ResponseDelayToken string
}

type Endpoint struct {
	store       *world.Store
	fabric      endpoint.FabricPort
	scheduler   scheduler.Port
	behavior    Behavior
	endpointRef string
	smfRef      string
	logger      observability.Logger
}

func NewEndpoint(store *world.Store, fabric endpoint.FabricPort, sched scheduler.Port, behavior Behavior, endpointRef, smfRef string, loggers ...observability.Logger) *Endpoint {
	if behavior.Establish == "" {
		behavior.Establish = EstablishAccept
	}
	var logger observability.Logger = observability.NopLogger{}
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &Endpoint{store: store, fabric: fabric, scheduler: sched, behavior: behavior, endpointRef: endpointRef, smfRef: smfRef, logger: logger}
}

func (u *Endpoint) Handle(ctx context.Context, msg pfcp.Message) error {
	switch m := msg.(type) {
	case pfcp.SessionEstablishmentRequest:
		return u.handleEstablish(ctx, m)
	case pfcp.SessionDeletionRequest:
		return u.handleDelete(ctx, m)
	default:
		return fmt.Errorf("upf unsupported PFCP message %T", msg)
	}
}

func (u *Endpoint) handleEstablish(ctx context.Context, m pfcp.SessionEstablishmentRequest) error {
	accepted := u.behavior.Establish != EstablishReject
	if accepted {
		_, err := u.store.Commit(ctx, m.Fence, nil, func(st *world.State) error {
			if existing, ok := st.PFCPResources[m.PFCPResourceRef]; ok {
				if existing.SUPI != m.SUPI || existing.PDUSessionID != m.PDUSessionID {
					return fmt.Errorf("resource identity conflict")
				}
				return nil
			}
			st.PFCPResources[m.PFCPResourceRef] = world.PFCPResourceState{PFCPResourceRef: m.PFCPResourceRef, SUPI: m.SUPI, PDUSessionID: m.PDUSessionID, Lifecycle: world.ResourceEstablished}
			return nil
		})
		if err != nil {
			return err
		}
	}
	resp := pfcp.SessionEstablishmentResponse{TransactionRef: m.TransactionRef, BackendOperationRef: m.BackendOperationRef, RuntimeInvocationRef: m.RuntimeInvocationRef, Fence: m.Fence, SUPI: m.SUPI, PDUSessionID: m.PDUSessionID, PFCPResourceRef: m.PFCPResourceRef, Accepted: accepted, ReasonCode: u.behavior.RejectReason}
	return u.respond(ctx, m.Fence.WorldGeneration, resp)
}

func (u *Endpoint) handleDelete(ctx context.Context, m pfcp.SessionDeletionRequest) error {
	_, err := u.store.Commit(ctx, m.Fence, nil, func(st *world.State) error {
		r, ok := st.PFCPResources[m.PFCPResourceRef]
		if !ok {
			return nil
		}
		if r.SUPI != m.SUPI || r.PDUSessionID != m.PDUSessionID {
			return fmt.Errorf("delete subject mismatch")
		}
		delete(st.PFCPResources, m.PFCPResourceRef)
		return nil
	})
	if err != nil {
		return err
	}
	resp := pfcp.SessionDeletionResponse{TransactionRef: m.TransactionRef, BackendOperationRef: m.BackendOperationRef, RuntimeInvocationRef: m.RuntimeInvocationRef, Fence: m.Fence, SUPI: m.SUPI, PDUSessionID: m.PDUSessionID, PFCPResourceRef: m.PFCPResourceRef, Accepted: true, RemoveSessionOnSuccess: m.RemoveSessionOnSuccess}
	return u.respond(ctx, m.Fence.WorldGeneration, resp)
}

func (u *Endpoint) respond(ctx context.Context, generation string, msg pfcp.Message) error {
	if u.behavior.ResponseDelayToken == "" {
		observability.PFCPEvent(u.logger, msg, observability.Ingress, u.endpointRef+"->"+u.smfRef)
		return u.fabric.Send(ctx, endpoint.MessageCandidate{SourceRef: u.endpointRef, DestinationRef: u.smfRef, Message: msg})
	}
	workRef, causalRef := responseWorkIdentity(msg)
	return u.scheduler.Schedule(scheduler.Work{WorkRef: workRef, CausalRef: causalRef, WorldGeneration: generation, DelayToken: u.behavior.ResponseDelayToken, Run: func() {
		observability.PFCPEvent(u.logger, msg, observability.Ingress, u.endpointRef+"->"+u.smfRef)
		_ = u.fabric.Send(context.Background(), endpoint.MessageCandidate{SourceRef: u.endpointRef, DestinationRef: u.smfRef, Message: msg})
	}})
}

func responseWorkIdentity(msg pfcp.Message) (string, string) {
	switch m := msg.(type) {
	case pfcp.SessionEstablishmentResponse:
		return "pfcp-response:establishment:" + m.TransactionRef, m.TransactionRef
	case pfcp.SessionDeletionResponse:
		return "pfcp-response:deletion:" + m.TransactionRef, m.TransactionRef
	default:
		return "pfcp-response:unknown", ""
	}
}
