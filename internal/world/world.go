package world

import (
	"context"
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

type RegistrationState struct {
	SUPI  string
	State RegistrationManagementState
}

type SessionKey struct {
	SUPI         string
	PDUSessionID int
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
	UPConnectionState string
}

type PFCPResourceState struct {
	PFCPResourceRef string
	SUPI            string
	PDUSessionID    int
	Lifecycle       ResourceLifecycle
}

type State struct {
	Registrations map[string]RegistrationState
	Sessions      map[SessionKey]PDUSessionState
	PFCPResources map[string]PFCPResourceState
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
	out := State{Registrations: map[string]RegistrationState{}, Sessions: map[SessionKey]PDUSessionState{}, PFCPResources: map[string]PFCPResourceState{}}
	for k, v := range in.Registrations {
		out.Registrations[k] = v
	}
	for k, v := range in.Sessions {
		out.Sessions[k] = v
	}
	for k, v := range in.PFCPResources {
		out.PFCPResources[k] = v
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
