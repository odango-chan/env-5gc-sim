package app

import (
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/fixture"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

func testSeedNetworkPolicy(dnn string, sst int, sd string, sessionID int, fiveQI int) map[string]any {
	policy := config.SeedNetworkPolicy{
		PolicyRef: "ca-lab/reference-5gc-network-policy@v1",
		Revision: 1,
		DNN: dnn, SST: sst, SD: sd, PDUSessionID: sessionID, FiveQI: fiveQI,
	}
	policy.Digest = config.NetworkPolicyDigest(policy)
	return map[string]any{
		"policyRef": policy.PolicyRef,
		"revision": policy.Revision,
		"dnn": policy.DNN,
		"sst": policy.SST,
		"sd": policy.SD,
		"pduSessionId": policy.PDUSessionID,
		"fiveQi": policy.FiveQI,
		"digest": policy.Digest,
	}
}

func TestRegisteredActiveSeedUsesDeclaredNetworkPolicy(t *testing.T) {
	params := map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"networkPolicy": testSeedNetworkPolicy("ims", 2, "00ABCD", 11, 9),
	}
	seed, err := seedFrom(config.SeedProfileRegisteredActivePDUSessions, params)
	if err != nil {
		t.Fatal(err)
	}
	state, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, supi := range []string{"001019876543210", "001019876543211"} {
		session, ok := state.Sessions[world.SessionKey{SUPI: supi, PDUSessionID: 11}]
		if !ok {
			t.Fatalf("missing declared session for %s", supi)
		}
		if session.DNN != "ims" || session.SNSSAI.SST != 2 || session.SNSSAI.SD != "00ABCD" {
			t.Fatalf("network policy drift for %s: %+v", supi, session)
		}
		if session.RequiredFiveQI != 9 || session.ResolvedFiveQI() != 9 || !session.QoSSatisfied() {
			t.Fatalf("qos policy drift for %s: required=%d resolved=%d satisfied=%v", supi, session.RequiredFiveQI, session.ResolvedFiveQI(), session.QoSSatisfied())
		}
		if session.UPConnectionState != world.UPConnectionActivated || session.Lifecycle != world.SessionEstablished {
			t.Fatalf("baseline session not active/established for %s: %+v", supi, session)
		}
	}
}

func TestRegisteredActiveSeedChangesWithPolicy(t *testing.T) {
	base := map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"networkPolicy": testSeedNetworkPolicy("enterprise", 3, "ABCDEF", 12, 5),
	}
	seed, err := seedFrom(config.SeedProfileRegisteredActivePDUSessions, base)
	if err != nil {
		t.Fatal(err)
	}
	state, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	session, ok := state.Sessions[world.SessionKey{SUPI: "001019876543210", PDUSessionID: 12}]
	if !ok {
		t.Fatal("policy-specific PDU session was not materialized")
	}
	if session.DNN != "enterprise" || session.SNSSAI.SST != 3 || session.SNSSAI.SD != "ABCDEF" || session.ResolvedFiveQI() != 5 {
		t.Fatalf("policy-specific state was not materialized: %+v", session)
	}
	if _, exists := state.Sessions[world.SessionKey{SUPI: "001019876543210", PDUSessionID: 10}]; exists {
		t.Fatal("legacy hard-coded PDU session id leaked into policy-specific seed")
	}
}
