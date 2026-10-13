package operation

import (
	"context"
	"strings"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

// ueRegistrationEnsure is the owner-local UE registration convergence the
// canonical 5GC file-transfer composition requires (UE authentication, security
// establishment, registration-context preparation and finalization are separate
// Skill steps but one owner-native outcome).
//
// The simulator's authoritative fact is the world registration state
// (REGISTERED + materialized context); the operation is idempotent: a UE the
// Environment already seeded as registered stays COMMITTED, and a UE the world
// does not know fails closed with INVALID_PRESTATE. No Benchmark/Trial identity
// is read, and no second registration state is invented.
func (s *Service) ueRegistrationEnsure(ctx context.Context, req contract.OperationRequest, backend string, start uint64) (contract.OperationResult, *contract.OperationAcceptanceError) {
	supi := strings.TrimSpace(req.Spec.SubjectRef.SUPI)
	if req.Spec.SubjectRef.Kind != "UE" || supi == "" {
		return contract.OperationResult{}, s.acceptanceError(req, "INVALID_PARAMETER", "UE subject with supi required")
	}
	fence := world.Fence{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration}
	_, err := s.store.Commit(ctx, fence, nil, func(st *world.State) error {
		registration, ok := st.Registrations[supi]
		if !ok || registration.EndpointIP == "" {
			return errInvalidPrestate
		}
		registration.State = world.RegistrationRegistered
		registration.ContextPresent = true
		st.Registrations[supi] = registration
		return nil
	})
	if err == errInvalidPrestate {
		return s.ownerResult(req, backend, start, "INVALID_PRESTATE", "UE_NOT_SEEDED", nil), nil
	}
	if err != nil {
		return contract.OperationResult{}, s.acceptanceError(req, "WORLD_GENERATION_MISMATCH", err.Error())
	}
	return s.ownerResult(req, backend, start, "COMPLETED", "", nil), nil
}
