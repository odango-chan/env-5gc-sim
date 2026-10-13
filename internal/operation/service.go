package operation

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type RefFactory interface{ Next(kind string) string }

type Service struct {
	store     *world.Store
	scheduler scheduler.Port
	smf       *smf.Controller
	refs      RefFactory
	journal   *Journal
	logger    observability.Logger
}

func NewService(store *world.Store, sched scheduler.Port, controller *smf.Controller, refs RefFactory, journal *Journal, loggers ...observability.Logger) *Service {
	var logger observability.Logger = observability.NopLogger{}
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &Service{store: store, scheduler: sched, smf: controller, refs: refs, journal: journal, logger: logger}
}
func (s *Service) Journal() *Journal { return s.journal }

func (s *Service) waitOperation(ctx context.Context, backend, duration string) (bool, error) {
	if terminal, err, handled := s.smf.WaitOperation(ctx, backend, duration); handled {
		return terminal, err
	}
	return s.scheduler.Wait(duration, func() bool { return s.journal.Terminal(backend) })
}

var errInvalidPrestate = errors.New("invalid prestate")

func (s *Service) Execute(ctx context.Context, req contract.OperationRequest) (contract.OperationResult, *contract.OperationAcceptanceError) {
	if ae := s.accept(req); ae != nil {
		return contract.OperationResult{}, ae
	}
	backend := s.refs.Next("backend-operation")
	s.journal.Start(backend)
	start := s.store.Handle().WorldRevision
	var result contract.OperationResult
	var acceptance *contract.OperationAcceptanceError
	switch req.Spec.OperationSemantic {
	case "UE_REGISTRATION_ENSURE":
		result, acceptance = s.ueRegistrationEnsure(ctx, req, backend, start)
	case "PDU_SESSION_CREATE":
		result, acceptance = s.create(ctx, req, backend, start)
	case "PDU_SESSION_MODIFY_QOS":
		result, acceptance = s.modifyQoS(ctx, req, backend, start)
	case "PDU_SESSION_RELEASE":
		result, acceptance = s.release(ctx, req, backend, start)
	case "PFCP_RESOURCE_CLEANUP":
		result, acceptance = s.cleanup(ctx, req, backend, start)
	case "EDGE_CACHE_ENSURE":
		result, acceptance = s.edgeCacheEnsure(ctx, req, backend, start)
	case "EDGE_CACHE_RECONCILE":
		result, acceptance = s.edgeCacheReconcile(req, backend, start)
	case "VIRTUAL_GROUP_CREATE":
		result, acceptance = s.virtualGroupCreate(ctx, req, backend, start)
	case "VIRTUAL_GROUP_RECONCILE_CREATE":
		result, acceptance = s.virtualGroupReconcileCreate(req, backend, start)
	case "VIRTUAL_GROUP_ASSIGN_MEMBERS":
		result, acceptance = s.virtualGroupAssignMembers(ctx, req, backend, start)
	case "VIRTUAL_GROUP_RECONCILE_MEMBERS":
		result, acceptance = s.virtualGroupReconcileMembers(req, backend, start)
	case "VIRTUAL_GROUP_RELEASE":
		result, acceptance = s.virtualGroupRelease(ctx, req, backend, start)
	case "VIRTUAL_GROUP_RECONCILE_RELEASE":
		result, acceptance = s.virtualGroupReconcileRelease(req, backend, start)
	case "TRANSFER_QOS_BOOST":
		result, acceptance = s.transferQoSBoost(ctx, req, backend, start)
	case "TRANSFER_QOS_RECONCILE":
		result, acceptance = s.transferQoSReconcile(req, backend, start)
	default:
		panic("accept allowed unsupported operation")
	}
	if !operationUsesPFCP(req.Spec.OperationSemantic) && acceptance == nil {
		direction := observability.Notice
		if result.Spec.ResultCode == "COMPLETED" {
			direction = observability.Ready
		}
		observabilityEvent := observability.Event{Level: observability.Info, Subject: observability.ForOperation(req), Layer: observability.LayerOP, Direction: direction, Name: req.Spec.OperationSemantic, Fields: observability.Fields("execution", "OWNER_STATE", "result", result.Spec.ResultCode)}
		if result.Spec.ReasonCode != "" {
			observabilityEvent.Fields = append(observabilityEvent.Fields, observability.Field{Key: "reason", Value: result.Spec.ReasonCode})
		}
		s.logger.Emit(observabilityEvent)
	}
	return result, acceptance
}

