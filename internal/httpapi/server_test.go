package httpapi

import (
	"context"
	"encoding/json"
	"github.com/odango-chan/env-5gc-sim/internal/app"
	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type dg struct{}

func (dg) DigestForPath(string) (string, bool) {
	return "sha256:0000000000000000000000000000000000000000000000000000000000000000", true
}

type eventCapture struct{ events []observability.Event }

func (c *eventCapture) Emit(e observability.Event) { c.events = append(c.events, e) }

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
func testAppWithSeed(t *testing.T, ready bool, profile string, seedParameters map[string]any, loggers ...observability.Logger) *app.App {
	t.Helper()
	c := config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: "v1", Spec: config.Spec{World: config.WorldSpec{WorldRef: "w", WorldGeneration: "g1", SchedulerBindingRef: "sched", SeedProfile: profile, SeedParameters: seedParameters}, Bindings: config.BindingsSpec{Scheduler: config.SchedulerAdapterSpec{BindingRef: "sched", ConnectionRef: "http://127.0.0.1:8788", EnvironmentRef: "env-1", ConsumerRef: "env-5gc-sim/test"}, Fabric: config.FabricAdapterSpec{ConnectionRef: "c3", EnvironmentRef: "env-1"}}}}
	a, err := app.New(c, "sha256:0000000000000000000000000000000000000000000000000000000000000000", &sched{b: "sched"}, &fabric{}, dg{}, loggers...)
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
func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func testHandler(s *Server) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/management/") || strings.HasPrefix(r.URL.Path, "/internal/") {
			s.ControlHandler().ServeHTTP(w, r)
			return
		}
		s.ProviderHandler().ServeHTTP(w, r)
	})
}
func TestProviderAndControlListenersAreIsolated(t *testing.T) {
	s := New(testApp(t, true))
	for _, path := range []string{"/v1/world", "/openapi.yaml", "/docs/"} {
		if w := do(s.ProviderHandler(), http.MethodGet, path, ""); w.Code != http.StatusOK {
			t.Fatalf("provider %s=%d", path, w.Code)
		}
	}
	for _, path := range []string{"/management/v1/identity", "/internal/v1/world/reset"} {
		if w := do(s.ProviderHandler(), http.MethodGet, path, ""); w.Code != http.StatusNotFound {
			t.Fatalf("provider exposed %s: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/management/v1/identity", "/management/v1/healthz", "/management/v1/readyz", "/openapi.yaml", "/docs/"} {
		if w := do(s.ControlHandler(), http.MethodGet, path, ""); w.Code != http.StatusOK {
			t.Fatalf("control %s=%d", path, w.Code)
		}
	}
	for _, path := range []string{"/v1/world", "/v1/facts/read", "/v1/operations"} {
		if w := do(s.ControlHandler(), http.MethodGet, path, ""); w.Code != http.StatusNotFound {
			t.Fatalf("control exposed %s: %d", path, w.Code)
		}
	}
	for _, path := range []string{"/identity", "/healthz", "/readyz", "/internal/fabric/delivery"} {
		if w := do(s.ProviderHandler(), http.MethodGet, path, ""); w.Code != http.StatusNotFound {
			t.Fatalf("provider root alias/callback %s=%d", path, w.Code)
		}
		if w := do(s.ControlHandler(), http.MethodGet, path, ""); w.Code != http.StatusNotFound {
			t.Fatalf("control root alias/callback %s=%d", path, w.Code)
		}
	}
}

func TestManagedNodeBaseV1SeparatesLivenessAndReadiness(t *testing.T) {
	h := testHandler(New(testApp(t, false)))

	idw := do(h, "GET", "/management/v1/identity", "")
	if idw.Code != http.StatusOK {
		t.Fatalf("managed identity=%d %s", idw.Code, idw.Body.String())
	}
	hw := do(h, "GET", "/management/v1/healthz", "")
	if hw.Code != http.StatusOK {
		t.Fatalf("managed health=%d %s", hw.Code, hw.Body.String())
	}
	rw := do(h, "GET", "/management/v1/readyz", "")
	if rw.Code != http.StatusServiceUnavailable {
		t.Fatalf("managed ready=%d %s", rw.Code, rw.Body.String())
	}

	var id, health, ready map[string]any
	if err := json.Unmarshal(idw.Body.Bytes(), &id); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(hw.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	idSpec := id["spec"].(map[string]any)
	healthSpec := health["spec"].(map[string]any)
	readySpec := ready["spec"].(map[string]any)
	if id["contractVersion"] != "managed-node.v1" || idSpec["componentRef"] != "env-5gc-sim" {
		t.Fatalf("bad managed identity: %v", id)
	}
	if healthSpec["alive"] != true {
		t.Fatalf("managed health is not liveness-only: %v", health)
	}
	if readySpec["ready"] != false {
		t.Fatalf("unestablished sim reported ready: %v", ready)
	}
	ref := idSpec["processInstanceRef"]
	if ref == "" || healthSpec["processInstanceRef"] != ref || readySpec["processInstanceRef"] != ref {
		t.Fatalf("managed projections do not share incarnation: id=%v health=%v ready=%v", id, health, ready)
	}
}

func TestManagedNodeBaseV1ReadyProjection(t *testing.T) {
	h := testHandler(New(testApp(t, true)))
	if w := do(h, "GET", "/management/v1/healthz", ""); w.Code != http.StatusOK {
		t.Fatalf("managed health=%d %s", w.Code, w.Body.String())
	}
	w := do(h, "GET", "/management/v1/readyz", "")
	if w.Code != http.StatusOK {
		t.Fatalf("managed ready=%d %s", w.Code, w.Body.String())
	}
	var ready map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	if ready["spec"].(map[string]any)["ready"] != true {
		t.Fatalf("ready sim projected not-ready: %v", ready)
	}
}

func TestManagedNodeDrainV1HTTPFenceAndAdmission(t *testing.T) {
	a := testApp(t, true)
	h := testHandler(New(a))

	idw := do(h, http.MethodGet, "/management/v1/identity", "")
	var identity map[string]any
	if idw.Code != http.StatusOK || json.Unmarshal(idw.Body.Bytes(), &identity) != nil {
		t.Fatalf("identity=%d %s", idw.Code, idw.Body.String())
	}
	idSpec := identity["spec"].(map[string]any)
	processRef, _ := idSpec["processInstanceRef"].(string)
	extensions, _ := idSpec["extensions"].([]any)
	foundDrain := false
	for _, extension := range extensions {
		if extension == "managed-node.drain/v1" {
			foundDrain = true
		}
	}
	if processRef == "" || !foundDrain {
		t.Fatalf("managed identity lacks drain extension: %v", identity)
	}

	staleBody := `{"apiVersion":"sandbox.control/v1alpha1","kind":"ManagedNodeDrainRequest","contractVersion":"managed-node.drain/v1","spec":{"operationId":"stale","expectedProcessInstanceRef":"old-process"}}`
	stale := do(h, http.MethodPost, "/management/v1/drain", staleBody)
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "PROCESS_INSTANCE_MISMATCH") {
		t.Fatalf("stale drain=%d %s", stale.Code, stale.Body.String())
	}

	body := `{"apiVersion":"sandbox.control/v1alpha1","kind":"ManagedNodeDrainRequest","contractVersion":"managed-node.drain/v1","spec":{"operationId":"drain-http","expectedProcessInstanceRef":"` + processRef + `"}}`
	start := do(h, http.MethodPost, "/management/v1/drain", body)
	if start.Code != http.StatusAccepted || !strings.Contains(start.Body.String(), `"operationKind":"DRAIN"`) {
		t.Fatalf("drain=%d %s", start.Code, start.Body.String())
	}
	op := do(h, http.MethodGet, "/management/v1/operations/drain-http", "")
	if op.Code != http.StatusOK || !strings.Contains(op.Body.String(), `"state":"SUCCEEDED"`) {
		t.Fatalf("operation=%d %s", op.Code, op.Body.String())
	}

	health := do(h, http.MethodGet, "/management/v1/healthz", "")
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"alive":true`) {
		t.Fatalf("health after drain=%d %s", health.Code, health.Body.String())
	}
	ready := do(h, http.MethodGet, "/management/v1/readyz", "")
	if ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), "SERVICE_DRAINING") {
		t.Fatalf("ready after drain=%d %s", ready.Code, ready.Body.String())
	}

	factBody := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	fact := do(h, http.MethodPost, "/v1/facts/read", factBody)
	if fact.Code != http.StatusServiceUnavailable || !strings.Contains(fact.Body.String(), "SERVICE_DRAINING") {
		t.Fatalf("fact admitted after drain=%d %s", fact.Code, fact.Body.String())
	}
}

func TestHTTPIdentityWorldAndFactRead(t *testing.T) {
	a := testApp(t, true)
	h := testHandler(New(a))
	for _, p := range []string{"/v1/world"} {
		w := do(h, "GET", p, "")
		if w.Code != 200 {
			t.Fatalf("%s=%d %s", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"/identity", "/healthz", "/readyz"} {
		if w := do(New(a).ProviderHandler(), http.MethodGet, p, ""); w.Code != http.StatusNotFound {
			t.Fatalf("root alias %s unexpectedly served: %d", p, w.Code)
		}
	}
	body := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	w := do(h, "POST", "/v1/facts/read", body)
	if w.Code != 200 {
		t.Fatalf("fact=%d %s", w.Code, w.Body.String())
	}
}

func TestHTTPFactReadConfirmsRegisteredActiveSessionSeed(t *testing.T) {
	a := testAppWithSeed(t, true, config.SeedProfileRegisteredActivePDUSessions, map[string]any{"supis": []any{"001019876543210", "001019876543211"}})
	h := testHandler(New(a))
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

func TestHTTPPduSessionActivitySeedAndTerminalLog(t *testing.T) {
	logger := &eventCapture{}
	a := testAppWithSeed(t, true, config.SeedProfileRegisteredActivePDUSessions, map[string]any{
		"supis":             []any{"001019876543210", "001019876543211"},
		"sessionActivities": []any{map[string]any{"supi": "001019876543210", "pduSessionId": 10, "active": true, "serviceClass": "video"}},
	}, logger)
	h := testHandler(New(a))
	body := factReadBody("PDU_SESSION_ACTIVITY", `{"kind":"PDU_SESSION","supi":"001019876543210","pduSessionId":10}`, "g1")
	w := do(h, http.MethodPost, "/v1/facts/read", body)
	if w.Code != http.StatusOK {
		t.Fatalf("activity read status=%d body=%s", w.Code, w.Body.String())
	}
	var res contract.FactReadResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Spec.Resolution != "FOUND" || res.Spec.SourceFact.Spec.Value.Active == nil || !*res.Spec.SourceFact.Spec.Value.Active || res.Spec.SourceFact.Spec.Value.ServiceClass != "video" {
		t.Fatalf("activity read = %+v", res.Spec)
	}
	if len(logger.events) < 2 {
		t.Fatalf("expected ingress and terminal logs, got %d", len(logger.events))
	}
	terminal := logger.events[len(logger.events)-1]
	values := map[string]string{}
	for _, field := range terminal.Fields {
		values[field.Key] = field.Value
	}
	if terminal.Level != observability.Info || terminal.Name != "PDU_SESSION_ACTIVITY" || terminal.Subject.SUPI != "001019876543210" || values["factSemantic"] != "PDU_SESSION_ACTIVITY" || values["supi"] != "001019876543210" || values["pduSessionId"] != "10" || values["resolution"] != "FOUND" || values["rev"] != "0" || values["duration"] == "" {
		t.Fatalf("terminal activity log missing required fields: %+v", terminal)
	}

	absent := do(h, http.MethodPost, "/v1/facts/read", factReadBody("PDU_SESSION_ACTIVITY", `{"kind":"PDU_SESSION","supi":"001019876543210","pduSessionId":11}`, "g1"))
	if absent.Code != http.StatusOK {
		t.Fatalf("activity absent status=%d body=%s", absent.Code, absent.Body.String())
	}
	var absentResult contract.FactReadResult
	if err := json.Unmarshal(absent.Body.Bytes(), &absentResult); err != nil {
		t.Fatal(err)
	}
	if absentResult.Spec.Resolution != "KNOWN_ABSENT" || absentResult.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("activity absent = %+v", absentResult.Spec)
	}
}

func TestHTTPFactReadBlockedWhenNotReady(t *testing.T) {
	h := testHandler(New(testApp(t, false)))
	body := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	w := do(h, "POST", "/v1/facts/read", body)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVICE_NOT_READY") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestHTTPOperationBlockedWhenNotReady(t *testing.T) {
	h := testHandler(New(testApp(t, false)))
	w := do(h, "POST", "/v1/operations", `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"w","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"imsi-001","pduSessionId":10},"responseWaitBudget":{"schedulerBindingRef":"sched","logicalDuration":"normal"}}}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SERVICE_NOT_READY") {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}
func TestHTTPStrictDecodeRejectsUnknownField(t *testing.T) {
	h := testHandler(New(testApp(t, true)))
	w := do(h, "POST", "/v1/facts/read", `{"bogus":true}`)
	if w.Code != 400 {
		t.Fatalf("got %d", w.Code)
	}
}
func TestHTTPOperationContextDetachedFromClientCancellation(t *testing.T) {
	a := testApp(t, true)
	h := testHandler(New(a))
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
