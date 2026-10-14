package binding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

const c1TestDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type fakeC1Owner struct {
	mu                       sync.Mutex
	binding                  c1Binding
	now                      uint64
	next                     uint64
	tickets                  map[string]c1Ticket
	workRefs                 map[string]string
	operations               map[string]c1AdvanceResult
	dropClaimResponseOnce    bool
	dropCompleteResponseOnce bool
}

func newFakeC1Owner(t *testing.T) (*fakeC1Owner, *httptest.Server) {
	t.Helper()
	o := &fakeC1Owner{
		binding: c1Binding{
			ContractVersion: c1ContractVersion, EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1",
			SchedulerBindingRef: "sched-1", SchedulerProfileRef: c1ProfileRef,
			SchedulerProfileDigest: c1TestDigest, LogicalNow: "0",
		},
		tickets: map[string]c1Ticket{}, workRefs: map[string]string{}, operations: map[string]c1AdvanceResult{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/environments/{environmentRef}/scheduler-binding", func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.binding.LogicalNow = strconv.FormatUint(o.now, 10)
		c1WriteJSON(w, http.StatusOK, o.binding)
	})
	mux.HandleFunc("POST /api/v1/environments/{environmentRef}/scheduler/schedules", func(w http.ResponseWriter, r *http.Request) {
		var req c1ScheduleRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if !o.scopeOK(req.EnvironmentRef, req.EnvironmentGeneration, req.SchedulerBindingRef) {
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_STALE_BINDING", "scope")
			return
		}
		if ref := o.workRefs[req.WorkRef]; ref != "" {
			old := o.tickets[ref]
			if old.LogicalDuration != req.LogicalDuration || old.CausalRef != req.CausalRef {
				c1WriteErr(w, http.StatusConflict, "SCHEDULER_WORK_REF_CONFLICT", "work drift")
				return
			}
			c1WriteJSON(w, http.StatusOK, old)
			return
		}
		delta, ok := fakeDuration(req.LogicalDuration)
		if !ok {
			c1WriteErr(w, http.StatusBadRequest, "SCHEDULER_INVALID_REQUEST", "duration")
			return
		}
		o.next++
		ref := fmt.Sprintf("schedule-%06d", o.next)
		state := "PENDING"
		if delta == 0 {
			state = "DUE"
		}
		ticket := c1Ticket{
			ContractVersion: c1ContractVersion, ScheduleRef: ref, WorkRef: req.WorkRef,
			EnvironmentRef: req.EnvironmentRef, EnvironmentGeneration: req.EnvironmentGeneration, SchedulerBindingRef: req.SchedulerBindingRef,
			LogicalDuration: req.LogicalDuration, DueLogicalTime: strconv.FormatUint(o.now+delta, 10), ScheduleSequence: strconv.FormatUint(o.next, 10),
			CausalRef: req.CausalRef, State: state,
		}
		o.tickets[ref] = ticket
		o.workRefs[req.WorkRef] = ref
		c1WriteJSON(w, http.StatusOK, ticket)
	})
	mux.HandleFunc("GET /api/v1/environments/{environmentRef}/scheduler/schedules/{scheduleRef}", func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		if !o.scopeOK(r.PathValue("environmentRef"), r.URL.Query().Get("environmentGeneration"), r.URL.Query().Get("schedulerBindingRef")) {
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_STALE_BINDING", "scope")
			return
		}
		ticket, ok := o.tickets[r.PathValue("scheduleRef")]
		if !ok {
			c1WriteErr(w, http.StatusNotFound, "SCHEDULER_TICKET_NOT_FOUND", "missing")
			return
		}
		c1WriteJSON(w, http.StatusOK, ticket)
	})
	mux.HandleFunc("POST /api/v1/environments/{environmentRef}/scheduler/advance", func(w http.ResponseWriter, r *http.Request) {
		var req c1AdvanceRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		if !o.scopeOK(req.EnvironmentRef, req.EnvironmentGeneration, req.SchedulerBindingRef) {
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_STALE_BINDING", "scope")
			return
		}
		if prior, ok := o.operations[req.OperationRef]; ok {
			prior.Disposition = "IDEMPOTENT_REPLAY"
			c1WriteJSON(w, http.StatusOK, prior)
			return
		}
		if req.Mode != "BY" {
			c1WriteErr(w, http.StatusBadRequest, "SCHEDULER_INVALID_REQUEST", "mode")
			return
		}
		delta, ok := fakeDuration(req.LogicalDuration)
		if !ok {
			c1WriteErr(w, http.StatusBadRequest, "SCHEDULER_INVALID_REQUEST", "duration")
			return
		}
		o.now += delta
		due := []c1Ticket{}
		for ref, ticket := range o.tickets {
			dueAt, _ := strconv.ParseUint(ticket.DueLogicalTime, 10, 64)
			if ticket.State == "PENDING" && dueAt <= o.now {
				ticket.State = "DUE"
				o.tickets[ref] = ticket
			}
			if ticket.State == "DUE" {
				due = append(due, ticket)
			}
		}
		result := c1AdvanceResult{ContractVersion: c1ContractVersion, OperationRef: req.OperationRef, LogicalNow: strconv.FormatUint(o.now, 10), Due: due, Disposition: "EXECUTED"}
		o.operations[req.OperationRef] = result
		c1WriteJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/v1/environments/{environmentRef}/scheduler/schedules/{scheduleRef}/claim", func(w http.ResponseWriter, r *http.Request) {
		var req c1ClaimRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		o.mu.Lock()
		if !o.scopeOK(req.EnvironmentRef, req.EnvironmentGeneration, req.SchedulerBindingRef) {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_STALE_BINDING", "scope")
			return
		}
		ref := r.PathValue("scheduleRef")
		ticket, ok := o.tickets[ref]
		if !ok {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusNotFound, "SCHEDULER_TICKET_NOT_FOUND", "missing")
			return
		}
		if ticket.State == "CLAIMED" || ticket.State == "COMPLETED" {
			if ticket.ClaimedBy != req.ConsumerRef {
				o.mu.Unlock()
				c1WriteErr(w, http.StatusConflict, "SCHEDULER_CLAIM_CONFLICT", "owner")
				return
			}
			o.mu.Unlock()
			c1WriteJSON(w, http.StatusOK, ticket)
			return
		}
		if ticket.State != "DUE" {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_TICKET_NOT_DUE", "not due")
			return
		}
		if earliest := o.earliestUnfinished(); earliest != "" && earliest != ref {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_CLAIM_ORDER", "order")
			return
		}
		ticket.State = "CLAIMED"
		ticket.ClaimedBy = req.ConsumerRef
		o.tickets[ref] = ticket
		drop := o.dropClaimResponseOnce
		o.dropClaimResponseOnce = false
		o.mu.Unlock()
		if drop {
			panic(http.ErrAbortHandler)
		}
		c1WriteJSON(w, http.StatusOK, ticket)
	})
	mux.HandleFunc("POST /api/v1/environments/{environmentRef}/scheduler/schedules/{scheduleRef}/complete", func(w http.ResponseWriter, r *http.Request) {
		var req c1ClaimRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		o.mu.Lock()
		ref := r.PathValue("scheduleRef")
		ticket, ok := o.tickets[ref]
		if !ok {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusNotFound, "SCHEDULER_TICKET_NOT_FOUND", "missing")
			return
		}
		if ticket.State == "COMPLETED" {
			if ticket.ClaimedBy != req.ConsumerRef {
				o.mu.Unlock()
				c1WriteErr(w, http.StatusConflict, "SCHEDULER_COMPLETE_CONFLICT", "owner")
				return
			}
			o.mu.Unlock()
			c1WriteJSON(w, http.StatusOK, ticket)
			return
		}
		if ticket.State != "CLAIMED" || ticket.ClaimedBy != req.ConsumerRef {
			o.mu.Unlock()
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_COMPLETE_CONFLICT", "state")
			return
		}
		ticket.State = "COMPLETED"
		o.tickets[ref] = ticket
		drop := o.dropCompleteResponseOnce
		o.dropCompleteResponseOnce = false
		o.mu.Unlock()
		if drop {
			panic(http.ErrAbortHandler)
		}
		c1WriteJSON(w, http.StatusOK, ticket)
	})
	mux.HandleFunc("POST /api/v1/environments/{environmentRef}/scheduler/schedules/{scheduleRef}/cancel", func(w http.ResponseWriter, r *http.Request) {
		var req c1ScopeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		ref := r.PathValue("scheduleRef")
		ticket, ok := o.tickets[ref]
		if !ok {
			c1WriteErr(w, http.StatusNotFound, "SCHEDULER_TICKET_NOT_FOUND", "missing")
			return
		}
		if ticket.State == "CLAIMED" || ticket.State == "COMPLETED" {
			c1WriteErr(w, http.StatusConflict, "SCHEDULER_CANCEL_CONFLICT", "state")
			return
		}
		ticket.State = "CANCELLED"
		o.tickets[ref] = ticket
		c1WriteJSON(w, http.StatusOK, ticket)
	})
	return o, httptest.NewServer(mux)
}

