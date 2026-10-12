package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

// ProcessConfig is the sole caller-facing runtime configuration. Binding and
// Sandbox identities are derived internally from the configured world.
type ProcessConfig struct {
	APIVersion      string            `json:"apiVersion"`
	Kind            string            `json:"kind"`
	ContractVersion string            `json:"contractVersion"`
	Spec            ProcessConfigSpec `json:"spec"`
}

type ProcessConfigSpec struct {
	Process ProcessSpec  `json:"process"`
	World   ProcessWorld `json:"world"`
	N4      N4Spec       `json:"n4"`
}

type ProcessWorld struct {
	WorldRef        string         `json:"worldRef"`
	WorldGeneration string         `json:"worldGeneration"`
	SeedProfile     string         `json:"seedProfile"`
	SeedParameters  map[string]any `json:"seedParameters,omitempty"`
	Behavior        *BehaviorSpec  `json:"behavior,omitempty"`
}

// LoadProcess strictly loads the only supported process config and materializes
// internal simulator identity. No external scheduler or Fabric binding is read.
func LoadProcess(path string, schemaLock []byte) (Config, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, "", err
	}
	if _, err := contractcodec.ParseJSON(raw); err != nil {
		return Config{}, "", fmt.Errorf("strict process config JSON: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var input ProcessConfig
	if err := dec.Decode(&input); err != nil {
		return Config{}, "", fmt.Errorf("strict process config decode: %w", err)
	}
	if err := ensureProcessEOF(dec); err != nil {
		return Config{}, "", err
	}
	cfg, err := MaterializeProcess(input, schemaLock)
	if err != nil {
		return Config{}, "", err
	}
	canonical, err := json.Marshal(input)
	if err != nil {
		return Config{}, "", fmt.Errorf("marshal canonical process config: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return cfg, "sha256:" + hex.EncodeToString(sum[:]), nil
}

func MaterializeProcess(input ProcessConfig, schemaLock []byte) (Config, error) {
	if input.APIVersion != "connectionagent.io/v1alpha1" || input.Kind != "FiveGCSimProcessConfig" || input.ContractVersion != ProcessConfigContractVersion {
		return Config{}, fmt.Errorf("unsupported process config identity")
	}
	if err := validateProcessAddress(input.Spec.Process.Listen, "process.listen", true); err != nil {
		return Config{}, err
	}
	for field, address := range map[string]string{
		"n4.smf.local": input.Spec.N4.SMF.Local,
		"n4.smf.peer":  input.Spec.N4.SMF.Peer,
		"n4.upf.local": input.Spec.N4.UPF.Local,
	} {
		if err := validateProcessAddress(address, field, false); err != nil {
			return Config{}, err
		}
		host, _, _ := net.SplitHostPort(address)
		if net.ParseIP(host).To4() == nil {
			return Config{}, fmt.Errorf("%s must use IPv4", field)
		}
	}
	timeout, err := time.ParseDuration(input.Spec.N4.ResponseTimeout)
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("n4.responseTimeout must be a positive duration")
	}
	world := input.Spec.World
	if world.WorldRef == "" || world.WorldGeneration == "" {
		return Config{}, fmt.Errorf("worldRef and worldGeneration required")
	}
	if err := ValidateSeedParameters(world.SeedProfile, world.SeedParameters); err != nil {
		return Config{}, err
	}
	if err := world.Behavior.validate(); err != nil {
		return Config{}, err
	}
	if len(schemaLock) == 0 {
		return Config{}, fmt.Errorf("schema lock is empty")
	}
	return Config{
		APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: ProcessConfigContractVersion,
		Spec: Spec{
			Process: input.Spec.Process,
			World: WorldSpec{
				WorldRef: world.WorldRef, WorldGeneration: world.WorldGeneration,
				SchedulerBindingRef: ProcessSchedulerBindingRef(world.WorldGeneration),
				SeedProfile:         world.SeedProfile, SeedParameters: world.SeedParameters, Behavior: world.Behavior,
			},
			N4:        input.Spec.N4,
			Contracts: ContractsSpec{APIProfile: "connectionagent.io/v1alpha1", SchemaLockDigest: SchemaLockDigest(schemaLock)},
		},
	}, nil
}

func ProcessSchedulerBindingRef(generation string) string { return "simulator-local:" + generation }

func validateProcessAddress(address, field string, allowZeroPort bool) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("%s must use an explicit non-wildcard IP address", field)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 0 || portNumber > 65535 || (portNumber == 0 && !allowZeroPort) {
		return fmt.Errorf("%s must use a valid port", field)
	}
	return nil
}

func ensureProcessEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing config document")
		}
		return fmt.Errorf("trailing config data: %w", err)
	}
	return nil
}
