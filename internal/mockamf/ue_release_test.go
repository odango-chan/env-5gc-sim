package mockamf

import (
	"bytes"
	"errors"
	"net/http"
	"testing"
)

func ueReleaseScenario(steps ...Step) Scenario {
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "ue-release-complete", UE: 0},
		Step{Action: "ue-release-n2-response", UE: 0})
	sc.Steps = append(sc.Steps, steps...)
	return sc
}

func runUEScenario(t *testing.T, steps ...Step) (*Peer, *fakeSMF, *RunResult) {
	t.Helper()
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	t.Cleanup(closeSMF)
	sc := ueReleaseScenario(steps...)
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	t.Cleanup(closePeer)
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	res, err := p.RunScenario(t.Context(), sc)
	if err != nil {
		t.Fatalf("RunScenario: %v\nresult=%+v", err, res)
	}
	return p, smf, res
}

// TestUEReleaseLifecycle proves the UE-initiated TS 23.502 release sequence:
// N1 Release Request -> SMF N1 Release Command + N2 Release Command ->
// UE Release Complete + RAN N2 Release Response.
func TestUEReleaseLifecycle(t *testing.T) {
	p, smf, res := runUEScenario(t)

	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateReleased {
		t.Fatalf("state = %s, want %s", sess.State, stateReleased)
	}
	if sess.ReleaseMode != "ue_requested" {
		t.Fatalf("release mode = %q", sess.ReleaseMode)
	}
	if sess.ReleaseCommandStatus != http.StatusOK {
		t.Fatalf("release command status = %d", sess.ReleaseCommandStatus)
	}
	if sess.N1ReleaseCompleteStatus != http.StatusNoContent ||
		sess.N2ReleaseResponseStatus != http.StatusNoContent {
		t.Fatalf("complete/n2 status = %d/%d", sess.N1ReleaseCompleteStatus, sess.N2ReleaseResponseStatus)
	}

	smf.mu.Lock()
	reqs, comps, n2s := smf.ueReleaseRequest, smf.ueReleaseComplete, smf.ueReleaseN2
	reqN1 := append([]byte(nil), smf.ueRequestN1...)
	cmdN1 := append([]byte(nil), smf.ueCommandN1...)
	n2Part := append([]byte(nil), smf.ueReleaseN2Part...)
	smf.mu.Unlock()
	if reqs != 1 || comps != 1 || n2s != 1 {
		t.Fatalf("SMF saw request/complete/n2 = %d/%d/%d", reqs, comps, n2s)
	}
	if !bytes.Equal(reqN1, []byte{0x2e, 1, 1, 0xd1}) {
		t.Fatalf("Release Request N1 = %x", reqN1)
	}
	if len(cmdN1) < 4 || !bytes.Equal(cmdN1[:4], []byte{0x2e, 1, 1, 0xd3}) {
		t.Fatalf("Release Command N1 = %x", cmdN1)
	}
	if !bytes.Equal(n2Part, mustEncodeReleaseResponse(t)) {
		t.Fatalf("N2 release response = %x", n2Part)
	}

	want := []string{"nsmf.ue_release.command", "nsmf.ue_release.complete", "nsmf.ue_release.n2_response"}
	got := map[string]bool{}
	for _, ev := range res.Events {
		got[ev.Type] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing ledger event %s", w)
		}
	}
}

// TestUEReleaseOrderIndependent proves the N2 response may arrive before the
// N1 Release Complete (TS 29.502 allows either order).
func TestUEReleaseOrderIndependent(t *testing.T) {
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "ue-release-n2-response", UE: 0},
		Step{Action: "ue-release-complete", UE: 0})
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateReleased {
		t.Fatalf("state = %s", sess.State)
	}
}

// TestUEReleaseRequiresEstablished proves the UE-release steps fail closed on a
// session that was never established.
func TestUEReleaseRequiresEstablished(t *testing.T) {
	smf := newFakeSMF(t)
	// Suppress the asynchronous establishment N1N2 transfer so the asserted
	// pre-transfer state cannot race the delivery goroutine (env-5gc-sim#84
	// ordering class). The test only needs the bound, non-update-acknowledged
	// session.
	smf.omitNamfDelivery = true
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := baseScenario()
	sc.Steps = []Step{
		{Action: "create", UE: 0},
		{Action: "ue-release-request", UE: 0},
	}
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateSMContextBound {
		t.Fatalf("state = %s", sess.State)
	}
}

// TestUEReleaseDuplicateCompleteRejected re-runs the duplicate case and asserts
// the fail-closed behavior and the single SMF exchange.
func TestUEReleaseDuplicateCompleteRejected(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "ue-release-complete", UE: 0},
		Step{Action: "ue-release-complete", UE: 0})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	smf.mu.Lock()
	comps := smf.ueReleaseComplete
	smf.mu.Unlock()
	if comps != 1 {
		t.Fatalf("SMF saw %d Release Completes, want 1", comps)
	}
}

// TestUEReleaseCommandCorrelationFailsClosed proves a Release Command for the
// wrong PDU session is rejected instead of being accepted as this session's.
func TestUEReleaseCommandCorrelationFailsClosed(t *testing.T) {
	smf := newFakeSMF(t)
	smf.commandPSIOverride = 7
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "ue-release-request", UE: 0})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); !errors.Is(err, ErrCorrelation) {
		t.Fatalf("error = %v, want ErrCorrelation", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State == stateReleased || sess.State == stateReleaseCommandReceived {
		t.Fatalf("state = %s after a rejected command", sess.State)
	}
}

// TestNetworkReleaseBlockedDuringUERelease proves a network-requested Release
// cannot be layered on top of an in-flight UE-requested release.
func TestNetworkReleaseBlockedDuringUERelease(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "release", UE: 0})
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
	smf.mu.Lock()
	networkReleases := smf.releases
	smf.mu.Unlock()
	if networkReleases != 0 {
		t.Fatalf("SMF saw %d network release requests, want 0", networkReleases)
	}
}

// TestUEReleaseRejectsInvalidN2Command proves the release answer fails closed
// when the PDU_RES_REL_CMD part is not a transfer the shared Codec facade can
// read: the peer does not accept the N1 command while ignoring an unreadable N2
// part.
func TestUEReleaseRejectsInvalidN2Command(t *testing.T) {
	smf := newFakeSMF(t)
	// 0x00 is not a valid PDUSessionResourceReleaseCommandTransfer (it has a
	// mandatory Cause child); the real OpenAMSM vector is 0x10.
	smf.ueReleaseN2Payload = []byte{0x00}
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := ueReleaseScenario()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); !errors.Is(err, ErrCorrelation) {
		t.Fatalf("error = %v, want ErrCorrelation", err)
	}
	sess, _ := p.Session(testSUPI, 1)
	if sess.State == stateReleased || sess.State == stateReleaseCommandReceived {
		t.Fatalf("state = %s after an invalid release command", sess.State)
	}
	smf.mu.Lock()
	completes := smf.ueReleaseComplete
	smf.mu.Unlock()
	if completes != 0 {
		t.Fatalf("SMF saw %d release completes after an invalid command", completes)
	}
}
