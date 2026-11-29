package mockamf

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidInput = errors.New("mockamf: invalid input")
	ErrTransport    = errors.New("mockamf: transport failure")
	ErrNotFound     = errors.New("mockamf: not found")
	ErrCorrelation  = errors.New("mockamf: correlation rejected")
	ErrConflict     = errors.New("mockamf: conflict")
	ErrTimeout      = errors.New("mockamf: timeout")
	// ErrStaleGeneration reports a wire request retained from an older
	// peer-local generation. The peer refuses to replay it into the current
	// generation instead of letting it mutate new state.
	ErrStaleGeneration = errors.New("mockamf: stale peer-local generation")
)

// Event is one peer-ledger record. Seq is the deterministic ordering authority;
// At is informational only.
type Event struct {
	Seq uint64    `json:"seq"`
	At  time.Time `json:"at"`
	// ScenarioLabel is the scenario's local label. It is not a Host Run
	// identity and must never be emitted as one.
	ScenarioLabel string         `json:"scenarioLabel,omitempty"`
	Type          string         `json:"type"`
	SUPI          string         `json:"supi,omitempty"`
	PSI           uint8          `json:"pduSessionId,omitempty"`
	Detail        map[string]any `json:"detail,omitempty"`
}

// Peer is the standalone Mock AMF SBI test peer.
type Peer struct {
	cfg    Config
	client *http.Client
	logger *log.Logger

	// mu guards every mutable field below. Inbound SBI handlers and concurrently
	// executing `parallel` scenario sub-steps share one Peer, so all
	// session/ledger/waiter access takes this lock. Published N1N2Event,
	// UEModifyRecord and FailureNotificationRecord values are not mutated after
	// they are attached to a session, which keeps snapshot copies safe to read.
	mu             sync.Mutex
	generation     uint64
	txCounter      uint64
	sessions       map[string]*Session
	pending        map[string]*pendingCreate
	tombstones     map[string]tombstone
	tombstoneOrder []string
	events         []Event
	seq            uint64
	waiters        map[string]chan struct{}
	// controlCh is the armed "await-control" scenario barrier. It is nil when
	// no step is waiting for the runner.
	controlCh chan struct{}
	// requestSeq allocates the private, peer-generated X-CA-Request-Id. The
	// sequence is peer-local and never a Host Run identity.
	requestSeq uint64
	// requests is the protocol-identity ledger for UpdateSMContext requests
	// this peer sent. It carries only request identity and peer-local state.
	requests []ProtocolRequestRecord
	// updates stores the exact request per (peer generation, session, logical
	// key) so a retry can reuse the same externalRequestId and body.
	updates map[string]*storedUpdate
	// updateHistory retains retired-generation requests for the explicit
	// stale-generation fixture. It is bounded by maxTombstones.
	updateHistory []*storedUpdate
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
		pending:    map[string]*pendingCreate{},
		tombstones: map[string]tombstone{},
		waiters:    map[string]chan struct{}{},
		updates:    map[string]*storedUpdate{},
	}
}

func (p *Peer) now() time.Time { return time.Now().UTC() }

func (p *Peer) event(ev Event) {
	ev.Seq = p.seq
	p.seq++
	ev.At = p.now()
	if ev.ScenarioLabel == "" {
		ev.ScenarioLabel = p.scenarioLabelLocked()
	}
	if len(p.events) >= p.cfg.MaxEvents {
		copy(p.events, p.events[1:])
		p.events = p.events[:len(p.events)-1]
	}
	p.events = append(p.events, ev)
}

