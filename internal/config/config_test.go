package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessConfigV3MaterializesLocalSchedulerAndN4(t *testing.T) {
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

func TestProcessConfigV3RejectsUnknownFieldsAndInvalidN4(t *testing.T) {
	for _, raw := range []string{
		"apiVersion: connectionagent.io/v1alpha1\nkind: FiveGCSimProcessConfig\ncontractVersion: v3\nspec:\n  process:\n    providerListen: 127.0.0.1:0\n    controlListen: 127.0.0.1:1\n    unexpected: true\n",
		"apiVersion: connectionagent.io/v1alpha1\nkind: FiveGCSimProcessConfig\ncontractVersion: v3\nspec:\n  process:\n    providerListen: 127.0.0.1:8080\n    controlListen: 127.0.0.1:8081\n  world:\n    worldRef: w\n    worldGeneration: g1\n    seedProfile: first-slice-registered-ue-v1\n    seedParameters:\n      supi: 001010000000001\n  n4:\n    smf:\n      local: 127.0.0.1:28805\n      peer: 127.0.0.1:38805\n    upf:\n      local: 127.0.0.1:38805\n    responseTimeout: 0s\n",
	} {
		d := t.TempDir()
		path := filepath.Join(d, "config.yaml")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadProcess(path, []byte("schema-lock")); err == nil {
			t.Fatalf("invalid config accepted: %s", raw)
		}
	}
}

func TestProcessConfigRejectsNonCanonicalYAMLFeatures(t *testing.T) {
	for name, raw := range map[string]string{
		"duplicate key":      "apiVersion: connectionagent.io/v1alpha1\napiVersion: connectionagent.io/v1alpha1\n",
		"multiple documents": "apiVersion: connectionagent.io/v1alpha1\n---\nkind: FiveGCSimProcessConfig\n",
		"alias":              "defaults: &defaults {x: y}\napiVersion: *defaults\n",
		"json input":         `{"apiVersion":"connectionagent.io/v1alpha1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadProcess(path, []byte("schema-lock")); err == nil {
				t.Fatalf("accepted %s", name)
			}
		})
	}
}

func TestProcessConfigYAMLDigestIgnoresMappingOrderAndFormatting(t *testing.T) {
	profiles := []string{
		"apiVersion: connectionagent.io/v1alpha1\nkind: FiveGCSimProcessConfig\ncontractVersion: v3\nspec:\n  process:\n    providerListen: 127.0.0.1:8080\n    controlListen: 127.0.0.1:8081\n  world:\n    worldRef: w\n    worldGeneration: g1\n    seedProfile: first-slice-registered-ue-v1\n    seedParameters:\n      supi: '001010000000001'\n  n4:\n    smf:\n      local: 127.0.0.1:28805\n      peer: 127.0.0.1:38805\n    upf:\n      local: 127.0.0.1:38805\n    responseTimeout: 5s\n",
		"# formatting and mapping order do not change semantic identity\ncontractVersion: v3\nkind: FiveGCSimProcessConfig\napiVersion: connectionagent.io/v1alpha1\nspec:\n  n4:\n    responseTimeout: 5s\n    upf:\n      local: 127.0.0.1:38805\n    smf:\n      peer: 127.0.0.1:38805\n      local: 127.0.0.1:28805\n  world:\n    seedParameters:\n      supi: '001010000000001'\n    seedProfile: first-slice-registered-ue-v1\n    worldGeneration: g1\n    worldRef: w\n  process:\n    controlListen: 127.0.0.1:8081\n    providerListen: 127.0.0.1:8080\n",
	}
	digests := make([]string, 0, len(profiles))
	for _, raw := range profiles {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		_, digest, err := LoadProcess(path, []byte("schema-lock"))
		if err != nil {
			t.Fatal(err)
		}
		digests = append(digests, digest)
	}
	if digests[0] != digests[1] {
		t.Fatalf("semantic digests differ: %q != %q", digests[0], digests[1])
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
