package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type catalog struct{}

func (catalog) HasScheduler(s string) bool { return s == "c1-owner" }
func (catalog) HasFabric(s string) bool    { return s == "c3-owner" }
func validConfig(t *testing.T) (string, []byte) {
	t.Helper()
	d := t.TempDir()
	lock := []byte(`{"roots":[{"path":"x","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000"}]}\n`)
	dg := SchemaLockDigest(lock)
	raw := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v1","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"w","worldGeneration":"g1","schedulerBindingRef":"sched","seedProfile":"first-slice-registered-ue-v1","seedParameters":{"supi":"imsi-001"}},"bindings":{"scheduler":{"adapter":"c1-owner","bindingRef":"sched","connectionRef":"http://127.0.0.1:8788","environmentRef":"env-1","consumerRef":"ca-5gc-sim/test"},"fabric":{"adapter":"c3-owner","connectionRef":"c3","environmentRef":"env-1"}},"contracts":{"apiProfile":"connectionagent.io/v1alpha1","schemaLockDigest":"` + dg + `"}}}`
	p := filepath.Join(d, "config.json")
	if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return p, lock
}
func TestProcessConfigStrictAndCurrentLock(t *testing.T) {
	p, l := validConfig(t)
	cfg, dg, err := Load(p, catalog{}, l)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Spec.World.WorldRef != "w" || !strings.HasPrefix(dg, "sha256:") {
		t.Fatalf("bad load %+v %s", cfg, dg)
	}
}
func TestProcessConfigRejectsUnknownField(t *testing.T) {
	raw := []byte(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v1","spec":{"bogus":true}}`)
	if _, err := Parse(raw); err == nil {
		t.Fatal("unknown field accepted")
	}
}
func TestProcessConfigRejectsAdapterAndLockDrift(t *testing.T) {
	p, l := validConfig(t)
	raw, _ := os.ReadFile(p)
	raw = []byte(strings.Replace(string(raw), `"c1-owner"`, `"other"`, 1))
	_ = os.WriteFile(p, raw, 0600)
	if _, _, err := Load(p, catalog{}, l); err == nil {
		t.Fatal("unknown adapter accepted")
	}
	p, l = validConfig(t)
	raw, _ = os.ReadFile(p)
	raw = []byte(strings.Replace(string(raw), `"schemaLockDigest":"sha256:`, `"schemaLockDigest":"sha256:ffffffff`, 1))
	_ = os.WriteFile(p, raw, 0600)
	if _, _, err := Load(p, catalog{}, l); err == nil {
		t.Fatal("stale lock digest accepted")
	}
}
