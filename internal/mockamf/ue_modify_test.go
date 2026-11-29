package mockamf

import (
	"bytes"
	"net"
	"net/http"
	"testing"

	"github.com/odango-chan/ca-client-tools/protocol/nas5gsm"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

func ueModifyScenario(steps ...Step) Scenario {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{
		QFI:              1,
		FiveQI:           9,
		GFBRUplinkKbps:   200,
		GFBRDownlinkKbps: 400,
		MFBRUplinkKbps:   500,
		MFBRDownlinkKbps: 1000,
	}
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-modify-request", UE: 0},
		Step{Action: "ue-modify-complete", UE: 0},
		Step{Action: "ue-modify-n2-response", UE: 0})
	sc.Steps = append(sc.Steps, steps...)
	return sc
}

func runUEModifyScenario(t *testing.T, sc Scenario) (*Peer, *fakeSMF, *RunResult) {
	t.Helper()
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	t.Cleanup(closeSMF)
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

// TestUEModifyLifecycle proves the UE-initiated TS 23.502 modification
// sequence: N1 Modification Request -> real SMF Modification Command + N2
// Modify Request -> N1 Modification Complete + N2 Modify Response.
func TestUEModifyLifecycle(t *testing.T) {
	sc := ueModifyScenario()
	p, smf, res := runUEModifyScenario(t, sc)

	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateModifyCompleted {
		t.Fatalf("state = %s, want %s", sess.State, stateModifyCompleted)
	}
	if sess.Modify == nil || sess.Modify.QFI != 1 {
		t.Fatalf("modify record = %+v", sess.Modify)
	}
	if sess.Modify.CommandStatus != http.StatusOK {
		t.Fatalf("command status = %d", sess.Modify.CommandStatus)
	}
	if sess.ModifyCompleteStatus != http.StatusNoContent || sess.N2ModifyResponseStatus != http.StatusNoContent {
		t.Fatalf("complete/n2 status = %d/%d", sess.ModifyCompleteStatus, sess.N2ModifyResponseStatus)
	}
	if sess.Modify.AuthorizedGFBRUplinkBps != 200_000 ||
		sess.Modify.AuthorizedGFBRDownlinkBps != 400_000 ||
		sess.Modify.AuthorizedMFBRUplinkBps != 500_000 ||
		sess.Modify.AuthorizedMFBRDownlinkBps != 1_000_000 {
		t.Fatalf("authorized bitrates = %+v", sess.Modify)
	}

	smf.mu.Lock()
	requests, completes, n2s := smf.ueModifyRequest, smf.ueModifyComplete, smf.ueModifyN2
	reqN1 := append([]byte(nil), smf.ueModifyRequestN1...)
	cmdN1 := append([]byte(nil), smf.ueModifyCommandN1...)
	n2Part := append([]byte(nil), smf.ueModifyN2Part...)
	smf.mu.Unlock()
	if requests != 1 || completes != 1 || n2s != 1 {
		t.Fatalf("SMF saw request/complete/n2 = %d/%d/%d", requests, completes, n2s)
	}
	decoded, err := nas5gsm.DecodeModificationRequest(reqN1)
	if err != nil {
		t.Fatalf("request N1: %v", err)
	}
	if decoded.PduSessionID != 1 || decoded.PTI != 1 || len(decoded.QoSFlowDescriptions) != 1 ||
		decoded.QoSFlowDescriptions[0].QFI != 1 {
		t.Fatalf("request N1 = %+v", decoded)
	}
	if !bytes.Equal(cmdN1[:4], []byte{0x2e, 1, 1, 0xcb}) {
		t.Fatalf("SMF command seen by peer = %x", cmdN1)
	}
	wantResponse, err := n2transfer.EncodeModifyResponseTransfer(n2transfer.ModifyResponse{
		DLAddress:  parseIPForTest(t, "10.10.0.8"),
		DLTeid:     1001,
		QosFlowIDs: []uint8{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(n2Part, wantResponse) {
		t.Fatalf("N2 modify response = %x, want %x", n2Part, wantResponse)
	}

	want := []string{"nsmf.ue_modify.command", "nsmf.ue_modify.complete", "nsmf.ue_modify.n2_response"}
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

// TestUEModifyOrderIndependent proves the N2 modify response may arrive before
// the N1 Modification Complete.
func TestUEModifyOrderIndependent(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-modify-request", UE: 0},
		Step{Action: "ue-modify-n2-response", UE: 0},
		Step{Action: "ue-modify-complete", UE: 0})
	p, _, _ := runUEModifyScenario(t, sc)
	sess, _ := p.Session(testSUPI, 1)
	if sess.State != stateModifyCompleted {
		t.Fatalf("state = %s", sess.State)
	}
}

// TestUEModifyRequiresCommand proves the peer never sends a Modification
// Complete without having observed the real SMF Modification Command for this
// transaction.
func TestUEModifyRequiresCommand(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = append(sc.Steps, Step{Action: "ue-modify-complete", UE: 0})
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
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("Modification Complete without a command must fail closed")
	}
	smf.mu.Lock()
	completes := smf.ueModifyComplete
	smf.mu.Unlock()
	if completes != 0 {
		t.Fatalf("SMF saw %d Modification Completes", completes)
	}
}

// TestUEModifyRejectsMismatchedCommand proves a command whose PTI does not
// match the original request is rejected instead of acknowledged.
func TestUEModifyRejectsMismatchedCommand(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-modify-request", UE: 0},
		Step{Action: "ue-modify-complete", UE: 0})
	smf := newFakeSMF(t)
	smf.commandPTIOverride = 7
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("a Modification Command with the wrong PTI must fail closed")
	}
	smf.mu.Lock()
	completes := smf.ueModifyComplete
	smf.mu.Unlock()
	if completes != 0 {
		t.Fatalf("SMF saw %d Modification Completes after a mismatched command", completes)
	}
}

// TestUEModifyRequiresActiveSession proves a modify on a session that never
// completed establishment fails closed.
func TestUEModifyRequiresActiveSession(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = []Step{
		{Action: "create", UE: 0},
		{Action: "ue-modify-request", UE: 0},
	}
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("modify before establishment must fail closed")
	}
}

