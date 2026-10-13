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

// Joint-Trial SUPI form shared with ca-provider-common 5gc.supi.
const anchorReaderSUPI = "001010000000001"

func readerFor(t *testing.T, store *world.Store) *fact.Reader {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	lock, err := fact.LoadSchemaLock(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return fact.NewReader(store, lock)
}

func anchorSetup(t *testing.T) (*world.Store, *fact.Reader) {
	t.Helper()
	spec := fixture.DefaultFirstSlice(anchorReaderSUPI)
	spec.Sessions = []fixture.SessionSeed{
		{SUPI: anchorReaderSUPI, PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}},
	}
	spec.PFCPResources = []fixture.PFCPResourceSeed{
		{PFCPResourceRef: "pfcp-a", SUPI: anchorReaderSUPI, PDUSessionID: 10, Lifecycle: world.ResourceEstablished},
	}
	st, err := fixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return store, readerFor(t, store)
}

func TestIdentityAnchor_RegistrationBindsSupiAndFence(t *testing.T) {
	_, r := anchorSetup(t)
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
		req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: anchorReaderSUPI}))
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.Resolution != "FOUND" {
		t.Fatalf("expected FOUND, got %+v", res.Spec)
	}
	sf := res.Spec.SourceFact
	if sf == nil || sf.Spec.SubjectRef.SUPI != anchorReaderSUPI {
		t.Fatalf("subject anchor lost in material: %#v", sf)
	}
	if sf.Spec.WorldRef != "world-1" || sf.Spec.WorldGeneration != "gen-1" || sf.Spec.SourceAuthority != "env-5gc-sim" {
		t.Fatalf("provenance fence lost: %#v", sf.Spec)
	}
	// Replay is deterministic: same world/revision/query yields same digest.
	again, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
		req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: anchorReaderSUPI}))
	if ae != nil {
		t.Fatal(ae)
	}
	if again.Spec.SourceFact.Spec.ContentDigest != sf.Spec.ContentDigest {
		t.Fatal("identical read produced different content digest")
	}
}

func TestIdentityAnchor_UnknownSupiIsKnownAbsent(t *testing.T) {
	_, r := anchorSetup(t)
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
		req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: "001010000000099"}))
	if ae != nil {
		t.Fatal(ae)
	}
	// 0 match -> authoritative absence, never a guessed identity.
	if res.Spec.Resolution != "KNOWN_ABSENT" || res.Spec.SourceFact == nil {
		t.Fatalf("expected KNOWN_ABSENT material, got %+v", res.Spec)
	}
	if res.Spec.SourceFact.Spec.Value != nil {
		t.Fatal("KNOWN_ABSENT must not carry a fabricated value object")
	}
}

func TestIdentityAnchor_SessionIdentityIsExact(t *testing.T) {
	_, r := anchorSetup(t)
	read := func(supi string, id int) string {
		res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
			req("PDU_SESSION", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: supi, PDUSessionID: id}))
		if ae != nil {
			t.Fatal(ae)
		}
		return res.Spec.Resolution
	}
	if got := read(anchorReaderSUPI, 10); got != "FOUND" {
		t.Fatalf("exact session not FOUND: %s", got)
	}
	// Same SUPI, other session id: absent, not merged.
	if got := read(anchorReaderSUPI, 11); got != "KNOWN_ABSENT" {
		t.Fatalf("sibling session id must be KNOWN_ABSENT: %s", got)
	}
	// Same session id, other SUPI: absent, not merged.
	if got := read("001010000000002", 10); got != "KNOWN_ABSENT" {
		t.Fatalf("cross-SUPI session must be KNOWN_ABSENT: %s", got)
	}
}

func TestIdentityAnchor_PfcpTracesToSession(t *testing.T) {
	_, r := anchorSetup(t)
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
		req("PFCP_RESOURCE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: anchorReaderSUPI, PDUSessionID: 10}))
	if ae != nil {
		t.Fatal(ae)
	}
	v := res.Spec.SourceFact.Spec.Value
	if res.Spec.Resolution != "FOUND" || v.ResourceCount != 1 || v.Resources[0].PFCPResourceRef != "pfcp-a" {
		t.Fatalf("PFCP linkage broken: %+v", res.Spec)
	}
	// Sibling session has no PFCP resource: absent, not attributed.
	sib, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary},
		req("PFCP_RESOURCE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: anchorReaderSUPI, PDUSessionID: 11}))
	if ae != nil {
		t.Fatal(ae)
	}
	if sib.Spec.Resolution != "KNOWN_ABSENT" {
		t.Fatalf("sibling PFCP must be KNOWN_ABSENT: %+v", sib.Spec)
	}
}

func TestIdentityAnchor_StaleGenerationFailsClosed(t *testing.T) {
	_, r := anchorSetup(t)
	q := req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: anchorReaderSUPI})
	q.Spec.WorldGeneration = "gen-stale"
	_, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, q)
	if ae == nil || ae.Spec.Code != "WORLD_GENERATION_MISMATCH" {
		t.Fatalf("stale generation must fail closed, got %+v", ae)
	}
}
