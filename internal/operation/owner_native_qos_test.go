package operation_test

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

// TestOwnerNative_CreateWithFiveQiInstallsDefaultQoSFlow proves the owner
// operation path can carry the session QoS requirement and that a successful
// N4 establishment installs the deterministic default QoS flow, so the
// published PDU-session QoS view converges without consumer invention.
func TestOwnerNative_CreateWithFiveQiInstallsDefaultQoSFlow(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{Establish: upf.EstablishAccept})
	q := createReq()
	q.Spec.Params.FiveQI = 8
	res, ae := c.Operations.Execute(context.Background(), q)
	if ae != nil {
		t.Fatal(ae.Spec)
	}
	if res.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("create result = %+v", res.Spec)
	}
	s := c.Store.Snapshot().State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]
	if s.RequiredFiveQI != 8 || s.UPConnectionState != world.UPConnectionActivated {
		t.Fatalf("session state = %+v", s)
	}
	if !s.Established() || !s.QoSSatisfied() || s.ResolvedFiveQI() != 8 || !s.UserPlaneAvailable() {
		t.Fatalf("derived views = established=%v qosSatisfied=%v resolved=%d available=%v", s.Established(), s.QoSSatisfied(), s.ResolvedFiveQI(), s.UserPlaneAvailable())
	}
	if len(s.QoSFlows) != 1 || s.QoSFlows[0].QFI != world.DefaultQoSFlowQFI || s.QoSFlows[0].FiveQI != 8 {
		t.Fatalf("QoS flows = %+v", s.QoSFlows)
	}
	testkit.RecordEvidence(t, "ONR-08", map[string]any{"result": res, "session": s})
}

// TestOwnerNative_CreateWithoutFiveQiIsHonestlyUnsatisfied keeps the
// QoS-unspecified create path honest: no flow is fabricated.
func TestOwnerNative_CreateWithoutFiveQiIsHonestlyUnsatisfied(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{Establish: upf.EstablishAccept})
	res, ae := c.Operations.Execute(context.Background(), createReq())
	if ae != nil {
		t.Fatal(ae.Spec)
	}
	if res.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("create result = %+v", res.Spec)
	}
	s := c.Store.Snapshot().State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]
	if s.RequiredFiveQI != 0 || len(s.QoSFlows) != 0 || s.QoSSatisfied() || !s.UserPlaneAvailable() {
		t.Fatalf("session state = %+v", s)
	}
	testkit.RecordEvidence(t, "ONR-09", map[string]any{"result": res, "session": s})
}

// TestOwnerNative_CreateRejectsNonPositiveFiveQi fails closed on an invalid
// QoS requirement rather than committing an invalid world state.
func TestOwnerNative_CreateRejectsNonPositiveFiveQi(t *testing.T) {
	c := setup(t, fixture.DefaultFirstSlice("imsi-001"), upf.Behavior{})
	q := createReq()
	q.Spec.Params.FiveQI = -1
	_, ae := c.Operations.Execute(context.Background(), q)
	if ae == nil || ae.Spec.Code != "INVALID_PARAMETER" {
		t.Fatalf("expected INVALID_PARAMETER, got %+v", ae)
	}
	if _, ok := c.Store.Snapshot().State.Sessions[world.SessionKey{SUPI: "imsi-001", PDUSessionID: 10}]; ok {
		t.Fatal("invalid fiveQi mutated world")
	}
}
