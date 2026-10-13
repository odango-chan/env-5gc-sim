package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
)

func factReadBody(semantic, subjectJSON, generation string) string {
	return `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"` + generation + `","factSemantic":"` + semantic + `","subjectRef":` + subjectJSON + `,"readMode":{"mode":"CURRENT"}}}`
}

// TestOwnerNativeReadSurfaceHTTP is the httptest-backed acceptance read of
// each owner-native prerequisite fact on the published HTTP surface. It also
// drives one create-with-QoS operation so the QoS/user-plane reads are backed
// by an owner-committed transition, not a hand-built value.
func TestOwnerNativeReadSurfaceHTTP(t *testing.T) {
	a := testApp(t, true)
	h := testHandler(New(a))
	read := func(semantic, subjectJSON string) contract.FactReadResult {
		t.Helper()
		w := do(h, http.MethodPost, "/v1/facts/read", factReadBody(semantic, subjectJSON, "g1"))
		if w.Code != http.StatusOK {
			t.Fatalf("%s read status=%d body=%s", semantic, w.Code, w.Body.String())
		}
		var res contract.FactReadResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}

	registration := read("UE_REGISTRATION", `{"kind":"UE","supi":"imsi-001"}`)
	if registration.Spec.Resolution != "FOUND" || registration.Spec.SourceFact.Spec.Value.RegistrationManagementState != "REGISTERED" {
		t.Fatalf("registration = %+v", registration.Spec)
	}
	registrationContext := read("UE_REGISTRATION_CONTEXT", `{"kind":"UE","supi":"imsi-001"}`)
	if registrationContext.Spec.Resolution != "FOUND" || registrationContext.Spec.SourceFact.Spec.Value.ContextState != "READY" || registrationContext.Spec.SourceFact.Spec.Value.Consistency != "CONSISTENT" {
		t.Fatalf("registration context = %+v", registrationContext.Spec)
	}
	absentSession := read("PDU_SESSION", `{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10}`)
	if absentSession.Spec.Resolution != "KNOWN_ABSENT" || absentSession.Spec.SourceFact == nil || absentSession.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("absent session = %+v", absentSession.Spec)
	}
	unknownUE := read("PDU_SESSION", `{"kind":"PDU_SESSION","supi":"imsi-unknown","pduSessionId":10}`)
	if unknownUE.Spec.Resolution != "KNOWN_ABSENT" {
		t.Fatalf("unknown UE session = %+v", unknownUE.Spec)
	}

	operationBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000001"},"fiveQi":8},"responseWaitBudget":{"schedulerBindingRef":"sched","logicalDuration":"normal"}}}`
	w := do(h, http.MethodPost, "/v1/operations", operationBody)
	if w.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", w.Code, w.Body.String())
	}
	var operation contract.OperationResult
	if err := json.Unmarshal(w.Body.Bytes(), &operation); err != nil {
		t.Fatal(err)
	}
	if operation.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("create result = %+v", operation.Spec)
	}

	established := read("PDU_SESSION", `{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10}`)
	v := established.Spec.SourceFact.Spec.Value
	if established.Spec.Resolution != "FOUND" || v.Established == nil || !*v.Established || v.QoSSatisfied == nil || !*v.QoSSatisfied || v.RequiredFiveQI == nil || *v.RequiredFiveQI != 8 || v.ResolvedFiveQI == nil || *v.ResolvedFiveQI != 8 {
		t.Fatalf("established session = %+v", established.Spec)
	}
	connectivity := read("USER_PLANE_CONNECTIVITY", `{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10}`)
	if connectivity.Spec.Resolution != "FOUND" || connectivity.Spec.SourceFact.Spec.Value.Available == nil || !*connectivity.Spec.SourceFact.Spec.Value.Available {
		t.Fatalf("connectivity = %+v", connectivity.Spec)
	}

	stale := do(h, http.MethodPost, "/v1/facts/read", factReadBody("UE_REGISTRATION", `{"kind":"UE","supi":"imsi-001"}`, "gen-stale"))
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale generation status=%d body=%s", stale.Code, stale.Body.String())
	}
	var staleError contract.FactReadAcceptanceError
	if err := json.Unmarshal(stale.Body.Bytes(), &staleError); err != nil || staleError.Spec.Code != "WORLD_GENERATION_MISMATCH" {
		t.Fatalf("stale generation error = %s", stale.Body.String())
	}
	revisionAfter := a.World().Spec.WorldRevision
	if a.Store().Handle().WorldRevision == 0 {
		t.Fatal("operation did not advance world revision")
	}

	testkit.RecordEvidence(t, "ONR-L01", map[string]any{
		"operation":           operation,
		"registration":        registration,
		"registrationContext": registrationContext,
		"absentSession":       absentSession,
		"unknownUESession":    unknownUE,
		"establishedSession":  established,
		"connectivity":        connectivity,
		"staleGeneration":     json.RawMessage(stale.Body.Bytes()),
		"worldRevision":       revisionAfter,
	})
}
