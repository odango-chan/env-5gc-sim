package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

// StandaloneConfig is the caller-facing configuration for the independent
// deterministic simulator process. Binding identities are materialized by
// this owner profile and are deliberately absent from its wire contract.
type StandaloneConfig struct {
	APIVersion      string               `json:"apiVersion"`
	Kind            string               `json:"kind"`
	ContractVersion string               `json:"contractVersion"`
	Spec            StandaloneConfigSpec `json:"spec"`
}

type StandaloneConfigSpec struct {
	Process StandaloneProcessSpec `json:"process"`
	World   StandaloneWorldSpec   `json:"world"`
	N4      N4Spec                `json:"n4"`
}

type StandaloneProcessSpec struct {
	Listen string `json:"listen"`
}

type StandaloneWorldSpec struct {
	WorldRef        string         `json:"worldRef"`
	WorldGeneration string         `json:"worldGeneration"`
	SeedProfile     string         `json:"seedProfile"`
	SeedParameters  map[string]any `json:"seedParameters,omitempty"`
	Behavior        *BehaviorSpec  `json:"behavior,omitempty"`
}

// LoadStandalone strictly decodes the standalone input, validates its
// owner-local fields, and materializes the existing process Config consumed
// by app.New. The returned digest is stable for the effective materialized
// configuration, including deterministic local binding identities.
func LoadStandalone(path string, schemaLock []byte) (Config, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, "", err
	}
	if _, err := contractcodec.ParseJSON(raw); err != nil {
		return Config{}, "", fmt.Errorf("strict standalone config JSON: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var standalone StandaloneConfig
	if err := dec.Decode(&standalone); err != nil {
		return Config{}, "", fmt.Errorf("strict standalone config decode: %w", err)
	}
	if err := ensureEOF(dec); err != nil {
		return Config{}, "", err
	}
	cfg, err := MaterializeStandalone(standalone, schemaLock)
	if err != nil {
		return Config{}, "", err
	}
	canonical, err := json.Marshal(cfg)
	if err != nil {
		return Config{}, "", fmt.Errorf("marshal effective standalone config: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return cfg, "sha256:" + hex.EncodeToString(sum[:]), nil
}

// MaterializeStandalone applies the stable internal binding identities for
// this process profile. It is exported to keep validation directly testable;
// normal callers should use LoadStandalone.
func MaterializeStandalone(c StandaloneConfig, schemaLock []byte) (Config, error) {
	if c.APIVersion != "connectionagent.io/v1alpha1" || c.Kind != "FiveGCSimStandaloneConfig" || c.ContractVersion != "v2" {
		return Config{}, fmt.Errorf("unsupported standalone config identity")
	}
	if err := validateSocketAddress(c.Spec.Process.Listen, "process.listen"); err != nil {
		return Config{}, err
	}
	for field, address := range map[string]string{"n4.smf.local": c.Spec.N4.SMF.Local, "n4.smf.peer": c.Spec.N4.SMF.Peer, "n4.upf.local": c.Spec.N4.UPF.Local} {
		if err := validateSocketAddress(address, field); err != nil {
			return Config{}, err
		}
		host, _, _ := net.SplitHostPort(address)
		if net.ParseIP(host).To4() == nil {
			return Config{}, fmt.Errorf("%s must use IPv4", field)
		}
	}
	responseTimeout, err := time.ParseDuration(c.Spec.N4.ResponseTimeout)
	if err != nil || responseTimeout <= 0 {
		return Config{}, fmt.Errorf("n4.responseTimeout must be a positive duration")
	}
	w := c.Spec.World
	if w.WorldRef == "" || w.WorldGeneration == "" {
		return Config{}, fmt.Errorf("worldRef and worldGeneration required")
	}
	if err := ValidateSeedParameters(w.SeedProfile, w.SeedParameters); err != nil {
		return Config{}, err
	}
	if err := w.Behavior.validate(); err != nil {
		return Config{}, err
	}
	if len(schemaLock) == 0 {
		return Config{}, fmt.Errorf("schema lock is empty")
	}
	schedulerRef := "standalone-local-scheduler:" + w.WorldGeneration
	environmentRef := "standalone-local-environment:" + w.WorldRef
	return Config{
		APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: "v1",
		Spec: Spec{
			Process: ProcessSpec{Listen: c.Spec.Process.Listen, Profile: ProcessProfileStandalone},
			World:   WorldSpec{WorldRef: w.WorldRef, WorldGeneration: w.WorldGeneration, SchedulerBindingRef: schedulerRef, SeedProfile: w.SeedProfile, SeedParameters: w.SeedParameters, Behavior: w.Behavior},
			N4:      c.Spec.N4,
			Bindings: BindingsSpec{
				Scheduler: SchedulerAdapterSpec{Adapter: "standalone-local", BindingRef: schedulerRef, ConnectionRef: "inproc://standalone-local-scheduler", EnvironmentRef: environmentRef, ConsumerRef: "ca-5gc-sim/serve-standalone"},
				Fabric:    FabricAdapterSpec{Adapter: "pfcp-udp", ConnectionRef: "udp://local-topology-v1", EnvironmentRef: environmentRef},
			},
			Contracts: ContractsSpec{APIProfile: "connectionagent.io/v1alpha1", SchemaLockDigest: SchemaLockDigest(schemaLock)},
		},
	}, nil
}

func validateSocketAddress(address, field string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("%s must use an explicit non-wildcard IP address", field)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 0 || portNumber > 65535 || (portNumber == 0 && field != "process.listen") {
		return fmt.Errorf("%s must use a valid port", field)
	}
	return nil
}
