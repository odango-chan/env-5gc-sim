package endpoint_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func comp(t *testing.T, b upf.Behavior) *testkit.Composition {
	t.Helper()
	st, err := fixture.Build(fixture.DefaultFirstSlice("imsi-001"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return testkit.NewComposition(store, b)
}
func opReq() contract.OperationRequest {
	q := contract.NewOperationRequest("world-1", "gen-1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
	q.Spec.Params = &contract.OperationParams{DNN: "internet", SNSSAI: &contract.SNSSAI{SST: 1, SD: "000001"}}
	return q
}

func TestS2_15_DeliveredPfcpEstablishmentCommitsResource(t *testing.T) {
	c := comp(t, upf.Behavior{Establish: upf.EstablishAccept, ResponseDelayToken: "late"})
	m := pfcp.SessionEstablishmentRequest{TransactionRef: "tx-direct", BackendOperationRef: "op-direct", Fence: world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"}, SUPI: "imsi-001", PDUSessionID: 10, PFCPResourceRef: "pfcp-direct"}
	if err := c.Fabric.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: m}); err != nil {
		t.Fatal(err)
	}
	snap := c.Store.Snapshot()
	r, ok := snap.State.PFCPResources["pfcp-direct"]
	if !ok || r.Lifecycle != world.ResourceEstablished || snap.Handle.WorldRevision != 1 {
		t.Fatalf("resource commit missing %+v", snap)
	}
	testkit.RecordEvidence(t, "S2-15", map[string]any{"transactionRef": "tx-direct", "resource": r, "revision": snap.Handle.WorldRevision})
}

func TestS2_16_EndpointRejectHasNoSuccessfulPfcpResource(t *testing.T) {
	c := comp(t, upf.Behavior{Establish: upf.EstablishReject, RejectReason: "NO_CAPACITY"})
	res, ae := c.Operations.Execute(context.Background(), opReq())
	if ae != nil {
		t.Fatal(ae)
	}
	snap := c.Store.Snapshot()
	s := snap.State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]
	if res.Spec.ResultCode != "REJECTED" || len(snap.State.PFCPResources) != 0 || s.Lifecycle != world.SessionFailedOrRecovery {
		t.Fatalf("reject semantics failed result=%+v state=%+v", res, snap)
	}
	testkit.RecordEvidence(t, "S2-16", map[string]any{"result": res, "session": s, "resourceCount": len(snap.State.PFCPResources)})
}

func TestS2_17_WaitExpiryDoesNotStopBackendProgress(t *testing.T) {
	c := comp(t, upf.Behavior{Establish: upf.EstablishAccept, ResponseDelayToken: "late"})
	returned, ae := c.Operations.Execute(context.Background(), opReq())
	if ae != nil {
		t.Fatal(ae)
	}
	if returned.Spec.ResultCode != "WAIT_EXPIRED" || returned.Spec.EndWorldRevision != "2" {
		t.Fatalf("expected wait expired at revision 2: %+v", returned)
	}
	before := c.Store.Snapshot()
	if before.State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}].Lifecycle != world.SessionCreating || len(before.State.PFCPResources) != 1 {
		t.Fatalf("bad partial state %+v", before)
	}
	c.Scheduler.RunAll()
	after := c.Store.Snapshot()
	if after.Handle.WorldRevision != 3 || after.State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}].Lifecycle != world.SessionEstablished {
		t.Fatalf("backend did not progress %+v", after)
	}
	if returned.Spec.ResultCode != "WAIT_EXPIRED" || returned.Spec.EndWorldRevision != "2" {
		t.Fatal("historical returned result mutated")
	}
	entry, ok := c.Journal.Entry(returned.Spec.BackendOperationRef)
	if !ok || entry.Returned == nil || entry.Returned.Spec.ResultCode != "WAIT_EXPIRED" || entry.Terminal == nil {
		t.Fatalf("journal progression missing %+v", entry)
	}
	testkit.RecordEvidence(t, "S2-17", map[string]any{"returned": returned, "before": before.Handle, "after": after.Handle, "journal": entry.Lifecycle})
}
