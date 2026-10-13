package operation_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func setup(t *testing.T, spec fixture.SeedSpec, behavior upf.Behavior) *testkit.Composition {
	t.Helper()
	st, err := fixture.Build(spec)
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return testkit.NewComposition(store, behavior)
}
func createReq() contract.OperationRequest {
	q := contract.NewOperationRequest("world-1", "gen-1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
	q.Spec.Params = &contract.OperationParams{DNN: "internet", SNSSAI: &contract.SNSSAI{SST: 1, SD: "000001"}}
	q.Spec.CallerCorrelationRefs = []contract.ExplicitRef{{Authority: "ca-runtime", Type: "runId", Ref: "run-1"}}
	return q
}
func cleanupReq(ref string) contract.OperationRequest {
	return contract.NewOperationRequest("world-1", "gen-1", "PFCP_RESOURCE_CLEANUP", contract.SubjectRef{Kind: "PFCP_RESOURCE", SUPI: "imsi-001", PDUSessionID: 10, PFCPResourceRef: ref}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
}

func TestS2_10_CreateCompletesThroughLocalPfcpPath(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{Establish: upf.EstablishAccept})
	res, ae := c.Operations.Execute(context.Background(), createReq())
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.ResultCode != "COMPLETED" || res.Spec.BackendEffectDispatch != "DISPATCHED" || res.Spec.StartWorldRevision != "0" || res.Spec.EndWorldRevision != "3" || len(res.Spec.ProtocolTransactionRefs) != 1 {
		t.Fatalf("bad create result %+v", res)
	}
	snap := c.Store.Snapshot()
	s := snap.State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]
	if s.Lifecycle != world.SessionEstablished || len(world.ResourcesFor(snap.State, world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10})) != 1 {
		t.Fatalf("bad final state %+v", snap)
	}
	testkit.RecordEvidence(t, "S2-10", map[string]any{"result": res, "handle": snap.Handle, "fabricCount": c.Fabric.Count()})
}

func TestS2_20_DispatchedCreateExposesExactCleanupHandle(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{Establish: upf.EstablishAccept})
	res, ae := c.Operations.Execute(context.Background(), createReq())
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.ResultCode != "COMPLETED" || res.Spec.PFCPResourceRef == "" {
		t.Fatalf("dispatched create did not expose cleanup handle: %+v", res.Spec)
	}
	resources := world.ResourcesFor(c.Store.Snapshot().State, world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10})
	if len(resources) != 1 || resources[0].PFCPResourceRef != res.Spec.PFCPResourceRef {
		t.Fatalf("result handle does not identify materialized resource: result=%q resources=%+v", res.Spec.PFCPResourceRef, resources)
	}
	testkit.RecordEvidence(t, "S2-20", map[string]any{"result": res, "resourceCount": len(resources)})
}

func TestS2_11_CreateConflictingResourceInvalidPrestate(t *testing.T) {
	spec := fixture.DefaultFirstSlice("imsi-001")
	spec.PFCPResources = []fixture.PFCPResourceSeed{{PFCPResourceRef: "orphan", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}}
	c := setup(t, spec, upf.Behavior{})
	before := c.Store.Snapshot()
	res, ae := c.Operations.Execute(context.Background(), createReq())
	if ae != nil {
		t.Fatal(ae)
	}
	after := c.Store.Snapshot()
	if res.Spec.ResultCode != "INVALID_PRESTATE" || res.Spec.BackendEffectDispatch != "NOT_DISPATCHED" || c.Fabric.Count() != 0 || after.Handle.WorldRevision != before.Handle.WorldRevision || len(after.State.PFCPResources) != 1 {
		t.Fatalf("prestate gate failed result=%+v fabric=%d before=%+v after=%+v", res, c.Fabric.Count(), before.Handle, after.Handle)
	}
	testkit.RecordEvidence(t, "S2-11", map[string]any{"result": res, "dispatchCount": c.Fabric.Count(), "resourceCount": len(after.State.PFCPResources)})
}

func TestS2_12_ExactCleanupAndAlreadyAbsentNoop(t *testing.T) {
	spec := fixture.DefaultFirstSlice("imsi-001")
	spec.Sessions = []fixture.SessionSeed{{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}}}
	spec.PFCPResources = []fixture.PFCPResourceSeed{{PFCPResourceRef: "r1", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}, {PFCPResourceRef: "r2", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}}
	c := setup(t, spec, upf.Behavior{})
	first, ae := c.Operations.Execute(context.Background(), cleanupReq("r1"))
	if ae != nil {
		t.Fatal(ae)
	}
	if first.Spec.ResultCode != "COMPLETED" || first.Spec.BackendEffectDispatch != "DISPATCHED" || first.Spec.EndWorldRevision != "2" {
		t.Fatalf("bad cleanup %+v", first)
	}
	snap := c.Store.Snapshot()
	if _, ok := snap.State.PFCPResources["r1"]; ok {
		t.Fatal("r1 not removed")
	}
	if _, ok := snap.State.PFCPResources["r2"]; !ok {
		t.Fatal("unrelated r2 removed")
	}
	count := c.Fabric.Count()
	second, ae := c.Operations.Execute(context.Background(), cleanupReq("r1"))
	if ae != nil {
		t.Fatal(ae)
	}
	if second.Spec.ResultCode != "COMPLETED" || second.Spec.BackendEffectDispatch != "NOT_DISPATCHED" || second.Spec.ReasonCode != "ALREADY_ABSENT" || second.Spec.StartWorldRevision != second.Spec.EndWorldRevision || c.Fabric.Count() != count {
		t.Fatalf("bad no-op cleanup %+v", second)
	}
	testkit.RecordEvidence(t, "S2-12", map[string]any{"first": first, "second": second, "remaining": snap.State.PFCPResources})
}