func operationUsesPFCP(semantic string) bool {
	switch semantic {
	case "PDU_SESSION_CREATE", "PDU_SESSION_RELEASE", "PFCP_RESOURCE_CLEANUP":
		return true
	}
	return false
}

func (s *Service) accept(req contract.OperationRequest) *contract.OperationAcceptanceError {
	h := s.store.Handle()
	if req.Spec.WorldRef != h.WorldRef {
		return s.acceptanceError(req, "WORLD_NOT_FOUND", "worldRef mismatch")
	}
	if req.Spec.WorldGeneration != h.WorldGeneration {
		return s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", "world generation mismatch")
	}
	if req.Spec.ExpectedWorldRevision != "" {
		n, err := strconv.ParseUint(req.Spec.ExpectedWorldRevision, 10, 64)
		if err != nil {
			return s.acceptanceError(req, "MALFORMED_REQUEST", "invalid expected revision")
		}
		if n != h.WorldRevision {
			return s.acceptanceError(req, "EXPECTED_REVISION_MISMATCH", "expected revision mismatch")
		}
	}
	if !s.scheduler.ValidateBinding(req.Spec.ResponseWaitBudget.SchedulerBindingRef) {
		return s.acceptanceError(req, "INVALID_PARAMETER", "scheduler binding mismatch")
	}
	if operationUsesPFCP(req.Spec.OperationSemantic) {
		if err := s.smf.ValidateOperationWait(req.Spec.ResponseWaitBudget.LogicalDuration); err != nil {
			return s.acceptanceError(req, "INVALID_PARAMETER", err.Error())
		}
	}
	switch req.Spec.OperationSemantic {
	case "UE_REGISTRATION_ENSURE",
		"PDU_SESSION_CREATE", "PDU_SESSION_MODIFY_QOS", "PDU_SESSION_RELEASE", "PFCP_RESOURCE_CLEANUP",
		"EDGE_CACHE_ENSURE", "EDGE_CACHE_RECONCILE",
		"VIRTUAL_GROUP_CREATE", "VIRTUAL_GROUP_RECONCILE_CREATE",
		"VIRTUAL_GROUP_ASSIGN_MEMBERS", "VIRTUAL_GROUP_RECONCILE_MEMBERS",
		"VIRTUAL_GROUP_RELEASE", "VIRTUAL_GROUP_RECONCILE_RELEASE",
		"TRANSFER_QOS_BOOST", "TRANSFER_QOS_RECONCILE":
	default:
		return s.acceptanceError(req, "UNSUPPORTED_OPERATION", "operation semantic not implemented in first slice")
	}
	return nil
}
func (s *Service) acceptanceError(req contract.OperationRequest, code, summary string) *contract.OperationAcceptanceError {
	semantic := req.Spec.OperationSemantic
	switch semantic {
	case "UE_REGISTRATION_ENSURE", "PDU_SESSION_CREATE", "PDU_SESSION_MODIFY_QOS", "PDU_SESSION_RELEASE", "PFCP_RESOURCE_CLEANUP",
		"EDGE_CACHE_ENSURE", "EDGE_CACHE_RECONCILE", "VIRTUAL_GROUP_CREATE", "VIRTUAL_GROUP_RECONCILE_CREATE",
		"VIRTUAL_GROUP_ASSIGN_MEMBERS", "VIRTUAL_GROUP_RECONCILE_MEMBERS", "VIRTUAL_GROUP_RELEASE",
		"VIRTUAL_GROUP_RECONCILE_RELEASE", "TRANSFER_QOS_BOOST", "TRANSFER_QOS_RECONCILE":
	default:
		semantic = ""
	}
	return &contract.OperationAcceptanceError{APIVersion: contract.APIVersion, Kind: "FiveGCSimOperationAcceptanceError", ContractVersion: contract.ContractVersion, Spec: contract.OperationAcceptanceErrorSpec{Code: code, WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration, OperationSemantic: semantic, Summary: summary, CallerCorrelationRefs: canonicalRefs(req.Spec.CallerCorrelationRefs)}}
}

