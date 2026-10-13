package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"

	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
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
	if c.APIVersion != "connectionagent.io/v1alpha1" || c.Kind != "FiveGCSimStandaloneConfig" || c.ContractVersion != "v1" {
		return Config{}, fmt.Errorf("unsupported standalone config identity")
	}
	if err := validateLoopbackListen(c.Spec.Process.Listen); err != nil {
		return Config{}, err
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
			Bindings: BindingsSpec{
				Scheduler: SchedulerAdapterSpec{Adapter: "standalone-local", BindingRef: schedulerRef, ConnectionRef: "inproc://standalone-local-scheduler", EnvironmentRef: environmentRef, ConsumerRef: "env-5gc-sim/serve-standalone"},
				Fabric:    FabricAdapterSpec{Adapter: "standalone-local", ConnectionRef: "inproc://standalone-local-fabric", EnvironmentRef: environmentRef},
			},
			Contracts: ContractsSpec{APIProfile: "connectionagent.io/v1alpha1", SchemaLockDigest: SchemaLockDigest(schemaLock)},
		},
	}, nil
}

func validateLoopbackListen(listen string) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("invalid process.listen: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("process.listen must use a loopback IP address")
	}
	return nil
}
