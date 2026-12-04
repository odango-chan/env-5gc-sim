package mockamf

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
	"gopkg.in/yaml.v3"
)

// Routing profiles from docs/design/mock-amf-sbi-peer.md §3.1.1.
const (
	RoutingLocationFollow       = "location_follow"
	RoutingOpenAMSMStepOverride = "openamsm_agent_step_override"
)

// Duration wraps time.Duration with YAML string decoding.
type Duration time.Duration

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) Value() time.Duration { return time.Duration(d) }

// Defaults applied by LoadConfig.
const (
	DefaultRequestTimeout  = 10 * time.Second
	DefaultScenarioTimeout = 30 * time.Second
	DefaultMaxBodyBytes    = 1 << 20
	DefaultMaxEvents       = 1000
)

// TS 29.500 §5.2.2.2 mandates the User-Agent header on every SBI request and
// requires it to start with the requester NF type. An SCP uses that prefix to
// identify the request's NF type during indirect communication, so this peer
// always sends one.
const defaultUserAgent = "AMF-MockAMF"

// sbiTargetAPIRootHeader is the TS 29.500 §6.10.3.2 header that names the final
// target of an indirect-communication hop. A delegated-discovery SCP forwards
// the request to that apiRoot instead of selecting an NF from the NRF.
const sbiTargetAPIRootHeader = "3gpp-Sbi-Target-ApiRoot"

// Config is the Mock AMF process configuration. It contains no credentials and
// only loopback defaults; external binds require explicit operator input.
type Config struct {
	Version string `yaml:"version"`
	Listen  string `yaml:"listen"`
	// AMFApiRoot is the base used to build callbacks owned by this peer (for
	// example smContextStatusUri). It must be reachable by the real SMF.
	AMFApiRoot string `yaml:"amfApiRoot"`
	// NsmfApiRoot is the selected Nsmf target (SMF or NW-Agent/Agent Host).
	NsmfApiRoot string `yaml:"nsmfApiRoot"`
	Routing     string `yaml:"routing"`

	// UserAgent is the TS 29.500 §5.2.2.2 User-Agent sent on every outbound
	// SBI request. It must start with this peer's NF type ("AMF"), which is what
	// an SCP reads to classify an indirectly communicated request.
	UserAgent string `yaml:"userAgent"`
	// SBITargetAPIRoot, when set, adds the TS 29.500 §6.10.3.2
	// 3gpp-Sbi-Target-ApiRoot header to every Nsmf facade request. Point
	// NsmfApiRoot at an SCP and this at the facade to use indirect
	// communication instead of calling the facade directly.
	SBITargetAPIRoot string `yaml:"sbiTargetApiRoot"`

	RequestTimeout  Duration `yaml:"requestTimeout"`
	ScenarioTimeout Duration `yaml:"scenarioTimeout"`
	MaxBodyBytes    int      `yaml:"maxBodyBytes"`
	MaxEvents       int      `yaml:"maxEvents"`

	// AllowedCallbackHosts is the lab NF callback host allowlist for outbound
	// failure notifications. Empty means only hosts of AMFApiRoot/NsmfApiRoot.
	AllowedCallbackHosts []string `yaml:"allowedCallbackHosts"`

	Scenario *Scenario `yaml:"scenario"`
}

// SNSSAI is the scenario S-NSSAI.
type SNSSAI struct {
	SST uint8  `yaml:"sst"`
	SD  string `yaml:"sd"`
}

// NASInput is the semantic 5GSM establishment-request input.
type NASInput struct {
	PTI            uint8        `yaml:"pti"`
	PDUSessionType string       `yaml:"pduSessionType"`
	SSCMode        uint8        `yaml:"sscMode"`
	EPCO           []EPCOOption `yaml:"epco"`
}

// EPCOOption is one extended protocol configuration option.
type EPCOOption struct {
	ProtocolID uint16 `yaml:"protocolId"`
	ValueHex   string `yaml:"valueHex"`
}