func (s *Service) create(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	if req.Spec.Params == nil || req.Spec.Params.SNSSAI == nil {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "create params with sNssai required")
	}
	if req.Spec.Params.FiveQI < 0 {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "fiveQi must be a positive 5QI when supplied")
	}
	key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		r, ok := st.Registrations[key.SUPI]
		if !ok || r.State != world.RegistrationRegistered {
			return errInvalidPrestate
		}
		if session, ok := st.Sessions[key]; ok {
			if session.Lifecycle != world.SessionCreating || !s.authorizedControlledRetry(req, key) {
				return errInvalidPrestate
			}
		}
		if len(world.ResourcesFor(*st, key)) > 0 {
			return errInvalidPrestate
		}
		st.Sessions[key] = world.PDUSessionState{SUPI: key.SUPI, PDUSessionID: key.PDUSessionID, Lifecycle: world.SessionCreating, DNN: req.Spec.Params.DNN, SNSSAI: world.SNSSAI{SST: req.Spec.Params.SNSSAI.SST, SD: req.Spec.Params.SNSSAI.SD}, RequiredFiveQI: req.Spec.Params.FiveQI}
		return nil
	})
	if errors.Is(err, errInvalidPrestate) {
		s.journal.SetLifecycle(backend, JournalPrestateRejected)
		r := s.result(req, backend, start, s.store.Handle().WorldRevision, "INVALID_PRESTATE", "NOT_DISPATCHED", "INVALID_PRESTATE", nil)
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	tx := s.refs.Next("pfcp-transaction")
	resource := s.refs.Next("pfcp-resource")
	s.journal.SetPFCPResource(backend, resource)
	s.journal.AddTransaction(backend, tx)
	s.journal.SetLifecycle(backend, JournalDispatched)
	m := pfcp.SessionEstablishmentRequest{TransactionRef: tx, BackendOperationRef: backend, RuntimeInvocationRef: runtimeInvocationRef(req.Spec.CallerCorrelationRefs), Fence: fence, SUPI: key.SUPI, PDUSessionID: key.PDUSessionID, PFCPResourceRef: resource}
	if err := s.smf.StartCreate(ctx, m); err != nil {
		r := s.result(req, backend, start, s.store.Handle().WorldRevision, "REJECTED", "DISPATCHED", "DISPATCH_FAILED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	terminal, waitErr := s.waitOperation(ctx, backend, req.Spec.ResponseWaitBudget.LogicalDuration)
	if waitErr != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", waitErr.Error())
	}
	end := s.store.Handle().WorldRevision
	if !terminal {
		s.journal.SetLifecycle(backend, JournalWaitExpiredReturned)
		r := s.result(req, backend, start, end, "WAIT_EXPIRED", "DISPATCHED", "PROTOCOL_RESPONSE_DEADLINE_EXPIRED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	e, _ := s.journal.Entry(backend)
	code := "COMPLETED"
	reason := ""
	if e.Terminal != nil && e.Terminal.Kind == smf.TerminalRejected {
		code = "REJECTED"
		reason = e.Terminal.ReasonCode
	}
	r := s.result(req, backend, start, end, code, "DISPATCHED", reason, []string{tx})
	s.journal.SetLifecycle(backend, JournalCompleted)
	s.journal.SetReturned(backend, r)
	return r, nil
}

func (s *Service) release(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	var resourceRef string
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		sess, ok := st.Sessions[key]
		if !ok || sess.Lifecycle != world.SessionEstablished {
			return errInvalidPrestate
		}
		resources := world.ResourcesFor(*st, key)
		if len(resources) != 1 {
			return errInvalidPrestate
		}
		resourceRef = resources[0].PFCPResourceRef
		sess.Lifecycle = world.SessionReleasing
		st.Sessions[key] = sess
		return nil
	})
	if errors.Is(err, errInvalidPrestate) {
		s.journal.SetLifecycle(backend, JournalPrestateRejected)
		r := s.result(req, backend, start, s.store.Handle().WorldRevision, "INVALID_PRESTATE", "NOT_DISPATCHED", "INVALID_PRESTATE", nil)
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	tx := s.refs.Next("pfcp-transaction")
	s.journal.AddTransaction(backend, tx)
	s.journal.SetLifecycle(backend, JournalDispatched)
	msg := pfcp.SessionDeletionRequest{TransactionRef: tx, BackendOperationRef: backend, RuntimeInvocationRef: runtimeInvocationRef(req.Spec.CallerCorrelationRefs), Fence: fence, SUPI: key.SUPI, PDUSessionID: key.PDUSessionID, PFCPResourceRef: resourceRef, RemoveSessionOnSuccess: true}
	if err := s.smf.StartDelete(ctx, msg); err != nil {
		r := s.result(req, backend, start, s.store.Handle().WorldRevision, "REJECTED", "DISPATCHED", "DISPATCH_FAILED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	terminal, waitErr := s.waitOperation(ctx, backend, req.Spec.ResponseWaitBudget.LogicalDuration)
	if waitErr != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", waitErr.Error())
	}
	end := s.store.Handle().WorldRevision
	if !terminal {
		r := s.result(req, backend, start, end, "WAIT_EXPIRED", "DISPATCHED", "PROTOCOL_RESPONSE_DEADLINE_EXPIRED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	r := s.result(req, backend, start, end, "COMPLETED", "DISPATCHED", "", []string{tx})
	s.journal.SetReturned(backend, r)
	return r, nil
}

func (s *Service) cleanup(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	ref := req.Spec.SubjectRef.PFCPResourceRef
	key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
	snap := s.store.Snapshot()
	rstate, ok := snap.State.PFCPResources[ref]
	if !ok {
		r := s.result(req, backend, start, start, "COMPLETED", "NOT_DISPATCHED", "ALREADY_ABSENT", nil)
		s.journal.SetReturned(backend, r)
		s.journal.ResolvePendingPFCPResource(ref, backend)
		return r, nil
	}
	if rstate.SUPI != key.SUPI || rstate.PDUSessionID != key.PDUSessionID {
		s.journal.SetLifecycle(backend, JournalPrestateRejected)
		r := s.result(req, backend, start, start, "INVALID_PRESTATE", "NOT_DISPATCHED", "SUBJECT_MISMATCH", nil)
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		r := st.PFCPResources[ref]
		r.Lifecycle = world.ResourceDeleting
		st.PFCPResources[ref] = r
		return nil
	})
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	tx := s.refs.Next("pfcp-transaction")
	s.journal.AddTransaction(backend, tx)
	s.journal.SetLifecycle(backend, JournalDispatched)
	if err := s.smf.StartDelete(ctx, pfcp.SessionDeletionRequest{TransactionRef: tx, BackendOperationRef: backend, RuntimeInvocationRef: runtimeInvocationRef(req.Spec.CallerCorrelationRefs), Fence: fence, SUPI: key.SUPI, PDUSessionID: key.PDUSessionID, PFCPResourceRef: ref}); err != nil {
		r := s.result(req, backend, start, s.store.Handle().WorldRevision, "REJECTED", "DISPATCHED", "DISPATCH_FAILED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	terminal, waitErr := s.waitOperation(ctx, backend, req.Spec.ResponseWaitBudget.LogicalDuration)
	if waitErr != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", waitErr.Error())
	}
	end := s.store.Handle().WorldRevision
	if !terminal {
		r := s.result(req, backend, start, end, "WAIT_EXPIRED", "DISPATCHED", "PROTOCOL_RESPONSE_DEADLINE_EXPIRED", []string{tx})
		s.journal.SetReturned(backend, r)
		return r, nil
	}
	r := s.result(req, backend, start, end, "COMPLETED", "DISPATCHED", "", []string{tx})
	s.journal.SetReturned(backend, r)
	s.journal.ResolvePendingPFCPResource(ref, backend)
	return r, nil
}

func runtimeInvocationRef(refs []contract.ExplicitRef) string {
	for _, ref := range refs {
		if ref.Authority != "ca-runtime" {
			continue
		}
		switch ref.Type {
		case "invocation", "runtime-invocation", "invocationRef":
			if ref.Ref != "" {
				return ref.Ref
			}
		}
	}
	return ""
}

// authorizedControlledRetry admits only the exact Runtime retry following a
// returned WAIT_EXPIRED operation for the same subject. A caller cannot turn
// an arbitrary CREATING marker into a new mutation by merely adding a
// correlation ref.
func (s *Service) authorizedControlledRetry(req contract.OperationRequest, key world.SessionKey) bool {
	for _, ref := range req.Spec.CallerCorrelationRefs {
		if ref.Authority != "ca-runtime" || ref.Type != "controlled-retry" || ref.Ref == "" {
			continue
		}
		entry, ok := s.journal.Entry(ref.Ref)
		if !ok || entry.Returned == nil || entry.Returned.Spec.ResultCode != "WAIT_EXPIRED" {
			return false
		}
		subject := entry.Returned.Spec.SubjectRef
		return subject.SUPI == key.SUPI && subject.PDUSessionID == key.PDUSessionID
	}
	return false
}

func (s *Service) result(req contract.OperationRequest, backend string, start, end uint64, code, dispatch, reason string, txs []string) contract.OperationResult {
	var pfcpResourceRef string
	if req.Spec.OperationSemantic == "PDU_SESSION_CREATE" && dispatch == "DISPATCHED" {
		if entry, ok := s.journal.Entry(backend); ok {
			pfcpResourceRef = entry.PFCPResourceRef
		}
	}
	wire := s.smf.ProtocolTransactions(backend)
	protocolTransactions := make([]contract.ProtocolTransaction, 0, len(wire))
	for _, item := range wire {
		protocolTransactions = append(protocolTransactions, contract.ProtocolTransaction{ProtocolTransactionRef: item.ProtocolTransactionRef, Protocol: item.Protocol, MessageKind: item.MessageKind, Direction: item.Direction, SequenceNumber: item.SequenceNumber, SourceEndpoint: item.SourceEndpoint, DestinationEndpoint: item.DestinationEndpoint})
	}
	return contract.OperationResult{APIVersion: contract.APIVersion, Kind: "FiveGCSimOperationResult", ContractVersion: contract.ContractVersion, Spec: contract.OperationResultSpec{BackendOperationRef: backend, OperationSemantic: req.Spec.OperationSemantic, SubjectRef: req.Spec.SubjectRef, PFCPResourceRef: pfcpResourceRef, WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration, StartWorldRevision: strconv.FormatUint(start, 10), EndWorldRevision: strconv.FormatUint(end, 10), ResultCode: code, BackendEffectDispatch: dispatch, ReasonCode: reason, CallerCorrelationRefs: canonicalRefs(req.Spec.CallerCorrelationRefs), ProtocolTransactionRefs: append([]string(nil), txs...), ProtocolTransactions: protocolTransactions}}
}

func canonicalRefs(in []contract.ExplicitRef) []contract.ExplicitRef {
	out := append([]contract.ExplicitRef(nil), in...)
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			a, b := out[i], out[j]
			ak := a.Authority + "\x00" + a.Type + "\x00" + a.Ref
			bk := b.Authority + "\x00" + b.Type + "\x00" + b.Ref
			if bk < ak {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

var _ = fmt.Sprintf
