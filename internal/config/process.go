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

	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
)

// ProcessConfig is the sole operator supplied process profile. Bindings are
// derived locally from the configured world; no C1/C3 owner is required at boot.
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
type N4Spec struct {
	SMF             N4SMFSpec `json:"smf"`
	UPF             N4UPFSpec `json:"upf"`
	ResponseTimeout string    `json:"responseTimeout"`
}
type N4SMFSpec struct {
	Local string `json:"local"`
	Peer  string `json:"peer"`
}
type N4UPFSpec struct {
	Local string `json:"local"`
}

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
	if err := ensureEOF(dec); err != nil {
		return Config{}, "", err
	}
	cfg, err := MaterializeProcess(input, schemaLock)
	if err != nil {
		return Config{}, "", err
	}
	canonical, err := json.Marshal(input)
	if err != nil {
		return Config{}, "", err
	}
	sum := sha256.Sum256(canonical)
	return cfg, "sha256:" + hex.EncodeToString(sum[:]), nil
}

func MaterializeProcess(input ProcessConfig, schemaLock []byte) (Config, error) {
	if input.APIVersion != "connectionagent.io/v1alpha1" || input.Kind != "FiveGCSimProcessConfig" || input.ContractVersion != ProcessConfigContractVersion {
		return Config{}, fmt.Errorf("unsupported process config identity")
	}
	for field, address := range map[string]string{"process.providerListen": input.Spec.Process.ProviderListen, "process.controlListen": input.Spec.Process.ControlListen} {
		if err := validateProcessAddress(address, field, true); err != nil {
			return Config{}, err
		}
	}
	if input.Spec.Process.ProviderListen == input.Spec.Process.ControlListen {
		return Config{}, fmt.Errorf("process provider and control listeners must be distinct")
	}
	for field, value := range map[string]string{"n4.smf.local": input.Spec.N4.SMF.Local, "n4.smf.peer": input.Spec.N4.SMF.Peer, "n4.upf.local": input.Spec.N4.UPF.Local} {
		if err := validateProcessAddress(value, field, false); err != nil {
			return Config{}, err
		}
		host, _, _ := net.SplitHostPort(value)
		if net.ParseIP(host).To4() == nil {
			return Config{}, fmt.Errorf("%s must use IPv4", field)
		}
	}
	timeout, err := time.ParseDuration(input.Spec.N4.ResponseTimeout)
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("n4.responseTimeout must be a positive duration")
	}
	w := input.Spec.World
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
	return Config{APIVersion: input.APIVersion, Kind: input.Kind, ContractVersion: ProcessConfigContractVersion, Spec: Spec{
		Process: input.Spec.Process, World: WorldSpec{WorldRef: w.WorldRef, WorldGeneration: w.WorldGeneration, SchedulerBindingRef: ProcessSchedulerBindingRef(w.WorldGeneration), SeedProfile: w.SeedProfile, SeedParameters: w.SeedParameters, Behavior: w.Behavior},
		N4: input.Spec.N4, Contracts: ContractsSpec{APIProfile: input.APIVersion, SchemaLockDigest: SchemaLockDigest(schemaLock)},
	}}, nil
}

func ProcessSchedulerBindingRef(generation string) string { return "simulator-local:" + generation }
func validateProcessAddress(value, field string, allowZeroPort bool) error {
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("%s must use an explicit non-wildcard IP address", field)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 || (n == 0 && !allowZeroPort) {
		return fmt.Errorf("%s must use a valid port", field)
	}
	return nil
}
