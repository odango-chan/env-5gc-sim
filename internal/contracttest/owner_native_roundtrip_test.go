package contracttest

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

// TestS0_06OwnerNativeFactReadRoundTrip proves that the values produced by the
// owner fact reader for every extended semantic round-trip through strict JSON
// and satisfy the C2 cross-record invariants against the committed schema lock.
// Schema validity itself stays owned by scripts/contract_gate.py (TestS0_01);
// this test keeps the producer and canonical machine contract aligned.
func TestS0_06OwnerNativeFactReadRoundTrip(t *testing.T) {
	lock := loadLock(t)
	st, err := fixture.Build(fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{{SUPI: "imsi-001", State: world.RegistrationRegistered, ContextPresent: true}},
		Sessions:      []fixture.SessionSeed{{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1, SD: "000001"}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	realLock, err := fact.LoadSchemaLock(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	reader := fact.NewReader(store, realLock)
	cases := []struct {
		semantic string
		subject  contract.SubjectRef
	}{
		{"UE_REGISTRATION", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"}},
		{"UE_REGISTRATION_CONTEXT", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"}},
		{"PDU_SESSION", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}},
		{"USER_PLANE_CONNECTIVITY", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}},
		{"PFCP_RESOURCE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}},
	}
	before := store.Handle().WorldRevision
	for _, tc := range cases {
		res, ae := reader.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, contract.NewFactReadRequest("world-1", "gen-1", tc.semantic, tc.subject))
		if ae != nil {
			t.Fatalf("%s: acceptance error %+v", tc.semantic, ae.Spec)
		}
		raw, err := contractcodec.CanonicalJSON(res)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := contractcodec.ParseJSON(raw)
		if err != nil {
			t.Fatalf("%s: strict parse: %v", tc.semantic, err)
		}
		if err := ValidateC2(parsed, lock); err != nil {
			t.Fatalf("%s: C2 round-trip: %v", tc.semantic, err)
		}
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("fact read round-trip mutated world")
	}
}
