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
	raw := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v1","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"w","worldGeneration":"g1","schedulerBindingRef":"sched","seedProfile":"first-slice-registered-ue-v1","seedParameters":{"supi":"imsi-001"}},"bindings":{"scheduler":{"adapter":"c1-owner","bindingRef":"sched","connectionRef":"http://127.0.0.1:8788","environmentRef":"env-1","consumerRef":"env-5gc-sim/test"},"fabric":{"adapter":"c3-owner","connectionRef":"c3","environmentRef":"env-1"}},"contracts":{"apiProfile":"connectionagent.io/v1alpha1","schemaLockDigest":"` + dg + `"}}}`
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

func TestRegisteredActivePDUSessionSeedParametersFailClosed(t *testing.T) {
	tests := []struct {
		name    string
		params  map[string]any
		wantErr bool
	}{
		{name: "valid", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}}},
		{name: "valid-session-activity", params: map[string]any{
			"supis":             []any{"001019876543210", "001019876543211"},
			"sessionActivities": []any{map[string]any{"supi": "001019876543210", "pduSessionId": 10, "active": true, "serviceClass": "video"}, map[string]any{"supi": "001019876543211", "pduSessionId": 10, "active": false}},
		}},
		{name: "activity-unknown-supi", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}, "sessionActivities": []any{map[string]any{"supi": "001019876543212", "pduSessionId": 10, "active": false}}}, wantErr: true},
		{name: "activity-wrong-session", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}, "sessionActivities": []any{map[string]any{"supi": "001019876543210", "pduSessionId": 11, "active": false}}}, wantErr: true},
		{name: "activity-missing-class", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}, "sessionActivities": []any{map[string]any{"supi": "001019876543210", "pduSessionId": 10, "active": true}}}, wantErr: true},
		{name: "activity-duplicate", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}, "sessionActivities": []any{map[string]any{"supi": "001019876543210", "pduSessionId": 10, "active": false}, map[string]any{"supi": "001019876543210", "pduSessionId": 10, "active": true, "serviceClass": "video"}}}, wantErr: true},
		{name: "single", params: map[string]any{"supis": []any{"001019876543210"}}, wantErr: true},
		{name: "duplicate", params: map[string]any{"supis": []any{"001019876543210", "001019876543210"}}, wantErr: true},
		{name: "malformed", params: map[string]any{"supis": []any{"imsi-001010000000001", "001019876543211"}}, wantErr: true},
		{name: "unknown", params: map[string]any{"supis": []any{"001019876543210", "001019876543211"}, "supi": "001019876543210"}, wantErr: true},
		// Declared canonical network policy materializes the prepared baseline.
		{name: "valid-policy", params: map[string]any{
			"supis":         []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7},
		}},
		{name: "policy-partial", params: map[string]any{
			"supis":         []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1},
		}, wantErr: true},
		{name: "policy-extra", params: map[string]any{
			"supis":         []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7, "slice": "x"},
		}, wantErr: true},
		{name: "policy-bad-fiveqi", params: map[string]any{
			"supis":         []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 0},
		}, wantErr: true},
		{name: "policy-bad-sd", params: map[string]any{
			"supis":         []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "GGGGGG", "pduSessionId": 10, "fiveQi": 7},
		}, wantErr: true},
		// The Environment owner's declared provenance is accepted and recorded;
		// malformed provenance fails closed.
		{name: "policy-with-provenance", params: map[string]any{
			"supis": []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{
				"policyRef": "ca-lab/reference-5gc-network-policy@v1", "revision": 1,
				"digest": "sha256:" + strings.Repeat("a", 64),
				"dnn":    "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7,
			},
		}},
		{name: "policy-bad-provenance-digest", params: map[string]any{
			"supis": []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{
				"policyRef": "ca-lab/reference-5gc-network-policy@v1", "revision": 1, "digest": "sha256:XYZ",
				"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7,
			},
		}, wantErr: true},
		{name: "policy-bad-provenance-revision", params: map[string]any{
			"supis": []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{
				"policyRef": "ca-lab/reference-5gc-network-policy@v1", "revision": 0,
				"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7,
			},
		}, wantErr: true},
		{name: "policy-unknown-provenance-key", params: map[string]any{
			"supis": []any{"001019876543210", "001019876543211"},
			"networkPolicy": map[string]any{
				"authorityAlt": "ca-lab",
				"dnn":          "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7,
			},
		}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSeedParameters(SeedProfileRegisteredActivePDUSessions, tt.params)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateSeedParameters() err=%v wantErr=%v", err, tt.wantErr)
			}
		})
	}
}
