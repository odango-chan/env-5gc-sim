package binding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

const (
	c1ContractVersion = "ca-sandbox.scheduler/v1alpha1"
	c1ProfileRef      = "ca-sandbox.logical-scheduler-v1"
)

var (
	ErrC1OwnerUnavailable = errors.New("C1_SCHEDULER_OWNER_UNAVAILABLE")
	ErrC1BindingMismatch  = errors.New("C1_SCHEDULER_BINDING_MISMATCH")
	ErrC1TicketConflict   = errors.New("C1_SCHEDULER_TICKET_CONFLICT")
)

type HTTPScheduler struct {
	expectedBindingRef string
	baseURL            string
	client             httpDoer
	pollInterval       time.Duration
	requestTimeout     time.Duration
	seq                atomic.Uint64

	mu         sync.RWMutex
	bound      bool
	binding    Context
	bindCtx    context.Context
	bindCancel context.CancelFunc
	ready      bool
	workRefs   map[string]string
}

type c1Binding struct {
	ContractVersion        string `json:"contractVersion"`
	EnvironmentRef         string `json:"environmentRef"`
	EnvironmentGeneration  string `json:"environmentGeneration"`
	SchedulerBindingRef    string `json:"schedulerBindingRef"`
	SchedulerProfileRef    string `json:"schedulerProfileRef"`
	SchedulerProfileDigest string `json:"schedulerProfileDigest"`
	LogicalNow             string `json:"logicalNow"`
}

type c1ScheduleRequest struct {
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	WorkRef               string `json:"workRef"`
	LogicalDuration       string `json:"logicalDuration"`
	CausalRef             string `json:"causalRef,omitempty"`
}

type c1Ticket struct {
	ContractVersion       string `json:"contractVersion"`
	ScheduleRef           string `json:"scheduleRef"`
	WorkRef               string `json:"workRef"`
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	LogicalDuration       string `json:"logicalDuration"`
	DueLogicalTime        string `json:"dueLogicalTime"`
	ScheduleSequence      string `json:"scheduleSequence"`
	CausalRef             string `json:"causalRef,omitempty"`
	State                 string `json:"state"`
	ClaimedBy             string `json:"claimedBy,omitempty"`
}

type c1ClaimRequest struct {
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	ConsumerRef           string `json:"consumerRef"`
}

type c1ScopeRequest struct {
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
}

type c1AdvanceRequest struct {
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	OperationRef          string `json:"operationRef"`
	Mode                  string `json:"mode"`
	LogicalDuration       string `json:"logicalDuration,omitempty"`
}

type c1AdvanceResult struct {
	ContractVersion string     `json:"contractVersion"`
	OperationRef    string     `json:"operationRef"`
	LogicalNow      string     `json:"logicalNow"`
	Due             []c1Ticket `json:"due"`
	Disposition     string     `json:"disposition"`
}

type c1ErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type c1HTTPError struct {
	Status  int
	Code    string
	Message string
}

func (e *c1HTTPError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return fmt.Sprintf("C1 owner HTTP %d", e.Status)
	}
	return fmt.Sprintf("C1 owner %s: %s", e.Code, e.Message)
}

func NewHTTPScheduler(bindingRef, baseURL string, client httpDoer) *HTTPScheduler {
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	return &HTTPScheduler{
		expectedBindingRef: strings.TrimSpace(bindingRef),
		baseURL:            strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		client:             client,
		pollInterval:       10 * time.Millisecond,
		requestTimeout:     2 * time.Second,
		workRefs:           map[string]string{},
	}
}

func (s *HTTPScheduler) BindingRef() string { return s.expectedBindingRef }

func (s *HTTPScheduler) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && s.ready
}

func (s *HTTPScheduler) ValidateBinding(v string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && s.ready && v == s.expectedBindingRef && s.binding.SchedulerBindingRef == s.expectedBindingRef
}

func (s *HTTPScheduler) Bind(ctx context.Context, b Context) error {
	return s.bind(ctx, b, false)
}

