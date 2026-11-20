package mockamf

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// releaseScenario is the established lifecycle with one Release step.
func releaseScenario(extra ...Step) Scenario {
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "release", UE: 0, Timeout: Duration(2 * time.Second)})
	sc.Steps = append(sc.Steps, extra...)
	return sc
}

// TestReleaseRecordsProtocolEvidence pins the Release wire shape the peer owes
// TS 29.502: POST <smContextUri>/release, application/json, the empty
// SmContextReleaseData object, and a 200/204 success status. It also proves the
// ledger keeps the exact request bytes and the SMF answer.
func TestReleaseRecordsProtocolEvidence(t *testing.T) {
	smf := newFakeSMF(t)
	smf.setReleaseResponse(http.StatusNoContent, nil, 0)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := releaseScenario()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	res, err := p.RunScenario(t.Context(), sc)
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	if res.Status != "PASS" {
		t.Fatalf("status = %s", res.Status)
	}

	target, contentType, userAgent, body := smf.lastRelease()
	if !strings.HasSuffix(target, "/nsmf-pdusession/v1/sm-contexts/ref-1/release") {
		t.Fatalf("release target = %q", target)
	}
	if contentType != releaseContentType {
		t.Fatalf("release Content-Type = %q, want %q", contentType, releaseContentType)
	}
	if string(body) != releaseEmptyBody {
		t.Fatalf("release body = %q, want the empty SmContextReleaseData object", body)
	}
	if nfType, _, _ := strings.Cut(userAgent, "-"); nfType != "AMF" {
		t.Fatalf("release User-Agent = %q", userAgent)
	}

	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateReleased || sess.ReleaseStatus != http.StatusNoContent {
		t.Fatalf("session state=%s releaseStatus=%d", sess.State, sess.ReleaseStatus)
	}

	var release map[string]any
	for _, ev := range res.Events {
		if ev.Type == "nsmf.release" {
			release = ev.Detail
		}
	}
	if release == nil {
		t.Fatal("no nsmf.release ledger event")
	}
	if release["status"] != http.StatusNoContent {
		t.Fatalf("ledger status = %v", release["status"])
	}
	if release["releaseContentType"] != releaseContentType {
		t.Fatalf("ledger content type = %v", release["releaseContentType"])
	}
	if release["releaseRequestBytes"] != len(releaseEmptyBody) {
		t.Fatalf("ledger request bytes = %v", release["releaseRequestBytes"])
	}
	if release["releaseRequestDigest"] != sha256Hex([]byte(releaseEmptyBody)) {
		t.Fatalf("ledger request digest = %v", release["releaseRequestDigest"])
	}
	if release["releaseRequestUri"] != p.cfg.NsmfApiRoot+"/nsmf-pdusession/v1/sm-contexts/ref-1/release" {
		t.Fatalf("ledger request URI = %v", release["releaseRequestUri"])
	}
	if release["releaseResponseDigest"] != sha256Hex(nil) {
		t.Fatalf("ledger response digest = %v", release["releaseResponseDigest"])
	}
	if release["releaseResponseHex"] != "" {
		t.Fatalf("ledger response hex = %v, want empty for a 204", release["releaseResponseHex"])
	}
}

// TestReleaseAccepts200WithReleasedData proves the second legal TS 29.502
// success shape: 200 with an SmContextReleasedData body.
func TestReleaseAccepts200WithReleasedData(t *testing.T) {
	smf := newFakeSMF(t)
	smf.setReleaseResponse(http.StatusOK, []byte(`{"apnRateStatus":{}}`), 0)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := releaseScenario()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	res, err := p.RunScenario(t.Context(), sc)
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateReleased || sess.ReleaseStatus != http.StatusOK {
		t.Fatalf("state=%s status=%d", sess.State, sess.ReleaseStatus)
	}
	for _, ev := range res.Events {
		if ev.Type == "nsmf.release" {
			if ev.Detail["releaseResponseDigest"] != sha256Hex([]byte(`{"apnRateStatus":{}}`)) {
				t.Fatalf("response digest = %v", ev.Detail["releaseResponseDigest"])
			}
			return
		}
	}
	t.Fatal("no nsmf.release ledger event")
}