// scenarioLabelLocked is the config scenario's local label. The peer never
// generates, holds or returns a Host Run/responseObligation identity.
func (p *Peer) scenarioLabelLocked() string {
	if p.cfg.Scenario != nil {
		return p.cfg.Scenario.Label()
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
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// routeSpec documents one registered route. It exists so an unmatched request
// can distinguish "unknown path" from "wrong method" without guessing.
type routeSpec struct {
	method  string
	pattern string
}

var registeredRoutes = []routeSpec{
	{http.MethodPost, "/namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages"},
	{http.MethodPost, "/namf-callback/v1/{supi}/sm-context-status/{psi}"},
	{http.MethodGet, "/mock-amf/v1/healthz"},
	{http.MethodGet, "/mock-amf/v1/events"},
	{http.MethodGet, "/mock-amf/v1/sessions"},
	{http.MethodPost, "/mock-amf/v1/reset"},
	{http.MethodPost, "/mock-amf/v1/continue"},
}

// Handler returns the h2c SBI + test-control handler.
func (p *Peer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages", p.handleNamfN1N2)
	mux.HandleFunc("POST /namf-callback/v1/{supi}/sm-context-status/{psi}", p.handleSMContextStatus)
	mux.HandleFunc("GET /mock-amf/v1/healthz", p.handleHealth)
	mux.HandleFunc("GET /mock-amf/v1/events", p.handleEvents)
	mux.HandleFunc("GET /mock-amf/v1/sessions", p.handleSessions)
	mux.HandleFunc("POST /mock-amf/v1/reset", p.handleReset)
	mux.HandleFunc("POST /mock-amf/v1/continue", p.handleContinue)
	// Keep unmatched requests observable. A missing route must be
	// distinguishable from a matched route that rejected its request body.
	mux.HandleFunc("/", p.handleUnmatched)
	return mux
}

func (p *Peer) handleUnmatched(w http.ResponseWriter, r *http.Request) {
	allowed := map[string]struct{}{}
	for _, route := range registeredRoutes {
		if pathMatches(route.pattern, r.URL.Path) {
			allowed[route.method] = struct{}{}
		}
	}
	if len(allowed) > 0 {
		methods := make([]string, 0, len(allowed))
		for m := range allowed {
			methods = append(methods, m)
		}
		sort.Strings(methods)
		w.Header().Set("Allow", strings.Join(methods, ", "))
		p.record(Event{Type: "sbi.method_not_allowed", Detail: map[string]any{
			"method": r.Method, "path": safeRequestPath(r.URL.Path),
			"httpProto": r.Proto, "allow": strings.Join(methods, ","),
		}})
		writeProblem(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED",
			fmt.Sprintf("%s is not allowed on %s", r.Method, safeRequestPath(r.URL.Path)))
		return
	}
	p.record(Event{Type: "sbi.unmatched_request", Detail: map[string]any{
		"method":      r.Method,
		"path":        safeRequestPath(r.URL.Path),
		"httpProto":   r.Proto,
		"contentType": r.Header.Get("Content-Type"),
	}})
	http.NotFound(w, r)
}

// pathMatches reports whether path satisfies a ServeMux-style pattern where
// "{name}" matches exactly one non-empty segment.
func pathMatches(pattern, path string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if strings.HasPrefix(ps[i], "{") && strings.HasSuffix(ps[i], "}") {
			if xs[i] == "" {
				return false
			}
			continue
		}
		if ps[i] != xs[i] {
			return false
		}
	}
	return true
}

// safePathSegments is the closed set of literal path segments that may appear
// in a logged route. Anything else is replaced by "{id}", so an unmatched or
// malformed path can never leak a subscriber identity or an opaque reference.
var safePathSegments = map[string]struct{}{
	"namf-comm":         {},
	"namf-callback":     {},
	"nsmf-pdusession":   {},
	"sm-contexts":       {},
	"n1-n2-messages":    {},
	"sm-context-status": {},
	"n1n2-transfers":    {},
	"subscriptions":     {},
	"mock-amf":          {},
	"v1":                {},
	"healthz":           {},
	"events":            {},
	"sessions":          {},
	"reset":             {},
	"modify":            {},
	"release":           {},
	"ue-contexts":       {},
	"continue":          {},
}

func safeRequestPath(path string) string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return "/"
	}
	segments := strings.Split(trimmed, "/")
	out := make([]string, len(segments))
	for i, segment := range segments {
		if _, ok := safePathSegments[strings.ToLower(segment)]; ok {
			out[i] = segment
			continue
		}
		out[i] = "{id}"
	}
	return "/" + strings.Join(out, "/")
}

func (p *Peer) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "peerLocalGeneration": p.currentGeneration()})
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

// resetRequest is the test-control reset body. reuseKeys is only safe when the
// caller has rotated or drained the externally reachable listener: two
// indistinguishable wire requests from different epochs cannot be separated by
// local metadata alone.
type resetRequest struct {
	ReuseKeys bool `json:"reuseKeys"`
}

func (p *Peer) handleReset(w http.ResponseWriter, r *http.Request) {
	var req resetRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", "reading body failed")
		return
	}
	if len(body) > 0 {
		if err := decodeStrictJSON(body, &req); err != nil {
			writeProblem(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
	}
	p.mu.Lock()
	gen := p.resetLocked()
	reused := 0
	if req.ReuseKeys {
		reused = len(p.tombstones)
		p.tombstones = map[string]tombstone{}
		p.tombstoneOrder = nil
	}
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"peerLocalGeneration": gen, "reusedKeys": reused})
}

func (p *Peer) handleContinue(w http.ResponseWriter, _ *http.Request) {
	if err := p.ContinueControl(); err != nil {
		writeProblem(w, http.StatusConflict, "NO_SCENARIO_BARRIER", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"continued": true})
}

// record appends one ledger event and emits a redacted log line. The ledger is
// test evidence; the log is operator-facing and must never carry a full SUPI,
// raw NAS/N2 octets, request bodies or unfiltered URLs.
func (p *Peer) record(ev Event) {
	p.mu.Lock()
	p.event(ev)
	p.mu.Unlock()

	if p.logger == nil || !logEvent(ev.Type) {
		return
	}
	p.logger.Printf("event=%s supi=%s psi=%d %s", ev.Type, hashIdentifier(ev.SUPI), ev.PSI, safeLogDetail(ev.Detail))
}

func logEvent(eventType string) bool {
	return strings.HasPrefix(eventType, "namf.") ||
		strings.HasPrefix(eventType, "sbi.") ||
		eventType == "peer.reset"
}