// Rebind re-pins the expected C1 scheduler binding across an Environment
// generation rotation. It is only valid at the explicit, fenced reset point:
// the new ref is accepted if and only if the authoritative owner advertises
// exactly the requested Environment/generation/binding/profile identity.
// Steady-state drift outside reset keeps failing closed in Bind.
func (s *HTTPScheduler) Rebind(ctx context.Context, b Context) error {
	return s.bind(ctx, b, true)
}

func (s *HTTPScheduler) bind(ctx context.Context, b Context, allowRepin bool) error {
	if err := validateC1OwnerOrigin(s.baseURL); err != nil {
		return fmt.Errorf("%w: owner connectionRef: %v", ErrC1BindingMismatch, err)
	}
	if b.EnvironmentRef == "" || b.EnvironmentGeneration == "" || b.SchedulerBindingRef == "" || b.ConsumerRef == "" {
		return fmt.Errorf("%w: incomplete Environment/scheduler/consumer identity", ErrC1BindingMismatch)
	}
	if !allowRepin {
		if b.SchedulerBindingRef != s.expectedBindingRef || strings.TrimRight(b.ConnectionRef, "/") != s.baseURL {
			return fmt.Errorf("%w: configured binding/connection drift", ErrC1BindingMismatch)
		}
	} else if strings.TrimRight(b.ConnectionRef, "/") != s.baseURL {
		return fmt.Errorf("%w: configured binding/connection drift", ErrC1BindingMismatch)
	}
	var owner c1Binding
	if err := s.doJSON(ctx, http.MethodGet, s.bindingPath(b.EnvironmentRef), nil, &owner); err != nil {
		return err
	}
	if owner.ContractVersion != c1ContractVersion ||
		owner.EnvironmentRef != b.EnvironmentRef ||
		owner.EnvironmentGeneration != b.EnvironmentGeneration ||
		owner.SchedulerBindingRef != b.SchedulerBindingRef ||
		owner.SchedulerProfileRef != c1ProfileRef ||
		!isC1Digest(owner.SchedulerProfileDigest) ||
		owner.LogicalNow == "" {
		return fmt.Errorf("%w: authoritative owner binding/profile mismatch", ErrC1BindingMismatch)
	}

	s.mu.Lock()
	if allowRepin {
		s.expectedBindingRef = b.SchedulerBindingRef
	}
	if s.bindCancel != nil {
		s.bindCancel()
	}
	bindCtx, cancel := context.WithCancel(context.Background())
	s.binding = b
	s.bound = true
	s.ready = true
	s.bindCtx = bindCtx
	s.workRefs = map[string]string{}
	s.bindCancel = cancel
	s.mu.Unlock()
	go s.watchBinding(bindCtx, b)
	return nil
}

func (s *HTTPScheduler) Unbind(context.Context) error {
	s.mu.Lock()
	if s.bindCancel != nil {
		s.bindCancel()
	}
	s.bound = false
	s.ready = false
	s.binding = Context{}
	s.bindCtx = nil
	s.workRefs = map[string]string{}
	s.bindCancel = nil
	s.mu.Unlock()
	return nil
}

func (s *HTTPScheduler) watchBinding(ctx context.Context, expected Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		probeCtx, cancel := context.WithTimeout(ctx, s.requestTimeout)
		var owner c1Binding
		err := s.doJSON(probeCtx, http.MethodGet, s.bindingPath(expected.EnvironmentRef), nil, &owner)
		cancel()
		if err != nil {
			s.setReadyFor(expected, false)
			continue
		}
		ok := owner.ContractVersion == c1ContractVersion &&
			owner.EnvironmentRef == expected.EnvironmentRef &&
			owner.EnvironmentGeneration == expected.EnvironmentGeneration &&
			owner.SchedulerBindingRef == expected.SchedulerBindingRef &&
			owner.SchedulerProfileRef == c1ProfileRef &&
			isC1Digest(owner.SchedulerProfileDigest) &&
			owner.LogicalNow != ""
		s.setReadyFor(expected, ok)
	}
}

