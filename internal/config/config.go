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
	"strings"
)

type Config struct {
	APIVersion      string `json:"apiVersion"`
	Kind            string `json:"kind"`
	ContractVersion string `json:"contractVersion"`
	Spec            Spec   `json:"spec"`
}

const (
	SeedProfileFirstSliceRegisteredUE      = "first-slice-registered-ue-v1"
	SeedProfileRegisteredActivePDUSessions = "registered-active-pdu-sessions-v1"
	maxSeedProfileSUPIs                    = 64
)

type SeedNetworkPolicy struct {
	PolicyRef    string
	Revision     int
	DNN          string
	SST          int
	SD           string
	PDUSessionID int
	FiveQI       int
	Digest       string
}

type Spec struct {
	Process   ProcessSpec   `json:"process"`
	World     WorldSpec     `json:"world"`
	Bindings  BindingsSpec  `json:"bindings"`
	Contracts ContractsSpec `json:"contracts"`
}
type ProcessSpec struct {
	Listen   string `json:"listen"`
	StateDir string `json:"stateDir,omitempty"`
}
type WorldSpec struct {
	WorldRef            string         `json:"worldRef"`
	WorldGeneration     string         `json:"worldGeneration"`
	SchedulerBindingRef string         `json:"schedulerBindingRef"`
	SeedProfile         string         `json:"seedProfile"`
	SeedParameters      map[string]any `json:"seedParameters,omitempty"`
}
type AdapterSpec struct {
	Adapter       string `json:"adapter"`
	BindingRef    string `json:"bindingRef,omitempty"`
	ConnectionRef string `json:"connectionRef"`
}
type SchedulerAdapterSpec struct {
	Adapter        string `json:"adapter"`
	BindingRef     string `json:"bindingRef"`
	ConnectionRef  string `json:"connectionRef"`
	EnvironmentRef string `json:"environmentRef"`
	ConsumerRef    string `json:"consumerRef"`
}
type FabricAdapterSpec struct {
	Adapter        string `json:"adapter"`
	ConnectionRef  string `json:"connectionRef"`
	EnvironmentRef string `json:"environmentRef"`
}
type BindingsSpec struct {
	Scheduler SchedulerAdapterSpec `json:"scheduler"`
	Fabric    FabricAdapterSpec    `json:"fabric"`
}
type ContractsSpec struct {
	APIProfile       string `json:"apiProfile"`
	SchemaLockDigest string `json:"schemaLockDigest"`
}

type AdapterCatalog interface {
	HasScheduler(string) bool
	HasFabric(string) bool
}

func Load(path string, catalog AdapterCatalog, schemaLock []byte) (Config, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, "", err
	}
	cfg, err := Parse(raw)
	if err != nil {
		return Config{}, "", err
	}
	if err := Validate(cfg, catalog, schemaLock); err != nil {
		return Config{}, "", err
	}
	canonical, _ := json.Marshal(cfg)
	sum := sha256.Sum256(canonical)
	return cfg, "sha256:" + hex.EncodeToString(sum[:]), nil
}

func Parse(raw []byte) (Config, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("strict config decode: %w", err)
	}
	if err := ensureEOF(dec); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
func ensureEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing config document")
		}
		return fmt.Errorf("trailing config data: %w", err)
	}
	return nil
}

