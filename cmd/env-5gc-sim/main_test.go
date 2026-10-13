package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/app"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/httpapi"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	schema "github.com/odango-chan/env-5gc-sim/schemas/v1alpha1"
)

func TestRetryEstablishRecoversAfterOwnerReadiness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int32
	done := make(chan struct{})
	go func() {
		retryEstablish(ctx, func(context.Context, string) error {
			if attempts.Add(1) < 3 {
				return context.DeadlineExceeded
			}
			close(done)
			return nil
		}, "http://127.0.0.1:1/internal/fabric/delivery")
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("retryEstablish did not recover after owner became ready")
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts=%d, want 3", got)
	}
}

func TestRetryEstablishLogsBindingFailureOnceThenReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output bytes.Buffer
	logger := &readySignalLogger{base: observability.NewConsole(&output, observability.Info), ready: make(chan struct{})}
	var attempts atomic.Int32
	done := make(chan struct{})
	go func() {
		retryEstablishLogged(ctx, func(context.Context, string) error {
			if attempts.Add(1) < 4 {
				return context.DeadlineExceeded
			}
			close(done)
			return nil
		}, "http://127.0.0.1:1/internal/fabric/delivery", logger, observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "READY", Fields: observability.Fields("mode", "integrated")})
	}()
	select {
	case <-logger.ready:
	case <-time.After(time.Second):
		t.Fatal("retry did not recover")
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "SIM ! BINDING_UNAVAILABLE") || !strings.Contains(lines[1], "SIM ✓ READY mode=integrated") {
		t.Fatalf("retry console output=%q", output.String())
	}
}

type readySignalLogger struct {
	base  observability.Logger
	ready chan struct{}
}

func (l *readySignalLogger) Emit(e observability.Event) {
	l.base.Emit(e)
	if e.Name == "READY" {
		close(l.ready)
	}
}