// RANInput binds the RAN-side N3 transport and QoS flows for this session.
type RANInput struct {
	N3Address string `yaml:"n3Address"`
	// N3Teid is the RAN N3 GTP-TEID. Zero means "derive a deterministic,
	// session-distinct value from the run identity".
	N3Teid     uint32  `yaml:"n3Teid"`
	QosFlowIDs []uint8 `yaml:"qosFlowIds"`
}

// N1N2Disposition values for the per-UE transfer policy.
const (
	// N1N2Accept consumes the transfer and answers 200 with
	// N1_N2_TRANSFER_INITIATED.
	N1N2Accept = "accept"
	// N1N2RejectSync answers 200 with N1_MSG_NOT_TRANSFERRED: the standard
	// synchronous "N1 message not transferred" result.
	N1N2RejectSync = "reject_sync"
	// N1N2RejectAsync answers 202 with ATTEMPTING_TO_REACH_UE plus an N1N2
	// message data URI, and later sends the standard failure notification.
	N1N2RejectAsync = "reject_async"
)

// N1N2Policy is the deterministic per-UE answer to an inbound
// N1N2MessageTransfer. It is test-control input, not a 3GPP wire concept.
type N1N2Policy struct {
	Disposition  string `yaml:"disposition"`
	FailureCause string `yaml:"failureCause"`
}

func (p N1N2Policy) failureCause() string {
	if p.FailureCause != "" {
		return p.FailureCause
	}
	return causeN1MsgNotTransferred
}

// UEScenario is one test UE / PDU session.
type UEScenario struct {
	SUPI         string      `yaml:"supi"`
	PDUSessionID uint8       `yaml:"pduSessionId"`
	DNN          string      `yaml:"dnn"`
	SNSSAI       SNSSAI      `yaml:"sNssai"`
	NAS          NASInput    `yaml:"nas"`
	RAN          RANInput    `yaml:"ran"`
	N1N2         N1N2Policy  `yaml:"n1n2"`
	Modify       ModifyInput `yaml:"modify"`
}

// ModifyInput is the semantic UE-requested QoS modification the peer sends in
// a real 5GSM PDU Session Modification Request. Only the TS 24.501 Requested
// QoS flow descriptions subset the shared lifecycle Codec facade projects is
// exposed: one QFI plus the GFBR/MFBR values the OpenAMSM handler actually
// applies.
type ModifyInput struct {
	QFI uint8 `yaml:"qfi"`
	// FiveQI, when nonzero, is requested as the target 5QI. OpenAMSM records
	// the 5QI parameter but does not change the flow's 5QI from it, so the
	// verified effect is the bitrate/QER change.
	FiveQI uint8 `yaml:"fiveQI"`
	// Bitrates are in Kbps; zero leaves the parameter out of the request.
	GFBRUplinkKbps   uint32 `yaml:"gfbrUplinkKbps"`
	GFBRDownlinkKbps uint32 `yaml:"gfbrDownlinkKbps"`
	MFBRUplinkKbps   uint32 `yaml:"mfbrUplinkKbps"`
	MFBRDownlinkKbps uint32 `yaml:"mfbrDownlinkKbps"`
}

// hasAnyBitrate reports whether at least one rate parameter is configured.
func (m ModifyInput) hasAnyBitrate() bool {
	return m.GFBRUplinkKbps != 0 || m.GFBRDownlinkKbps != 0 ||
		m.MFBRUplinkKbps != 0 || m.MFBRDownlinkKbps != 0
}

// ParallelAction is the step action that runs its Steps concurrently.
const ParallelAction = "parallel"

// Step is one explicit scenario action. UE is a zero-based index into UEs.
// A ParallelAction step ignores UE and runs Steps as concurrent sub-steps; each
// sub-step keeps its own timeout. Nested parallel groups are rejected.
type Step struct {
	Action  string   `yaml:"action"`
	UE      int      `yaml:"ue"`
	Timeout Duration `yaml:"timeout"`
	Steps   []Step   `yaml:"steps"`
	// Request names the logical UpdateSMContext request a resend-update step
	// replays. It is test-control input, not a wire field.
	Request string `yaml:"request,omitempty"`
	// RetryMode is one of retry, new, conflict or stale for resend-update.
	RetryMode string `yaml:"retryMode,omitempty"`
	// RetryGeneration selects a retired peer-local generation for the stale
	// mode. Zero selects the oldest retained generation newer than none.
	RetryGeneration uint64 `yaml:"retryGeneration,omitempty"`
	// ReuseKeys is valid only for action peer-reset; it is the existing
	// test-control reset switch.
	ReuseKeys bool `yaml:"reuseKeys,omitempty"`
}

