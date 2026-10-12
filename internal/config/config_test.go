package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func processFile(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "process.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func validProcessJSON() string {
	return "{\"apiVersion\":\"connectionagent.io/v1alpha1\",\"kind\":\"FiveGCSimProcessConfig\",\"contractVersion\":\"v2\",\"spec\":{\"process\":{\"listen\":\"127.0.0.1:0\"},\"world\":{\"worldRef\":\"world-1\",\"worldGeneration\":\"generation-1\",\"seedProfile\":\"registered-active-pdu-sessions-v1\",\"seedParameters\":{\"supis\":[\"001010000000001\",\"001010000000002\"],\"sessionActivities\":[{\"supi\":\"001010000000001\",\"pduSessionId\":10,\"active\":true,\"serviceClass\":\"video\"},{\"supi\":\"001010000000002\",\"pduSessionId\":10,\"active\":false}]}},\"n4\":{\"smf\":{\"local\":\"127.0.0.1:28805\",\"peer\":\"127.0.0.1:38805\"},\"upf\":{\"local\":\"127.0.0.1:38805\"},\"responseTimeout\":\"5s\"}}}"
}

func TestProcessConfigStrictDecodeAndMaterialization(t *testing.T) {
	cfg, digest, err := LoadProcess(processFile(t, validProcessJSON()), []byte("schema-lock"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(digest, "sha256:") || cfg.Spec.World.SchedulerBindingRef != "simulator-local:generation-1" {
		t.Fatalf("unexpected canonical process materialization: %+v %q", cfg.Spec.World, digest)
	}
	if cfg.Spec.N4.SMF.Peer != "127.0.0.1:38805" {
		t.Fatalf("unexpected process N4 config: %+v", cfg.Spec.N4)
	}
}

func TestProcessConfigRejectsUnknownFieldsAndLegacyKind(t *testing.T) {
	unknown := strings.Replace(validProcessJSON(), "\"n4\":", "\"fabric\":{},\"n4\":", 1)
	if _, _, err := LoadProcess(processFile(t, unknown), []byte("lock")); err == nil {
		t.Fatal("unknown external binding field accepted")
	}
	legacy := strings.Replace(validProcessJSON(), "FiveGCSimProcessConfig", "FiveGCSimStandaloneConfig", 1)
	if _, _, err := LoadProcess(processFile(t, legacy), []byte("lock")); err == nil {
		t.Fatal("retired standalone kind accepted")
	}
	wrongVersion := strings.Replace(validProcessJSON(), "\"contractVersion\":\"v2\"", "\"contractVersion\":\"v1\"", 1)
	if _, _, err := LoadProcess(processFile(t, wrongVersion), []byte("lock")); err == nil {
		t.Fatal("legacy config version accepted")
	}
}

func TestProcessConfigRejectsDuplicateKeysAndInvalidN4(t *testing.T) {
	duplicate := strings.Replace(validProcessJSON(), "\"worldRef\":\"world-1\"", "\"worldRef\":\"world-1\",\"worldRef\":\"world-2\"", 1)
	if _, _, err := LoadProcess(processFile(t, duplicate), []byte("lock")); err == nil {
		t.Fatal("duplicate process config key accepted")
	}
	for _, invalid := range []string{
		strings.Replace(validProcessJSON(), "\"local\":\"127.0.0.1:28805\"", "\"local\":\"localhost:28805\"", 1),
		strings.Replace(validProcessJSON(), "\"peer\":\"127.0.0.1:38805\"", "\"peer\":\"0.0.0.0:38805\"", 1),
		strings.Replace(validProcessJSON(), "\"responseTimeout\":\"5s\"", "\"responseTimeout\":\"0s\"", 1),
	} {
		if _, _, err := LoadProcess(processFile(t, invalid), []byte("lock")); err == nil {
			t.Fatalf("invalid process config accepted: %s", invalid)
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
