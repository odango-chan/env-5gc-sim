package operation

import (
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
)

func TestPendingAuthoritativeCountTracksWaitExpiredUntilTerminal(t *testing.T) {
	j := NewJournal()
	j.Start("backend-1")
	j.SetLifecycle("backend-1", JournalWaitExpiredReturned)
	j.SetReturned("backend-1", contract.OperationResult{
		Spec: contract.OperationResultSpec{
			BackendOperationRef:   "backend-1",
			ResultCode:            "WAIT_EXPIRED",
			BackendEffectDispatch: "DISPATCHED",
		},
	})
	if got := j.PendingAuthoritativeCount(); got != 1 {
		t.Fatalf("pending=%d, want 1", got)
	}

	j.ObserveTerminal(smf.TerminalEvent{BackendOperationRef: "backend-1"})
	if got := j.PendingAuthoritativeCount(); got != 0 {
		t.Fatalf("pending after terminal=%d, want 0", got)
	}
}

func TestPendingAuthoritativeCountIgnoresReturnedNonPendingResults(t *testing.T) {
	j := NewJournal()
	for ref, result := range map[string]contract.OperationResultSpec{
		"completed": {BackendOperationRef: "completed", ResultCode: "COMPLETED", BackendEffectDispatch: "DISPATCHED"},
		"rejected":  {BackendOperationRef: "rejected", ResultCode: "REJECTED", BackendEffectDispatch: "DISPATCHED"},
		"local":     {BackendOperationRef: "local", ResultCode: "COMPLETED", BackendEffectDispatch: "NOT_DISPATCHED"},
	} {
		j.Start(ref)
		j.SetReturned(ref, contract.OperationResult{Spec: result})
	}
	if got := j.PendingAuthoritativeCount(); got != 0 {
		t.Fatalf("pending=%d, want 0", got)
	}
}