// Scenario is the versioned test-control input. It is not a 3GPP wire contract.
type Scenario struct {
	Version string `yaml:"version"`
	Name    string `yaml:"name"`
	// RunID is the historical YAML field name for the scenario-local label.
	// It is not a Host Run identity. New fixtures should use scenarioLabel.
	RunID string `yaml:"runId,omitempty"`
	// ScenarioLabel is the preferred scenario-local label. The peer never
	// generates, holds or returns a Host Run/responseObligation identity.
	ScenarioLabel string `yaml:"scenarioLabel,omitempty"`
	// OwnerEvidenceRef is an opaque reference to the external Owner
	// outcome/Receipt evidence. The Mock AMF records the reference only; it
	// never synthesizes, owns or fakes Owner business state.
	OwnerEvidenceRef string       `yaml:"ownerEvidenceRef,omitempty"`
	UEs              []UEScenario `yaml:"ues"`
	Steps            []Step       `yaml:"steps"`
}

// Label returns the scenario-local label. RunID is accepted only as the
// historical YAML spelling; it is never used as a Host Run identity.
func (s *Scenario) Label() string {
	if s == nil {
		return ""
	}
	if s.ScenarioLabel != "" {
		return s.ScenarioLabel
	}
	return s.RunID
}

// LoadConfig reads and validates a YAML config file.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadScenario reads and validates a standalone scenario file.
func LoadScenario(path string) (Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Scenario{}, err
	}
	var s Scenario
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return Scenario{}, fmt.Errorf("parse scenario: %w", err)
	}
	if err := s.Validate(); err != nil {
		return Scenario{}, err
	}
	return s, nil
}

// NormalizeAndValidate applies defaults and rejects ambiguous input.
func (c *Config) NormalizeAndValidate() error {
	if c.Version == "" {
		c.Version = "mock-amf/v1alpha1"
	}
	if c.Version != "mock-amf/v1alpha1" {
		return fmt.Errorf("unsupported config version %q", c.Version)
	}
	if c.Listen == "" {
		return fmt.Errorf("listen is required")
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	}
	if c.AMFApiRoot == "" {
		return fmt.Errorf("amfApiRoot is required")
	}
	if err := validateHTTPRoot("amfApiRoot", c.AMFApiRoot); err != nil {
		return err
	}
	if c.NsmfApiRoot == "" {
		return fmt.Errorf("nsmfApiRoot is required")
	}
	if err := validateHTTPRoot("nsmfApiRoot", c.NsmfApiRoot); err != nil {
		return err
	}
	switch c.Routing {
	case RoutingLocationFollow, RoutingOpenAMSMStepOverride:
	case "":
		return fmt.Errorf("routing is required (%s or %s)", RoutingLocationFollow, RoutingOpenAMSMStepOverride)
	default:
		return fmt.Errorf("unsupported routing profile %q", c.Routing)
	}
	if c.UserAgent == "" {
		c.UserAgent = defaultUserAgent
	}
	if err := validateUserAgent(c.UserAgent); err != nil {
		return err
	}
	if c.SBITargetAPIRoot != "" {
		if err := validateHTTPRoot("sbiTargetApiRoot", c.SBITargetAPIRoot); err != nil {
			return err
		}
	}
	if c.RequestTimeout == 0 {
		c.RequestTimeout = Duration(DefaultRequestTimeout)
	}
	if c.ScenarioTimeout == 0 {
		c.ScenarioTimeout = Duration(DefaultScenarioTimeout)
	}
	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if c.MaxEvents == 0 {
		c.MaxEvents = DefaultMaxEvents
	}
	if c.MaxBodyBytes < 1024 || c.MaxBodyBytes > 64<<20 {
		return fmt.Errorf("maxBodyBytes %d outside 1024..67108864", c.MaxBodyBytes)
	}
	if c.MaxEvents < 1 || c.MaxEvents > 1_000_000 {
		return fmt.Errorf("maxEvents %d outside 1..1000000", c.MaxEvents)
	}
	if c.Scenario != nil {
		if err := c.Scenario.Validate(); err != nil {
			return fmt.Errorf("scenario: %w", err)
		}
	}
	return nil
}

