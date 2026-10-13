package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/config"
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
		}, "")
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
		}, "", logger, observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "READY", Fields: observability.Fields("mode", "integrated")})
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
		"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimProcessConfig", "contractVersion": "v3",
		"spec": map[string]any{
			"process": map[string]any{"providerListen": "127.0.0.1:0", "controlListen": "127.0.0.1:1"},
			"world":   map[string]any{"worldRef": "w", "worldGeneration": "g1", "seedProfile": "first-slice-registered-ue-v1", "seedParameters": map[string]any{"supi": "imsi-001"}},
			"n4":      map[string]any{"smf": map[string]any{"local": "127.0.0.1:28805", "peer": "127.0.0.1:38805"}, "upf": map[string]any{"local": "127.0.0.1:38805"}, "responseTimeout": "5s"},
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
		got["contractVersion"] != "v3" ||
		got["schemaLockDigest"] != config.SchemaLockDigest(schema.SchemaLock) {
		t.Fatalf("contract-info=%+v", got)
	}
}