func TestServeStandaloneStartsReadyWithoutExternalOwners(t *testing.T) {
	raw := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimStandaloneConfig","contractVersion":"v1","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"world-standalone","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}}}}`
	path := filepath.Join(t.TempDir(), "standalone.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadStandalone(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	var console bytes.Buffer
	logger := observability.NewConsole(&console, observability.Info)
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatalf("local Establish: %v", err)
	}
	if !a.Ready() || a.Identity().Spec.ProcessProfile != config.ProcessProfileStandalone {
		t.Fatalf("standalone process not READY/profiled: health=%+v identity=%+v", a.Health(), a.Identity())
	}
	handler := httpapi.New(a).Handler()
	for _, route := range []string{"/identity", "/healthz", "/v1/world"} {
		t.Run(route, func(t *testing.T) {
			repetitions := 1
			if route == "/healthz" {
				repetitions = 5
			}
			for i := 0; i < repetitions; i++ {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s status=%d body=%s", route, rec.Code, rec.Body.String())
				}
			}
		})
	}
	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("health poll %d status=%d", i, rec.Code)
		}
	}
	factRequest := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	factResponse := httptest.NewRecorder()
	handler.ServeHTTP(factResponse, httptest.NewRequest(http.MethodPost, "/v1/facts/read", strings.NewReader(factRequest)))
	var fact contract.FactReadResult
	if factResponse.Code != http.StatusOK || json.Unmarshal(factResponse.Body.Bytes(), &fact) != nil || fact.Spec.Resolution != "FOUND" || fact.Spec.SourceFact == nil {
		t.Fatalf("standalone C2 fact read status=%d body=%s", factResponse.Code, factResponse.Body.String())
	}
	if console.Len() != 0 {
		t.Fatalf("read-only health/world/fact calls polluted INFO console: %s", console.String())
	}
	operation := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000000"}},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(operation)))
	var result contract.OperationResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("standalone C6 operation status=%d body=%s", rec.Code, rec.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(console.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("PDU create emitted %d console lines, want API/N4/N4/API exactly once:\n%s", len(lines), console.String())
	}
	wantFragments := []string{" 001010000000001 API <- PDU_SESSION_CREATE pdu=11", " 001010000000001 N4 -> PFCP SessionEstablishmentRequest", " 001010000000001 N4 <- PFCP SessionEstablishmentResponse", " 001010000000001 API -> PDU_SESSION_CREATE result=COMPLETED"}
	var requestTx, responseTx string
	for i, fragment := range wantFragments {
		if !strings.Contains(lines[i], fragment) {
			t.Fatalf("line %d=%q, want fragment %q", i, lines[i], fragment)
		}
		if i == 1 {
			requestTx = fieldValue(lines[i], "tx")
		}
		if i == 2 {
			responseTx = fieldValue(lines[i], "tx")
		}
	}
	if requestTx == "" || requestTx != responseTx {
		t.Fatalf("PFCP transaction refs differ: request=%q response=%q", requestTx, responseTx)
	}
	beforeOwnerOnly := len(lines)
	registration := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"UE_REGISTRATION_ENSURE","subjectRef":{"kind":"UE","supi":"001010000000001"},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	regResponse := httptest.NewRecorder()
	handler.ServeHTTP(regResponse, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(registration)))
	if regResponse.Code != http.StatusOK {
		t.Fatalf("owner-state operation status=%d body=%s", regResponse.Code, regResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	ownerLines := lines[beforeOwnerOnly:]
	for _, line := range ownerLines {
		if strings.Contains(line, " N4 ") || strings.Contains(line, "NAS") || strings.Contains(line, "N11") {
			t.Fatalf("owner-state registration fabricated protocol log: %q", line)
		}
	}
	if len(ownerLines) != 3 || !strings.Contains(ownerLines[1], " OP ✓ UE_REGISTRATION_ENSURE execution=OWNER_STATE") {
		t.Fatalf("owner-state flow output=%q", ownerLines)
	}
	beforeRelease := len(lines)
	release := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"PDU_SESSION_RELEASE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	releaseResponse := httptest.NewRecorder()
	handler.ServeHTTP(releaseResponse, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(release)))
	var releaseResult contract.OperationResult
	if releaseResponse.Code != http.StatusOK || json.Unmarshal(releaseResponse.Body.Bytes(), &releaseResult) != nil || releaseResult.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("release status=%d body=%s", releaseResponse.Code, releaseResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	releaseLines := lines[beforeRelease:]
	if len(releaseLines) != 4 || !strings.Contains(releaseLines[1], "N4 -> PFCP SessionDeletionRequest") || !strings.Contains(releaseLines[2], "N4 <- PFCP SessionDeletionResponse") {
		t.Fatalf("release PFCP log flow=%q", releaseLines)
	}
	if tx1, tx2 := fieldValue(releaseLines[1], "tx"), fieldValue(releaseLines[2], "tx"); tx1 == "" || tx1 != tx2 {
		t.Fatalf("release transaction refs differ: %q %q", tx1, tx2)
	}
	reset := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimWorldResetRequest","contractVersion":"v1","spec":{"expectedWorldRef":"world-standalone","expectedWorldGeneration":"g1","newWorldGeneration":"g2","newSchedulerBindingRef":"standalone-local-scheduler:g2","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}}}`
	beforeReset := len(lines)
	resetResponse := httptest.NewRecorder()
	handler.ServeHTTP(resetResponse, httptest.NewRequest(http.MethodPost, "/internal/v1/world/reset", strings.NewReader(reset)))
	var resetResult contract.WorldResetResult
	if resetResponse.Code != http.StatusOK || json.Unmarshal(resetResponse.Body.Bytes(), &resetResult) != nil || resetResult.Spec.World.Spec.WorldGeneration != "g2" || resetResult.Spec.World.Spec.SchedulerBindingRef != "standalone-local-scheduler:g2" || resetResult.Spec.World.Spec.WorldRevision != "0" || !resetResult.Spec.Health.Spec.Ready {
		t.Fatalf("standalone reset status=%d body=%s", resetResponse.Code, resetResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	resetLines := lines[beforeReset:]
	if len(resetLines) != 3 || !strings.Contains(resetLines[0], " SYSTEM API <- WORLD_RESET") || !strings.Contains(resetLines[1], " SYSTEM SIM ✓ WORLD_RESET") || !strings.Contains(resetLines[2], " SYSTEM API -> WORLD_RESET result=COMPLETED") {
		t.Fatalf("reset log flow=%q", resetLines)
	}
}

func fieldValue(line, key string) string {
	for _, part := range strings.Fields(line) {
		if strings.HasPrefix(part, key+"=") {
			return strings.TrimPrefix(part, key+"=")
		}
	}
	return ""
}

func TestIntegratedServeStillRequiresExternalBindings(t *testing.T) {
	cfg := config.Config{APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: "v1", Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:0"},
		World:   config.WorldSpec{WorldRef: "world-integrated", WorldGeneration: "g1", SchedulerBindingRef: "sched-g1", SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "001010000000001"}},
		Bindings: config.BindingsSpec{
			Scheduler: config.SchedulerAdapterSpec{Adapter: "c1-owner", BindingRef: "sched-g1", ConnectionRef: "http://127.0.0.1:1", EnvironmentRef: "env-1", ConsumerRef: "env-5gc-sim/test"},
			Fabric:    config.FabricAdapterSpec{Adapter: "c3-owner", ConnectionRef: "http://127.0.0.1:1", EnvironmentRef: "env-1"},
		},
	}}
	catalog := catalog()
	sched, err := catalog.Scheduler(cfg.Spec.Bindings.Scheduler.Adapter, cfg.Spec.Bindings.Scheduler.BindingRef, cfg.Spec.Bindings.Scheduler.ConnectionRef)
	if err != nil {
		t.Fatal(err)
	}
	fabric, err := catalog.Fabric(cfg.Spec.Bindings.Fabric.Adapter, cfg.Spec.Bindings.Fabric.ConnectionRef)
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.New(cfg, "sha256:0000000000000000000000000000000000000000000000000000000000000000", sched, fabric, mustSchemaLock(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err == nil {
		t.Fatal("integrated serve established without external C1 owner")
	}
	if a.Ready() || a.Identity().Spec.ProcessProfile != config.ProcessProfileIntegratedReference {
		t.Fatalf("integrated serve fell back or reported ready: health=%+v identity=%+v", a.Health(), a.Identity())
	}
}

func mustSchemaLock(t *testing.T) *config.SchemaLock {
	t.Helper()
	lock, err := config.ParseSchemaLock(schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

func TestCheckConfigDoesNotDependOnWorkingDirectory(t *testing.T) {
	d := t.TempDir()
	cfg := map[string]any{
		"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimProcessConfig", "contractVersion": "v1",
		"spec": map[string]any{
			"process":   map[string]any{"listen": "127.0.0.1:0"},
			"world":     map[string]any{"worldRef": "w", "worldGeneration": "g1", "schedulerBindingRef": "sched", "seedProfile": "first-slice-registered-ue-v1", "seedParameters": map[string]any{"supi": "imsi-001"}},
			"bindings":  map[string]any{"scheduler": map[string]any{"adapter": "c1-owner", "bindingRef": "sched", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1", "consumerRef": "env-5gc-sim/test"}, "fabric": map[string]any{"adapter": "c3-owner", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1"}},
			"contracts": map[string]any{"apiProfile": "connectionagent.io/v1alpha1", "schemaLockDigest": config.SchemaLockDigest(schema.SchemaLock)},
		},
	}
	raw, _ := json.Marshal(cfg)
	path := filepath.Join(d, "config.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	if err := checkConfig([]string{"--config", path}); err != nil {
		t.Fatal(err)
	}
}

func TestContractInfoMatchesEmbeddedSchemaLock(t *testing.T) {
	old := os.Stdout
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = write
	defer func() { os.Stdout = old }()
	if err := contractInfo(nil); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(read); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["apiProfile"] != "connectionagent.io/v1alpha1" ||
		got["processConfigKind"] != "FiveGCSimProcessConfig" ||
		got["contractVersion"] != "v1" ||
		got["schemaLockDigest"] != config.SchemaLockDigest(schema.SchemaLock) {
		t.Fatalf("contract-info=%+v", got)
	}
}
