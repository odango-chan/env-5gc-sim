package fact_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func setup(t *testing.T) (*world.Store, *fact.Reader) {
	t.Helper()
	st, err := fixture.Build(fixture.DefaultFirstSlice("imsi-001"))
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
	return store, fact.NewReader(store, lock)
}
func req(semantic string, subject contract.SubjectRef) contract.FactReadRequest {
	return contract.NewFactReadRequest("world-1", "gen-1", semantic, subject)
}

func TestS2_05_RegistrationFoundSourceFact(t *testing.T) {
	store, r := setup(t)
	before := store.Handle().WorldRevision
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"}))
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.Resolution != "FOUND" || res.Spec.SourceFact == nil {
		t.Fatalf("bad result %+v", res)
	}
	sf := res.Spec.SourceFact
	if sf.Spec.Value == nil || sf.Spec.Value.RegistrationManagementState != "REGISTERED" || sf.Spec.ContentDigest == "" || sf.Spec.SchemaDigest == "" {
		t.Fatalf("bad source fact %+v", sf)
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("read mutated world")
	}
	testkit.RecordEvidence(t, "S2-05", res)
}

func TestS2_06_PduSessionKnownAbsent(t *testing.T) {
	_, r := setup(t)
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req("PDU_SESSION", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}))
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.Resolution != "KNOWN_ABSENT" || res.Spec.SourceFact == nil || res.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("expected known absent with no fake value: %+v", res)
	}
	testkit.RecordEvidence(t, "S2-06", res)
}

func TestUnsupportedFactSemanticErrorOmitsUnknownEnum(t *testing.T) {
	_, reader := setup(t)
	_, acceptance := reader.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req("UNKNOWN_FACT", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"}))
	if acceptance == nil || acceptance.Spec.Code != "UNSUPPORTED_FACT_SEMANTIC" || acceptance.Spec.FactSemantic != "" {
		t.Fatalf("unsupported fact response is not schema-admissible: %+v", acceptance)
	}
}

func TestS2_07_HistoricalRevisionUnavailable(t *testing.T) {
	_, r := setup(t)
	q := req("PDU_SESSION", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10})
	q.Spec.ReadMode = contract.ReadMode{Mode: "AT_REVISION", Revision: "99"}
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, q)
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.Resolution != "UNAVAILABLE" || res.Spec.ReasonCode != "REVISION_NOT_AVAILABLE" || res.Spec.SourceFact != nil {
		t.Fatalf("bad historical result %+v", res)
	}
	testkit.RecordEvidence(t, "S2-07", map[string]any{"request": q, "result": res})
}

func TestS2_08_PfcpResourceMultiplicityPreserved(t *testing.T) {
	store, r := setup(t)
	f := world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}
	subject := contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}
	_, err := store.Commit(context.Background(), f, nil, func(st *world.State) error {
		st.PFCPResources["z-ref"] = world.PFCPResourceState{PFCPResourceRef: "z-ref", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	one, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req("PFCP_RESOURCE", subject))
	if ae != nil {
		t.Fatal(ae)
	}
	if one.Spec.SourceFact.Spec.Value.ResourceCount != 1 {
		t.Fatal("expected one resource")
	}
	_, err = store.Commit(context.Background(), f, nil, func(st *world.State) error {
		st.PFCPResources["a-ref"] = world.PFCPResourceState{PFCPResourceRef: "a-ref", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	two, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req("PFCP_RESOURCE", subject))
	if ae != nil {
		t.Fatal(ae)
	}
	v := two.Spec.SourceFact.Spec.Value
	if v.ResourceCount != 2 || len(v.Resources) != 2 || v.Resources[0].PFCPResourceRef != "a-ref" || v.Resources[1].PFCPResourceRef != "z-ref" {
		t.Fatalf("multiplicity/order lost: %+v", v)
	}
	testkit.RecordEvidence(t, "S2-08", map[string]any{"one": one, "two": two})
}

func TestS2_09_OrdinaryReadCannotElevateAccess(t *testing.T) {
	_, r := setup(t)
	q := req("UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"})
	q.Spec.CorrelationRefs = []contract.ExplicitRef{{Authority: "caller", Type: "accessClass", Ref: "EVALUATOR_ONLY"}}
	ordinary, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, q)
	if ae != nil {
		t.Fatal(ae)
	}
	eval, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.EvaluatorOnly}, q)
	if ae != nil {
		t.Fatal(ae)
	}
	if ordinary.Spec.SourceFact.Spec.AccessClass != "ORDINARY" || eval.Spec.SourceFact.Spec.AccessClass != "EVALUATOR_ONLY" {
		t.Fatalf("access boundary failed ordinary=%s evaluator=%s", ordinary.Spec.SourceFact.Spec.AccessClass, eval.Spec.SourceFact.Spec.AccessClass)
	}
	testkit.RecordEvidence(t, "S2-09", map[string]any{"ordinary": ordinary, "evaluator": eval})
}