func (s *HTTPScheduler) setReadyFor(expected Context, ready bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bound {
		return
	}
	if s.binding.EnvironmentRef != expected.EnvironmentRef ||
		s.binding.EnvironmentGeneration != expected.EnvironmentGeneration ||
		s.binding.SchedulerBindingRef != expected.SchedulerBindingRef ||
		s.binding.ConsumerRef != expected.ConsumerRef {
		return
	}
	s.ready = ready
}

func (s *HTTPScheduler) Schedule(work scheduler.Work) error {
	b, bindCtx, err := s.snapshot(work.WorldGeneration)
	if err != nil {
		return err
	}
	work.WorkRef = strings.TrimSpace(work.WorkRef)
	work.CausalRef = strings.TrimSpace(work.CausalRef)
	work.DelayToken = strings.TrimSpace(work.DelayToken)
	if work.WorkRef == "" || work.DelayToken == "" || work.Run == nil {
		return fmt.Errorf("%w: incomplete scheduled work", ErrC1TicketConflict)
	}
	fingerprint := work.WorldGeneration + "|" + work.DelayToken + "|" + work.CausalRef
	s.mu.Lock()
	if prior, ok := s.workRefs[work.WorkRef]; ok {
		s.mu.Unlock()
		if prior != fingerprint {
			return fmt.Errorf("%w: workRef %s reused with different material", ErrC1TicketConflict, work.WorkRef)
		}
		return nil
	}
	s.workRefs[work.WorkRef] = fingerprint
	s.mu.Unlock()
	keep := false
	defer func() {
		if keep {
			return
		}
		s.mu.Lock()
		delete(s.workRefs, work.WorkRef)
		s.mu.Unlock()
	}()
	req := c1ScheduleRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
		WorkRef:               work.WorkRef,
		LogicalDuration:       work.DelayToken,
		CausalRef:             strings.TrimSpace(work.CausalRef),
	}
	var ticket c1Ticket
	if err := s.idempotentJSON(bindCtx, http.MethodPost, s.scheduleCollectionPath(b.EnvironmentRef), req, &ticket); err != nil {
		if errors.Is(err, ErrC1OwnerUnavailable) || errors.Is(err, ErrC1BindingMismatch) {
			s.setReadyFor(b, false)
		}
		return err
	}
	if err := validateC1Ticket(ticket, b, work.WorkRef, work.DelayToken, work.CausalRef); err != nil {
		return err
	}
	keep = true
	go s.awaitAndExecute(bindCtx, b, ticket.ScheduleRef, work)
	return nil
}