func parseIPForTest(t *testing.T, raw string) net.IP {
	t.Helper()
	ip := net.ParseIP(raw)
	if ip == nil {
		t.Fatalf("invalid IP %q", raw)
	}
	return ip
}

// TestUEModifyRejectsWrongAuthorizedQFI proves an authorized description for a
// different QFI than the UE requested is never treated as success.
func TestUEModifyRejectsWrongAuthorizedQFI(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = append(sc.Steps, Step{Action: "ue-modify-request", UE: 0})
	smf := newFakeSMF(t)
	smf.commandQFIOverride = 5
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("an authorized description for another QFI must fail closed")
	}
}

// TestUEModifyDuplicateRequestFailsClosed proves a second Modification Request
// on a transaction that already received its command is rejected without a
// second SMF update.
func TestUEModifyDuplicateRequestFailsClosed(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].Modify = ModifyInput{QFI: 1, MFBRDownlinkKbps: 1000}
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-modify-request", UE: 0},
		Step{Action: "ue-modify-request", UE: 0})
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
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("a duplicate Modification Request must fail closed")
	}
	smf.mu.Lock()
	requests := smf.ueModifyRequest
	smf.mu.Unlock()
	if requests != 1 {
		t.Fatalf("SMF saw %d modification requests, want 1", requests)
	}
}

