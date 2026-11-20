package mockamf

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

var (
	ErrInvalidInput = errors.New("mockamf: invalid input")
	ErrTransport    = errors.New("mockamf: transport failure")
	ErrNotFound     = errors.New("mockamf: not found")
	ErrCorrelation  = errors.New("mockamf: correlation rejected")
	ErrConflict     = errors.New("mockamf: conflict")
	ErrTimeout      = errors.New("mockamf: timeout")
)

// Event is one peer-ledger record. Seq is the deterministic ordering authority;
// At is informational only.
type Event struct {
	Seq    uint64         `json:"seq"`
	At     time.Time      `json:"at"`
	RunID  string         `json:"runId,omitempty"`
	Type   string         `json:"type"`
	SUPI   string         `json:"supi,omitempty"`
	PSI    uint8          `json:"pduSessionId,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
}

// N1N2Event is the accepted Namf N1N2MessageTransfer projection.
type N1N2Event struct {
	ReceivedAt  time.Time `json:"receivedAt"`
	NGAPIEType  string    `json:"ngapIeType"`
	ContentID   string    `json:"contentId"`
	N2Digest    string    `json:"n2Digest,omitempty"`
	UPFAddress  string    `json:"upfAddress,omitempty"`
	UPFTeid     uint32    `json:"upfTeid,omitempty"`
	QosFlowIDs  []uint8   `json:"qosFlowIds,omitempty"`
	FailureURI  string    `json:"n1n2FailureTxfNotifUri,omitempty"`
	Disposition string    `json:"disposition"`
}

// Session is Mock AMF-local protocol state. It is never authoritative SMF state.
type Session struct {
	Key            string     `json:"key"`
	RunID          string     `json:"runId"`
	Generation     uint64     `json:"generation"`
	SUPI           string     `json:"supi"`
	PSI            uint8      `json:"pduSessionId"`
	State          string     `json:"state"`
	LogicalURI     string     `json:"logicalSmContextUri,omitempty"`
	EffectiveURI   string     `json:"effectiveRequestUri,omitempty"`
	CreateStatus   int        `json:"createStatus,omitempty"`
	N1N2           *N1N2Event `json:"n1n2,omitempty"`
	N1N2Duplicates int        `json:"n1n2Duplicates"`
	UpdateStatus   int        `json:"updateStatus,omitempty"`
	ReleaseStatus  int        `json:"releaseStatus,omitempty"`
}

// Peer is the standalone Mock AMF SBI test peer.
type Peer struct {
	cfg    Config
	client *http.Client
	logger *log.Logger

	mu         sync.Mutex
	generation uint64
	sessions   map[string]*Session
	tombstones map[string]uint64
	events     []Event
	seq        uint64
	waiters    map[string]chan struct{}
	early      map[string][]*N1N2Event
}

// NewPeer creates a peer. The caller owns process lifecycle.
func NewPeer(cfg Config, logger *log.Logger) *Peer {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Peer{
		cfg:        cfg,
		client:     NewH2CClient(),
		logger:     logger,
		sessions:   map[string]*Session{},
		tombstones: map[string]uint64{},
		waiters:    map[string]chan struct{}{},
		early:      map[string][]*N1N2Event{},
	}
}

func sessionKey(supi string, psi uint8) string {
	return fmt.Sprintf("%s/%d", supi, psi)
}

func (p *Peer) now() time.Time { return time.Now().UTC() }

func (p *Peer) event(ev Event) {
	ev.Seq = p.seq
	p.seq++
	ev.At = p.now()
	if ev.RunID == "" {
		ev.RunID = p.runIDLocked()
	}
	if len(p.events) >= p.cfg.MaxEvents {
		copy(p.events, p.events[1:])
		p.events = p.events[:len(p.events)-1]
	}
	p.events = append(p.events, ev)
}

func (p *Peer) runIDLocked() string {
	if p.cfg.Scenario != nil {
		return p.cfg.Scenario.RunID
	}
	return ""
}

// Events returns a copy of the peer ledger.
func (p *Peer) Events() []Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Event, len(p.events))
	copy(out, p.events)
	return out
}

// Sessions returns a copy of the local session projection.
func (p *Peer) Sessions() []Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Session, 0, len(p.sessions))
	for _, s := range p.sessions {
		out = append(out, *s)
	}
	return out
}

// Handler returns the h2c SBI + test-control handler.
func (p *Peer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages", p.handleNamfN1N2)
	mux.HandleFunc("POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages/failures", p.handleNamfFailureNotify)
	mux.HandleFunc("POST /namf-callback/v1/{supi}/sm-context-status/{psi}", p.handleSMContextStatus)
	mux.HandleFunc("GET /mock-amf/v1/healthz", p.handleHealth)
	mux.HandleFunc("GET /mock-amf/v1/events", p.handleEvents)
	mux.HandleFunc("GET /mock-amf/v1/sessions", p.handleSessions)
	mux.HandleFunc("POST /mock-amf/v1/reset", p.handleReset)
	// Keep unmatched requests observable. A missing route must be distinguishable
	// from a matched SBI route that rejected its request body.
	mux.HandleFunc("/", p.handleUnmatched)
	return mux
}

func (p *Peer) handleUnmatched(w http.ResponseWriter, r *http.Request) {
	p.record(Event{Type: "sbi.unmatched_request", Detail: map[string]any{
		"method":      r.Method,
		"path":        safeRequestPath(r.URL.Path),
		"contentType": r.Header.Get("Content-Type"),
	}})
	http.NotFound(w, r)
}

func safeRequestPath(path string) string {
	for _, prefix := range []string{
		"/namf-comm/v1/ue-contexts/",
		"/namf-callback/v1/",
	} {
		if strings.HasPrefix(path, prefix) {
			rest := strings.TrimPrefix(path, prefix)
			if slash := strings.IndexByte(rest, '/'); slash >= 0 {
				return prefix + "{id}" + rest[slash:]
			}
			return prefix + "{id}"
		}
	}
	return path
}

func (p *Peer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "generation": p.currentGeneration()})
}

func (p *Peer) currentGeneration() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.generation
}

func (p *Peer) handleEvents(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"events": p.Events()})
}

func (p *Peer) handleSessions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sessions": p.Sessions()})
}

func (p *Peer) handleReset(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	p.generation++
	gen := p.generation
	for key, s := range p.sessions {
		p.tombstones[key] = s.Generation
		delete(p.sessions, key)
	}
	p.early = map[string][]*N1N2Event{}
	p.event(Event{Type: "peer.reset", Detail: map[string]any{"generation": gen}})
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"generation": gen})
}

type namfTransferBody struct {
	N2InfoContainer *struct {
		N2InformationClass string `json:"n2InformationClass"`
		SMInfo             *struct {
			PDUSessionID  uint8 `json:"pduSessionId"`
			N2InfoContent *struct {
				NGAPIEType string `json:"ngapIeType"`
				NGAPData   *struct {
					ContentID string `json:"contentId"`
				} `json:"ngapData"`
			} `json:"n2InfoContent"`
			N1InfoContent *struct {
				ContentID string `json:"contentId"`
			} `json:"n1InfoContent"`
		} `json:"smInfo"`
	} `json:"n2InfoContainer"`
	N1N2FailureTxfNotifURI string `json:"n1n2FailureTxfNotifURI"`
	PDUSessionID           uint8  `json:"pduSessionId"`
}

func (p *Peer) handleNamfN1N2(w http.ResponseWriter, r *http.Request) {
	rawUEContextID := r.PathValue("ueContextId")
	contentType := r.Header.Get("Content-Type")
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(p.cfg.MaxBodyBytes)+1))
	if err != nil {
		p.rejectNamfN1N2(w, rawUEContextID, 0, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if len(body) > p.cfg.MaxBodyBytes {
		p.rejectNamfN1N2(w, rawUEContextID, 0, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "request body exceeds limit")
		return
	}
	ueContextID, err := url.PathUnescape(rawUEContextID)
	if err != nil || ueContextID == "" {
		p.rejectNamfN1N2(w, rawUEContextID, 0, http.StatusBadRequest, "INVALID_REQUEST", "invalid ueContextId")
		return
	}
	bodyDigest := sha256.Sum256(body)
	p.record(Event{Type: "namf.n1n2.request_received", SUPI: ueContextID, Detail: map[string]any{
		"method": r.Method, "route": r.Pattern, "contentType": contentType,
		"bodyBytes": len(body), "bodySha256": hex.EncodeToString(bodyDigest[:]),
	}})

	jsonBody := body
	var binary []byte
	var binaryContentID string
	var parts []Part
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		var err error
		parts, err = ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
		if err != nil {
			p.rejectNamfN1N2(w, ueContextID, 0, http.StatusBadRequest, "INVALID_MULTIPART", err.Error())
			return
		}
		jsonBody = nil
		for _, part := range parts {
			if jsonBody == nil && strings.HasPrefix(strings.ToLower(part.ContentType), "application/json") {
				jsonBody = part.Data
			}
		}
		if jsonBody == nil {
			p.rejectNamfN1N2(w, ueContextID, 0, http.StatusBadRequest, "INVALID_MULTIPART", "missing JSON root part")
			return
		}
	}
	var msg namfTransferBody
	if err := json.Unmarshal(jsonBody, &msg); err != nil {
		p.rejectNamfN1N2(w, ueContextID, 0, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	psi := msg.PDUSessionID
	var ngapType, contentID string
	if msg.N2InfoContainer != nil && msg.N2InfoContainer.SMInfo != nil {
		sm := msg.N2InfoContainer.SMInfo
		if psi == 0 {
			psi = sm.PDUSessionID
		}
		if sm.N2InfoContent != nil {
			ngapType = sm.N2InfoContent.NGAPIEType
			if sm.N2InfoContent.NGAPData != nil {
				contentID = sm.N2InfoContent.NGAPData.ContentID
			}
		}
	}
	if psi == 0 {
		p.rejectNamfN1N2(w, ueContextID, 0, http.StatusBadRequest, "INVALID_REQUEST", "pduSessionId is required")
		return
	}
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		for _, part := range parts {
			if contentID != "" && part.ContentID == contentID {
				binary = part.Data
				binaryContentID = part.ContentID
				break
			}
		}
		if len(binary) == 0 {
			p.rejectNamfN1N2(w, ueContextID, psi, http.StatusBadRequest, "INVALID_MULTIPART", "n2InfoContent.ngapData.contentId not present")
			return
		}
	}

	ev := &N1N2Event{
		ReceivedAt: p.now(),
		NGAPIEType: ngapType,
		ContentID:  binaryContentID,
		FailureURI: msg.N1N2FailureTxfNotifURI,
	}
	if len(binary) > 0 {
		sum := sha256.Sum256(binary)
		ev.N2Digest = "sha256:" + hex.EncodeToString(sum[:])
		switch ngapType {
		case "PDU_RES_SETUP_REQ":
			req, err := n2transfer.DecodeSetupRequestTransfer(binary)
			if err != nil {
				p.rejectNamfN1N2(w, ueContextID, psi, http.StatusBadRequest, "INVALID_N2_TRANSFER", err.Error())
				return
			}
			ev.UPFAddress = req.UPFAddress.String()
			ev.UPFTeid = req.UPFTeid
			ev.QosFlowIDs = req.QosFlowIDs
		default:
			p.rejectNamfN1N2(w, ueContextID, psi, http.StatusBadRequest, "UNSUPPORTED_N2_INFO", "unsupported ngapIeType "+ngapType)
			return
		}
	}

	if err := p.acceptN1N2(ueContextID, psi, ev); err != nil {
		status := http.StatusNotFound
		cause := "SESSION_NOT_FOUND"
		if errors.Is(err, ErrCorrelation) {
			status, cause = http.StatusGone, "STALE_CORRELATION_REJECTED"
		} else if errors.Is(err, ErrConflict) {
			status, cause = http.StatusConflict, "SESSION_CORRELATION_CONFLICT"
		}
		p.rejectNamfN1N2(w, ueContextID, psi, status, cause, err.Error())
		return
	}
	p.record(Event{Type: "namf.n1n2.accepted", SUPI: ueContextID, PSI: psi, Detail: map[string]any{
		"status": http.StatusOK, "ngapIeType": ev.NGAPIEType, "contentId": ev.ContentID,
	}})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ACCEPTED"})
}

func (p *Peer) rejectNamfN1N2(w http.ResponseWriter, supi string, psi uint8, status int, cause, detail string) {
	p.record(Event{Type: "namf.n1n2.rejected", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": status, "cause": cause, "detail": detail,
	}})
	writeProblem(w, status, cause, detail)
}

func (p *Peer) acceptN1N2(supi string, psi uint8, ev *N1N2Event) error {
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[key]
	if !ok {
		if gen, tomb := p.tombstones[key]; tomb {
			p.event(Event{Type: "namf.n1n2.stale", SUPI: supi, PSI: psi, Detail: map[string]any{"oldGeneration": gen}})
			return fmt.Errorf("%w: %s belongs to an old generation", ErrCorrelation, key)
		}
		if len(p.early[key]) >= 8 {
			p.event(Event{Type: "namf.n1n2.early_overflow", SUPI: supi, PSI: psi})
			return fmt.Errorf("%w: too many unmatched callbacks for %s", ErrConflict, key)
		}
		p.early[key] = append(p.early[key], ev)
		p.event(Event{Type: "namf.n1n2.buffered", SUPI: supi, PSI: psi, Detail: map[string]any{"ngapIeType": ev.NGAPIEType}})
		return nil
	}
	if s.N1N2 != nil {
		s.N1N2Duplicates++
		p.event(Event{Type: "namf.n1n2.duplicate", SUPI: supi, PSI: psi, Detail: map[string]any{"duplicates": s.N1N2Duplicates}})
		p.signalLocked(key)
		return nil
	}
	ev.Disposition = "CONSUMED"
	s.N1N2 = ev
	s.State = "N1N2_RECEIVED"
	p.event(Event{Type: "namf.n1n2.received", SUPI: supi, PSI: psi, Detail: map[string]any{
		"ngapIeType": ev.NGAPIEType, "n2Digest": ev.N2Digest, "upfTeid": ev.UPFTeid,
		"qosFlowIds": ev.QosFlowIDs, "contentId": ev.ContentID,
	}})
	p.signalLocked(key)
	return nil
}

func (p *Peer) signalLocked(key string) {
	if ch, ok := p.waiters[key]; ok {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// BindCreate associates an SM Context Location with a session after Create.
func (p *Peer) BindCreate(runID, supi string, psi uint8, status int, location string) (*Session, error) {
	if supi == "" || psi < 1 || location == "" {
		return nil, fmt.Errorf("%w: supi, pduSessionId and Location are required", ErrInvalidInput)
	}
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.sessions[key]; exists {
		return nil, fmt.Errorf("%w: session %s already bound", ErrConflict, key)
	}
	p.generation++
	gen := p.generation
	delete(p.tombstones, key)
	s := &Session{
		Key: key, RunID: runID, Generation: gen, SUPI: supi, PSI: psi,
		State: "SM_CONTEXT_BOUND", LogicalURI: location, CreateStatus: status,
	}
	p.sessions[key] = s
	if buffered := p.early[key]; len(buffered) > 0 {
		first := buffered[0]
		first.Disposition = "CONSUMED_AFTER_BUFFER"
		s.N1N2 = first
		s.State = "N1N2_RECEIVED"
		s.N1N2Duplicates = len(buffered) - 1
		delete(p.early, key)
		p.event(Event{Type: "namf.n1n2.attached_from_buffer", SUPI: supi, PSI: psi, Detail: map[string]any{"buffered": len(buffered)}})
	}
	p.event(Event{Type: "nsmf.create.bound", SUPI: supi, PSI: psi, Detail: map[string]any{"status": status, "location": location, "generation": gen}})
	return s, nil
}

// Session returns a copy by key.
func (p *Peer) Session(supi string, psi uint8) (Session, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return Session{}, false
	}
	return *s, true
}

// WaitForN1N2 waits until the session has a consumed N1N2 event. It returns the
// existing event immediately when one already arrived.
func (p *Peer) WaitForN1N2(ctx context.Context, supi string, psi uint8, timeout time.Duration) (N1N2Event, error) {
	key := sessionKey(supi, psi)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		p.mu.Lock()
		if s, ok := p.sessions[key]; ok && s.N1N2 != nil {
			ev := *s.N1N2
			p.mu.Unlock()
			return ev, nil
		}
		ch, ok := p.waiters[key]
		if !ok {
			ch = make(chan struct{}, 1)
			p.waiters[key] = ch
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return N1N2Event{}, ctx.Err()
		case <-deadline.C:
			return N1N2Event{}, fmt.Errorf("%w: waiting for N1N2 for %s", ErrTimeout, key)
		case <-ch:
		}
	}
}

// SetEffectiveURI records the routing result for evidence.
func (p *Peer) SetEffectiveURI(supi string, psi uint8, effective string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[sessionKey(supi, psi)]; ok {
		s.EffectiveURI = effective
		p.event(Event{Type: "nsmf.routing.bound", SUPI: supi, PSI: psi, Detail: map[string]any{
			"logicalSmContextUri": s.LogicalURI, "effectiveRequestUri": effective, "routingProfile": p.cfg.Routing,
		}})
	}
}

// MarkUpdate / MarkRelease update local protocol state and ledger.
func (p *Peer) MarkUpdate(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[sessionKey(supi, psi)]; ok {
		s.UpdateStatus = status
		s.State = "UPDATE_ACKNOWLEDGED"
		p.event(Event{Type: "nsmf.update", SUPI: supi, PSI: psi, Detail: map[string]any{"status": status}})
	}
}

func (p *Peer) MarkRelease(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[sessionKey(supi, psi)]; ok {
		s.ReleaseStatus = status
		s.State = "RELEASE_ACKNOWLEDGED"
		p.event(Event{Type: "nsmf.release", SUPI: supi, PSI: psi, Detail: map[string]any{"status": status}})
	}
}

func (p *Peer) record(ev Event) {
	p.mu.Lock()
	p.event(ev)
	p.mu.Unlock()

	if p.logger != nil && (strings.HasPrefix(ev.Type, "namf.n1n2.") || ev.Type == "sbi.unmatched_request") {
		p.logger.Printf("event=%s supi=%s psi=%d detail=%v", ev.Type, ev.SUPI, ev.PSI, ev.Detail)
	}
}

func (p *Peer) handleSMContextStatus(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(p.cfg.MaxBodyBytes)+1))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	supi, _ := url.PathUnescape(r.PathValue("supi"))
	psiStr := r.PathValue("psi")
	var psi uint8
	if _, err := fmt.Sscanf(psiStr, "%d", &psi); err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid pduSessionId")
		return
	}
	var payload map[string]any
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			writeProblem(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	p.record(Event{Type: "namf.sm_context_status.received", SUPI: supi, PSI: psi, Detail: map[string]any{"status": payload["status"], "bodyPresent": len(body) > 0}})
	w.WriteHeader(http.StatusNoContent)
}

func (p *Peer) handleNamfFailureNotify(w http.ResponseWriter, _ *http.Request) {
	p.record(Event{Type: "namf.failure_notification.received"})
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeProblem(w http.ResponseWriter, status int, cause, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status,
		"cause": cause, "detail": detail,
	})
}

// SendFailureNotification posts a standard N1N2 transfer failure notification
// to the NF-provided URI. The URI host must be allowlisted.
func (p *Peer) SendFailureNotification(ctx context.Context, uri, supi string, psi uint8, cause string) (int, error) {
	if uri == "" {
		return 0, fmt.Errorf("%w: no n1n2FailureTxfNotifURI in the Namf request", ErrInvalidInput)
	}
	if err := p.checkCallbackHost(uri); err != nil {
		return 0, err
	}
	payload := map[string]any{
		"n1n2FailureTxfNotifURI": uri,
		"n2SmInfoType":           "PDU_RES_SETUP_FAIL",
		"cause":                  cause,
		"supi":                   supi,
		"pduSessionId":           psi,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, strings.NewReader(string(raw)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrTransport, err)
	}
	if err := requireHTTP2(resp); err != nil {
		resp.Body.Close()
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, nil
}

func (p *Peer) checkCallbackHost(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("%w: invalid callback URI %q", ErrInvalidInput, raw)
	}
	allowed := map[string]struct{}{}
	for _, h := range p.cfg.AllowedCallbackHosts {
		allowed[h] = struct{}{}
	}
	for _, root := range []string{p.cfg.AMFApiRoot, p.cfg.NsmfApiRoot} {
		if ru, err := url.Parse(root); err == nil {
			allowed[ru.Hostname()] = struct{}{}
		}
	}
	if _, ok := allowed[u.Hostname()]; !ok {
		return fmt.Errorf("%w: callback host %q is not allowlisted", ErrInvalidInput, u.Hostname())
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: callback scheme %q", ErrInvalidInput, u.Scheme)
	}
	return nil
}
