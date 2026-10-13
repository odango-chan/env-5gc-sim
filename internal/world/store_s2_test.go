package world_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func newStore(t *testing.T) *world.Store {
	t.Helper()
	st, err := fixture.Build(fixture.DefaultFirstSlice("imsi-001"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestS2_01_ResetFencesOldGeneration(t *testing.T) {
	s := newStore(t)
	old := world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}
	seed, _ := fixture.Build(fixture.DefaultFirstSlice("imsi-001"))
	h, err := s.Reset(context.Background(), old, "gen-2", "sched-2", seed)
	if err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot()
	_, err = s.Commit(context.Background(), old, nil, func(st *world.State) error {
		st.Registrations["imsi-x"] = world.RegistrationState{SUPI: "imsi-x", State: world.RegistrationRegistered, EndpointIP: world.EndpointForSUPI("imsi-x")}
		return nil
	})
	if !world.IsCode(err, world.ErrWorldGenerationMismatch) {
		t.Fatalf("expected generation mismatch, got %v", err)
	}
	after := s.Snapshot()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("old generation mutated reset world")
	}
	if h.WorldGeneration != "gen-2" || h.WorldRevision != 0 {
		t.Fatalf("bad reset handle: %+v", h)
	}
	testkit.RecordEvidence(t, "S2-01", map[string]any{"before": before.Handle, "after": after.Handle, "error": err.Error()})
}

func TestS2_02_AtomicCommitAdvancesRevisionOnce(t *testing.T) {
	s := newStore(t)
	f := world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}
	res, err := s.Commit(context.Background(), f, nil, func(st *world.State) error {
		st.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}] = world.PDUSessionState{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionCreating, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}}
		st.PFCPResources["r1"] = world.PFCPResourceState{PFCPResourceRef: "r1", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablishing}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.BeforeRevision != 0 || res.AfterRevision != 1 || !res.Changed {
		t.Fatalf("unexpected commit result %+v", res)
	}
	testkit.RecordEvidence(t, "S2-02", res)
}

func TestS2_03_PartialEffectsUseSeparateCommits(t *testing.T) {
	s := newStore(t)
	f := world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}
	r1, err := s.Commit(context.Background(), f, nil, func(st *world.State) error {
		st.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}] = world.PDUSessionState{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionCreating, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mid := s.Snapshot()
	r2, err := s.Commit(context.Background(), f, nil, func(st *world.State) error {
		st.PFCPResources["r1"] = world.PFCPResourceState{PFCPResourceRef: "r1", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if r1.AfterRevision != 1 || mid.Handle.WorldRevision != 1 || r2.AfterRevision != 2 {
		t.Fatalf("revisions %v %v %v", r1, mid.Handle, r2)
	}
	testkit.RecordEvidence(t, "S2-03", map[string]any{"first": r1, "intermediate": mid.Handle, "second": r2})
}

func TestS2_04_SeedIsDeterministicAndIsolated(t *testing.T) {
	spec := fixture.DefaultFirstSlice("imsi-001")
	a, err := fixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	b, err := fixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different state")
	}
	s, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Registrations["imsi-001"] = world.RegistrationState{SUPI: "imsi-001", State: world.RegistrationDeregistered, EndpointIP: world.EndpointForSUPI("imsi-001")}
	snap := s.Snapshot()
	if snap.State.Registrations["imsi-001"].State != world.RegistrationRegistered {
		t.Fatal("seed mutation aliased into store")
	}
	snap.State.Registrations["imsi-001"] = world.RegistrationState{SUPI: "imsi-001", State: world.RegistrationDeregistered, EndpointIP: world.EndpointForSUPI("imsi-001")}
	if s.Snapshot().State.Registrations["imsi-001"].State != world.RegistrationRegistered {
		t.Fatal("snapshot mutation aliased into store")
	}
	testkit.RecordEvidence(t, "S2-04", map[string]any{"handle": s.Handle(), "deterministic": true, "isolated": true})
}