func Validate(c Config, catalog AdapterCatalog, schemaLock []byte) error {
	if c.APIVersion != "connectionagent.io/v1alpha1" || c.Kind != "FiveGCSimProcessConfig" || c.ContractVersion != "v1" {
		return fmt.Errorf("unsupported process config identity")
	}
	if c.Spec.Process.Listen == "" {
		return fmt.Errorf("process.listen required")
	}
	if _, _, err := net.SplitHostPort(c.Spec.Process.Listen); err != nil {
		return fmt.Errorf("invalid process.listen: %w", err)
	}
	w := c.Spec.World
	if w.WorldRef == "" || w.WorldGeneration == "" || w.SchedulerBindingRef == "" {
		return fmt.Errorf("world identity and schedulerBindingRef required")
	}
	if w.SeedProfile != SeedProfileFirstSliceRegisteredUE && w.SeedProfile != SeedProfileRegisteredActivePDUSessions {
		return fmt.Errorf("unknown seedProfile %q", w.SeedProfile)
	}
	if err := ValidateSeedParameters(w.SeedProfile, w.SeedParameters); err != nil {
		return err
	}
	if c.Spec.Bindings.Scheduler.Adapter == "" || c.Spec.Bindings.Scheduler.BindingRef == "" ||
		c.Spec.Bindings.Scheduler.ConnectionRef == "" || c.Spec.Bindings.Scheduler.EnvironmentRef == "" ||
		c.Spec.Bindings.Scheduler.ConsumerRef == "" {
		return fmt.Errorf("scheduler binding incomplete")
	}
	if c.Spec.Bindings.Scheduler.BindingRef != w.SchedulerBindingRef {
		return fmt.Errorf("scheduler bindingRef mismatch")
	}
	if c.Spec.Bindings.Fabric.Adapter == "" || c.Spec.Bindings.Fabric.ConnectionRef == "" || c.Spec.Bindings.Fabric.EnvironmentRef == "" {
		return fmt.Errorf("fabric binding incomplete")
	}
	if c.Spec.Bindings.Fabric.EnvironmentRef != c.Spec.Bindings.Scheduler.EnvironmentRef {
		return fmt.Errorf("scheduler/fabric environmentRef mismatch")
	}
	if c.Spec.Bindings.Scheduler.EnvironmentRef != c.Spec.Bindings.Fabric.EnvironmentRef {
		return fmt.Errorf("scheduler/fabric environmentRef mismatch")
	}
	if catalog == nil || !catalog.HasScheduler(c.Spec.Bindings.Scheduler.Adapter) {
		return fmt.Errorf("scheduler adapter %q is not registered", c.Spec.Bindings.Scheduler.Adapter)
	}
	if !catalog.HasFabric(c.Spec.Bindings.Fabric.Adapter) {
		return fmt.Errorf("fabric adapter %q is not registered", c.Spec.Bindings.Fabric.Adapter)
	}
	if c.Spec.Contracts.APIProfile != "connectionagent.io/v1alpha1" {
		return fmt.Errorf("unsupported apiProfile")
	}
	if len(schemaLock) == 0 {
		return fmt.Errorf("schema lock is empty")
	}
	sum := sha256.Sum256(schemaLock)
	want := "sha256:" + hex.EncodeToString(sum[:])
	if c.Spec.Contracts.SchemaLockDigest != want {
		return fmt.Errorf("schemaLockDigest mismatch: want %s", want)
	}
	return nil
}

// ValidateSeedParameters applies the strict parameter contract for a named
// seed profile. The generic process schema intentionally leaves this object
// open; this profile validator is its only extension point.
func ValidateSeedParameters(profile string, m map[string]any) error {
	switch profile {
	case SeedProfileFirstSliceRegisteredUE:
		if len(m) != 1 {
			return fmt.Errorf("seedParameters must contain exactly supi")
		}
		v, ok := m["supi"].(string)
		if !ok || v == "" {
			return fmt.Errorf("seedParameters.supi required")
		}
		return nil
	case SeedProfileRegisteredActivePDUSessions:
		if len(m) != 2 {
			return fmt.Errorf("seedParameters must contain exactly supis and networkPolicy")
		}
		values, ok := m["supis"].([]any)
		if !ok || len(values) < 2 || len(values) > maxSeedProfileSUPIs {
			return fmt.Errorf("seedParameters.supis must contain 2..%d IMSIs", maxSeedProfileSUPIs)
		}
		seen := map[string]bool{}
		for i, raw := range values {
			supi, ok := raw.(string)
			if !ok || !validIMSI(supi) {
				return fmt.Errorf("seedParameters.supis[%d] must be a 15-digit IMSI", i)
			}
			if seen[supi] {
				return fmt.Errorf("seedParameters.supis contains duplicate IMSI %q", supi)
			}
			seen[supi] = true
		}
		_, err := RegisteredActiveNetworkPolicy(m)
		return err
	default:
		return fmt.Errorf("unknown seedProfile %q", profile)
	}
}