func TestS2_13_StaleGenerationAndRevisionFailBeforeDispatch(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{})
	before := c.Store.Snapshot()
	stale := createReq()
	stale.Spec.WorldGeneration = "gen-old"
	_, ae := c.Operations.Execute(context.Background(), stale)
	if ae == nil || ae.Spec.Code != "WORLD_GENERATION_MISMATCH" {
		t.Fatalf("bad stale error %+v", ae)
	}
	rev := createReq()
	rev.Spec.ExpectedWorldRevision = "9"
	_, ae2 := c.Operations.Execute(context.Background(), rev)
	if ae2 == nil || ae2.Spec.Code != "EXPECTED_REVISION_MISMATCH" {
		t.Fatalf("bad revision error %+v", ae2)
	}
	after := c.Store.Snapshot()
	if c.Fabric.Count() != 0 || after.Handle.WorldRevision != before.Handle.WorldRevision {
		t.Fatalf("acceptance failure had side effect fabric=%d after=%+v", c.Fabric.Count(), after.Handle)
	}
	testkit.RecordEvidence(t, "S2-13", map[string]any{"stale": ae, "revision": ae2, "dispatchCount": c.Fabric.Count()})
}

func TestS2_14_CallerCorrelationDoesNotDeduplicateBackendOperation(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{})
	q := cleanupReq("missing")
	q.Spec.CallerCorrelationRefs = []contract.ExplicitRef{{Authority: "ca-runtime", Type: "invocationRef", Ref: "same"}}
	a, ae := c.Operations.Execute(context.Background(), q)
	if ae != nil {
		t.Fatal(ae)
	}
	b, ae := c.Operations.Execute(context.Background(), q)
	if ae != nil {
		t.Fatal(ae)
	}
	if a.Spec.BackendOperationRef == b.Spec.BackendOperationRef {
		t.Fatalf("backend operation deduplicated: %s", a.Spec.BackendOperationRef)
	}
	testkit.RecordEvidence(t, "S2-14", map[string]any{"first": a, "second": b})
}

func TestReleaseCompletesThroughExactPfcpPath(t *testing.T) {
	spec := fixture.DefaultFirstSlice("imsi-001")
	spec.Sessions = []fixture.SessionSeed{{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}}}
	spec.PFCPResources = []fixture.PFCPResourceSeed{{PFCPResourceRef: "r1", SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.ResourceEstablished}}
	c := setup(t, spec, upf.Behavior{})
	q := contract.NewOperationRequest("world-1", "gen-1", "PDU_SESSION_RELEASE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
	res, ae := c.Operations.Execute(context.Background(), q)
	if ae != nil {
		t.Fatal(ae)
	}
	if res.Spec.ResultCode != "COMPLETED" || res.Spec.StartWorldRevision != "0" || res.Spec.EndWorldRevision != "3" {
		t.Fatalf("bad release result %+v", res)
	}
	snap := c.Store.Snapshot()
	if _, ok := snap.State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]; ok {
		t.Fatal("session not removed")
	}
	if _, ok := snap.State.PFCPResources["r1"]; ok {
		t.Fatal("PFCP resource not removed")
	}
}

func TestUnsupportedOperationFailsBeforeBackendAllocation(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{})
	q := contract.NewOperationRequest("world-1", "gen-1", "SOMETHING_NEW", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
	_, ae := c.Operations.Execute(context.Background(), q)
	if ae == nil || ae.Spec.Code != "UNSUPPORTED_OPERATION" || ae.Spec.OperationSemantic != "" {
		t.Fatalf("expected unsupported operation acceptance error, got %+v", ae)
	}
	if c.Fabric.Count() != 0 {
		t.Fatal("unsupported operation dispatched backend effect")
	}
	if _, ok := c.Journal.Entry("backend-operation-001"); ok {
		t.Fatal("unsupported operation allocated backend operation")
	}
}

func TestConcurrentCreateReservesSubjectOnce(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{Establish: upf.EstablishAccept})
	results := make(chan contract.OperationResult, 2)
	errs := make(chan *contract.OperationAcceptanceError, 2)
	for i := 0; i < 2; i++ {
		go func() {
			r, ae := c.Operations.Execute(context.Background(), createReq())
			results <- r
			errs <- ae
		}()
	}
	completed, invalid := 0, 0
	for i := 0; i < 2; i++ {
		if ae := <-errs; ae != nil {
			t.Fatalf("unexpected acceptance error %+v", ae)
		}
		r := <-results
		switch r.Spec.ResultCode {
		case "COMPLETED":
			completed++
		case "INVALID_PRESTATE":
			invalid++
		default:
			t.Fatalf("unexpected result %+v", r)
		}
	}
	if completed != 1 || invalid != 1 {
		t.Fatalf("reservation failed completed=%d invalid=%d", completed, invalid)
	}
	if got := len(world.ResourcesFor(c.Store.Snapshot().State, world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10})); got != 1 {
		t.Fatalf("expected one PFCP resource, got %d", got)
	}
}