func validateHTTPRoot(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%s must be http(s), got %q", name, u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("%s must include a host", name)
	}
	return nil
}

// validateUserAgent enforces the TS 29.500 User-Agent shape this peer can send:
// a single header value that starts with the AMF NF type. An SCP silently
// cannot attribute a request whose User-Agent carries no known NF type, so a
// misconfigured value must fail before any network I/O.
func validateUserAgent(v string) error {
	if v == "" || strings.TrimSpace(v) != v {
		return fmt.Errorf("userAgent must be non-empty without surrounding whitespace")
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("userAgent contains a control character")
		}
	}
	nfType, _, _ := strings.Cut(v, "-")
	if nfType != "AMF" {
		return fmt.Errorf("userAgent %q must start with the AMF NF type (for example %q); "+
			"an SCP derives the requester NF type from it", v, defaultUserAgent)
	}
	return nil
}

// Validate checks scenario semantics before any network I/O.
func (s *Scenario) Validate() error {
	if s.Version == "" {
		s.Version = "mock-amf/v1alpha1"
	}
	if s.Version != "mock-amf/v1alpha1" {
		return fmt.Errorf("unsupported scenario version %q", s.Version)
	}
	if s.Name == "" {
		return fmt.Errorf("name is required")
	}
	if s.ScenarioLabel != "" && s.RunID != "" && s.ScenarioLabel != s.RunID {
		return fmt.Errorf("scenarioLabel and runId disagree; runId is only the historical spelling of the scenario label")
	}
	if s.Label() == "" {
		return fmt.Errorf("scenarioLabel is required (runId is accepted only as its historical spelling)")
	}
	if len(s.UEs) == 0 {
		return fmt.Errorf("at least one UE is required")
	}
	seen := map[string]struct{}{}
	usedTeids := map[uint32]int{}
	for i := range s.UEs {
		ue := &s.UEs[i]
		if i == 0 {
			// defaults for the lab profile
			if ue.DNN == "" {
				ue.DNN = "internet"
			}
			if ue.SNSSAI.SST == 0 {
				ue.SNSSAI.SST = 1
			}
			if ue.SNSSAI.SD == "" {
				ue.SNSSAI.SD = "000001"
			}
		}
		if !strings.HasPrefix(ue.SUPI, "imsi-") || len(ue.SUPI) < 7 {
			return fmt.Errorf("ues[%d].supi must be the OpenAMSM wire form imsi-<digits>", i)
		}
		if ue.PDUSessionID < 1 || ue.PDUSessionID > 15 {
			return fmt.Errorf("ues[%d].pduSessionId %d outside 1..15", i, ue.PDUSessionID)
		}
		key := fmt.Sprintf("%s/%d", ue.SUPI, ue.PDUSessionID)
		if _, dup := seen[key]; dup {
			return fmt.Errorf("duplicate UE/session %s", key)
		}
		seen[key] = struct{}{}
		if ue.DNN == "" {
			return fmt.Errorf("ues[%d].dnn is required", i)
		}
		if ue.NAS.PTI < 1 || ue.NAS.PTI > 254 {
			return fmt.Errorf("ues[%d].nas.pti %d outside 1..254", i, ue.NAS.PTI)
		}
		if _, err := ParsePDUSessionType(ue.NAS.PDUSessionType); err != nil {
			return fmt.Errorf("ues[%d].nas.pduSessionType: %w", i, err)
		}
		if ue.NAS.SSCMode > 3 {
			return fmt.Errorf("ues[%d].nas.sscMode %d outside 0..3", i, ue.NAS.SSCMode)
		}
		if _, err := nas5gsmEPCO(ue.NAS.EPCO); err != nil {
			return fmt.Errorf("ues[%d].nas.epco: %w", i, err)
		}
		if net.ParseIP(ue.RAN.N3Address) == nil {
			return fmt.Errorf("ues[%d].ran.n3Address %q is not an IP", i, ue.RAN.N3Address)
		}
		if ue.RAN.N3Teid != 0 {
			if prev, dup := usedTeids[ue.RAN.N3Teid]; dup {
				return fmt.Errorf("ues[%d].ran.n3Teid %d duplicates ues[%d]", i, ue.RAN.N3Teid, prev)
			}
			usedTeids[ue.RAN.N3Teid] = i
		}
		if len(ue.RAN.QosFlowIDs) == 0 {
			ue.RAN.QosFlowIDs = []uint8{1}
		}
		seenQFI := map[uint8]struct{}{}
		for _, q := range ue.RAN.QosFlowIDs {
			if q < 1 || q > 63 {
				return fmt.Errorf("ues[%d].ran.qosFlowIds value %d outside 1..63", i, q)
			}
			if _, dup := seenQFI[q]; dup {
				return fmt.Errorf("ues[%d].ran.qosFlowIds value %d is duplicated", i, q)
			}
			seenQFI[q] = struct{}{}
		}
		if ue.Modify.QFI != 0 {
			if ue.Modify.QFI < 1 || ue.Modify.QFI > 63 {
				return fmt.Errorf("ues[%d].modify.qfi %d outside 1..63", i, ue.Modify.QFI)
			}
			if !ue.Modify.hasAnyBitrate() {
				return fmt.Errorf("ues[%d].modify needs at least one GFBR/MFBR parameter", i)
			}
			for name, v := range map[string]uint32{
				"gfbrUplinkKbps":   ue.Modify.GFBRUplinkKbps,
				"gfbrDownlinkKbps": ue.Modify.GFBRDownlinkKbps,
				"mfbrUplinkKbps":   ue.Modify.MFBRUplinkKbps,
				"mfbrDownlinkKbps": ue.Modify.MFBRDownlinkKbps,
			} {
				if v == 0 {
					continue
				}
				if _, err := codecadapter.BitrateFromKbps(uint64(v)); err != nil {
					return fmt.Errorf("ues[%d].modify.%s: %w", i, name, err)
				}
			}
		} else if ue.Modify.hasAnyBitrate() || ue.Modify.FiveQI != 0 {
			return fmt.Errorf("ues[%d].modify.qfi is required when any modify parameter is set", i)
		}
		switch ue.N1N2.Disposition {
		case "", N1N2Accept, N1N2RejectSync, N1N2RejectAsync:
		default:
			return fmt.Errorf("ues[%d].n1n2.disposition %q is not supported", i, ue.N1N2.Disposition)
		}
		if ue.N1N2.FailureCause != "" {
			switch ue.N1N2.FailureCause {
			case causeN1MsgNotTransferred, causeN2MsgNotTransferred:
			default:
				return fmt.Errorf("ues[%d].n1n2.failureCause %q is not a supported N1N2MessageTransferCause",
					i, ue.N1N2.FailureCause)
			}
			if ue.N1N2.Disposition == "" || ue.N1N2.Disposition == N1N2Accept {
				return fmt.Errorf("ues[%d].n1n2.failureCause requires a rejecting disposition", i)
			}
		}
	}
	if len(s.Steps) == 0 {
		return fmt.Errorf("at least one step is required")
	}
	for i, st := range s.Steps {
		if err := validateStep("steps", i, st, len(s.UEs), false); err != nil {
			return err
		}
	}
	return nil
}

