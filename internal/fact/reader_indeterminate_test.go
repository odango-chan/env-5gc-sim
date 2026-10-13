package fact_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func indeterminateReader(t *testing.T) *fact.Reader {
	t.Helper()
	st, err := fixture.Build(fixture.SeedSpec{Registrations: []fixture.RegistrationSeed{
		{SUPI: "001019876543210", State: world.RegistrationRegistered, ContextPresent: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	lock, err := fact.LoadSchemaLock(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return fact.NewReader(store, lock, "UE_REGISTRATION")
}

// TestIndeterminateBehaviorFixtureReportsPresentFencedUnknown proves the owner
// behavior fixture yields a present, world-fenced INDETERMINATE result (with a
// reason code and no source fact) only for the declared semantic, while every
// other semantic stays definitive.
func TestIndeterminateBehaviorFixtureReportsPresentFencedUnknown(t *testing.T) {
	reader := indeterminateReader(t)
	request := contract.NewFactReadRequest("world-1", "gen-1", "UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: "001019876543210"})
	result, ae := reader.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, request)
	if ae != nil {
		t.Fatalf("acceptance error: %+v", ae)
	}
	if result.Spec.Resolution != "INDETERMINATE" || result.Spec.ReasonCode != "OWNER_BEHAVIOR_INDETERMINATE" {
		t.Fatalf("resolution=%q reason=%q", result.Spec.Resolution, result.Spec.ReasonCode)
	}
	if result.Spec.SourceFact != nil {
		t.Fatal("an indeterminate read must not publish a source fact")
	}
	if result.Spec.EvaluatedWorldRevision == "" {
		t.Fatal("an indeterminate read must stay world-fenced")
	}

	other := contract.NewFactReadRequest("world-1", "gen-1", "UE_REGISTRATION_CONTEXT", contract.SubjectRef{Kind: "UE", SUPI: "001019876543210"})
	otherResult, ae := reader.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, other)
	if ae != nil {
		t.Fatalf("acceptance error: %+v", ae)
	}
	if otherResult.Spec.Resolution == "INDETERMINATE" {
		t.Fatal("a semantic outside the behavior fixture must stay definitive")
	}
}
