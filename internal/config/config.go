package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	APIVersion      string `json:"apiVersion"`
	Kind            string `json:"kind"`
	ContractVersion string `json:"contractVersion"`
	Spec            Spec   `json:"spec"`
}

const (
	ProcessProfileIntegratedReference      = "integrated-reference-simulation"
	ProcessProfileStandalone               = "standalone-deterministic-simulator"
	SeedProfileFirstSliceRegisteredUE      = "first-slice-registered-ue-v1"
	SeedProfileRegisteredActivePDUSessions = "registered-active-pdu-sessions-v1"
	maxSeedProfileSUPIs                    = 64
)

type Spec struct {
	Process   ProcessSpec   `json:"process"`
	World     WorldSpec     `json:"world"`
	Bindings  BindingsSpec  `json:"bindings"`
	Contracts ContractsSpec `json:"contracts"`
}
type ProcessSpec struct {
	Listen   string `json:"listen"`
	StateDir string `json:"stateDir,omitempty"`
	Profile  string `json:"-"`
}
type WorldSpec struct {
	WorldRef            string         `json:"worldRef"`
	WorldGeneration     string         `json:"worldGeneration"`
	SchedulerBindingRef string         `json:"schedulerBindingRef"`
	SeedProfile         string         `json:"seedProfile"`
	SeedParameters      map[string]any `json:"seedParameters,omitempty"`
	Behavior            *BehaviorSpec  `json:"behavior,omitempty"`
}

// BehaviorSpec is the deployment-private owner behavior fixture. It selects
// fact semantics the owner reports as INDETERMINATE (a present, fenced,
// authoritative "cannot be decided" result) instead of authoring a value.
type BehaviorSpec struct {
	IndeterminateFacts []string `json:"indeterminateFacts,omitempty"`
}

var knownFactSemantics = map[string]bool{
	"UE_REGISTRATION": true, "UE_REGISTRATION_CONTEXT": true, "PDU_SESSION": true,
	"USER_PLANE_CONNECTIVITY": true, "PFCP_RESOURCE": true, "TRANSFER_PARTICIPANTS": true,
	"VIRTUAL_GROUP": true, "TRANSFER_QOS": true, "PDU_SESSION_ACTIVITY": true,
}

func (b *BehaviorSpec) validate() error {
	if b == nil {
		return nil
	}
	seen := map[string]bool{}
	for i, semantic := range b.IndeterminateFacts {
		if !knownFactSemantics[semantic] {
			return fmt.Errorf("behavior.indeterminateFacts[%d] %q is not a known fact semantic", i, semantic)
		}
		if seen[semantic] {
			return fmt.Errorf("behavior.indeterminateFacts contains duplicate %q", semantic)
		}
		seen[semantic] = true
	}
	return nil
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
	if err := w.Behavior.validate(); err != nil {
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
		if len(m) < 1 || len(m) > 3 {
			return fmt.Errorf("seedParameters must contain supis and optional networkPolicy/sessionActivities")
		}
		for key := range m {
			if key != "supis" && key != "networkPolicy" && key != "sessionActivities" {
				return fmt.Errorf("seedParameters.%s is not part of the registered-active-pdu-sessions-v1 profile", key)
			}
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
		if err := ValidateSeedNetworkPolicy(m["networkPolicy"]); err != nil {
			return err
		}
		if raw, present := m["sessionActivities"]; present {
			policy, declared, err := SeedNetworkPolicyFrom(m["networkPolicy"])
			if err != nil {
				return err
			}
			sessionID := policy.PDUSessionID
			if !declared {
				sessionID = 10 // frozen registered-active profile default
			}
			return validateSessionActivitySeeds(raw, values, sessionID)
		}
		return nil
	default:
		return fmt.Errorf("unknown seedProfile %q", profile)
	}
}

func validateSessionActivitySeeds(raw any, seededSUPIs []any, seededSessionID int) error {
	items, ok := raw.([]any)
	if !ok || len(items) > maxSeedProfileSUPIs {
		return fmt.Errorf("seedParameters.sessionActivities must be an array with at most %d entries", maxSeedProfileSUPIs)
	}
	knownSUPI := make(map[string]bool, len(seededSUPIs))
	for _, rawSUPI := range seededSUPIs {
		if supi, ok := rawSUPI.(string); ok {
			knownSUPI[supi] = true
		}
	}
	seen := map[string]bool{}
	for i, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			return fmt.Errorf("seedParameters.sessionActivities[%d] must be an object", i)
		}
		for key := range item {
			if key != "supi" && key != "pduSessionId" && key != "active" && key != "serviceClass" {
				return fmt.Errorf("seedParameters.sessionActivities[%d].%s is not a canonical field", i, key)
			}
		}
		supi, ok := item["supi"].(string)
		if !ok || supi == "" || !knownSUPI[supi] {
			return fmt.Errorf("seedParameters.sessionActivities[%d].supi must identify a seeded UE", i)
		}
		id, err := seedInt(item["pduSessionId"])
		if err != nil || id <= 0 || id != seededSessionID {
			return fmt.Errorf("seedParameters.sessionActivities[%d].pduSessionId must identify a seeded PDU Session", i)
		}
		active, ok := item["active"].(bool)
		if !ok {
			return fmt.Errorf("seedParameters.sessionActivities[%d].active must be boolean", i)
		}
		serviceClass, hasService := item["serviceClass"]
		if hasService {
			value, ok := serviceClass.(string)
			if !ok || strings.TrimSpace(value) == "" {
				return fmt.Errorf("seedParameters.sessionActivities[%d].serviceClass must be a non-empty string when present", i)
			}
		}
		if active && !hasService {
			return fmt.Errorf("seedParameters.sessionActivities[%d].serviceClass required when active is true", i)
		}
		key := fmt.Sprintf("%s\x00%d", supi, id)
		if seen[key] {
			return fmt.Errorf("seedParameters.sessionActivities contains duplicate (%s, %d)", supi, id)
		}
		seen[key] = true
	}
	return nil
}

