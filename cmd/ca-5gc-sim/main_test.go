package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/odango-chan/ca-5gc-sim/internal/config"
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