func (s *HTTPScheduler) Wait(logicalDuration string, terminal func() bool) (bool, error) {
	if terminal == nil {
		return false, fmt.Errorf("%w: terminal predicate required", ErrC1TicketConflict)
	}
	if terminal() {
		return true, nil
	}
	b, bindCtx, err := s.snapshot("")
	if err != nil {
		return false, err
	}
	n := s.seq.Add(1)
	workRef := fmt.Sprintf("%s:wait:%06d", b.ConsumerRef, n)
	operationRef := fmt.Sprintf("%s:advance:%06d", b.ConsumerRef, n)
	req := c1ScheduleRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
		WorkRef:               workRef,
		LogicalDuration:       logicalDuration,
		CausalRef:             workRef,
	}
	var deadline c1Ticket
	if err := s.idempotentJSON(bindCtx, http.MethodPost, s.scheduleCollectionPath(b.EnvironmentRef), req, &deadline); err != nil {
		if errors.Is(err, ErrC1OwnerUnavailable) || errors.Is(err, ErrC1BindingMismatch) {
			s.setReadyFor(b, false)
		}
		return false, durationError(logicalDuration, err)
	}
	if err := validateC1Ticket(deadline, b, workRef, logicalDuration, workRef); err != nil {
		return false, err
	}
	if terminal() {
		_ = s.cancelTicket(bindCtx, b, deadline.ScheduleRef)
		return true, nil
	}

	advance := c1AdvanceRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
		OperationRef:          operationRef,
		Mode:                  "BY",
		LogicalDuration:       logicalDuration,
	}
	var advanced c1AdvanceResult
	if err := s.idempotentJSON(bindCtx, http.MethodPost, s.advancePath(b.EnvironmentRef), advance, &advanced); err != nil {
		if errors.Is(err, ErrC1OwnerUnavailable) || errors.Is(err, ErrC1BindingMismatch) {
			s.setReadyFor(b, false)
		}
		_ = s.cancelTicket(bindCtx, b, deadline.ScheduleRef)
		return false, durationError(logicalDuration, err)
	}
	if advanced.ContractVersion != c1ContractVersion || advanced.OperationRef != operationRef ||
		advanced.LogicalNow == "" || (advanced.Disposition != "EXECUTED" && advanced.Disposition != "IDEMPOTENT_REPLAY") {
		return false, fmt.Errorf("%w: invalid advance result", ErrC1TicketConflict)
	}

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		if terminal() {
			_ = s.cancelTicket(bindCtx, b, deadline.ScheduleRef)
			return true, nil
		}
		select {
		case <-bindCtx.Done():
			return false, fmt.Errorf("%w: scheduler binding ended", ErrC1BindingMismatch)
		case <-ticker.C:
		}
		var current c1Ticket
		if err := s.doJSON(bindCtx, http.MethodGet, s.ticketPath(b, deadline.ScheduleRef), nil, &current); err != nil {
			if errors.Is(err, ErrC1OwnerUnavailable) || errors.Is(err, ErrC1BindingMismatch) {
				s.setReadyFor(b, false)
			}
			return false, err
		}
		if err := validateC1Ticket(current, b, workRef, logicalDuration, workRef); err != nil {
			return false, err
		}
		switch current.State {
		case "PENDING":
			continue
		case "DUE":
			claimed, wait, err := s.claimTicket(bindCtx, b, current.ScheduleRef)
			if err != nil {
				return false, err
			}
			if wait {
				continue
			}
			if claimed.State != "CLAIMED" || claimed.ClaimedBy != b.ConsumerRef {
				return false, fmt.Errorf("%w: deadline claim identity mismatch", ErrC1TicketConflict)
			}
			if err := s.completeTicket(bindCtx, b, current.ScheduleRef); err != nil {
				return false, err
			}
			return terminal(), nil
		case "CLAIMED":
			if current.ClaimedBy != b.ConsumerRef {
				return false, fmt.Errorf("%w: deadline claimed by another consumer", ErrC1TicketConflict)
			}
			if err := s.completeTicket(bindCtx, b, current.ScheduleRef); err != nil {
				return false, err
			}
			return terminal(), nil
		case "COMPLETED":
			if current.ClaimedBy != b.ConsumerRef {
				return false, fmt.Errorf("%w: deadline completed by another consumer", ErrC1TicketConflict)
			}
			return terminal(), nil
		case "CANCELLED":
			return false, fmt.Errorf("%w: deadline ticket cancelled", ErrC1TicketConflict)
		default:
			return false, fmt.Errorf("%w: unsupported ticket state %q", ErrC1TicketConflict, current.State)
		}
	}
}

func (s *HTTPScheduler) awaitAndExecute(ctx context.Context, b Context, scheduleRef string, work scheduler.Work) {
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		var current c1Ticket
		if err := s.doJSON(ctx, http.MethodGet, s.ticketPath(b, scheduleRef), nil, &current); err != nil {
			continue
		}
		if err := validateC1Ticket(current, b, work.WorkRef, work.DelayToken, work.CausalRef); err != nil {
			return
		}
		switch current.State {
		case "PENDING":
			continue
		case "DUE":
			claimed, wait, err := s.claimTicket(ctx, b, scheduleRef)
			if err != nil {
				return
			}
			if wait {
				continue
			}
			if claimed.State != "CLAIMED" || claimed.ClaimedBy != b.ConsumerRef {
				return
			}
			work.Run()
			_ = s.completeTicket(ctx, b, scheduleRef)
			return
		case "CLAIMED":
			// Never replay local side effects merely because a prior claim is visible.
			// A CLAIMED ticket after process-local ambiguity requires higher-level
			// reconciliation; first-slice restart restoration is intentionally absent.
			return
		case "COMPLETED", "CANCELLED":
			return
		default:
			return
		}
	}
}

