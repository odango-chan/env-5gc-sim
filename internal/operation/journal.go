package operation

import (
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
	"sync"
)

type Lifecycle string

const (
	JournalAccepted            Lifecycle = "ACCEPTED"
	JournalPrestateRejected    Lifecycle = "PRESTATE_REJECTED"
	JournalDispatched          Lifecycle = "DISPATCHED"
	JournalWaitExpiredReturned Lifecycle = "WAIT_EXPIRED_RETURNED"
	JournalTerminalObserved    Lifecycle = "TERMINAL_RESPONSE_OBSERVED"
	JournalCompleted           Lifecycle = "COMPLETED"
)

type Entry struct {
	BackendOperationRef     string
	PFCPResourceRef         string
	RecoveredByOperationRef string
	Lifecycle               Lifecycle
	Terminal                *smf.TerminalEvent
	Returned                *contract.OperationResult
	ProtocolTransactionRefs []string
}

type Journal struct {
	mu      sync.RWMutex
	entries map[string]Entry
}

func NewJournal() *Journal { return &Journal{entries: map[string]Entry{}} }
func (j *Journal) Start(ref string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries[ref] = Entry{BackendOperationRef: ref, Lifecycle: JournalAccepted}
}
func (j *Journal) SetLifecycle(ref string, l Lifecycle) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := j.entries[ref]
	e.Lifecycle = l
	j.entries[ref] = e
}
func (j *Journal) AddTransaction(ref, tx string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := j.entries[ref]
	e.ProtocolTransactionRefs = append(e.ProtocolTransactionRefs, tx)
	j.entries[ref] = e
}
func (j *Journal) SetPFCPResource(ref, resourceRef string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := j.entries[ref]
	e.PFCPResourceRef = resourceRef
	j.entries[ref] = e
}

// ResolvePendingPFCPResource records owner-local recovery after an exact
// cleanup or authoritative ALREADY_ABSENT result. It leaves the original
// returned OperationResult and lifecycle unchanged.
func (j *Journal) ResolvePendingPFCPResource(resourceRef, recoveryOperationRef string) {
	if resourceRef == "" || recoveryOperationRef == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for ref, e := range j.entries {
		if e.PFCPResourceRef != resourceRef || e.Returned == nil || e.Terminal != nil || e.RecoveredByOperationRef != "" {
			continue
		}
		if e.Returned.Spec.BackendEffectDispatch != "DISPATCHED" || e.Returned.Spec.ResultCode != "WAIT_EXPIRED" {
			continue
		}
		e.RecoveredByOperationRef = recoveryOperationRef
		j.entries[ref] = e
	}
}
func (j *Journal) SetReturned(ref string, r contract.OperationResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := j.entries[ref]
	copy := r
	e.Returned = &copy
	j.entries[ref] = e
}
func (j *Journal) ObserveTerminal(ev smf.TerminalEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := j.entries[ev.BackendOperationRef]
	copy := ev
	e.Terminal = &copy
	e.Lifecycle = JournalTerminalObserved
	j.entries[ev.BackendOperationRef] = e
}
func (j *Journal) Terminal(ref string) bool {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.entries[ref].Terminal != nil
}

func (j *Journal) PendingAuthoritativeCount() int {
	j.mu.RLock()
	defer j.mu.RUnlock()
	count := 0
	for _, entry := range j.entries {
		if entry.Returned == nil || entry.Terminal != nil || entry.RecoveredByOperationRef != "" {
			continue
		}
		if entry.Returned.Spec.BackendEffectDispatch == "DISPATCHED" &&
			entry.Returned.Spec.ResultCode == "WAIT_EXPIRED" {
			count++
		}
	}
	return count
}
func (j *Journal) Entry(ref string) (Entry, bool) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	e, ok := j.entries[ref]
	if e.ProtocolTransactionRefs != nil {
		e.ProtocolTransactionRefs = append([]string(nil), e.ProtocolTransactionRefs...)
	}
	if e.Terminal != nil {
		c := *e.Terminal
		e.Terminal = &c
	}
	if e.Returned != nil {
		c := *e.Returned
		e.Returned = &c
	}
	return e, ok
}
