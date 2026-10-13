package operation_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func registrationSpec() fixture.SeedSpec {
	return fixture.SeedSpec{Registrations: []fixture.RegistrationSeed{
		{SUPI: "001019876543210", State: world.RegistrationRegistered, ContextPresent: true},
		{SUPI: "001019876543211", State: world.RegistrationDeregistered, ContextPresent: true},
	}}
}

func ueRegistrationReq(supi string) contract.OperationRequest {
	return transferReq("UE_REGISTRATION_ENSURE", contract.SubjectRef{Kind: "UE", SUPI: supi})
}

// TestUERegistrationEnsureIsIdempotentOwnerConvergence proves the canonical
// registration convergence is an owner-local, idempotent operation: an already
// registered UE stays COMMITTED and an inconsistent (deregistered but
// context-bearing) UE is converged to the single owner-native registration
// state without any legacy backend dispatch.
func TestUERegistrationEnsureIsIdempotentOwnerConvergence(t *testing.T) {
	c := setup(t, registrationSpec(), upf.Behavior{})

	registered := ueRegistrationReq("001019876543210")
	got, ae := c.Operations.Execute(context.Background(), registered)
	if ae != nil || got.Spec.ResultCode != "COMPLETED" || got.Spec.BackendEffectDispatch != "NOT_DISPATCHED" {
		t.Fatalf("registered ensure result=%+v ae=%+v", got, ae)
	}

	inconsistent := ueRegistrationReq("001019876543211")
	got, ae = c.Operations.Execute(context.Background(), inconsistent)
	if ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("inconsistent ensure result=%+v ae=%+v", got, ae)
	}
	state := c.Store.Snapshot().State
	converged := state.Registrations["001019876543211"]
	if converged.State != world.RegistrationRegistered || !converged.ContextPresent {
		t.Fatalf("registration was not converged: %+v", converged)
	}

	// The write path is idempotent: repeating the ensure stays COMPLETED.
	got, ae = c.Operations.Execute(context.Background(), registered)
	if ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("repeated ensure result=%+v ae=%+v", got, ae)
	}
}

func TestUERegistrationEnsureFailsClosedOnUnknownUE(t *testing.T) {
	c := setup(t, registrationSpec(), upf.Behavior{})
	got, ae := c.Operations.Execute(context.Background(), ueRegistrationReq("001019876599999"))
	if ae != nil {
		t.Fatalf("unexpected acceptance error: %+v", ae)
	}
	if got.Spec.ResultCode != "INVALID_PRESTATE" || got.Spec.ReasonCode != "UE_NOT_SEEDED" {
		t.Fatalf("unknown UE result=%+v", got.Spec)
	}
}

func TestUERegistrationEnsureRejectsIncompleteSubject(t *testing.T) {
	c := setup(t, registrationSpec(), upf.Behavior{})
	if _, ae := c.Operations.Execute(context.Background(), transferReq("UE_REGISTRATION_ENSURE", contract.SubjectRef{Kind: "UE"})); ae == nil || ae.Spec.Code != "INVALID_PARAMETER" {
		t.Fatalf("empty supi accepted: %+v", ae)
	}
	if _, ae := c.Operations.Execute(context.Background(), transferReq("UE_REGISTRATION_ENSURE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "001019876543210", PDUSessionID: 10})); ae == nil || ae.Spec.Code != "INVALID_PARAMETER" {
		t.Fatalf("wrong subject kind accepted: %+v", ae)
	}
}