// TestCreateResponseCarriesN1N2 proves the peer consumes the native
// CreateSMContext response body carrying the N1/N2 setup parts, which is how
// a plain Scheme A SMF returns the establishment information. No Namf
// transfer is involved.
func TestCreateResponseCarriesN1N2(t *testing.T) {
	sc := baseScenario()
	smf := newFakeSMF(t)
	smf.createBodyN1N2 = true
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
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
	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateUpdateAcknowledged {
		t.Fatalf("state = %s", sess.State)
	}
	if sess.SetupN1N2 == nil || sess.SetupN1N2.NGAPIEType != ngapIeTypeSetupRequest {
		t.Fatalf("setup N1N2 = %+v", sess.SetupN1N2)
	}
	found := false
	for _, ev := range res.Events {
		if ev.Type == "nsmf.create.n1n2" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing nsmf.create.n1n2 ledger event")
	}
}

// TestCreateResponseN1N2RejectsWrongQFI proves a Create body N2 whose QFI set
// does not match the scenario fails closed.
func TestCreateResponseN1N2RejectsWrongQFI(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].RAN.QosFlowIDs = []uint8{2}
	smf := newFakeSMF(t)
	smf.createBodyN1N2 = true
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	if _, err := p.RunScenario(t.Context(), sc); err == nil {
		t.Fatal("a Create body with mismatched QFIs must fail closed")
	}
}

// TestNamfModifyCommandCorrelation proves a Modification Command delivered by
// Namf (Scheme C) is decoded, correlated by QFI and recorded for the peer's
// transaction instead of being treated as an opaque digest.
func TestNamfModifyCommandCorrelation(t *testing.T) {
	key := sessionKey(testSUPI, 6)
	p := &Peer{
		cfg: Config{MaxEvents: 100},
		sessions: map[string]*Session{key: {
			Key: key, ScenarioLabel: "run-test-1", SUPI: testSUPI, PSI: 6,
			State: stateUpdateAcknowledged, TransactionID: "tx-1",
		}},
	}
	command := mustDecodeHex(t, "2e0601cb79001a01604501010902030100c8030301019004030101f405030103e8")
	ev := N1N2Event{
		NGAPIEType: ngapIeTypeModifyRequest, ResponseStatus: http.StatusOK,
		QosFlowIDs: []uint8{1}, n1: command,
		N1Digest: "sha256:command", N2Digest: "sha256:n2",
	}
	if err := p.recordNamfModifyCommand(testSUPI, 6, ev); err != nil {
		t.Fatal(err)
	}
	sess, _ := p.Session(testSUPI, 6)
	if sess.State != stateModifyCommandReceived {
		t.Fatalf("state = %s", sess.State)
	}
	if sess.Modify == nil || sess.Modify.QFI != 1 || sess.Modify.AuthorizedFiveQI != 9 {
		t.Fatalf("record = %+v", sess.Modify)
	}
	if sess.Modify.AuthorizedGFBRUplinkBps != 200_000 ||
		sess.Modify.AuthorizedMFBRDownlinkBps != 1_000_000 {
		t.Fatalf("authorized = %+v", sess.Modify)
	}
	if err := verifyModifyRecord(ModifyInput{QFI: 1, FiveQI: 9, GFBRUplinkKbps: 200,
		GFBRDownlinkKbps: 400, MFBRUplinkKbps: 500, MFBRDownlinkKbps: 1000}, sess.Modify); err != nil {
		t.Fatalf("verify: %v", err)
	}

	// A command whose authorized QFI is not in the N2 list must fail closed and
	// leave the session untouched.
	p2 := &Peer{cfg: Config{MaxEvents: 10}, sessions: map[string]*Session{key: {
		Key: key, SUPI: testSUPI, PSI: 6, State: stateUpdateAcknowledged, TransactionID: "tx-2",
	}}}
	bad := N1N2Event{NGAPIEType: ngapIeTypeModifyRequest, ResponseStatus: http.StatusOK,
		QosFlowIDs: []uint8{2}, n1: command}
	if err := p2.recordNamfModifyCommand(testSUPI, 6, bad); err == nil {
		t.Fatal("mismatched N2 QFI set must fail closed")
	}
	if sess2, _ := p2.Session(testSUPI, 6); sess2.Modify != nil || sess2.State != stateUpdateAcknowledged {
		t.Fatalf("session mutated on rejection: %+v", sess2)
	}
}
