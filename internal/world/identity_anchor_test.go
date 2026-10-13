package world_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

// Stable joint-Trial SUPI form: exactly the 15-digit value carried by
// ca-provider-common identities["5gc.supi"] for the same subjectRef.
const anchorSUPI = "001010000000001"
const anchorOtherSUPI = "001010000000002"

func anchorSeed() fixture.SeedSpec {
	spec := fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{
			{SUPI: anchorSUPI, State: world.RegistrationRegistered},
			{SUPI: anchorOtherSUPI, State: world.RegistrationRegistered},
		},
		Sessions: []fixture.SessionSeed{
			{SUPI: anchorSUPI, PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}},
			{SUPI: anchorSUPI, PDUSessionID: 11, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}},
			{SUPI: anchorOtherSUPI, PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}},
		},
		PFCPResources: []fixture.PFCPResourceSeed{
			{PFCPResourceRef: "z-res", SUPI: anchorSUPI, PDUSessionID: 10, Lifecycle: world.ResourceEstablished},
			{PFCPResourceRef: "a-res", SUPI: anchorSUPI, PDUSessionID: 10, Lifecycle: world.ResourceEstablished},
			{PFCPResourceRef: "only-11", SUPI: anchorSUPI, PDUSessionID: 11, Lifecycle: world.ResourceEstablished},
		},
	}
	return spec
}

func newAnchorStore(t *testing.T) *world.Store {
	t.Helper()
	st, err := fixture.Build(anchorSeed())
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestIdentityAnchor_SupiStableWithinGeneration(t *testing.T) {
	store := newAnchorStore(t)
	snap := store.Snapshot()
	if snap.Handle.WorldGeneration != "gen-1" {
		t.Fatalf("unexpected generation %q", snap.Handle.WorldGeneration)
	}
	reg, ok := snap.State.Registrations[anchorSUPI]
	if !ok || reg.SUPI != anchorSUPI || reg.State != world.RegistrationRegistered {
		t.Fatalf("registration anchor lost: %#v", reg)
	}
	key := world.SessionKey{SUPI: anchorSUPI, PDUSessionID: 10}
	sess, ok := snap.State.Sessions[key]
	if !ok || sess.SUPI != anchorSUPI || sess.PDUSessionID != 10 {
		t.Fatalf("session anchor lost: %#v", sess)
	}
	// Same pduSessionId under a different SUPI is a different anchor.
	other, ok := snap.State.Sessions[world.SessionKey{SUPI: anchorOtherSUPI, PDUSessionID: 10}]
	if !ok || other.SUPI != anchorOtherSUPI {
		t.Fatalf("cross-SUPI session isolation broken: %#v", other)
	}
	if _, ok := snap.State.Sessions[world.SessionKey{SUPI: anchorSUPI, PDUSessionID: 99}]; ok {
		t.Fatal("unknown session must be absent, not fabricated")
	}
}

func TestIdentityAnchor_MultiSessionNotMerged(t *testing.T) {
	store := newAnchorStore(t)
	snap := store.Snapshot()
	for10 := world.ResourcesFor(snap.State, world.SessionKey{SUPI: anchorSUPI, PDUSessionID: 10})
	for11 := world.ResourcesFor(snap.State, world.SessionKey{SUPI: anchorSUPI, PDUSessionID: 11})
	if len(for10) != 2 || len(for11) != 1 {
		t.Fatalf("session resources merged or lost: 10=%#v 11=%#v", for10, for11)
	}
	if for11[0].PFCPResourceRef != "only-11" {
		t.Fatalf("wrong resource attributed to session 11: %#v", for11[0])
	}
	// Deterministic order: sorted by resource ref, independent of insertion order.
	if for10[0].PFCPResourceRef != "a-res" || for10[1].PFCPResourceRef != "z-res" {
		t.Fatalf("resource order not deterministic: %#v", for10)
	}
}

func TestIdentityAnchor_PfcpTracesToSupiAndSession(t *testing.T) {
	store := newAnchorStore(t)
	snap := store.Snapshot()
	for _, r := range snap.State.PFCPResources {
		key := world.SessionKey{SUPI: r.SUPI, PDUSessionID: r.PDUSessionID}
		if _, ok := snap.State.Sessions[key]; !ok {
			t.Fatalf("orphan PFCP resource without session anchor: %#v", r)
		}
		if _, ok := snap.State.Registrations[r.SUPI]; !ok {
			t.Fatalf("PFCP resource without registration anchor: %#v", r)
		}
	}
}

func TestIdentityAnchor_ResetClearsAllResidue(t *testing.T) {
	store := newAnchorStore(t)
	oldFence := world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}
	const nextSUPI = "001010000000099"
	next, err := fixture.Build(fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{{SUPI: nextSUPI, State: world.RegistrationRegistered}},
	})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := store.Reset(context.Background(), oldFence, "gen-2", "sched-2", next)
	if err != nil {
		t.Fatal(err)
	}
	if handle.WorldGeneration != "gen-2" || handle.WorldRevision != 0 {
		t.Fatalf("bad post-reset handle: %#v", handle)
	}
	snap := store.Snapshot()
	if _, ok := snap.State.Registrations[anchorSUPI]; ok {
		t.Fatal("old SUPI registration survived reset")
	}
	for key := range snap.State.Sessions {
		if key.SUPI == anchorSUPI || key.SUPI == anchorOtherSUPI {
			t.Fatalf("old session survived reset: %#v", key)
		}
	}
	if len(snap.State.PFCPResources) != 0 {
		t.Fatalf("old PFCP resources survived reset: %#v", snap.State.PFCPResources)
	}
	if _, ok := snap.State.Registrations[nextSUPI]; !ok {
		t.Fatalf("new seed SUPI missing: %#v", snap.State.Registrations)
	}
	// Old-generation fence must fail closed, never read the new world.
	if err := store.ValidateFence(oldFence); err == nil {
		t.Fatal("stale generation fence accepted after reset")
	} else if !world.IsCode(err, world.ErrWorldGenerationMismatch) {
		t.Fatalf("wrong fence error: %v", err)
	}
}
