package operation

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func (s *Service) edgeCacheEnsure(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "TRANSFER subject with transferId required")
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	if _, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		if existing, ok := st.EdgeCaches[transferID]; ok && existing.State == "READY" {
			return nil
		}
		st.EdgeCaches[transferID] = world.EdgeCacheState{TransferID: transferID, State: "READY"}
		return nil
	}); err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) edgeCacheReconcile(req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "TRANSFER subject with transferId required")
	}
	cache, ok := s.store.Snapshot().State.EdgeCaches[transferID]
	if !ok || cache.State != "READY" {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "EDGE_CACHE_ABSENT", nil), nil
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) virtualGroupCreate(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	p := req.Spec.Params
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" || p == nil ||
		strings.TrimSpace(p.SenderSUPI) == "" || len(p.ReceiverSUPIs) == 0 ||
		p.DurationSeconds <= 0 || p.FiveQI <= 0 {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "transfer create subject/params incomplete")
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	groupID := stableGroupID(transferID)
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		if cache, ok := st.EdgeCaches[transferID]; !ok || cache.State != "READY" {
			return errInvalidPrestate
		}
		if !registered(st, p.SenderSUPI) {
			return errInvalidPrestate
		}
		receivers := canonicalStrings(p.ReceiverSUPIs)
		for _, supi := range receivers {
			if !registered(st, supi) {
				return errInvalidPrestate
			}
		}
		if existing, ok := st.VirtualGroups[transferID]; ok {
			if existing.GroupID != groupID || existing.SenderSUPI != p.SenderSUPI ||
				!reflect.DeepEqual(existing.ReceiverSUPIs, receivers) ||
				existing.BaselineFiveQI != p.FiveQI || existing.State == "RELEASED" {
				return errInvalidPrestate
			}
			return nil
		}
		st.VirtualGroups[transferID] = world.VirtualGroupState{
			TransferID: transferID, GroupID: groupID, State: "CREATED",
			SenderSUPI: p.SenderSUPI, ReceiverSUPIs: receivers,
			BaselineFiveQI: p.FiveQI,
		}
		return nil
	})
	if err == errInvalidPrestate {
		return s.ownerResult(req, backend, start, "INVALID_PRESTATE", "INVALID_PRESTATE", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", &contract.OperationOutput{GroupID: groupID}), nil
}

func (s *Service) virtualGroupReconcileCreate(req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "TRANSFER subject with transferId required")
	}
	group, ok := s.store.Snapshot().State.VirtualGroups[transferID]
	if !ok || group.State == "RELEASED" {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "VIRTUAL_GROUP_ABSENT", nil), nil
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", &contract.OperationOutput{GroupID: group.GroupID}), nil
}

