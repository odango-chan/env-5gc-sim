package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func standaloneFile(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "standalone.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func validStandaloneJSON() string {
	return `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimStandaloneConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"world-1","worldGeneration":"generation-1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}},"n4":{"smf":{"local":"127.0.0.1:8805","peer":"127.0.0.1:18805"},"upf":{"local":"127.0.0.1:18806"},"responseTimeout":"5s"}}}`
}

func TestStandaloneConfigStrictDecodeAndMaterialization(t *testing.T) {
	lock := []byte(`{"roots":[{"path":"profile","digest":"sha256:0000000000000000000000000000000000000000000000000000000000000000"}]}`)
	path := standaloneFile(t, validStandaloneJSON())
	cfg, digest, err := LoadStandalone(path, lock)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(digest, "sha256:") || cfg.Spec.World.SchedulerBindingRef != "standalone-local-scheduler:generation-1" {
		t.Fatalf("unexpected materialized config/digest: %+v %q", cfg.Spec.World, digest)
	}
	if cfg.Spec.Bindings.Scheduler.ConnectionRef != "inproc://standalone-local-scheduler" ||
		cfg.Spec.Bindings.Fabric.ConnectionRef != "udp://local-topology-v1" || cfg.Spec.Bindings.Fabric.Adapter != "pfcp-udp" ||
		cfg.Spec.Bindings.Scheduler.ConsumerRef != "ca-5gc-sim/serve-standalone" {
		t.Fatalf("unexpected internal binding identities: %+v", cfg.Spec.Bindings)
	}
	_, digest2, err := LoadStandalone(path, lock)
	if err != nil || digest != digest2 {
		t.Fatalf("effective digest not stable: %q %q err=%v", digest, digest2, err)
	}
}

func TestStandaloneConfigRejectsUnknownField(t *testing.T) {
	raw := strings.Replace(validStandaloneJSON(), `"listen":"127.0.0.1:0"`, `"listen":"127.0.0.1:0","fabric":{}`, 1)
	if _, _, err := LoadStandalone(standaloneFile(t, raw), []byte("lock")); err == nil {
		t.Fatal("unknown standalone config field accepted")
	}
}

func TestStandaloneConfigRejectsOldV1Profile(t *testing.T) {
	raw := strings.Replace(validStandaloneJSON(), `"contractVersion":"v2"`, `"contractVersion":"v1"`, 1)
	if _, _, err := LoadStandalone(standaloneFile(t, raw), []byte("lock")); err == nil {
		t.Fatal("v1 config without the required N4 profile was accepted as v2")
	}
}

func TestStandaloneConfigRejectsInvalidN4AddressesAndTimeout(t *testing.T) {
	cases := map[string]string{
		"wildcard local": `"local":"127.0.0.1:8805"`,
		"hostname peer":  `"peer":"127.0.0.1:18805"`,
		"missing port":   `"local":"127.0.0.1:8805"`,
		"zero timeout":   `"responseTimeout":"5s"`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			value := validStandaloneJSON()
			switch name {
			case "wildcard local":
				value = strings.Replace(value, raw, `"local":"0.0.0.0:8805"`, 1)
			case "hostname peer":
				value = strings.Replace(value, raw, `"peer":"localhost:18805"`, 1)
			case "missing port":
				value = strings.Replace(value, raw, `"local":"127.0.0.1"`, 1)
			case "zero timeout":
				value = strings.Replace(value, raw, `"responseTimeout":"0s"`, 1)
			}
			if _, _, err := LoadStandalone(standaloneFile(t, value), []byte("lock")); err == nil {
				t.Fatal("invalid N4 config accepted")
			}
		})
	}
}

func TestStandaloneConfigRejectsDuplicateJSONKeys(t *testing.T) {
	raw := strings.Replace(validStandaloneJSON(), `"worldRef":"world-1"`, `"worldRef":"world-1","worldRef":"world-2"`, 1)
	if _, _, err := LoadStandalone(standaloneFile(t, raw), []byte("lock")); err == nil {
		t.Fatal("duplicate standalone config key accepted")
	}
}

func TestStandaloneConfigRequiresExplicitNonWildcardIPAddresses(t *testing.T) {
	for _, listen := range []string{"0.0.0.0:8080", "localhost:8080"} {
		t.Run(listen, func(t *testing.T) {
			raw := strings.Replace(validStandaloneJSON(), "127.0.0.1:0", listen, 1)
			if _, _, err := LoadStandalone(standaloneFile(t, raw), []byte("lock")); err == nil {
				t.Fatalf("non-loopback listen %q accepted", listen)
			}
		})
	}
}

func TestStandaloneConfigReusesSeedValidation(t *testing.T) {
	raw := strings.Replace(validStandaloneJSON(), `"fiveQi":9`, `"fiveQi":0`, 1)
	if _, _, err := LoadStandalone(standaloneFile(t, raw), []byte("lock")); err == nil {
		t.Fatal("invalid registered-active seed policy accepted")
	}
}