func (o *fakeC1Owner) scopeOK(env, generation, bindingRef string) bool {
	return env == o.binding.EnvironmentRef && generation == o.binding.EnvironmentGeneration && bindingRef == o.binding.SchedulerBindingRef
}
func (o *fakeC1Owner) earliestUnfinished() string {
	best := ""
	var bestDue, bestSeq uint64
	for ref, t := range o.tickets {
		if t.State != "DUE" && t.State != "CLAIMED" {
			continue
		}
		due, _ := strconv.ParseUint(t.DueLogicalTime, 10, 64)
		seq, _ := strconv.ParseUint(t.ScheduleSequence, 10, 64)
		if best == "" || due < bestDue || (due == bestDue && seq < bestSeq) {
			best = ref
			bestDue = due
			bestSeq = seq
		}
	}
	return best
}
func (o *fakeC1Owner) advanceBy(delta uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.now += delta
	for ref, t := range o.tickets {
		due, _ := strconv.ParseUint(t.DueLogicalTime, 10, 64)
		if t.State == "PENDING" && due <= o.now {
			t.State = "DUE"
			o.tickets[ref] = t
		}
	}
}
func (o *fakeC1Owner) stateForWork(workRef string) c1Ticket {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.tickets[o.workRefs[workRef]]
}
func c1WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func c1WriteErr(w http.ResponseWriter, status int, code, msg string) {
	c1WriteJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
}
func fakeDuration(token string) (uint64, bool) {
	if token == "normal" {
		return 1000, true
	}
	if !strings.HasSuffix(token, "ms") {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(token, "ms"), 10, 64)
	return n, err == nil
}

