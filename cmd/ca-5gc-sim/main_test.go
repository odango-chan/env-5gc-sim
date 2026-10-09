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

	"github.com/odango-chan/ca-5gc-sim/internal/app"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/httpapi"
	schema "github.com/odango-chan/ca-5gc-sim/schemas/v1alpha1"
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
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock)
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
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status=%d body=%s", route, rec.Code, rec.Body.String())
			}
		})
	}
	factRequest := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	factResponse := httptest.NewRecorder()
	handler.ServeHTTP(factResponse, httptest.NewRequest(http.MethodPost, "/v1/facts/read", strings.NewReader(factRequest)))
	var fact contract.FactReadResult
	if factResponse.Code != http.StatusOK || json.Unmarshal(factResponse.Body.Bytes(), &fact) != nil || fact.Spec.Resolution != "FOUND" || fact.Spec.SourceFact == nil {
		t.Fatalf("standalone C2 fact read status=%d body=%s", factResponse.Code, factResponse.Body.String())
	}
	operation := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000000"}},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(operation)))
	var result contract.OperationResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("standalone C6 operation status=%d body=%s", rec.Code, rec.Body.String())
	}
	reset := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimWorldResetRequest","contractVersion":"v1","spec":{"expectedWorldRef":"world-standalone","expectedWorldGeneration":"g1","newWorldGeneration":"g2","newSchedulerBindingRef":"standalone-local-scheduler:g2","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}}}`
	resetResponse := httptest.NewRecorder()
	handler.ServeHTTP(resetResponse, httptest.NewRequest(http.MethodPost, "/internal/v1/world/reset", strings.NewReader(reset)))
	var resetResult contract.WorldResetResult
	if resetResponse.Code != http.StatusOK || json.Unmarshal(resetResponse.Body.Bytes(), &resetResult) != nil || resetResult.Spec.World.Spec.WorldGeneration != "g2" || resetResult.Spec.World.Spec.SchedulerBindingRef != "standalone-local-scheduler:g2" || resetResult.Spec.World.Spec.WorldRevision != "0" || !resetResult.Spec.Health.Spec.Ready {
		t.Fatalf("standalone reset status=%d body=%s", resetResponse.Code, resetResponse.Body.String())
	}
}

func TestIntegratedServeStillRequiresExternalBindings(t *testing.T) {
	cfg := config.Config{APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: "v1", Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:0"},
		World:   config.WorldSpec{WorldRef: "world-integrated", WorldGeneration: "g1", SchedulerBindingRef: "sched-g1", SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "001010000000001"}},
		Bindings: config.BindingsSpec{
			Scheduler: config.SchedulerAdapterSpec{Adapter: "c1-owner", BindingRef: "sched-g1", ConnectionRef: "http://127.0.0.1:1", EnvironmentRef: "env-1", ConsumerRef: "ca-5gc-sim/test"},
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
			"bindings":  map[string]any{"scheduler": map[string]any{"adapter": "c1-owner", "bindingRef": "sched", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1", "consumerRef": "ca-5gc-sim/test"}, "fabric": map[string]any{"adapter": "c3-owner", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1"}},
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