// SeedNetworkPolicy is the declared 5GC network policy a seed profile may
// materialize. It is the simulator's owner-local projection of the canonical
// Environment-owned policy (dnn/sst/sd/pduSessionId/fiveQi); the simulator
// never authors the value.
type SeedNetworkPolicy struct {
	DNN          string
	SST          int
	SD           string
	PDUSessionID int
	FiveQI       int
	// Provenance is the Environment owner's declared policy identity. The Lab
	// is the value/digest authority: the simulator records the provenance it
	// was handed and never re-derives or authors it. These fields are optional
	// so a pre-provenance caller keeps working.
	PolicyRef  string
	Revision   int
	Generation string
	Digest     string
}

// seedNetworkPolicyValueKeys are the five owner-local policy values the
// simulator materializes. Provenance keys are optional and never interpreted
// as values.
var seedNetworkPolicyValueKeys = []string{"dnn", "sst", "sd", "pduSessionId", "fiveQi"}

var seedNetworkPolicyProvenanceKeys = []string{"policyRef", "revision", "generation", "digest"}

// ValidateSeedNetworkPolicy applies the strict optional policy contract. A nil
// value keeps the profile's historical defaults; a present value must be
// complete and within the 5GC owner's ranges.
func ValidateSeedNetworkPolicy(raw any) error {
	if raw == nil {
		return nil
	}
	value, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("seedParameters.networkPolicy must be an object")
	}
	allowed := map[string]bool{}
	for _, key := range seedNetworkPolicyValueKeys {
		allowed[key] = true
	}
	for _, key := range seedNetworkPolicyProvenanceKeys {
		allowed[key] = true
	}
	for key := range value {
		if !allowed[key] {
			return fmt.Errorf("seedParameters.networkPolicy.%s is not a canonical policy field", key)
		}
	}
	for _, key := range seedNetworkPolicyValueKeys {
		if _, ok := value[key]; !ok {
			return fmt.Errorf("seedParameters.networkPolicy.%s required", key)
		}
	}
	if dnn, ok := value["dnn"].(string); !ok || strings.TrimSpace(dnn) == "" {
		return fmt.Errorf("seedParameters.networkPolicy.dnn must be a non-empty string")
	}
	if sst, err := seedInt(value["sst"]); err != nil || sst < 0 || sst > 255 {
		return fmt.Errorf("seedParameters.networkPolicy.sst must be an integer in 0..255")
	}
	sd, ok := value["sd"].(string)
	if !ok || !validSD(sd) {
		return fmt.Errorf("seedParameters.networkPolicy.sd must be a 6-hex-digit string")
	}
	if pduSessionID, err := seedInt(value["pduSessionId"]); err != nil || pduSessionID < 1 || pduSessionID > 255 {
		return fmt.Errorf("seedParameters.networkPolicy.pduSessionId must be an integer in 1..255")
	}
	if fiveQI, err := seedInt(value["fiveQi"]); err != nil || fiveQI < 1 || fiveQI > 255 {
		return fmt.Errorf("seedParameters.networkPolicy.fiveQi must be an integer in 1..255")
	}
	// Optional Environment provenance: recorded, never re-derived. The Lab owns
	// the value/digest fence; the simulator only refuses malformed provenance.
	if raw, present := value["policyRef"]; present {
		ref, ok := raw.(string)
		if !ok || strings.TrimSpace(ref) == "" || strings.TrimSpace(ref) != ref || len(ref) > 256 {
			return fmt.Errorf("seedParameters.networkPolicy.policyRef must be a non-empty ref")
		}
	}
	if raw, present := value["revision"]; present {
		revision, err := seedInt(raw)
		if err != nil || revision < 1 {
			return fmt.Errorf("seedParameters.networkPolicy.revision must be an integer >= 1")
		}
	}
	if raw, present := value["generation"]; present {
		generation, ok := raw.(string)
		if !ok || strings.TrimSpace(generation) == "" {
			return fmt.Errorf("seedParameters.networkPolicy.generation must be a non-empty string")
		}
	}
	if raw, present := value["digest"]; present {
		digest, ok := raw.(string)
		if !ok || !validSeedPolicyDigest(digest) {
			return fmt.Errorf("seedParameters.networkPolicy.digest must be a sha256:<64 lowercase hex> digest")
		}
	}
	return nil
}

