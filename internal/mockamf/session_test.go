package mockamf

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSameUEMultiplePDUSessionsStayIndependent(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	bindSession(t, p, testSUPI, 2)

	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 3001, QosFlowIDs: []uint8{1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := p.acceptN1N2(testSUPI, 2, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 3002, QosFlowIDs: []uint8{9},
	}); err != nil {
		t.Fatal(err)
	}
	one, _ := p.Session(testSUPI, 1)
	two, _ := p.Session(testSUPI, 2)
	if one.N1N2 == nil || one.N1N2.UPFTeid != 3001 || one.N1N2.QosFlowIDs[0] != 1 {
		t.Fatalf("PSI 1 = %+v", one.N1N2)
	}
	if two.N1N2 == nil || two.N1N2.UPFTeid != 3002 || two.N1N2.QosFlowIDs[0] != 9 {
		t.Fatalf("PSI 2 = %+v", two.N1N2)
	}
	if one.TransactionID == two.TransactionID {
		t.Fatal("PDU sessions of one UE share a transaction identity")
	}
	if one.Key == two.Key {
		t.Fatal("PDU sessions of one UE share a session key")
	}
	// Releasing one PDU session must not retire the other.
	p.MarkRelease(testSUPI, 1, http.StatusNoContent)
	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ"}); err == nil {
		t.Fatal("released PSI 1 accepted another transfer")
	}
	two, _ = p.Session(testSUPI, 2)
	if two.State != stateN1N2Received {
		t.Fatalf("PSI 2 was affected by PSI 1 release: %s", two.State)
	}
}

func TestTwoSessionsDoNotCrossDeliver(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	bindSession(t, p, testSUPI2, 2)

	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 1001, QosFlowIDs: []uint8{1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := p.acceptN1N2(testSUPI2, 2, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2002, QosFlowIDs: []uint8{2},
	}); err != nil {
		t.Fatal(err)
	}
	a, _ := p.Session(testSUPI, 1)
	b, _ := p.Session(testSUPI2, 2)
	if a.N1N2 == nil || a.N1N2.UPFTeid != 1001 || a.N1N2.QosFlowIDs[0] != 1 {
		t.Fatalf("session A got %+v", a.N1N2)
	}
	if b.N1N2 == nil || b.N1N2.UPFTeid != 2002 || b.N1N2.QosFlowIDs[0] != 2 {
		t.Fatalf("session B got %+v", b.N1N2)
	}
	// An unknown PSI for a known SUPI must not fall back to another session.
	if _, _, _, err := p.acceptN1N2(testSUPI, 9, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ"}); err == nil {
		t.Fatal("unknown PSI was accepted")
	}
	if a.N1N2.UPFTeid != 1001 {
		t.Fatal("unknown PSI mutated session A")
	}
}

func TestWaitForN1N2IsConsumptionFenced(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2001, QosFlowIDs: []uint8{1},
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := p.WaitForN1N2(ctx, testSUPI, 1, 500*time.Millisecond); err != nil {
		t.Fatalf("first wait: %v", err)
	}
	// A replay from the same event cannot satisfy the next scenario step.
	if _, err := p.WaitForN1N2(ctx, testSUPI, 1, 200*time.Millisecond); err == nil {
		t.Fatal("second wait consumed the same event again")
	}
}

func TestReleaseRetiresKeyWithoutGuessing(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	p.MarkRelease(testSUPI, 1, http.StatusNoContent)

	s, ok := p.Session(testSUPI, 1)
	if !ok || s.State != stateReleased {
		t.Fatalf("session = %+v", s)
	}
	// A late N1N2 for the released SM Context must be refused as stale, not
	// associated with a new transaction.
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d body=%s", resp.StatusCode, responseBody)
	}
	var problem problemDetails
	if err := json.Unmarshal(responseBody, &problem); err != nil {
		t.Fatal(err)
	}
	if problem.Cause != "STALE_SM_CONTEXT" {
		t.Fatalf("cause = %q", problem.Cause)
	}
	if _, err := p.BeginCreate(testSUPI, 1); err == nil {
		t.Fatal("retired key was reused without an explicit reset")
	}
}

func TestResetRotatesGenerationAndFencesSessions(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	before, _ := p.Session(testSUPI, 1)

	p.mu.Lock()
	gen := p.resetLocked()
	p.mu.Unlock()
	if gen <= before.Generation {
		t.Fatalf("generation did not advance: %d -> %d", before.Generation, gen)
	}
	if _, ok := p.Session(testSUPI, 1); ok {
		t.Fatal("session survived reset")
	}
	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ"}); err == nil {
		t.Fatal("post-reset callback for an old key was accepted")
	}
}

func TestBeginCreateRejectsDuplicateAndLiveKeys(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BeginCreate(testSUPI, 1); err == nil {
		t.Fatal("duplicate in-flight Create was accepted")
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated, "http://smf/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BeginCreate(testSUPI, 1); err == nil {
		t.Fatal("BeginCreate for a live session was accepted")
	}
	// BindCreate without a fence is a programming error, not a silent bind.
	if _, err := p.BindCreate("run", testSUPI, 2, http.StatusCreated, "http://smf/y"); err == nil {
		t.Fatal("BindCreate without a Create fence was accepted")
	}
}

func TestScenarioRejectsUnsupportedStep(t *testing.T) {
	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "reject-n1n2", UE: 0})
	if err := sc.Validate(); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestScenarioValidatesN1N2Policy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy N1N2Policy
		ok     bool
	}{
		{"default", N1N2Policy{}, true},
		{"accept", N1N2Policy{Disposition: N1N2Accept}, true},
		{"reject sync", N1N2Policy{Disposition: N1N2RejectSync}, true},
		{"reject async", N1N2Policy{Disposition: N1N2RejectAsync}, true},
		{"bad disposition", N1N2Policy{Disposition: "maybe"}, false},
		{"bad cause", N1N2Policy{Disposition: N1N2RejectSync, FailureCause: "WHATEVER"}, false},
		{"cause without rejection", N1N2Policy{FailureCause: causeN1MsgNotTransferred}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := baseScenario()
			sc.UEs[0].N1N2 = tc.policy
			err := sc.Validate()
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