// RegisteredActiveNetworkPolicy decodes the authoritative profile-local policy.
func RegisteredActiveNetworkPolicy(seedParameters map[string]any) (SeedNetworkPolicy, error) {
	raw, ok := seedParameters["networkPolicy"].(map[string]any)
	if !ok {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy required")
	}
	if len(raw) != 8 {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy must contain exactly policyRef, revision, dnn, sst, sd, pduSessionId, fiveQi and digest")
	}
	policy := SeedNetworkPolicy{}
	var okString bool
	policy.PolicyRef, okString = raw["policyRef"].(string)
	policy.PolicyRef = strings.TrimSpace(policy.PolicyRef)
	if !okString || policy.PolicyRef == "" || len(policy.PolicyRef) > 256 {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy.policyRef must be a non-empty ref")
	}
	var err error
	if policy.Revision, err = seedInteger(raw["revision"], "revision", 1, 2147483647); err != nil {
		return SeedNetworkPolicy{}, err
	}
	policy.DNN, okString = raw["dnn"].(string)
	policy.DNN = strings.TrimSpace(policy.DNN)
	if !okString || policy.DNN == "" || len(policy.DNN) > 100 {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy.dnn must be a non-empty Data Network Name of at most 100 characters")
	}
	if policy.SST, err = seedInteger(raw["sst"], "sst", 0, 255); err != nil {
		return SeedNetworkPolicy{}, err
	}
	sd, ok := raw["sd"].(string)
	sd = strings.ToUpper(strings.TrimSpace(sd))
	if !ok || len(sd) != 6 || !isHex(sd) {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy.sd must be six hexadecimal characters")
	}
	policy.SD = sd
	if policy.PDUSessionID, err = seedInteger(raw["pduSessionId"], "pduSessionId", 1, 15); err != nil {
		return SeedNetworkPolicy{}, err
	}
	if policy.FiveQI, err = seedInteger(raw["fiveQi"], "fiveQi", 1, 255); err != nil {
		return SeedNetworkPolicy{}, err
	}
	policy.Digest, okString = raw["digest"].(string)
	policy.Digest = strings.TrimSpace(policy.Digest)
	if !okString || !validSHA256(policy.Digest) {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy.digest must be sha256:<64 hex>")
	}
	if want := NetworkPolicyDigest(policy); policy.Digest != want {
		return SeedNetworkPolicy{}, fmt.Errorf("seedParameters.networkPolicy.digest mismatch: declared %s computed %s", policy.Digest, want)
	}
	return policy, nil
}

func NetworkPolicyDigest(policy SeedNetworkPolicy) string {
	value := map[string]any{
		"policyRef": policy.PolicyRef,
		"revision": policy.Revision,
		"dnn": policy.DNN,
		"sst": policy.SST,
		"sd": policy.SD,
		"pduSessionId": policy.PDUSessionID,
		"fiveQi": policy.FiveQI,
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	raw := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validSHA256(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	return isHex(strings.ToUpper(strings.TrimPrefix(value, "sha256:")))
}

func seedInteger(raw any, field string, min, max int) (int, error) {
	var value int
	switch v := raw.(type) {
	case int:
		value = v
	case int32:
		value = int(v)
	case int64:
		value = int(v)
	case float64:
		value = int(v)
		if float64(value) != v {
			return 0, fmt.Errorf("seedParameters.networkPolicy.%s must be an integer", field)
		}
	default:
		return 0, fmt.Errorf("seedParameters.networkPolicy.%s must be an integer", field)
	}
	if value < min || value > max {
		return 0, fmt.Errorf("seedParameters.networkPolicy.%s must be in %d..%d", field, min, max)
	}
	return value, nil
}

func isHex(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func validIMSI(value string) bool {
	if len(value) != 15 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
func SchemaLockDigest(data []byte) string {
	s := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(s[:])
}

type SchemaLock struct {
	Roots []struct {
		Path   string `json:"path"`
		Digest string `json:"digest"`
	} `json:"roots"`
}

func ParseSchemaLock(data []byte) (*SchemaLock, error) {
	var lock SchemaLock
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parse schema lock: %w", err)
	}
	if len(lock.Roots) == 0 {
		return nil, fmt.Errorf("schema lock has no roots")
	}
	return &lock, nil
}
func (l *SchemaLock) DigestForPath(path string) (string, bool) {
	for _, root := range l.Roots {
		if root.Path == path {
			return root.Digest, true
		}
	}
	return "", false
}
