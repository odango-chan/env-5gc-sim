package httpapi

import (
	"context"
	"encoding/json"
	"github.com/odango-chan/ca-5gc-sim/internal/app"
	"github.com/odango-chan/ca-5gc-sim/internal/binding"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/scheduler"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type dg struct{}

func (dg) DigestForPath(string) (string, bool) {
	return "sha256:0000000000000000000000000000000000000000000000000000000000000000", true
}

type sched struct{ b string }

func (s *sched) BindingRef() string            { return s.b }
func (s *sched) ValidateBinding(v string) bool { return v == s.b }
func (s *sched) Schedule(w scheduler.Work) error {
	if w.Run != nil {
		w.Run()
	}
	return nil
}
func (s *sched) Wait(_ string, t func() bool) (bool, error) { return t(), nil }
func (s *sched) Bind(_ context.Context, c binding.Context) error {
	s.b = c.SchedulerBindingRef
	return nil
}
func (s *sched) Unbind(context.Context) error { return nil }

type fabric struct{ r *endpoint.Registry }

func (f *fabric) Bind(_ context.Context, _ binding.Context, r *endpoint.Registry) error {
	f.r = r
	return nil
}
func (f *fabric) Unbind(context.Context) error { return nil }
func (f *fabric) Send(ctx context.Context, c endpoint.MessageCandidate) error {
	h, _ := f.r.Resolve(c.DestinationRef)
	return h.Handle(ctx, c.Message)
}
func testApp(t *testing.T, ready bool) *app.App {
	return testAppWithSeed(t, ready, config.SeedProfileFirstSliceRegisteredUE, map[string]any{"supi": "imsi-001"})
}
func testAppWithSeed(t *testing.T, ready bool, profile string, seedParameters map[string]any) *app.App {
	t.Helper()
	c := config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: "v1", Spec: config.Spec{World: config.WorldSpec{WorldRef: "w", WorldGeneration: "g1", SchedulerBindingRef: "sched", SeedProfile: profile, SeedParameters: seedParameters}, Bindings: config.BindingsSpec{Scheduler: config.SchedulerAdapterSpec{BindingRef: "sched", ConnectionRef: "http://127.0.0.1:8788", EnvironmentRef: "env-1", ConsumerRef: "ca-5gc-sim/test"}, Fabric: config.FabricAdapterSpec{ConnectionRef: "c3", EnvironmentRef: "env-1"}}}}
	a, err := app.New(c, "sha256:0000000000000000000000000000000000000000000000000000000000000000", &sched{b: "sched"}, &fabric{}, dg{})
	if err != nil {
		t.Fatal(err)
	}
	if ready {
		if err := a.Establish(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return a
}
func registeredActiveSeedParametersForHTTPTest() map[string]any {
	policy := config.SeedNetworkPolicy{
		PolicyRef: "ca-lab/reference-5gc-network-policy@v1",
		Revision:  1,
		DNN: "internet", SST: 1, SD: "000000", PDUSessionID: 10, FiveQI: 7,
	}
	policy.Digest = config.NetworkPolicyDigest(policy)
	return map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"networkPolicy": map[string]any{
			"policyRef": policy.PolicyRef, "revision": policy.Revision,
			"dnn": policy.DNN, "sst": policy.SST, "sd": policy.SD,
			"pduSessionId": policy.PDUSessionID, "fiveQi": policy.FiveQI,
			"digest": policy.Digest,
		},
	}
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestHTTPHealthUses503UntilReady(t *testing.T) {
	h := New(testApp(t, false)).Handler()
	w := do(h, "GET", "/healthz", "")
	if w.Code != 503 {
		t.Fatalf("got %d", w.Code)
	}
}
func TestHTTPIdentityWorldAndFactRead(t *testing.T) {
	a := testApp(t, true)
	h := New(a).Handler()
	for _, p := range []string{"/identity", "/healthz", "/v1/world"} {
		w := do(h, "GET", p, "")
		if w.Code != 200 {
			t.Fatalf("%s=%d %s", p, w.Code, w.Body.String())
		}
	}
	body := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	w := do(h, "POST", "/v1/facts/read", body)
	if w.Code != 200 {
		t.Fatalf("fact=%d %s", w.Code, w.Body.String())
	}
}

func TestHTTPFactReadConfirmsRegisteredActiveSessionSeed(t *testing.T) {
	a := testAppWithSeed(t, true, config.SeedProfileRegisteredActivePDUSessions, registeredActiveSeedParametersForHTTPTest())
	h := New(a).Handler()
	for _, supi := range []string{"001019876543210", "001019876543211"} {
		regBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"UE_REGISTRATION","subjectRef":{"kind":"UE","supi":"` + supi + `"},"readMode":{"mode":"CURRENT"}}}`
		regResponse := do(h, http.MethodPost, "/v1/facts/read", regBody)
		var registration contract.FactReadResult
		if regResponse.Code != http.StatusOK || json.Unmarshal(regResponse.Body.Bytes(), &registration) != nil || registration.Spec.Resolution != "FOUND" || registration.Spec.SourceFact == nil || registration.Spec.SourceFact.Spec.Value == nil || registration.Spec.SourceFact.Spec.Value.RegistrationManagementState != "REGISTERED" {
			t.Fatalf("registration fact for %s: status=%d body=%s", supi, regResponse.Code, regResponse.Body.String())
		}
		sessionBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"` + supi + `","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
		sessionResponse := do(h, http.MethodPost, "/v1/facts/read", sessionBody)
		var session contract.FactReadResult
		if sessionResponse.Code != http.StatusOK || json.Unmarshal(sessionResponse.Body.Bytes(), &session) != nil || session.Spec.Resolution != "FOUND" || session.Spec.SourceFact == nil || session.Spec.SourceFact.Spec.Value == nil || session.Spec.SourceFact.Spec.Value.SMLifecycle != "ESTABLISHED" || session.Spec.SourceFact.Spec.Value.UPConnectionState != "ACTIVATED" {
			t.Fatalf("session fact for %s: status=%d body=%s", supi, sessionResponse.Code, sessionResponse.Body.String())
		}
		contextBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"UE_REGISTRATION_CONTEXT","subjectRef":{"kind":"UE","supi":"` + supi + `"},"readMode":{"mode":"CURRENT"}}}`
		contextResponse := do(h, http.MethodPost, "/v1/facts/read", contextBody)
		var registrationContext contract.FactReadResult
		if contextResponse.Code != http.StatusOK || json.Unmarshal(contextResponse.Body.Bytes(), &registrationContext) != nil || registrationContext.Spec.Resolution != "FOUND" || registrationContext.Spec.SourceFact == nil || registrationContext.Spec.SourceFact.Spec.Value == nil || registrationContext.Spec.SourceFact.Spec.Value.ContextState != "READY" || registrationContext.Spec.SourceFact.Spec.Value.Consistency != "CONSISTENT" {
			t.Fatalf("registration-context fact for %s: status=%d body=%s", supi, contextResponse.Code, contextResponse.Body.String())
		}
		connectivityBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"USER_PLANE_CONNECTIVITY","subjectRef":{"kind":"PDU_SESSION","supi":"` + supi + `","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
		connectivityResponse := do(h, http.MethodPost, "/v1/facts/read", connectivityBody)
		var connectivity contract.FactReadResult
		if connectivityResponse.Code != http.StatusOK || json.Unmarshal(connectivityResponse.Body.Bytes(), &connectivity) != nil || connectivity.Spec.Resolution != "FOUND" || connectivity.Spec.SourceFact == nil || connectivity.Spec.SourceFact.Spec.Value == nil || connectivity.Spec.SourceFact.Spec.Value.Available == nil || !*connectivity.Spec.SourceFact.Spec.Value.Available {
			t.Fatalf("user-plane fact for %s: status=%d body=%s", supi, connectivityResponse.Code, connectivityResponse.Body.String())
		}
	}
}

func TestHTTPFactReadBlockedWhenNotReady(t *testing.T) {
	h := New(testApp(t, false)).Handler()
	body := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	w := do(h, "POST", "/v1/facts/read", body)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVICE_NOT_READY") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestHTTPOperationBlockedWhenNotReady(t *testing.T) {
	h := New(testApp(t, false)).Handler()
	w := do(h, "POST", "/v1/operations", `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"responseWaitBudget":{"schedulerBindingRef":"sched","logicalDuration":"normal"}}}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVICE_NOT_READY") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
func TestHTTPStrictDecodeRejectsUnknownField(t *testing.T) {
	h := New(testApp(t, true)).Handler()
	w := do(h, "POST", "/v1/facts/read", `{"bogus":true}`)
	if w.Code != 400 {
		t.Fatalf("got %d", w.Code)
	}
}
func TestHTTPOperationContextDetachedFromClientCancellation(t *testing.T) {
	a := testApp(t, true)
	h := New(a).Handler()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	body := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"params":{"dnn":"internet","sNssai":{"sst":1}},"responseWaitBudget":{"schedulerBindingRef":"sched","logicalDuration":"normal"}}}`
	r := httptest.NewRequest("POST", "/v1/operations", strings.NewReader(body)).WithContext(ctx)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("detached operation got %d %s", w.Code, w.Body.String())
	}
}
