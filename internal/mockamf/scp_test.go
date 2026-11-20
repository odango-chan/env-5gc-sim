package mockamf

import (
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// scpProxy is a minimal SCP stand-in for indirect communication. Like the real
// OpenAMSM SCP it:
//   - requires a User-Agent that starts with a known NF type, because that is
//     how it attributes an indirectly communicated request to a requester;
//   - forwards to the 3gpp-Sbi-Target-ApiRoot target without consulting the NRF
//     when that header is present;
//   - relays the target's status, headers and body back to the original
//     requester unchanged.
//
// It deliberately fails the request the same way the real SCP does (HTTP 500
// "server callback error") when the User-Agent is missing or unusable, so a
// regression in the peer's header handling cannot pass silently.
type scpProxy struct {
	t      *testing.T
	client *http.Client

	mu        sync.Mutex
	forwarded []scpForward
}

type scpForward struct {
	Method      string
	Path        string
	UserAgent   string
	TargetRoot  string
	ContentType string
}

func newSCPProxy(t *testing.T) *scpProxy {
	return &scpProxy{t: t, client: NewH2CClient()}
}

func (s *scpProxy) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgent := r.Header.Get("User-Agent")
		target := r.Header.Get(sbiTargetAPIRootHeader)
		nfType, _, _ := strings.Cut(userAgent, "-")
		if nfType == "" || target == "" {
			s.t.Logf("SCP rejected %s %s: userAgent=%q targetApiRoot=%q", r.Method, r.URL.Path, userAgent, target)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"title":"server callback error","status":500}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		req, err := http.NewRequestWithContext(r.Context(), r.Method,
			strings.TrimRight(target, "/")+r.URL.Path, strings.NewReader(string(body)))
		if err != nil {
			s.t.Errorf("SCP forward request: %v", err)
			http.Error(w, "bad forward", http.StatusInternalServerError)
			return
		}
		for _, h := range []string{"Content-Type", "Accept"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		req.Header.Set("User-Agent", userAgent)
		// The real SCP re-sets 3gpp-Sbi-Target-ApiRoot on the forwarded
		// request (src/scp/sbi-path.c::send_request); the facade ignores it.
		req.Header.Set(sbiTargetAPIRootHeader, target)

		s.mu.Lock()
		s.forwarded = append(s.forwarded, scpForward{
			Method: r.Method, Path: r.URL.Path, UserAgent: userAgent, TargetRoot: target,
			ContentType: r.Header.Get("Content-Type"),
		})
		s.mu.Unlock()

		resp, err := s.client.Do(req)
		if err != nil {
			s.t.Errorf("SCP forward do: %v", err)
			http.Error(w, "forward failed", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(respBody)
	})
}

func (s *scpProxy) snapshot() []scpForward {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]scpForward(nil), s.forwarded...)
}