func (s *HTTPScheduler) claimTicket(ctx context.Context, b Context, scheduleRef string) (c1Ticket, bool, error) {
	req := c1ClaimRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
		ConsumerRef:           b.ConsumerRef,
	}
	var claimed c1Ticket
	err := s.idempotentJSON(ctx, http.MethodPost, s.claimPath(b.EnvironmentRef, scheduleRef), req, &claimed)
	if err != nil {
		var ownerErr *c1HTTPError
		if errors.As(err, &ownerErr) && (ownerErr.Code == "SCHEDULER_CLAIM_ORDER" || ownerErr.Code == "SCHEDULER_TICKET_NOT_DUE") {
			return c1Ticket{}, true, nil
		}
		return c1Ticket{}, false, err
	}
	return claimed, false, nil
}

func (s *HTTPScheduler) completeTicket(ctx context.Context, b Context, scheduleRef string) error {
	req := c1ClaimRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
		ConsumerRef:           b.ConsumerRef,
	}
	var completed c1Ticket
	if err := s.idempotentJSON(ctx, http.MethodPost, s.completePath(b.EnvironmentRef, scheduleRef), req, &completed); err != nil {
		return err
	}
	if completed.State != "COMPLETED" || completed.ClaimedBy != b.ConsumerRef {
		return fmt.Errorf("%w: complete response identity mismatch", ErrC1TicketConflict)
	}
	return nil
}

func (s *HTTPScheduler) cancelTicket(ctx context.Context, b Context, scheduleRef string) error {
	req := c1ScopeRequest{
		EnvironmentRef:        b.EnvironmentRef,
		EnvironmentGeneration: b.EnvironmentGeneration,
		SchedulerBindingRef:   b.SchedulerBindingRef,
	}
	var cancelled c1Ticket
	if err := s.idempotentJSON(ctx, http.MethodPost, s.cancelPath(b.EnvironmentRef, scheduleRef), req, &cancelled); err != nil {
		var ownerErr *c1HTTPError
		if errors.As(err, &ownerErr) && ownerErr.Code == "SCHEDULER_CANCEL_CONFLICT" {
			return nil
		}
		return err
	}
	if cancelled.State != "CANCELLED" {
		return fmt.Errorf("%w: cancel response state %q", ErrC1TicketConflict, cancelled.State)
	}
	return nil
}

func (s *HTTPScheduler) snapshot(generation string) (Context, context.Context, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.bound || s.bindCtx == nil {
		return Context{}, nil, fmt.Errorf("%w: scheduler is not bound", ErrC1BindingMismatch)
	}
	if generation != "" && generation != s.binding.WorldGeneration {
		return Context{}, nil, fmt.Errorf("%w: work world generation mismatch", ErrC1BindingMismatch)
	}
	return s.binding, s.bindCtx, nil
}

func validateC1Ticket(t c1Ticket, b Context, workRef, duration, causalRef string) error {
	if t.ContractVersion != c1ContractVersion || t.ScheduleRef == "" ||
		t.WorkRef != workRef || t.EnvironmentRef != b.EnvironmentRef ||
		t.EnvironmentGeneration != b.EnvironmentGeneration ||
		t.SchedulerBindingRef != b.SchedulerBindingRef ||
		t.LogicalDuration != duration || t.CausalRef != strings.TrimSpace(causalRef) ||
		t.DueLogicalTime == "" || t.ScheduleSequence == "" {
		return fmt.Errorf("%w: owner ticket identity mismatch", ErrC1TicketConflict)
	}
	switch t.State {
	case "PENDING", "DUE", "CLAIMED", "COMPLETED", "CANCELLED":
	default:
		return fmt.Errorf("%w: unsupported ticket state %q", ErrC1TicketConflict, t.State)
	}
	if (t.State == "CLAIMED" || t.State == "COMPLETED") && t.ClaimedBy == "" {
		return fmt.Errorf("%w: claimed/completed ticket missing claimedBy", ErrC1TicketConflict)
	}
	if t.State != "CLAIMED" && t.State != "COMPLETED" && t.ClaimedBy != "" {
		return fmt.Errorf("%w: unclaimed ticket carries claimedBy", ErrC1TicketConflict)
	}
	return nil
}

