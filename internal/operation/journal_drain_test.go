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

func TestExactCleanupResolvesPendingCreateWithoutChangingItsReturnedResult(t *testing.T) {
	j := NewJournal()
	j.Start("backend-create")
	j.SetPFCPResource("backend-create", "pfcp-resource-exact")
	j.SetLifecycle("backend-create", JournalWaitExpiredReturned)
	original := contract.OperationResult{Spec: contract.OperationResultSpec{
		BackendOperationRef: "backend-create", ResultCode: "WAIT_EXPIRED", BackendEffectDispatch: "DISPATCHED",
	}}
	j.SetReturned("backend-create", original)
	j.Start("backend-other")
	j.SetPFCPResource("backend-other", "pfcp-resource-other")
	j.SetLifecycle("backend-other", JournalWaitExpiredReturned)
	j.SetReturned("backend-other", contract.OperationResult{Spec: contract.OperationResultSpec{
		BackendOperationRef: "backend-other", ResultCode: "WAIT_EXPIRED", BackendEffectDispatch: "DISPATCHED",
	}})
	if got := j.PendingAuthoritativeCount(); got != 2 {
		t.Fatalf("pending before exact cleanup=%d, want 2", got)
	}

	j.ResolvePendingPFCPResource("pfcp-resource-exact", "backend-cleanup")
	if got := j.PendingAuthoritativeCount(); got != 1 {
		t.Fatalf("pending after exact cleanup=%d, want unrelated operation to remain pending", got)
	}
	entry, ok := j.Entry("backend-create")
	if !ok || entry.Returned == nil || entry.Returned.Spec.ResultCode != "WAIT_EXPIRED" ||
		entry.Lifecycle != JournalWaitExpiredReturned || entry.RecoveredByOperationRef != "backend-cleanup" {
		t.Fatalf("exact cleanup rewrote original operation evidence: %+v", entry)
	}
	other, _ := j.Entry("backend-other")
	if other.RecoveredByOperationRef != "" {
		t.Fatalf("cleanup resolved an unrelated PFCP resource: %+v", other)
	}
}
