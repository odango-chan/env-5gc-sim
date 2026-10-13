package operation_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

const qosSUPIA = "001010000000001"
const qosSUPIB = "001010000000002"

func qosSeed() fixture.SeedSpec {
	return fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{
			{SUPI: qosSUPIA, State: world.RegistrationRegistered, ContextPresent: true},
			{SUPI: qosSUPIB, State: world.RegistrationRegistered, ContextPresent: true},
		},
		Sessions: []fixture.SessionSeed{
			{SUPI: qosSUPIA, PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1, SD: "000000"}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 9, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 9}, {QFI: 5, FiveQI: 4}}},
			{SUPI: qosSUPIB, PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "private", SNSSAI: world.SNSSAI{SST: 2, SD: "010203"}, UPConnectionState: world.UPConnectionDeactivated, RequiredFiveQI: 5, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 5}}},
		},
		PFCPResources: []fixture.PFCPResourceSeed{
			{PFCPResourceRef: "pfcp-a", SUPI: qosSUPIA, PDUSessionID: 10, Lifecycle: world.ResourceEstablished},
			{PFCPResourceRef: "pfcp-b", SUPI: qosSUPIB, PDUSessionID: 10, Lifecycle: world.ResourceEstablished},
		},
	}
}

func modifyQoSRequest(supi string, sessionID, fiveQi int) contract.OperationRequest {
	request := contract.NewOperationRequest("world-1", "gen-1", "PDU_SESSION_MODIFY_QOS", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: supi, PDUSessionID: sessionID}, contract.SchedulerWaitBudget{SchedulerBindingRef: "sched-1", LogicalDuration: "5s"})
	request.Spec.Params = &contract.OperationParams{FiveQI: fiveQi}
	return request
}

func TestPduSessionModifyQoSChangesOnlyRequestedSessionQoS(t *testing.T) {
	c := setup(t, qosSeed(), upf.Behavior{})
	before := c.Store.Snapshot()
	request := modifyQoSRequest(qosSUPIA, 10, 7)
	result, acceptance := c.Operations.Execute(context.Background(), request)
	if acceptance != nil || result.Spec.ResultCode != "COMPLETED" || result.Spec.BackendEffectDispatch != "NOT_DISPATCHED" || result.Spec.StartWorldRevision != "0" || result.Spec.EndWorldRevision != "1" {
		t.Fatalf("modify result=%+v acceptance=%+v", result, acceptance)
	}
	after := c.Store.Snapshot()
	want := before.State
	targetKey := world.SessionKey{SUPI: qosSUPIA, PDUSessionID: 10}
	target := want.Sessions[targetKey]
	target.RequiredFiveQI = 7
	target.QoSFlows[0].FiveQI = 7
	want.Sessions[targetKey] = target
	if !reflect.DeepEqual(after.State, want) {
		t.Fatalf("mutation escaped target required5qi and QFI 1 update\nwant=%+v\ngot=%+v", want, after.State)
	}
	if result.Spec.EndWorldRevision != "1" || after.Handle.WorldRevision != 1 {
		t.Fatalf("changed mutation revision = %s / %d", result.Spec.EndWorldRevision, after.Handle.WorldRevision)
	}
	repeat, acceptance := c.Operations.Execute(context.Background(), request)
	if acceptance != nil || repeat.Spec.ResultCode != "COMPLETED" || repeat.Spec.StartWorldRevision != "1" || repeat.Spec.EndWorldRevision != "1" || c.Store.Handle().WorldRevision != 1 {
		t.Fatalf("idempotent modify=%+v acceptance=%+v currentRevision=%d", repeat, acceptance, c.Store.Handle().WorldRevision)
	}
}

func TestPduSessionModifyQoSCreatesMissingDefaultFlowAndRejectsInvalidPrestate(t *testing.T) {
	seed := qosSeed()
	seed.Sessions[0].QoSFlows = []world.QoSFlowState{{QFI: 5, FiveQI: 4}}
	c := setup(t, seed, upf.Behavior{})
	result, acceptance := c.Operations.Execute(context.Background(), modifyQoSRequest(qosSUPIA, 10, 7))
	if acceptance != nil || result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("create default flow result=%+v acceptance=%+v", result, acceptance)
	}
	after := c.Store.Snapshot().State.Sessions[world.SessionKey{SUPI: qosSUPIA, PDUSessionID: 10}]
	if !reflect.DeepEqual(after.QoSFlows, []world.QoSFlowState{{QFI: 5, FiveQI: 4}, {QFI: 1, FiveQI: 7}}) {
		t.Fatalf("missing default flow was not added while preserving others: %+v", after.QoSFlows)
	}
	invalid := []struct {
		name    string
		request contract.OperationRequest
	}{
		{name: "absent", request: modifyQoSRequest("001010000000003", 10, 7)},
		{name: "non-established", request: modifyQoSRequest(qosSUPIA, 99, 7)},
		{name: "fiveqi-zero", request: modifyQoSRequest(qosSUPIA, 10, 0)},
	}
	// Add a present but non-established target so the state remains valid.
	seed.Sessions = append(seed.Sessions, fixture.SessionSeed{SUPI: qosSUPIA, PDUSessionID: 99, Lifecycle: world.SessionCreating, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}})
	c2 := setup(t, seed, upf.Behavior{})
	for _, test := range invalid {
		t.Run(test.name, func(t *testing.T) {
			before := c2.Store.Snapshot()
			result, acceptance := c2.Operations.Execute(context.Background(), test.request)
			after := c2.Store.Snapshot()
			if acceptance != nil || result.Spec.ResultCode != "INVALID_PRESTATE" || result.Spec.BackendEffectDispatch != "NOT_DISPATCHED" || before.Handle.WorldRevision != after.Handle.WorldRevision || !reflect.DeepEqual(before.State, after.State) {
				t.Fatalf("invalid prestate result=%+v acceptance=%+v before=%+v after=%+v", result, acceptance, before.Handle, after.Handle)
			}
		})
	}
}

func TestPduSessionModifyQoSRejectsFieldsOutsideCanonicalRequestShape(t *testing.T) {
	c := setup(t, qosSeed(), upf.Behavior{})
	for _, test := range []struct {
		name    string
		request contract.OperationRequest
	}{
		{name: "extra-param", request: func() contract.OperationRequest {
			q := modifyQoSRequest(qosSUPIA, 10, 7)
			q.Spec.Params.DNN = "other"
			return q
		}()},
		{name: "extra-subject-field", request: func() contract.OperationRequest {
			q := modifyQoSRequest(qosSUPIA, 10, 7)
			q.Spec.SubjectRef.TransferID = "transfer-1"
			return q
		}()},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := c.Store.Snapshot()
			result, acceptance := c.Operations.Execute(context.Background(), test.request)
			after := c.Store.Snapshot()
			if acceptance == nil || acceptance.Spec.Code != "INVALID_PARAMETER" || acceptance.Spec.OperationSemantic != "PDU_SESSION_MODIFY_QOS" || result.Spec.ResultCode != "" || !reflect.DeepEqual(before.State, after.State) || before.Handle.WorldRevision != after.Handle.WorldRevision {
				t.Fatalf("out-of-contract request result=%+v acceptance=%+v before=%+v after=%+v", result, acceptance, before.Handle, after.Handle)
			}
		})
	}
}
