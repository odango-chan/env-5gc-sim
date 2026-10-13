package operation_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func transferSpec() fixture.SeedSpec {
	return fixture.SeedSpec{Registrations: []fixture.RegistrationSeed{
		{SUPI: "001019876543210", State: world.RegistrationRegistered, ContextPresent: true},
		{SUPI: "001019876543211", State: world.RegistrationRegistered, ContextPresent: true},
	}}
}

func transferReq(semantic string, subject contract.SubjectRef) contract.OperationRequest {
	return contract.NewOperationRequest("world-1", "gen-1", semantic, subject, contract.SchedulerWaitBudget{
		SchedulerBindingRef: "sched-1", LogicalDuration: "5s",
	})
}

func TestTransferResourceLifecycleIsOwnerLocalAndReconcilable(t *testing.T) {
	c := setup(t, transferSpec(), upf.Behavior{})
	transferID := "tr-e00-001"

	edge := transferReq("EDGE_CACHE_ENSURE", contract.SubjectRef{Kind: "TRANSFER", TransferID: transferID})
	if got, ae := c.Operations.Execute(context.Background(), edge); ae != nil || got.Spec.ResultCode != "COMPLETED" || got.Spec.BackendEffectDispatch != "NOT_DISPATCHED" {
		t.Fatalf("edge ensure result=%+v ae=%+v", got, ae)
	}
	if got, ae := c.Operations.Execute(context.Background(), transferReq("EDGE_CACHE_RECONCILE", edge.Spec.SubjectRef)); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("edge reconcile result=%+v ae=%+v", got, ae)
	}

	create := transferReq("VIRTUAL_GROUP_CREATE", contract.SubjectRef{Kind: "TRANSFER", TransferID: transferID})
	create.Spec.Params = &contract.OperationParams{
		SenderSUPI:      "001019876543210",
		ReceiverSUPIs:   []string{"001019876543211"},
		DurationSeconds: 3600,
		FiveQI:          7,
	}
	created, ae := c.Operations.Execute(context.Background(), create)
	if ae != nil || created.Spec.ResultCode != "COMPLETED" || created.Spec.Output == nil || created.Spec.Output.GroupID == "" {
		t.Fatalf("create result=%+v ae=%+v", created, ae)
	}
	groupID := created.Spec.Output.GroupID

	reconciledCreate, ae := c.Operations.Execute(context.Background(), transferReq("VIRTUAL_GROUP_RECONCILE_CREATE", contract.SubjectRef{Kind: "TRANSFER", TransferID: transferID}))
	if ae != nil || reconciledCreate.Spec.ResultCode != "COMPLETED" || reconciledCreate.Spec.Output == nil || reconciledCreate.Spec.Output.GroupID != groupID {
		t.Fatalf("reconcile create=%+v ae=%+v", reconciledCreate, ae)
	}

	members := []contract.MemberEndpoint{
		{IMSI: "001019876543210", IP: world.EndpointForSUPI("001019876543210")},
		{IMSI: "001019876543211", IP: world.EndpointForSUPI("001019876543211")},
	}
	assign := transferReq("VIRTUAL_GROUP_ASSIGN_MEMBERS", contract.SubjectRef{Kind: "VIRTUAL_GROUP", TransferID: transferID, GroupID: groupID})
	assign.Spec.Params = &contract.OperationParams{Members: members}
	if got, ae := c.Operations.Execute(context.Background(), assign); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("assign result=%+v ae=%+v", got, ae)
	}
	reconcileMembers := transferReq("VIRTUAL_GROUP_RECONCILE_MEMBERS", assign.Spec.SubjectRef)
	reconcileMembers.Spec.Params = &contract.OperationParams{Members: members}
	if got, ae := c.Operations.Execute(context.Background(), reconcileMembers); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("reconcile members=%+v ae=%+v", got, ae)
	}

	boost := transferReq("TRANSFER_QOS_BOOST", contract.SubjectRef{Kind: "TRANSFER", TransferID: transferID})
	if got, ae := c.Operations.Execute(context.Background(), boost); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("qos boost=%+v ae=%+v", got, ae)
	}
	if got, ae := c.Operations.Execute(context.Background(), transferReq("TRANSFER_QOS_RECONCILE", boost.Spec.SubjectRef)); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("qos reconcile=%+v ae=%+v", got, ae)
	}

	release := transferReq("VIRTUAL_GROUP_RELEASE", assign.Spec.SubjectRef)
	if got, ae := c.Operations.Execute(context.Background(), release); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("release=%+v ae=%+v", got, ae)
	}
	if got, ae := c.Operations.Execute(context.Background(), transferReq("VIRTUAL_GROUP_RECONCILE_RELEASE", assign.Spec.SubjectRef)); ae != nil || got.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("release reconcile=%+v ae=%+v", got, ae)
	}

	snap := c.Store.Snapshot()
	group := snap.State.VirtualGroups[transferID]
	if group.GroupID != groupID || group.State != "RELEASED" || group.QoSBoostState != "COMMITTED" || len(group.Members) != 2 {
		t.Fatalf("final owner state=%+v", group)
	}
	if c.Fabric.Count() != 0 {
		t.Fatalf("owner-local transfer resources must not create protocol transactions: %d", c.Fabric.Count())
	}
}

func TestTransferReconcileReportsNotCommittedWithoutBlindMutation(t *testing.T) {
	c := setup(t, transferSpec(), upf.Behavior{})
	subject := contract.SubjectRef{Kind: "TRANSFER", TransferID: "tr-absent"}
	for _, semantic := range []string{"EDGE_CACHE_RECONCILE", "VIRTUAL_GROUP_RECONCILE_CREATE", "TRANSFER_QOS_RECONCILE"} {
		got, ae := c.Operations.Execute(context.Background(), transferReq(semantic, subject))
		if ae != nil || got.Spec.ResultCode != "NOT_COMMITTED" || got.Spec.BackendEffectDispatch != "NOT_DISPATCHED" {
			t.Fatalf("%s result=%+v ae=%+v", semantic, got, ae)
		}
	}
	if c.Store.Handle().WorldRevision != 0 {
		t.Fatalf("reconcile-only reads mutated owner world: rev=%d", c.Store.Handle().WorldRevision)
	}
}
