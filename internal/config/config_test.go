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

func registeredActiveParams() map[string]any {
	policy := SeedNetworkPolicy{
		PolicyRef: "ca-lab/reference-5gc-network-policy@v1",
		Revision: 1,
		DNN: "ims", SST: 2, SD: "00ABCD", PDUSessionID: 11, FiveQI: 9,
	}
	policy.Digest = NetworkPolicyDigest(policy)
	return map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"networkPolicy": map[string]any{
			"policyRef": policy.PolicyRef, "revision": policy.Revision,
			"dnn": policy.DNN, "sst": policy.SST, "sd": "00abcd",
			"pduSessionId": policy.PDUSessionID, "fiveQi": policy.FiveQI,
			"digest": policy.Digest,
		},
	}
}

func TestRegisteredActivePDUSessionSeedParametersFailClosed(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr bool
	}{
		{name: "valid"},
		{name: "single", mutate: func(p map[string]any) { p["supis"] = []any{"001019876543210"} }, wantErr: true},
		{name: "duplicate", mutate: func(p map[string]any) { p["supis"] = []any{"001019876543210", "001019876543210"} }, wantErr: true},
		{name: "malformed", mutate: func(p map[string]any) { p["supis"] = []any{"imsi-001010000000001", "001019876543211"} }, wantErr: true},
		{name: "missing-policy", mutate: func(p map[string]any) { delete(p, "networkPolicy") }, wantErr: true},
		{name: "unknown-top-level", mutate: func(p map[string]any) { p["supi"] = "001019876543210" }, wantErr: true},
		{name: "bad-sd", mutate: func(p map[string]any) { p["networkPolicy"].(map[string]any)["sd"] = "xyz" }, wantErr: true},
		{name: "bad-session-id", mutate: func(p map[string]any) { p["networkPolicy"].(map[string]any)["pduSessionId"] = 0 }, wantErr: true},
		{name: "bad-five-qi", mutate: func(p map[string]any) { p["networkPolicy"].(map[string]any)["fiveQi"] = 0 }, wantErr: true},
		{name: "bad-digest", mutate: func(p map[string]any) { p["networkPolicy"].(map[string]any)["digest"] = "sha256:" + strings.Repeat("0", 64) }, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := registeredActiveParams()
			if tt.mutate != nil {
				tt.mutate(params)
			}
			err := ValidateSeedParameters(SeedProfileRegisteredActivePDUSessions, params)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateSeedParameters() err=%v wantErr=%v", err, tt.wantErr)
			}
		})
	}
}

func TestRegisteredActiveNetworkPolicyNormalizesSD(t *testing.T) {
	policy, err := RegisteredActiveNetworkPolicy(registeredActiveParams())
	if err != nil {
		t.Fatal(err)
	}
	if policy.PolicyRef != "ca-lab/reference-5gc-network-policy@v1" || policy.Revision != 1 ||
		policy.DNN != "ims" || policy.SST != 2 || policy.SD != "00ABCD" || policy.PDUSessionID != 11 || policy.FiveQI != 9 ||
		policy.Digest != NetworkPolicyDigest(policy) {
		t.Fatalf("unexpected policy: %+v", policy)
	}
}