// TestDuplicateReleaseFailsClosed proves a released session is terminal: the
// second Release is refused locally and never reaches the SMF again.
func TestDuplicateReleaseFailsClosed(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "release", UE: 0, Timeout: Duration(2 * time.Second)},
		Step{Action: "release", UE: 0, Timeout: Duration(2 * time.Second)})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	res, err := p.RunScenario(t.Context(), sc)
	if err == nil {
		t.Fatal("second release succeeded, want a local fail-closed conflict")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	if res == nil || res.Status != "FAIL" {
		t.Fatalf("result status = %v", res)
	}
	last := res.Steps[len(res.Steps)-1]
	if last.Status != "FAIL" || last.Action != "release" {
		t.Fatalf("last step = %+v", last)
	}
	creates, updates, releases := smf.snapshot()
	if creates != 1 || updates != 1 || releases != 1 {
		t.Fatalf("SMF saw creates=%d updates=%d releases=%d, want exactly one release", creates, updates, releases)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateReleased {
		t.Fatalf("state = %s", sess.State)
	}
}

// TestReleaseFailureKeepsSessionAndRetryIsAllowed proves a rejected Release is
// not recorded as released and that a deliberate retry is still possible.
func TestReleaseFailureKeepsSessionAndRetryIsAllowed(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0, Timeout: Duration(2 * time.Second)})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	smf.setReleaseResponse(http.StatusInternalServerError, []byte(`{"cause":"SYSTEM_FAILURE","detail":"boom"}`), 0)
	res, err := p.RunScenario(t.Context(), sc)
	if err == nil {
		t.Fatal("release with 500 succeeded")
	}
	if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "SYSTEM_FAILURE") {
		t.Fatalf("error = %v, want the recorded 500 and problem cause", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateUpdateAcknowledged || sess.ReleaseStatus != 0 {
		t.Fatalf("state=%s releaseStatus=%d after a failed release", sess.State, sess.ReleaseStatus)
	}
	var rejected map[string]any
	for _, ev := range res.Events {
		if ev.Type == "nsmf.release.rejected" {
			rejected = ev.Detail
		}
	}
	if rejected == nil || rejected["status"] != http.StatusInternalServerError {
		t.Fatalf("release rejection ledger = %v", rejected)
	}

	// Retry after a first refusal: the session is still usable, so the runner
	// can release it once the SMF recovers.
	smf.setReleaseResponse(http.StatusNoContent, nil, 0)
	if err := p.releaseSMContext(t.Context(), sc, sc.UEs[0]); err != nil {
		t.Fatalf("retry release: %v", err)
	}
	sess, _ = p.Session(testSUPI, 1)
	if sess.State != stateReleased || sess.ReleaseStatus != http.StatusNoContent {
		t.Fatalf("state=%s status=%d after retry", sess.State, sess.ReleaseStatus)
	}
	_, _, releases := smf.snapshot()
	if releases != 2 {
		t.Fatalf("SMF saw %d release requests, want 2 (failed + retry)", releases)
	}
}

// TestReleaseTimeoutIsNotRecordedAsReleased proves a timeout is an honest
// transport failure: nothing is marked released and the error is ErrTimeout,
// not a fabricated NOT_COMMITTED release.
func TestReleaseTimeoutIsNotRecordedAsReleased(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0, Timeout: Duration(150 * time.Millisecond)})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	// The fake SMF accepts the request but answers after the step deadline.
	smf.setReleaseResponse(http.StatusNoContent, nil, 2*time.Second)
	res, err := p.RunScenario(t.Context(), sc)
	if err == nil {
		t.Fatal("release past the step deadline succeeded")
	}
	if !strings.Contains(err.Error(), "context deadline exceeded") &&
		!strings.Contains(err.Error(), "timeout") {
		t.Fatalf("error = %v, want a timeout", err)
	}
	if res == nil || res.Status != "FAIL" {
		t.Fatalf("result = %v", res)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State == stateReleased || sess.ReleaseStatus != 0 {
		t.Fatalf("timeout was recorded as a release: state=%s status=%d", sess.State, sess.ReleaseStatus)
	}
}

// TestAwaitControlBarrierIsExplicit proves the scenario barrier: it blocks, it
// only advances on POST /mock-amf/v1/continue, and a stray continue fails
// closed. The harness uses it to read independent backend state between the
// Update and the Release of the same session.
func TestAwaitControlBarrierIsExplicit(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "await-control", UE: 0, Timeout: Duration(5 * time.Second)},
		Step{Action: "release", UE: 0, Timeout: Duration(2 * time.Second)})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	client := NewH2CClient()

	// Nothing armed yet: a continue must not be remembered for later.
	resp, err := client.Post(peerURL+"/mock-amf/v1/continue", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("continue without a barrier = %d, want 409", resp.StatusCode)
	}

	done := make(chan error, 1)
	go func() { _, err := p.RunScenario(t.Context(), sc); done <- err }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		armed := false
		for _, ev := range p.Events() {
			if ev.Type == "scenario.await_control" {
				armed = true
			}
		}
		if armed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scenario never armed the control barrier; sessions=%+v events=%+v",
				p.Sessions(), p.Events())
		}
		time.Sleep(5 * time.Millisecond)
	}

	// The peer must be established but not released at the barrier.
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateUpdateAcknowledged {
		t.Fatalf("state at the barrier = %s, want %s", sess.State, stateUpdateAcknowledged)
	}
	if _, _, releases := smf.snapshot(); releases != 0 {
		t.Fatalf("Release was sent before the barrier was released")
	}

	resp, err = client.Post(peerURL+"/mock-amf/v1/continue", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	var ok struct {
		Continued bool `json:"continued"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ok); err != nil {
		t.Fatalf("continue body: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !ok.Continued {
		t.Fatalf("continue = %d %+v", resp.StatusCode, ok)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("scenario: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scenario did not finish after the control signal")
	}
	sess, _ = p.Session(testSUPI, 1)
	if sess.State != stateReleased {
		t.Fatalf("final state = %s", sess.State)
	}
}

// TestAwaitControlTimesOut proves the barrier cannot be skipped: without a
// control signal the step fails closed instead of continuing the scenario.
func TestAwaitControlTimesOut(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0",
		NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	err := p.AwaitControl(ctx)
	if err == nil {
		t.Fatal("barrier advanced without a control signal")
	}
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
	// The barrier must be disarmed after the timeout, so a stale continue is
	// rejected rather than consumed by the next step.
	if err := p.ContinueControl(); !errors.Is(err, ErrConflict) {
		t.Fatalf("continue after timeout = %v, want ErrConflict", err)
	}
}
