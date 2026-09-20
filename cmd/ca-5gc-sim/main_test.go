package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/config"
	schema "github.com/odango-chan/ca-5gc-sim/schemas/v1alpha1"
)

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
