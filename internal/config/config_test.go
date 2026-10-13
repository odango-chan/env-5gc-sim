package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessConfigV2MaterializesLocalSchedulerAndN4(t *testing.T) {
	input := ProcessConfig{APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: ProcessConfigContractVersion, Spec: ProcessConfigSpec{
		Process: ProcessSpec{ProviderListen: "127.0.0.1:0", ControlListen: "127.0.0.1:1"},
		World:   ProcessWorld{WorldRef: "w", WorldGeneration: "g1", SeedProfile: SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "001010000000001"}},
		N4:      N4Spec{SMF: N4SMFSpec{Local: "127.0.0.1:28805", Peer: "127.0.0.1:38805"}, UPF: N4UPFSpec{Local: "127.0.0.1:38805"}, ResponseTimeout: "5s"},
	}}
	cfg, err := MaterializeProcess(input, []byte("schema-lock"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Spec.World.SchedulerBindingRef != "simulator-local:g1" || cfg.Spec.N4.SMF.Peer != "127.0.0.1:38805" {
		t.Fatalf("bad process materialization: %+v", cfg.Spec)
	}
}

func TestProcessConfigV2RejectsUnknownFieldsAndInvalidN4(t *testing.T) {
	for _, raw := range []string{
		`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v3","spec":{"process":{"providerListen":"127.0.0.1:0","controlListen":"127.0.0.1:1","unexpected":true}}}`,
		`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v3","spec":{"process":{"providerListen":"127.0.0.1:8080","controlListen":"127.0.0.1:8081"},"world":{"worldRef":"w","worldGeneration":"g1","seedProfile":"first-slice-registered-ue-v1","seedParameters":{"supi":"001010000000001"}},"n4":{"smf":{"local":"127.0.0.1:28805","peer":"127.0.0.1:38805"},"upf":{"local":"127.0.0.1:38805"},"responseTimeout":"0s"}}}`,
	} {
		d := t.TempDir()
		path := filepath.Join(d, "config.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadProcess(path, []byte("schema-lock")); err == nil {
			t.Fatalf("invalid config accepted: %s", raw)
		}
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
