package mockamf

import (
	"strings"
	"testing"
)

func baseConfig() Config {
	return Config{
		Listen:      "127.0.0.1:0",
		AMFApiRoot:  "http://127.0.0.1:19092",
		NsmfApiRoot: "http://127.0.0.1:18091",
		Routing:     RoutingOpenAMSMStepOverride,
	}
}

func TestConfigUserAgentDefaultsToAMF(t *testing.T) {
	cfg := baseConfig()
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if cfg.UserAgent != defaultUserAgent {
		t.Fatalf("userAgent = %q, want %q", cfg.UserAgent, defaultUserAgent)
	}
	if got, _, _ := strings.Cut(cfg.UserAgent, "-"); got != "AMF" {
		t.Fatalf("default userAgent does not start with the AMF NF type: %q", cfg.UserAgent)
	}
	if cfg.SBITargetAPIRoot != "" {
		t.Fatalf("sbiTargetApiRoot default = %q, want empty (direct communication)", cfg.SBITargetAPIRoot)
	}
}

func TestConfigUserAgentValidation(t *testing.T) {
	tests := []struct {
		name    string
		agent   string
		wantErr string
	}{
		{name: "AMF prefix", agent: "AMF-mock-amf"},
		{name: "AMF only", agent: "AMF"},
		{name: "SMF prefix", agent: "SMF-mock-amf", wantErr: "must start with the AMF NF type"},
		{name: "no NF type", agent: "mock-amf", wantErr: "must start with the AMF NF type"},
		{name: "surrounding space", agent: " AMF-x", wantErr: "surrounding whitespace"},
		{name: "control character", agent: "AMF-\x00x", wantErr: "control character"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseConfig()
			cfg.UserAgent = tc.agent
			err := cfg.NormalizeAndValidate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validate(%q) = %v, want acceptance", tc.agent, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validate(%q) = nil, want an error containing %q", tc.agent, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("validate(%q) = %v, want an error containing %q", tc.agent, err, tc.wantErr)
			}
		})
	}
}

func TestConfigSBITargetAPIRootValidation(t *testing.T) {
	tests := []struct {
		name    string
		root    string
		wantErr bool
	}{
		{name: "empty means direct", root: ""},
		{name: "http", root: "http://10.30.20.200:7777"},
		{name: "https", root: "https://scp.example:7777"},
		{name: "no scheme", root: "10.30.20.200:7777", wantErr: true},
		{name: "grpc scheme", root: "grpc://10.30.20.200:7777", wantErr: true},
		{name: "no host", root: "http://", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseConfig()
			cfg.SBITargetAPIRoot = tc.root
			err := cfg.NormalizeAndValidate()
			if tc.wantErr && err == nil {
				t.Fatalf("validate(%q) = nil, want an error", tc.root)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("validate(%q) = %v, want acceptance", tc.root, err)
			}
		})
	}
}

func TestScenarioModifyInputValidation(t *testing.T) {
	tests := []struct {
		name    string
		modify  ModifyInput
		wantErr string
	}{
		{name: "valid", modify: ModifyInput{QFI: 1, GFBRUplinkKbps: 200, MFBRDownlinkKbps: 1000}},
		{name: "qfi zero", modify: ModifyInput{MFBRDownlinkKbps: 1}, wantErr: "modify.qfi is required"},
		{name: "qfi too high", modify: ModifyInput{QFI: 64, MFBRDownlinkKbps: 1}, wantErr: "outside 1..63"},
		{name: "no bitrate", modify: ModifyInput{QFI: 1}, wantErr: "at least one GFBR/MFBR"},
		{name: "inexact bitrate", modify: ModifyInput{QFI: 1, GFBRUplinkKbps: 70001}, wantErr: "not exactly representable"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sc := baseScenario()
			sc.UEs[0].Modify = tc.modify
			err := sc.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validate = %v, want acceptance", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("validate = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
	for _, action := range []string{"ue-modify-request", "await-modify-command", "ue-modify-complete", "ue-modify-n2-response"} {
		sc := baseScenario()
		sc.Steps = append(sc.Steps, Step{Action: action, UE: 0})
		if err := sc.Validate(); err != nil {
			t.Fatalf("scenario action %s rejected: %v", action, err)
		}
	}
}