// TestIndirectCommunicationThroughSCP proves the target D3 topology at the
// peer's protocol boundary: Create and Update are addressed to an SCP, the SCP
// forwards them to the configured Nsmf facade only because the peer supplied
// the TS 29.500 User-Agent and 3gpp-Sbi-Target-ApiRoot headers, and the
// facade's response (including the SM Context Location) reaches the peer
// unchanged.
func TestIndirectCommunicationThroughSCP(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, stopSMF := startH2CServer(t, smf.handler())
	defer stopSMF()
	smf.selfURL = smfURL

	scp := newSCPProxy(t)
	scpURL, stopSCP := startH2CServer(t, scp.handler())
	defer stopSCP()

	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot:       "http://127.0.0.1:0",
		NsmfApiRoot:      scpURL,
		Routing:          RoutingOpenAMSMStepOverride,
		SBITargetAPIRoot: smfURL,
		UserAgent:        "AMF-mockamf-test",
	})
	defer closePeer()
	smf.peerURL = peerURL

	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0})
	res, err := p.RunScenario(t.Context(), sc)
	if err != nil {
		t.Fatalf("scenario: %v", err)
	}
	if res.Status != "PASS" {
		t.Fatalf("scenario status = %s steps=%+v", res.Status, res.Steps)
	}

	creates, updates, releases := smf.snapshot()
	if creates != 1 || updates != 1 || releases != 1 {
		t.Fatalf("facade saw creates=%d updates=%d releases=%d, want 1/1/1", creates, updates, releases)
	}
	if smf.createUserAgent != "AMF-mockamf-test" || smf.updateUserAgent != "AMF-mockamf-test" {
		t.Fatalf("facade User-Agent create=%q update=%q", smf.createUserAgent, smf.updateUserAgent)
	}
	if smf.createTargetAPIRoot != smfURL || smf.updateTargetAPIRoot != smfURL {
		t.Fatalf("facade target apiRoot create=%q update=%q, want %q",
			smf.createTargetAPIRoot, smf.updateTargetAPIRoot, smfURL)
	}

	forwarded := scp.snapshot()
	if len(forwarded) != 3 {
		t.Fatalf("SCP forwarded %d requests, want 3 (Create, Update, Release): %+v", len(forwarded), forwarded)
	}
	if forwarded[0].Path != "/nsmf-pdusession/v1/sm-contexts" {
		t.Fatalf("first forwarded path = %q", forwarded[0].Path)
	}
	if !strings.HasSuffix(forwarded[1].Path, "/modify") {
		t.Fatalf("second forwarded path = %q, want the SM Context modify path", forwarded[1].Path)
	}
	if !strings.HasSuffix(forwarded[2].Path, "/sm-contexts/ref-1/release") {
		t.Fatalf("third forwarded path = %q, want the SM Context release path", forwarded[2].Path)
	}
	if forwarded[2].ContentType != releaseContentType {
		t.Fatalf("forwarded release Content-Type = %q, want %q", forwarded[2].ContentType, releaseContentType)
	}
	releaseTarget, releaseCT, _, releaseBody := smf.lastRelease()
	if !strings.HasSuffix(releaseTarget, "/sm-contexts/ref-1/release") {
		t.Fatalf("facade received release target = %q", releaseTarget)
	}
	if releaseCT != releaseContentType || string(releaseBody) != releaseEmptyBody {
		t.Fatalf("facade received release body = %q (%s)", releaseBody, releaseCT)
	}
	if smf.releaseUserAgent != "AMF-mockamf-test" {
		t.Fatalf("facade release User-Agent = %q", smf.releaseUserAgent)
	}
	for i, f := range forwarded {
		if f.TargetRoot != smfURL {
			t.Fatalf("forwarded[%d] target = %q, want %q", i, f.TargetRoot, smfURL)
		}
		if nfType, _, _ := strings.Cut(f.UserAgent, "-"); nfType != "AMF" {
			t.Fatalf("forwarded[%d] User-Agent = %q, want an AMF NF-type prefix", i, f.UserAgent)
		}
	}

	// The peer must keep the facade's real SM Context Location as the logical
	// URI while sending follow-ups to the SCP (agent_step_override).
	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session not bound")
	}
	if !strings.HasPrefix(sess.LogicalURI, smfURL+"/nsmf-pdusession/v1/sm-contexts/") {
		t.Fatalf("logicalSmContextUri = %q, want the facade Location", sess.LogicalURI)
	}
	if !strings.HasPrefix(sess.EffectiveURI, scpURL+"/nsmf-pdusession/v1/sm-contexts/") {
		t.Fatalf("effectiveRequestUri = %q, want the SCP apiRoot", sess.EffectiveURI)
	}

	var routingDetail map[string]any
	var updateDetail map[string]any
	var createDetail map[string]any
	for _, ev := range res.Events {
		switch ev.Type {
		case "nsmf.routing.bound":
			routingDetail = ev.Detail
		case "nsmf.update":
			updateDetail = ev.Detail
		case "nsmf.create.bound":
			createDetail = ev.Detail
		}
	}
	if createDetail == nil {
		t.Fatal("no nsmf.create.bound event recorded")
	}
	// The Create request bytes must be the ones the facade received, and the
	// N1 part must be the generated 5GSM message, not a reconstruction.
	if createDetail["createRequestHex"] != hex.EncodeToString(smf.createRaw) {
		t.Fatal("create ledger hex does not match the bytes the facade received")
	}
	if createDetail["createRequestDigest"] != sha256Hex(smf.createRaw) {
		t.Fatalf("create ledger digest = %v, want %s", createDetail["createRequestDigest"], sha256Hex(smf.createRaw))
	}
	if createDetail["createRequestBytes"] != len(smf.createRaw) {
		t.Fatalf("create ledger bytes = %v, want %d", createDetail["createRequestBytes"], len(smf.createRaw))
	}
	if createDetail["createN1Digest"] != sha256Hex(smf.createN1) {
		t.Fatal("create ledger N1 digest does not match the N1 the facade received")
	}
	if createDetail["createRoutingProfile"] != RoutingOpenAMSMStepOverride {
		t.Fatalf("create routing profile = %v", createDetail["createRoutingProfile"])
	}
	if routingDetail == nil {
		t.Fatal("no nsmf.routing.bound event recorded")
	}
	if routingDetail["sbiTargetApiRoot"] != smfURL {
		t.Fatalf("routing event sbiTargetApiRoot = %v, want %q", routingDetail["sbiTargetApiRoot"], smfURL)
	}
	if routingDetail["indirectCommunication"] != true {
		t.Fatalf("routing event indirectCommunication = %v, want true", routingDetail["indirectCommunication"])
	}
	if updateDetail == nil {
		t.Fatal("no nsmf.update event recorded")
	}
	// The ledger must pin the exact Setup Response bytes the facade received,
	// not a reconstruction, so the acceptance artifact can be tied to a digest.
	if updateDetail["n2SetupResponseDigest"] != sha256Hex(smf.updateN2) {
		t.Fatalf("ledger digest = %v, want %s", updateDetail["n2SetupResponseDigest"], sha256Hex(smf.updateN2))
	}
	if updateDetail["n2SetupResponseHex"] != hex.EncodeToString(smf.updateN2) {
		t.Fatalf("ledger hex does not match the bytes the facade received")
	}
	if updateDetail["ranN3Address"] != "10.10.0.8" || updateDetail["ranN3Teid"] != uint32(1001) {
		t.Fatalf("ledger RAN identity = %v/%v", updateDetail["ranN3Address"], updateDetail["ranN3Teid"])
	}
	if updateDetail["updateSmContextRequest"] != "PDU_RES_SETUP_RSP" {
		t.Fatalf("ledger request type = %v", updateDetail["updateSmContextRequest"])
	}
	decoded := smf.updateN2Dec
	if !decoded.RANAddress.Equal(net.ParseIP("10.10.0.8")) || decoded.RANTeid != 1001 {
		t.Fatalf("facade decoded RAN %v/%d", decoded.RANAddress, decoded.RANTeid)
	}
}

