package mockamf

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAsyncRejectionSendsStandardFailureNotification(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.UEs[0].N1N2 = N1N2Policy{Disposition: N1N2RejectAsync}
	sc.Steps = []Step{
		{Action: "create", UE: 0},
		{Action: "await-n1n2", UE: 0},
	}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	// These tests assert a per-UE rejection policy. The peer can only express it
	// once the SM Context is bound; a transfer that beats the 201 takes the
	// documented early-callback path (200 N1_N2_TRANSFER_INITIATED, attached as
	// CONSUMED). Wait for the bind instead of racing the goroutine (#88).
	smf.deliverAfterBind = true

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := peer.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v result=%+v", err, res)
	}
	// Wait until the SMF has processed the 202 response, exactly as the real SMF
	// would before it can accept the failure notification.
	delivery := smf.deliveryFor(t, testSUPI, 1)
	if status, err := peer.SendFailureNotification(ctx, testSUPI, 1); err != nil {
		t.Fatalf("SendFailureNotification: %v", err)
	} else if status != http.StatusNoContent {
		t.Fatalf("failure notification status = %d", status)
	}
	if delivery.Status != http.StatusAccepted {
		t.Fatalf("Namf status = %d body=%s", delivery.Status, delivery.Body)
	}
	if delivery.ContentType != mimeJSON {
		t.Fatalf("Namf Content-Type = %q", delivery.ContentType)
	}
	var rsp n1n2Response
	if err := json.Unmarshal(delivery.Body, &rsp); err != nil {
		t.Fatalf("response %s: %v", delivery.Body, err)
	}
	if rsp.Cause != causeAttemptingToReachUE {
		t.Fatalf("cause = %q", rsp.Cause)
	}
	if _, ok := asyncTransferCauses[rsp.Cause]; !ok {
		t.Fatalf("cause %q is not an asynchronous TS 29.518 cause", rsp.Cause)
	}
	if delivery.Location == "" {
		t.Fatal("202 response must carry the N1N2 message data Location")
	}

	failure := smf.waitFailure(t)
	if failure.Status != http.StatusNoContent {
		t.Fatalf("failure notification status = %d", failure.Status)
	}
	if failure.Body.Cause != causeN1MsgNotTransferred {
		t.Fatalf("failure cause = %q", failure.Body.Cause)
	}
	if failure.Body.N1N2MsgDataURI != delivery.Location {
		t.Fatalf("n1n2MsgDataUri = %q, want the 202 Location %q", failure.Body.N1N2MsgDataURI, delivery.Location)
	}
	if failure.MatchedTarget != sessionKey(testSUPI, 1) {
		t.Fatalf("SMF could not correlate the failure notification: matched=%q", failure.MatchedTarget)
	}
	// Only the two contract properties may be present.
	var raw map[string]any
	if err := json.Unmarshal(failure.Raw, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw["cause"] == nil || raw["n1n2MsgDataUri"] == nil {
		t.Fatalf("failure notification body is not contract-shaped: %v", raw)
	}

	s, ok := peer.Session(testSUPI, 1)
	if !ok || s.Failure == nil {
		t.Fatalf("failure record missing: %+v", s)
	}
	if s.Failure.Status != http.StatusNoContent || s.Failure.MsgDataURI != delivery.Location {
		t.Fatalf("failure record = %+v", s.Failure)
	}
	// The async rejection must not produce a setup response.
	_, updates, _ := smf.snapshot()
	if updates != 0 {
		t.Fatalf("updates = %d after async rejection", updates)
	}
}