// validateStep validates one top-level step or one parallel sub-step. inGroup
// is true while validating the members of a parallel group; a parallel action
// is only legal at the top level.
func validateStep(path string, index int, st Step, ueCount int, inGroup bool) error {
	label := fmt.Sprintf("%s[%d]", path, index)
	if st.Action == ParallelAction {
		if inGroup {
			return fmt.Errorf("%s.action %q: nested parallel groups are not supported", label, st.Action)
		}
		if len(st.Steps) == 0 {
			return fmt.Errorf("%s: action %q requires at least one sub-step", label, st.Action)
		}
		for j, sub := range st.Steps {
			if sub.Action == ParallelAction {
				return fmt.Errorf("%s.steps[%d].action %q: nested parallel groups are not supported",
					label, j, sub.Action)
			}
			if err := validateStep(label+".steps", j, sub, ueCount, true); err != nil {
				return err
			}
		}
		return nil
	}
	if st.UE < 0 || st.UE >= ueCount {
		return fmt.Errorf("%s.ue %d outside 0..%d", label, st.UE, ueCount-1)
	}
	if len(st.Steps) > 0 {
		return fmt.Errorf("%s.steps is only allowed with action %q", label, ParallelAction)
	}
	switch st.Action {
	case "create", "await-n1n2", "update-setup-response", "release", "notify-failure",
		"expect-no-n1n2", "await-control", "ue-release-request", "ue-release-complete",
		"ue-release-n2-response", "ue-release-confirmations", "await-n2-modify",
		"update-modify-response", "ue-modify-request", "ue-modify-complete",
		"ue-modify-n2-response", "await-modify-command":
		if st.Request != "" || st.RetryMode != "" || st.RetryGeneration != 0 || st.ReuseKeys {
			return fmt.Errorf("%s: request/retryMode/retryGeneration/reuseKeys are only valid for resend-update or peer-reset", label)
		}
	case "peer-reset":
		if st.Request != "" || st.RetryMode != "" || st.RetryGeneration != 0 {
			return fmt.Errorf("%s: request/retryMode/retryGeneration are not valid for peer-reset", label)
		}
	case "resend-update":
		if st.Request == "" {
			return fmt.Errorf("%s.request is required for resend-update", label)
		}
		switch st.RetryMode {
		case "retry", "new", "conflict":
			if st.RetryGeneration != 0 {
				return fmt.Errorf("%s.retryGeneration is only valid with retryMode stale", label)
			}
		case "stale":
		default:
			return fmt.Errorf("%s.retryMode %q is not supported (retry/new/conflict/stale)", label, st.RetryMode)
		}
		if st.ReuseKeys {
			return fmt.Errorf("%s.reuseKeys is only valid for peer-reset", label)
		}
	default:
		return fmt.Errorf("%s.action %q is not supported", label, st.Action)
	}
	return nil
}