func bindHTTPScheduler(t *testing.T, server *httptest.Server) *HTTPScheduler {
	t.Helper()
	s := NewHTTPScheduler("sched-1", server.URL, server.Client())
	s.pollInterval = time.Millisecond
	s.requestTimeout = time.Second
	err := s.Bind(context.Background(), Context{
		WorldRef: "world-1", WorldGeneration: "gen-1",
		EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1", ConnectionRef: server.URL, ConsumerRef: "env-5gc-sim/test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHTTPSchedulerBindRejectsOwnerBindingDrift(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	owner.mu.Lock()
	owner.binding.EnvironmentGeneration = "gen-2"
	owner.mu.Unlock()
	s := NewHTTPScheduler("sched-1", server.URL, server.Client())
	err := s.Bind(context.Background(), Context{
		WorldRef: "world-1", WorldGeneration: "gen-1", EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1", ConnectionRef: server.URL, ConsumerRef: "env-5gc-sim/test",
	})
	if !errors.Is(err, ErrC1BindingMismatch) {
		t.Fatalf("err=%v", err)
	}
}

func TestHTTPSchedulerRebindAcrossGenerationRotation(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	rotated := Context{
		WorldRef: "world-1", WorldGeneration: "gen-2",
		EnvironmentRef: "env-1", EnvironmentGeneration: "gen-2",
		SchedulerBindingRef: "sched-2", ConnectionRef: server.URL, ConsumerRef: "env-5gc-sim/test",
	}
	if err := s.Bind(context.Background(), rotated); !errors.Is(err, ErrC1BindingMismatch) {
		t.Fatalf("steady-state rotation unexpectedly accepted: %v", err)
	}
	owner.mu.Lock()
	owner.binding.EnvironmentGeneration = "gen-2"
	owner.binding.SchedulerBindingRef = "sched-2"
	owner.mu.Unlock()
	hallucinated := rotated
	hallucinated.SchedulerBindingRef = "sched-9"
	if err := s.Rebind(context.Background(), hallucinated); !errors.Is(err, ErrC1BindingMismatch) {
		t.Fatalf("rebind of non-owner ref unexpectedly accepted: %v", err)
	}
	if err := s.Rebind(context.Background(), rotated); err != nil {
		t.Fatalf("owner-advertised rotation rejected: %v", err)
	}
	if s.BindingRef() != "sched-2" || !s.Ready() || !s.ValidateBinding("sched-2") {
		t.Fatalf("rebind did not re-pin scheduler binding: ref=%s ready=%v", s.BindingRef(), s.Ready())
	}
}

func TestHTTPSchedulerScheduleRunsOnlyAfterDueClaimAndCompletes(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	var calls atomic.Int32
	done := make(chan struct{})
	err := s.Schedule(scheduler.Work{
		WorkRef: "pfcp-response:establishment:tx-1", CausalRef: "tx-1", WorldGeneration: "gen-1", DelayToken: "5ms",
		Run: func() {
			if calls.Add(1) == 1 {
				close(done)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("work ran before logical advance")
	case <-time.After(10 * time.Millisecond):
	}
	owner.advanceBy(5)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("due work not executed")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if owner.stateForWork("pfcp-response:establishment:tx-1").State == "COMPLETED" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := owner.stateForWork("pfcp-response:establishment:tx-1"); got.State != "COMPLETED" || got.ClaimedBy != "env-5gc-sim/test" {
		t.Fatalf("ticket=%+v", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestHTTPSchedulerWaitLetsEarlierResponseWinBeforeDeadline(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	var terminal atomic.Bool
	err := s.Schedule(scheduler.Work{
		WorkRef: "pfcp-response:establishment:tx-2", CausalRef: "tx-2", WorldGeneration: "gen-1", DelayToken: "5ms",
		Run: func() { terminal.Store(true) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.Wait("10ms", terminal.Load)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("earlier response did not win before deterministic deadline")
	}
	// Wait observes the terminal callback before the scheduler owner necessarily
	// processes the callback's completion acknowledgement. Under the race detector,
	// allow that asynchronous owner update to settle before checking its ticket.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if owner.stateForWork("pfcp-response:establishment:tx-2").State == "COMPLETED" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("response ticket=%+v", owner.stateForWork("pfcp-response:establishment:tx-2"))
}

func TestHTTPSchedulerWaitExpiresByClaimingDeadlineTicket(t *testing.T) {
	_, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	ok, err := s.Wait("10ms", func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("non-terminal operation did not expire")
	}
}

func TestHTTPSchedulerClaimAndCompleteResponseLossDoNotReplaySideEffect(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	owner.mu.Lock()
	owner.dropClaimResponseOnce = true
	owner.dropCompleteResponseOnce = true
	owner.mu.Unlock()
	s := bindHTTPScheduler(t, server)
	var calls atomic.Int32
	done := make(chan struct{})
	err := s.Schedule(scheduler.Work{
		WorkRef: "pfcp-response:deletion:tx-3", CausalRef: "tx-3", WorldGeneration: "gen-1", DelayToken: "0ms",
		Run: func() {
			if calls.Add(1) == 1 {
				close(done)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("work not executed")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if owner.stateForWork("pfcp-response:deletion:tx-3").State == "COMPLETED" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got := owner.stateForWork("pfcp-response:deletion:tx-3"); got.State != "COMPLETED" {
		t.Fatalf("ticket=%+v", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("ambiguous claim/complete replayed local side effect %d times", calls.Load())
	}
}

func TestHTTPSchedulerUnbindFencesOldGenerationWork(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	var calls atomic.Int32
	if err := s.Schedule(scheduler.Work{
		WorkRef: "pfcp-response:establishment:tx-old", CausalRef: "tx-old", WorldGeneration: "gen-1", DelayToken: "10ms",
		Run: func() { calls.Add(1) },
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Unbind(context.Background()); err != nil {
		t.Fatal(err)
	}
	owner.advanceBy(10)
	time.Sleep(25 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("old generation work executed after unbind: %d", calls.Load())
	}
}

func TestHTTPSchedulerDuplicateWorkRefStartsOneExecutor(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	var calls atomic.Int32
	done := make(chan struct{})
	work := scheduler.Work{
		WorkRef: "pfcp-response:establishment:tx-dedup", CausalRef: "tx-dedup", WorldGeneration: "gen-1", DelayToken: "5ms",
		Run: func() {
			if calls.Add(1) == 1 {
				close(done)
			}
		},
	}
	if err := s.Schedule(work); err != nil {
		t.Fatal(err)
	}
	if err := s.Schedule(work); err != nil {
		t.Fatal(err)
	}
	owner.advanceBy(5)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("deduplicated work not executed")
	}
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("duplicate WorkRef executed %d times", calls.Load())
	}
}

func TestHTTPSchedulerRejectsWorkRefMaterialDrift(t *testing.T) {
	_, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	work := scheduler.Work{WorkRef: "pfcp-response:establishment:tx-drift", CausalRef: "tx-drift", WorldGeneration: "gen-1", DelayToken: "5ms", Run: func() {}}
	if err := s.Schedule(work); err != nil {
		t.Fatal(err)
	}
	work.DelayToken = "10ms"
	if err := s.Schedule(work); !errors.Is(err, ErrC1TicketConflict) {
		t.Fatalf("err=%v", err)
	}
}

func waitForC1State(t *testing.T, want bool, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if f() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("readiness did not become %v", want)
}

func TestHTTPSchedulerWatchDropsAndRecoversReadinessOnOwnerBindingDrift(t *testing.T) {
	owner, server := newFakeC1Owner(t)
	defer server.Close()
	s := bindHTTPScheduler(t, server)
	if !s.Ready() {
		t.Fatal("bound scheduler not ready")
	}
	owner.mu.Lock()
	owner.binding.EnvironmentGeneration = "gen-2"
	owner.mu.Unlock()
	waitForC1State(t, false, s.Ready)
	owner.mu.Lock()
	owner.binding.EnvironmentGeneration = "gen-1"
	owner.mu.Unlock()
	waitForC1State(t, true, s.Ready)
}
