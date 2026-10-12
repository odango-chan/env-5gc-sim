package world

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
)

type RegistrationManagementState string

const (
	RegistrationRegistered   RegistrationManagementState = "REGISTERED"
	RegistrationDeregistered RegistrationManagementState = "DEREGISTERED"
)

type SessionLifecycle string

const (
	SessionCreating         SessionLifecycle = "CREATING"
	SessionEstablished      SessionLifecycle = "ESTABLISHED"
	SessionModifying        SessionLifecycle = "MODIFYING"
	SessionReleasing        SessionLifecycle = "RELEASING"
	SessionFailedOrRecovery SessionLifecycle = "FAILED_OR_RECOVERY"
)

type ResourceLifecycle string

const (
	ResourceEstablishing ResourceLifecycle = "ESTABLISHING"
	ResourceEstablished  ResourceLifecycle = "ESTABLISHED"
	ResourceModifying    ResourceLifecycle = "MODIFYING"
	ResourceDeleting     ResourceLifecycle = "DELETING"
)

// UserPlaneConnectionState is the SMF session's user-plane connection state.
// It is a session dimension distinct from session existence and from
// PFCP resource state. The empty value means "not modeled" for a session
// that has no user-plane context yet.
type UserPlaneConnectionState string

const (
	UPConnectionNotModeled  UserPlaneConnectionState = ""
	UPConnectionActivated   UserPlaneConnectionState = "ACTIVATED"
	UPConnectionDeactivated UserPlaneConnectionState = "DEACTIVATED"
	UPConnectionUnknown     UserPlaneConnectionState = "UNKNOWN"
)

// RegistrationContextState / RegistrationContextConsistency are derived owner
// views over the authoritative registration management state plus the
// presence of a materialized registration context. They are not a second
// mutable truth.
type RegistrationContextState string

const (
	RegistrationContextReady    RegistrationContextState = "READY"
	RegistrationContextNotReady RegistrationContextState = "NOT_READY"
)

type RegistrationContextConsistency string

const (
	RegistrationContextConsistent   RegistrationContextConsistency = "CONSISTENT"
	RegistrationContextInconsistent RegistrationContextConsistency = "INCONSISTENT"
)

// DefaultQoSFlowQFI is the deterministic QoS Flow Identifier the simulator
// assigns to the single default QoS flow of a session created with an
// explicit required 5QI. This is an intentional owner-local simplification:
// the first slice models one default flow, not a full QoS rule set.
const DefaultQoSFlowQFI = 1

type RegistrationState struct {
	SUPI       string
	State      RegistrationManagementState
	EndpointIP string
	// ContextPresent reports whether a registration context is materialized
	// for this UE. A REGISTERED UE without a context (and a deregistered UE
	// retaining one) is an authoritative inconsistent domain state, not an
	// error.
	ContextPresent bool
}

// ContextState derives the registration-context readiness view.
func (r RegistrationState) ContextState() RegistrationContextState {
	if r.State == RegistrationRegistered && r.ContextPresent {
		return RegistrationContextReady
	}
	return RegistrationContextNotReady
}

// Consistency derives whether the materialized registration context agrees
// with the registration management state.
func (r RegistrationState) Consistency() RegistrationContextConsistency {
	if (r.State == RegistrationRegistered) == r.ContextPresent {
		return RegistrationContextConsistent
	}
	return RegistrationContextInconsistent
}

type SessionKey struct {
	SUPI         string
	PDUSessionID int
}

// SessionActivityKey identifies service activity independently of the
// session's lifecycle, QoS, and user-plane connectivity state.
type SessionActivityKey struct {
	SUPI         string
	PDUSessionID int
}

type SessionActivityState struct {
	SUPI         string
	PDUSessionID int
	Active       bool
	ServiceClass string
}

// QoSFlowState is one installed QoS flow. 5QI is the QoS class actually
// installed for the flow; the session may additionally carry the 5QI its
// QoS policy requires (RequiredFiveQI).
type QoSFlowState struct {
	QFI    int
	FiveQI int
}

type SNSSAI struct {
	SST int
	SD  string
}

type PDUSessionState struct {
	SUPI              string
	PDUSessionID      int
	Lifecycle         SessionLifecycle
	DNN               string
	SNSSAI            SNSSAI
	UPConnectionState UserPlaneConnectionState
	// RequiredFiveQI is the 5QI the session's QoS policy requires, or 0 when
	// no requirement is modeled.
	RequiredFiveQI int
	// QoSFlows are the installed QoS flows.
	QoSFlows []QoSFlowState
}