// TestDirectCommunicationSendsNoTargetApiRoot guards the default: a direct
// facade call must not claim an indirect target it is not using.
func TestDirectCommunicationSendsNoTargetApiRoot(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, stopSMF := startH2CServer(t, smf.handler())
	defer stopSMF()
	smf.selfURL = smfURL

	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot:  "http://127.0.0.1:0",
		NsmfApiRoot: smfURL,
		Routing:     RoutingOpenAMSMStepOverride,
	})
	defer closePeer()
	smf.peerURL = peerURL

	if _, err := p.RunScenario(t.Context(), baseScenario()); err != nil {
		t.Fatalf("scenario: %v", err)
	}
	if smf.createUserAgent != defaultUserAgent {
		t.Fatalf("facade User-Agent = %q, want %q", smf.createUserAgent, defaultUserAgent)
	}
	if smf.createTargetAPIRoot != "" {
		t.Fatalf("direct create carried target apiRoot %q, want none", smf.createTargetAPIRoot)
	}
	if smf.updateTargetAPIRoot != "" {
		t.Fatalf("direct update carried target apiRoot %q, want none", smf.updateTargetAPIRoot)
	}
}

// TestSCPRequiresConfiguredTarget ensures the peer does not silently pretend to
// use an SCP: pointing NsmfApiRoot at an SCP without sbiTargetApiRoot must fail
// at the SCP, and the runner must report the real status instead of a PASS.
func TestSCPRequiresConfiguredTarget(t *testing.T) {
	scp := newSCPProxy(t)
	scpURL, stopSCP := startH2CServer(t, scp.handler())
	defer stopSCP()

	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot:  "http://127.0.0.1:0",
		NsmfApiRoot: scpURL,
		Routing:     RoutingOpenAMSMStepOverride,
	})
	defer closePeer()

	s := baseScenario()
	s.Steps = s.Steps[:1] // create only
	if _, err := p.RunScenario(t.Context(), s); err == nil {
		t.Fatal("create through a target-less SCP succeeded, want the SCP rejection")
	} else if !strings.Contains(err.Error(), "500") {
		t.Fatalf("create error = %v, want the SCP 500 status", err)
	}
	if _, ok := p.Session(testSUPI, 1); ok {
		t.Fatal("session was bound despite the SCP rejection")
	}
}
