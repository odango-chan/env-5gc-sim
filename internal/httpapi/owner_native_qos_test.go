package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
)

func TestHTTPPduSessionModifyQoSRoundTripAndIdempotency(t *testing.T) {
	seed := map[string]any{
		"supis":         []any{"001010000000001", "001010000000002"},
		"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 9},
	}
	a := testAppWithSeed(t, true, config.SeedProfileRegisteredActivePDUSessions, seed)
	h := testHandler(New(a))
	request := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","operationSemantic":"PDU_SESSION_MODIFY_QOS","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"params":{"fiveQi":7},"responseWaitBudget":{"schedulerBindingRef":"sched","logicalDuration":"5s"}}}`
	first := do(h, http.MethodPost, "/v1/operations", request)
	var result contract.OperationResult
	if first.Code != http.StatusOK || json.Unmarshal(first.Body.Bytes(), &result) != nil || result.Spec.ResultCode != "COMPLETED" || result.Spec.EndWorldRevision != "1" {
		t.Fatalf("modify HTTP status=%d body=%s", first.Code, first.Body.String())
	}
	factRequest := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	read := do(h, http.MethodPost, "/v1/facts/read", factRequest)
	var fact contract.FactReadResult
	if read.Code != http.StatusOK || json.Unmarshal(read.Body.Bytes(), &fact) != nil || fact.Spec.SourceFact == nil || fact.Spec.SourceFact.Spec.Value == nil {
		t.Fatalf("C2 readback status=%d body=%s", read.Code, read.Body.String())
	}
	value := fact.Spec.SourceFact.Spec.Value
	if value.Established == nil || !*value.Established || value.RequiredFiveQI == nil || *value.RequiredFiveQI != 7 || value.ResolvedFiveQI == nil || *value.ResolvedFiveQI != 7 || value.QoSSatisfied == nil || !*value.QoSSatisfied {
		t.Fatalf("C2 did not prove requested QoS: %+v", value)
	}
	repeat := do(h, http.MethodPost, "/v1/operations", request)
	var repeated contract.OperationResult
	if repeat.Code != http.StatusOK || json.Unmarshal(repeat.Body.Bytes(), &repeated) != nil || repeated.Spec.ResultCode != "COMPLETED" || repeated.Spec.StartWorldRevision != "1" || repeated.Spec.EndWorldRevision != "1" || a.World().Spec.WorldRevision != "1" {
		t.Fatalf("idempotent HTTP modify status=%d body=%s world=%+v", repeat.Code, repeat.Body.String(), a.World().Spec)
	}
}
