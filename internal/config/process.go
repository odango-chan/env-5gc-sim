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

	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
	"gopkg.in/yaml.v3"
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
	jsonRaw, err := strictYAMLToJSON(raw)
	if err != nil {
		return Config{}, "", fmt.Errorf("strict process config YAML: %w", err)
	}
	if _, err := contractcodec.ParseJSON(jsonRaw); err != nil {
		return Config{}, "", fmt.Errorf("strict process config JSON: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(jsonRaw))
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

// strictYAMLToJSON accepts the YAML representation of the canonical process
// profile while rejecting YAML features that have no JSON contract equivalent.
func strictYAMLToJSON(raw []byte) ([]byte, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 {
		return nil, fmt.Errorf("expected one YAML document")
	}
	if doc.Content[0].Kind != yaml.MappingNode || doc.Content[0].Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf("process config must be a block-style YAML mapping")
	}
	value, err := yamlJSONValue(doc.Content[0])
	if err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("multiple YAML documents are not allowed")
	}
	return json.Marshal(value)
}

func yamlJSONValue(n *yaml.Node) (any, error) {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return nil, fmt.Errorf("YAML anchors and aliases are not allowed")
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return nil, fmt.Errorf("mapping keys must be strings")
			}
			if _, exists := out[k.Value]; exists {
				return nil, fmt.Errorf("duplicate mapping key %q", k.Value)
			}
			v, err := yamlJSONValue(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[k.Value] = v
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			v, err := yamlJSONValue(child)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		if n.Tag != "!!str" && n.Tag != "!!bool" && n.Tag != "!!int" && n.Tag != "!!float" && n.Tag != "!!null" {
			return nil, fmt.Errorf("unsupported YAML scalar tag %q", n.Tag)
		}
		var value any
		if err := n.Decode(&value); err != nil {
			return nil, err
		}
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported YAML node kind %d", n.Kind)
	}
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