func (s *HTTPScheduler) bindingPath(environmentRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler-binding"
}
func (s *HTTPScheduler) scheduleCollectionPath(environmentRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler/schedules"
}
func (s *HTTPScheduler) ticketPath(b Context, scheduleRef string) string {
	q := url.Values{}
	q.Set("environmentGeneration", b.EnvironmentGeneration)
	q.Set("schedulerBindingRef", b.SchedulerBindingRef)
	return "/api/v1/environments/" + url.PathEscape(b.EnvironmentRef) + "/scheduler/schedules/" + url.PathEscape(scheduleRef) + "?" + q.Encode()
}
func (s *HTTPScheduler) claimPath(environmentRef, scheduleRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler/schedules/" + url.PathEscape(scheduleRef) + "/claim"
}
func (s *HTTPScheduler) completePath(environmentRef, scheduleRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler/schedules/" + url.PathEscape(scheduleRef) + "/complete"
}
func (s *HTTPScheduler) cancelPath(environmentRef, scheduleRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler/schedules/" + url.PathEscape(scheduleRef) + "/cancel"
}
func (s *HTTPScheduler) advancePath(environmentRef string) string {
	return "/api/v1/environments/" + url.PathEscape(environmentRef) + "/scheduler/advance"
}

func (s *HTTPScheduler) idempotentJSON(ctx context.Context, method, path string, requestBody, responseBody any) error {
	err := s.doJSON(ctx, method, path, requestBody, responseBody)
	if !errors.Is(err, ErrC1OwnerUnavailable) {
		return err
	}
	return s.doJSON(ctx, method, path, requestBody, responseBody)
}

func (s *HTTPScheduler) doJSON(ctx context.Context, method, path string, requestBody, responseBody any) error {
	var body io.Reader
	if requestBody != nil {
		raw, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, body)
	if err != nil {
		return err
	}
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrC1OwnerUnavailable, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: read response: %v", ErrC1OwnerUnavailable, err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		ownerErr := &c1HTTPError{Status: res.StatusCode}
		var envelope c1ErrorEnvelope
		if len(raw) != 0 && strictDecodeJSON(raw, &envelope) == nil {
			ownerErr.Code = envelope.Error.Code
			ownerErr.Message = envelope.Error.Message
		}
		switch ownerErr.Code {
		case "SCHEDULER_STALE_BINDING", "ENVIRONMENT_CLOSED":
			return fmt.Errorf("%w: %w", ErrC1BindingMismatch, ownerErr)
		}
		if res.StatusCode == http.StatusNotFound || res.StatusCode >= 500 {
			return fmt.Errorf("%w: %w", ErrC1OwnerUnavailable, ownerErr)
		}
		return ownerErr
	}
	if responseBody == nil {
		return nil
	}
	if err := strictDecodeJSON(raw, responseBody); err != nil {
		return fmt.Errorf("%w: decode owner response: %v", ErrC1OwnerUnavailable, err)
	}
	return nil
}

func validateC1OwnerOrigin(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("expected absolute http(s) origin")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("credentials/path/query/fragment are not allowed")
	}
	return nil
}

func isC1Digest(v string) bool {
	if len(v) != 71 || !strings.HasPrefix(v, "sha256:") {
		return false
	}
	for _, r := range v[7:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func durationError(token string, err error) error {
	var ownerErr *c1HTTPError
	if errors.As(err, &ownerErr) && ownerErr.Code == "SCHEDULER_INVALID_REQUEST" {
		return &scheduler.UnsupportedDurationError{Token: token}
	}
	return err
}