// Established reports the derived established/active lifecycle view. It is
// derived from Lifecycle and is never a second mutable truth.
func (s PDUSessionState) Established() bool { return s.Lifecycle == SessionEstablished }

// QoSSatisfied reports whether the installed QoS flows satisfy the session's
// modeled requirement. An unspecified requirement (0) is satisfied by any
// installed flow; a session with no installed flow is never satisfied.
func (s PDUSessionState) QoSSatisfied() bool {
	if len(s.QoSFlows) == 0 {
		return false
	}
	if s.RequiredFiveQI == 0 {
		return true
	}
	for _, f := range s.QoSFlows {
		if f.FiveQI == s.RequiredFiveQI {
			return true
		}
	}
	return false
}

// ResolvedFiveQI is the 5QI of the session's default (lowest-QFI) installed
// flow, or 0 when no flow is installed.
func (s PDUSessionState) ResolvedFiveQI() int {
	resolved, ok := 0, false
	bestQFI := 0
	for _, f := range s.QoSFlows {
		if !ok || f.QFI < bestQFI {
			bestQFI, resolved, ok = f.QFI, f.FiveQI, true
		}
	}
	return resolved
}

// UserPlaneAvailable derives the user-plane availability view. It requires a
// committed established session with an activated user-plane connection; it
// is deliberately not equivalent to "the session object exists".
func (s PDUSessionState) UserPlaneAvailable() bool {
	return s.Lifecycle == SessionEstablished && s.UPConnectionState == UPConnectionActivated
}

// SortedQoSFlows returns the flows in canonical ascending-QFI order.
func (s PDUSessionState) SortedQoSFlows() []QoSFlowState {
	out := append([]QoSFlowState(nil), s.QoSFlows...)
	sort.Slice(out, func(i, j int) bool { return out[i].QFI < out[j].QFI })
	return out
}

type PFCPResourceState struct {
	PFCPResourceRef string
	SUPI            string
	PDUSessionID    int
	Lifecycle       ResourceLifecycle
}

type MemberEndpoint struct {
	SUPI string
	IP   string
}

type EdgeCacheState struct {
	TransferID string
	State      string
}

type VirtualGroupState struct {
	TransferID     string
	GroupID        string
	State          string
	SenderSUPI     string
	ReceiverSUPIs  []string
	Members        []MemberEndpoint
	BaselineFiveQI int
	QoSBoostState  string
}

type State struct {
	Registrations     map[string]RegistrationState
	Sessions          map[SessionKey]PDUSessionState
	SessionActivities map[SessionActivityKey]SessionActivityState
	PFCPResources     map[string]PFCPResourceState
	EdgeCaches        map[string]EdgeCacheState
	VirtualGroups     map[string]VirtualGroupState
}

type Handle struct {
	WorldRef            string
	WorldGeneration     string
	WorldRevision       uint64
	SchedulerBindingRef string
}

type Fence struct{ WorldRef, WorldGeneration string }

type Snapshot struct {
	Handle Handle
	State  State
}

type ErrorCode string

const (
	ErrWorldClosed              ErrorCode = "WORLD_CLOSED"
	ErrWorldRefMismatch         ErrorCode = "WORLD_REF_MISMATCH"
	ErrWorldGenerationMismatch  ErrorCode = "WORLD_GENERATION_MISMATCH"
	ErrExpectedRevisionMismatch ErrorCode = "EXPECTED_REVISION_MISMATCH"
	ErrInvariant                ErrorCode = "WORLD_INVARIANT_VIOLATION"
)

type StoreError struct {
	Code    ErrorCode
	Message string
}

func (e *StoreError) Error() string {
	if e.Message != "" {
		return string(e.Code) + ": " + e.Message
	}
	return string(e.Code)
}
func IsCode(err error, code ErrorCode) bool {
	var e *StoreError
	return errors.As(err, &e) && e.Code == code
}

type CommitResult struct {
	BeforeRevision, AfterRevision uint64
	Changed                       bool
}

type Store struct {
	mu     sync.RWMutex
	handle Handle
	state  State
	closed bool
}

func NewStore(handle Handle, state State) (*Store, error) {
	cl := cloneState(state)
	if err := ValidateState(cl); err != nil {
		return nil, err
	}
	return &Store{handle: handle, state: cl}, nil
}

func (s *Store) Handle() Handle { s.mu.RLock(); defer s.mu.RUnlock(); return s.handle }
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Snapshot{Handle: s.handle, State: cloneState(s.state)}
}