func TestSyncRejectionReturnsN1NotTransferred(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.UEs[0].N1N2 = N1N2Policy{Disposition: N1N2RejectSync}
	sc.Steps = []Step{
		{Action: "create", UE: 0},
		{Action: "await-n1n2", UE: 0},
	}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	// These tests assert a per-UE rejection policy. The peer can only express it
	// once the SM Context is bound; a transfer that beats the 201 takes the
	// documented early-callback path (200 N1_N2_TRANSFER_INITIATED, attached as
	// CONSUMED). Wait for the bind instead of racing the goroutine (#88).
	smf.deliverAfterBind = true

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := peer.RunScenario(ctx, sc); err != nil {
		t.Fatalf("RunScenario: %v", err)
	}

	delivery := smf.deliveryFor(t, testSUPI, 1)
	if delivery.Status != http.StatusOK {
		t.Fatalf("status = %d body=%s", delivery.Status, delivery.Body)
	}
	var rsp n1n2Response
	if err := json.Unmarshal(delivery.Body, &rsp); err != nil {
		t.Fatal(err)
	}
	if rsp.Cause != causeN1MsgNotTransferred {
		t.Fatalf("cause = %q", rsp.Cause)
	}
	if delivery.Location != "" {
		t.Fatalf("sync rejection must not carry Location, got %q", delivery.Location)
	}
	s, _ := peer.Session(testSUPI, 1)
	if s.State != stateN1N2Rejected {
		t.Fatalf("state = %s", s.State)
	}
	// A rejected transfer cannot be turned into a setup response.
	sc2 := baseScenario()
	if err := peer.updateSetupResponse(ctx, sc2, sc.UEs[0]); err == nil {
		t.Fatal("update-setup-response accepted a rejected transfer")
	}
}

func TestFailureNotificationRequiresFailureURI(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.UEs[0].N1N2 = N1N2Policy{Disposition: N1N2RejectAsync}
	sc.Steps = []Step{
		{Action: "create", UE: 0},
		{Action: "await-n1n2", UE: 0},
		{Action: "notify-failure", UE: 0},
	}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	// These tests assert a per-UE rejection policy. The peer can only express it
	// once the SM Context is bound; a transfer that beats the 201 takes the
	// documented early-callback path (200 N1_N2_TRANSFER_INITIATED, attached as
	// CONSUMED). Wait for the bind instead of racing the goroutine (#88).
	smf.deliverAfterBind = true
	smf.mu.Lock()
	smf.omitFailure = true
	smf.mu.Unlock()

	if _, err := peer.RunScenario(context.Background(), sc); err == nil {
		t.Fatal("scenario without a failure URI must fail")
	}
	if _, err := peer.SendFailureNotification(context.Background(), testSUPI, 1); err == nil {
		t.Fatal("SendFailureNotification without a URI must fail")
	}
}

func TestFailureNotificationRejectsUnallowlistedTarget(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1",
		Routing: RoutingLocationFollow, AllowedCallbackHosts: []string{"allowed.example"},
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	p.mu.Lock()
	s := p.sessions[sessionKey(testSUPI, 1)]
	s.N1N2 = &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", Disposition: dispositionPendingAsync,
		FailureURI: "http://attacker.example/n1-n2-failure-notify",
		MsgDataURI: "http://127.0.0.1:9/namf-comm/v1/n1n2-transfers/x/y",
	}
	s.State = stateN1N2PendingAsync
	p.mu.Unlock()

	if _, err := p.SendFailureNotification(context.Background(), testSUPI, 1); err == nil {
		t.Fatal("unallowlisted callback host was accepted")
	} else if !strings.Contains(err.Error(), "allowlisted") {
		t.Fatalf("error = %v", err)
	}
}

func TestFailureNotificationRejectsUserinfoAndNonHTTP(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	for _, raw := range []string{
		"http://user:pass@127.0.0.1:1/callback",
		"ftp://127.0.0.1:1/callback",
		"not-a-uri",
	} {
		if err := p.checkCallbackHost(raw); err == nil {
			t.Fatalf("callback URI %q was accepted", raw)
		}
	}
	if err := p.checkCallbackHost("http://127.0.0.1:1/callback"); err != nil {
		t.Fatalf("loopback callback rejected: %v", err)
	}
}

func TestFailureNotificationCauseIsEnum(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].N1N2 = N1N2Policy{Disposition: N1N2RejectAsync, FailureCause: causeN2MsgNotTransferred}
	if err := sc.Validate(); err != nil {
		t.Fatalf("scenario: %v", err)
	}
	if got := sc.UEs[0].N1N2.failureCause(); got != causeN2MsgNotTransferred {
		t.Fatalf("failureCause = %q", got)
	}
	if got := (N1N2Policy{}).failureCause(); got != causeN1MsgNotTransferred {
		t.Fatalf("default failureCause = %q", got)
	}
}