func (s *Service) virtualGroupAssignMembers(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID, groupID := strings.TrimSpace(req.Spec.SubjectRef.TransferID), strings.TrimSpace(req.Spec.SubjectRef.GroupID)
	p := req.Spec.Params
	if req.Spec.SubjectRef.Kind != "VIRTUAL_GROUP" || transferID == "" || groupID == "" || p == nil || len(p.Members) == 0 {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "VIRTUAL_GROUP subject and members required")
	}
	members := canonicalMembers(p.Members)
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		group, ok := st.VirtualGroups[transferID]
		if !ok || group.GroupID != groupID || group.State == "RELEASED" {
			return errInvalidPrestate
		}
		for _, member := range members {
			reg, ok := st.Registrations[member.IMSI]
			if !ok || reg.State != world.RegistrationRegistered || reg.EndpointIP != member.IP {
				return errInvalidPrestate
			}
		}
		group.Members = make([]world.MemberEndpoint, 0, len(members))
		for _, member := range members {
			group.Members = append(group.Members, world.MemberEndpoint{SUPI: member.IMSI, IP: member.IP})
		}
		group.State = "MEMBERS_ASSIGNED"
		st.VirtualGroups[transferID] = group
		return nil
	})
	if err == errInvalidPrestate {
		return s.ownerResult(req, backend, start, "INVALID_PRESTATE", "INVALID_PRESTATE", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) virtualGroupReconcileMembers(req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID, groupID := strings.TrimSpace(req.Spec.SubjectRef.TransferID), strings.TrimSpace(req.Spec.SubjectRef.GroupID)
	p := req.Spec.Params
	if req.Spec.SubjectRef.Kind != "VIRTUAL_GROUP" || transferID == "" || groupID == "" || p == nil || len(p.Members) == 0 {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "VIRTUAL_GROUP subject and members required")
	}
	group, ok := s.store.Snapshot().State.VirtualGroups[transferID]
	if !ok || group.GroupID != groupID || group.State != "MEMBERS_ASSIGNED" {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "MEMBERS_NOT_ASSIGNED", nil), nil
	}
	got := make([]contract.MemberEndpoint, 0, len(group.Members))
	for _, member := range group.Members {
		got = append(got, contract.MemberEndpoint{IMSI: member.SUPI, IP: member.IP})
	}
	if !reflect.DeepEqual(canonicalMembers(got), canonicalMembers(p.Members)) {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "MEMBERS_DIFFER", nil), nil
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) virtualGroupRelease(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID, groupID := strings.TrimSpace(req.Spec.SubjectRef.TransferID), strings.TrimSpace(req.Spec.SubjectRef.GroupID)
	if req.Spec.SubjectRef.Kind != "VIRTUAL_GROUP" || transferID == "" || groupID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "VIRTUAL_GROUP subject required")
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		group, ok := st.VirtualGroups[transferID]
		if !ok || group.GroupID != groupID {
			return errInvalidPrestate
		}
		group.State = "RELEASED"
		st.VirtualGroups[transferID] = group
		return nil
	})
	if err == errInvalidPrestate {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "VIRTUAL_GROUP_ABSENT", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) virtualGroupReconcileRelease(req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID, groupID := strings.TrimSpace(req.Spec.SubjectRef.TransferID), strings.TrimSpace(req.Spec.SubjectRef.GroupID)
	if req.Spec.SubjectRef.Kind != "VIRTUAL_GROUP" || transferID == "" || groupID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "VIRTUAL_GROUP subject required")
	}
	group, ok := s.store.Snapshot().State.VirtualGroups[transferID]
	if !ok {
		return s.ownerResult(req, backend, start, "COMPLETED", "ALREADY_ABSENT", nil), nil
	}
	if group.GroupID == groupID && group.State == "RELEASED" {
		return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
	}
	return s.ownerResult(req, backend, start, "NOT_COMMITTED", "VIRTUAL_GROUP_NOT_RELEASED", nil), nil
}

func (s *Service) transferQoSBoost(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "TRANSFER subject with transferId required")
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		group, ok := st.VirtualGroups[transferID]
		if !ok || group.State != "MEMBERS_ASSIGNED" {
			return errInvalidPrestate
		}
		group.QoSBoostState = "COMMITTED"
		st.VirtualGroups[transferID] = group
		return nil
	})
	if err == errInvalidPrestate {
		return s.ownerResult(req, backend, start, "INVALID_PRESTATE", "INVALID_PRESTATE", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) transferQoSReconcile(req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	transferID := strings.TrimSpace(req.Spec.SubjectRef.TransferID)
	if req.Spec.SubjectRef.Kind != "TRANSFER" || transferID == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "TRANSFER subject with transferId required")
	}
	group, ok := s.store.Snapshot().State.VirtualGroups[transferID]
	if !ok || group.QoSBoostState != "COMMITTED" {
		return s.ownerResult(req, backend, start, "NOT_COMMITTED", "QOS_BOOST_NOT_COMMITTED", nil), nil
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}

func (s *Service) ownerResult(req contract.OperationRequest, backend string, start uint64, code, reason string, output *contract.OperationOutput) contract.OperationResult {
	end := s.store.Handle().WorldRevision
	r := s.result(req, backend, start, end, code, "NOT_DISPATCHED", reason, nil)
	r.Spec.Output = output
	if code == "INVALID_PRESTATE" {
		s.journal.SetLifecycle(backend, JournalPrestateRejected)
	} else {
		s.journal.SetLifecycle(backend, JournalCompleted)
	}
	s.journal.SetReturned(backend, r)
	return r
}

func registered(st *world.State, supi string) bool {
	r, ok := st.Registrations[supi]
	return ok && r.State == world.RegistrationRegistered && r.EndpointIP != ""
}

func canonicalStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func canonicalMembers(values []contract.MemberEndpoint) []contract.MemberEndpoint {
	out := append([]contract.MemberEndpoint(nil), values...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].IMSI != out[j].IMSI {
			return out[i].IMSI < out[j].IMSI
		}
		return out[i].IP < out[j].IP
	})
	return out
}

func stableGroupID(transferID string) string {
	sum := sha256.Sum256([]byte(transferID))
	left := binary.BigEndian.Uint32(sum[0:4]) % 100000000
	right := binary.BigEndian.Uint16(sum[4:6]) % 1000
	return fmt.Sprintf("vg-%08d-%03d", left, right)
}