func (s *Store) ValidateFence(f Fence) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.validateFenceLocked(f)
}
func (s *Store) validateFenceLocked(f Fence) error {
	if s.closed {
		return &StoreError{Code: ErrWorldClosed}
	}
	if f.WorldRef != s.handle.WorldRef {
		return &StoreError{Code: ErrWorldRefMismatch}
	}
	if f.WorldGeneration != s.handle.WorldGeneration {
		return &StoreError{Code: ErrWorldGenerationMismatch}
	}
	return nil
}

func (s *Store) Commit(ctx context.Context, fence Fence, expected *uint64, mutate func(*State) error) (CommitResult, error) {
	if err := ctx.Err(); err != nil {
		return CommitResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.validateFenceLocked(fence); err != nil {
		return CommitResult{}, err
	}
	before := s.handle.WorldRevision
	if expected != nil && *expected != before {
		return CommitResult{}, &StoreError{Code: ErrExpectedRevisionMismatch, Message: fmt.Sprintf("expected %d current %d", *expected, before)}
	}
	draft := cloneState(s.state)
	if err := mutate(&draft); err != nil {
		return CommitResult{BeforeRevision: before, AfterRevision: before}, err
	}
	if err := ValidateState(draft); err != nil {
		return CommitResult{BeforeRevision: before, AfterRevision: before}, err
	}
	if reflect.DeepEqual(draft, s.state) {
		return CommitResult{BeforeRevision: before, AfterRevision: before, Changed: false}, nil
	}
	s.state = draft
	s.handle.WorldRevision++
	return CommitResult{BeforeRevision: before, AfterRevision: s.handle.WorldRevision, Changed: true}, nil
}

func (s *Store) Reset(ctx context.Context, current Fence, newGeneration, newScheduler string, seed State) (Handle, error) {
	if err := ctx.Err(); err != nil {
		return Handle{}, err
	}
	cl := cloneState(seed)
	if err := ValidateState(cl); err != nil {
		return Handle{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.validateFenceLocked(current); err != nil {
		return Handle{}, err
	}
	s.handle.WorldGeneration = newGeneration
	s.handle.SchedulerBindingRef = newScheduler
	s.handle.WorldRevision = 0
	s.state = cl
	return s.handle, nil
}
func (s *Store) Close() { s.mu.Lock(); defer s.mu.Unlock(); s.closed = true }

func cloneState(in State) State {
	out := State{
		Registrations:     map[string]RegistrationState{},
		Sessions:          map[SessionKey]PDUSessionState{},
		SessionActivities: map[SessionActivityKey]SessionActivityState{},
		PFCPResources:     map[string]PFCPResourceState{},
		EdgeCaches:        map[string]EdgeCacheState{},
		VirtualGroups:     map[string]VirtualGroupState{},
	}
	for k, v := range in.Registrations {
		out.Registrations[k] = v
	}
	for k, v := range in.Sessions {
		cp := v
		cp.QoSFlows = append([]QoSFlowState(nil), v.QoSFlows...)
		out.Sessions[k] = cp
	}
	for k, v := range in.SessionActivities {
		out.SessionActivities[k] = v
	}
	for k, v := range in.PFCPResources {
		out.PFCPResources[k] = v
	}
	for k, v := range in.EdgeCaches {
		out.EdgeCaches[k] = v
	}
	for k, v := range in.VirtualGroups {
		cp := v
		cp.ReceiverSUPIs = append([]string(nil), v.ReceiverSUPIs...)
		cp.Members = append([]MemberEndpoint(nil), v.Members...)
		out.VirtualGroups[k] = cp
	}
	return out
}
func CloneState(in State) State { return cloneState(in) }

func ValidateState(st State) error {
	for supi, r := range st.Registrations {
		if supi == "" || r.SUPI != supi {
			return &StoreError{Code: ErrInvariant, Message: "registration identity mismatch"}
		}
		if r.State != RegistrationRegistered && r.State != RegistrationDeregistered {
			return &StoreError{Code: ErrInvariant, Message: "invalid registration state"}
		}
		if r.EndpointIP == "" {
			return &StoreError{Code: ErrInvariant, Message: "registration endpoint missing"}
		}
	}
	for k, s := range st.Sessions {
		if k.SUPI == "" || k.PDUSessionID <= 0 || s.SUPI != k.SUPI || s.PDUSessionID != k.PDUSessionID {
			return &StoreError{Code: ErrInvariant, Message: "session identity mismatch"}
		}
		switch s.Lifecycle {
		case SessionCreating, SessionEstablished, SessionModifying, SessionReleasing, SessionFailedOrRecovery:
		default:
			return &StoreError{Code: ErrInvariant, Message: "invalid session lifecycle"}
		}
		switch s.UPConnectionState {
		case UPConnectionNotModeled, UPConnectionActivated, UPConnectionDeactivated, UPConnectionUnknown:
		default:
			return &StoreError{Code: ErrInvariant, Message: "invalid user-plane connection state"}
		}
		if s.RequiredFiveQI < 0 {
			return &StoreError{Code: ErrInvariant, Message: "invalid required 5QI"}
		}
		seenQFI := map[int]struct{}{}
		for _, f := range s.QoSFlows {
			if f.QFI <= 0 || f.FiveQI <= 0 {
				return &StoreError{Code: ErrInvariant, Message: "invalid QoS flow"}
			}
			if _, dup := seenQFI[f.QFI]; dup {
				return &StoreError{Code: ErrInvariant, Message: "duplicate QoS flow QFI"}
			}
			seenQFI[f.QFI] = struct{}{}
		}
	}
	for k, activity := range st.SessionActivities {
		if k.SUPI == "" || k.PDUSessionID <= 0 || activity.SUPI != k.SUPI || activity.PDUSessionID != k.PDUSessionID {
			return &StoreError{Code: ErrInvariant, Message: "session activity identity mismatch"}
		}
		if _, ok := st.Registrations[k.SUPI]; !ok {
			return &StoreError{Code: ErrInvariant, Message: "session activity SUPI is not in world"}
		}
		if _, ok := st.Sessions[SessionKey{SUPI: k.SUPI, PDUSessionID: k.PDUSessionID}]; !ok {
			return &StoreError{Code: ErrInvariant, Message: "session activity PDU Session is not in world"}
		}
		if activity.Active && activity.ServiceClass == "" {
			return &StoreError{Code: ErrInvariant, Message: "active session activity requires service class"}
		}
	}
	for ref, r := range st.PFCPResources {
		if ref == "" || r.PFCPResourceRef != ref || r.SUPI == "" || r.PDUSessionID <= 0 {
			return &StoreError{Code: ErrInvariant, Message: "PFCP resource identity mismatch"}
		}
		switch r.Lifecycle {
		case ResourceEstablishing, ResourceEstablished, ResourceModifying, ResourceDeleting:
		default:
			return &StoreError{Code: ErrInvariant, Message: "invalid PFCP resource lifecycle"}
		}
	}
	for transferID, cache := range st.EdgeCaches {
		if transferID == "" || cache.TransferID != transferID || cache.State != "READY" {
			return &StoreError{Code: ErrInvariant, Message: "edge-cache identity/state mismatch"}
		}
	}
	for transferID, group := range st.VirtualGroups {
		if transferID == "" || group.TransferID != transferID || group.GroupID == "" || group.SenderSUPI == "" || group.BaselineFiveQI <= 0 {
			return &StoreError{Code: ErrInvariant, Message: "virtual-group identity mismatch"}
		}
		switch group.State {
		case "CREATED", "MEMBERS_ASSIGNED", "RELEASED":
		default:
			return &StoreError{Code: ErrInvariant, Message: "invalid virtual-group state"}
		}
		if _, ok := st.Registrations[group.SenderSUPI]; !ok {
			return &StoreError{Code: ErrInvariant, Message: "virtual-group sender is not in world"}
		}
		for _, supi := range group.ReceiverSUPIs {
			if _, ok := st.Registrations[supi]; !ok {
				return &StoreError{Code: ErrInvariant, Message: "virtual-group receiver is not in world"}
			}
		}
		for _, member := range group.Members {
			registration, ok := st.Registrations[member.SUPI]
			if !ok || registration.EndpointIP != member.IP {
				return &StoreError{Code: ErrInvariant, Message: "virtual-group member endpoint drift"}
			}
		}
		if group.QoSBoostState != "" && group.QoSBoostState != "COMMITTED" {
			return &StoreError{Code: ErrInvariant, Message: "invalid transfer QoS boost state"}
		}
	}
	return nil
}

func ResourcesFor(st State, key SessionKey) []PFCPResourceState {
	out := []PFCPResourceState{}
	for _, r := range st.PFCPResources {
		if r.SUPI == key.SUPI && r.PDUSessionID == key.PDUSessionID {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PFCPResourceRef < out[j].PFCPResourceRef })
	return out
}

// EndpointForSUPI is an owner-local deterministic endpoint allocation for the
// simulated 5GC world. The endpoint is stored in RegistrationState and is read
// from that world by transfer participant resolution; callers never derive it.
func EndpointForSUPI(supi string) string {
	sum := sha256.Sum256([]byte(supi))
	second := int(sum[0])%254 + 1
	third := int(sum[1])%254 + 1
	return fmt.Sprintf("10.0.%d.%d", second, third)
}