// policyFor returns the deterministic N1N2 answer configured for a session.
func (c Config) policyFor(supi string, psi uint8) N1N2Policy {
	if c.Scenario != nil {
		for _, ue := range c.Scenario.UEs {
			if ue.SUPI == supi && ue.PDUSessionID == psi {
				return ue.N1N2
			}
		}
	}
	return N1N2Policy{}
}

// ParsePDUSessionType maps scenario strings to the TS 24.501 value.
func ParsePDUSessionType(s string) (codecadapter.PduSessionType, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "IPV4":
		return codecadapter.PduSessionTypeIPv4, nil
	case "IPV6":
		return codecadapter.PduSessionTypeIPv6, nil
	case "IPV4V6":
		return codecadapter.PduSessionTypeIPv4v6, nil
	case "UNSTRUCTURED":
		return codecadapter.PduSessionTypeUnstructured, nil
	case "ETHERNET":
		return codecadapter.PduSessionTypeEthernet, nil
	default:
		return 0, fmt.Errorf("unsupported PDU session type %q", s)
	}
}

// nas5gsmEPCO validates and returns the raw ePCO option list configured for a
// scenario. The options are encoded into NAS only through the shared Codec
// facade, so this function additionally proves every option is representable by
// the pinned Free5GC value type; an option that cannot be encoded losslessly
// fails here instead of being hand-encoded by the peer.
func nas5gsmEPCO(opts []EPCOOption) ([]byte, error) {
	var out []byte
	for i, opt := range opts {
		value, err := decodeHex(opt.ValueHex)
		if err != nil {
			return nil, fmt.Errorf("option %d valueHex: %w", i, err)
		}
		if len(value) > 255 {
			return nil, fmt.Errorf("option %d value length %d exceeds 255", i, len(value))
		}
		out = append(out, byte(opt.ProtocolID>>8), byte(opt.ProtocolID), byte(len(value)))
		out = append(out, value...)
	}
	if len(out) > 0 {
		if err := codecadapter.ValidateEPCO(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}