// validSeedPolicyDigest reports whether value is a canonical sha256 digest.
func validSeedPolicyDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, r := range value[len("sha256:"):] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// SeedNetworkPolicyFrom parses a validated seedParameters.networkPolicy. The
// boolean reports whether a policy was declared.
func SeedNetworkPolicyFrom(raw any) (SeedNetworkPolicy, bool, error) {
	if raw == nil {
		return SeedNetworkPolicy{}, false, nil
	}
	if err := ValidateSeedNetworkPolicy(raw); err != nil {
		return SeedNetworkPolicy{}, false, err
	}
	value := raw.(map[string]any)
	sst, _ := seedInt(value["sst"])
	pduSessionID, _ := seedInt(value["pduSessionId"])
	fiveQI, _ := seedInt(value["fiveQi"])
	policy := SeedNetworkPolicy{
		DNN: value["dnn"].(string), SST: sst, SD: strings.ToUpper(value["sd"].(string)),
		PDUSessionID: pduSessionID, FiveQI: fiveQI,
	}
	if ref, ok := value["policyRef"].(string); ok {
		policy.PolicyRef = ref
	}
	if raw, ok := value["revision"]; ok {
		policy.Revision, _ = seedInt(raw)
	}
	if generation, ok := value["generation"].(string); ok {
		policy.Generation = generation
	}
	if digest, ok := value["digest"].(string); ok {
		policy.Digest = digest
	}
	return policy, true, nil
}

func seedInt(raw any) (int, error) {
	switch v := raw.(type) {
	case float64:
		if v != math.Trunc(v) {
			return 0, fmt.Errorf("not an integer")
		}
		return int(v), nil
	case int:
		return v, nil
	case json.Number:
		i, err := v.Int64()
		if err != nil {
			return 0, err
		}
		return int(i), nil
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, err
		}
		return i, nil
	default:
		return 0, fmt.Errorf("not an integer")
	}
}

// SeedInteger converts a previously validated seed parameter integer for the
// seed-to-fixture boundary.
func SeedInteger(raw any) (int, error) { return seedInt(raw) }

func validSD(value string) bool {
	if len(value) != 6 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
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
