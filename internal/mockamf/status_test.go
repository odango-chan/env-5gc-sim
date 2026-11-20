package mockamf

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func postStatus(t *testing.T, peerURL, supi, psi, contentType string, body []byte) (*http.Response, []byte) {
	t.Helper()
	target := peerURL + "/namf-callback/v1/" + supi + "/sm-context-status/" + psi
	req, err := http.NewRequest(http.MethodPost, target, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatalf("POST status: %v", err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	return resp, responseBody
}

func releasedNotification(t *testing.T) []byte {
	t.Helper()
	return mustMarshal(t, map[string]any{
		"statusInfo": map[string]any{"resourceStatus": resourceStatusReleased},
	})
}

func TestSMContextStatusReleasedCorrelates(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	before, _ := p.Session(testSUPI, 1)

	resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	s, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session disappeared")
	}
	if s.SMContextStatus == nil || s.SMContextStatus.ResourceStatus != resourceStatusReleased {
		t.Fatalf("status record = %+v", s.SMContextStatus)
	}
	if s.SMContextStatus.TransactionID != before.TransactionID {
		t.Fatalf("status correlated to %q, want %q", s.SMContextStatus.TransactionID, before.TransactionID)
	}
	if s.State != stateReleased {
		t.Fatalf("state = %s", s.State)
	}
	var sawAccepted bool
	for _, ev := range p.Events() {
		if ev.Type == "namf.sm_context_status.accepted" && ev.PSI == 1 && ev.SUPI == testSUPI {
			sawAccepted = true
		}
	}
	if !sawAccepted {
		t.Fatal("accepted status event missing")
	}
}

func TestSMContextStatusDuplicateIsRecordedNotDoubleApplied(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	if resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t)); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("first status = %d body=%s", resp.StatusCode, body)
	}
	resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("duplicate status = %d body=%s", resp.StatusCode, body)
	}
	s, _ := p.Session(testSUPI, 1)
	if s.SMContextStatus == nil || s.SMContextStatus.ResourceStatus != resourceStatusReleased {
		t.Fatalf("status record = %+v", s.SMContextStatus)
	}
	if s.SMContextStatusDuplicates != 1 {
		t.Fatalf("duplicate count = %d", s.SMContextStatusDuplicates)
	}
	var duplicates int
	for _, ev := range p.Events() {
		if ev.Type == "namf.sm_context_status.duplicate" {
			duplicates++
		}
	}
	if duplicates != 1 {
		t.Fatalf("duplicate events = %d", duplicates)
	}
}

func TestSMContextStatusUnknownContextIsRejected(t *testing.T) {
	_, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t))
	assertProblem(t, resp, body, http.StatusNotFound, "SM_CONTEXT_NOT_FOUND")
}

func TestSMContextStatusWrongPSIIsRejected(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	resp, body := postStatus(t, peerURL, testSUPI, "2", mimeJSON, releasedNotification(t))
	assertProblem(t, resp, body, http.StatusNotFound, "SM_CONTEXT_NOT_FOUND")
	if s, _ := p.Session(testSUPI, 1); s.SMContextStatus != nil {
		t.Fatal("wrong-PSI notification mutated the bound session")
	}
}

func TestSMContextStatusAfterResetIsStale(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	p.mu.Lock()
	p.resetLocked()
	p.mu.Unlock()
	resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t))
	assertProblem(t, resp, body, http.StatusNotFound, "STALE_SM_CONTEXT")
}

func TestSMContextStatusRejectsBadBodies(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)

	cases := []struct {
		name        string
		contentType string
		body        []byte
		wantStatus  int
		wantCause   string
	}{
		{"wrong media type", "text/plain", []byte(`{}`), http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE"},
		{"invalid json", mimeJSON, []byte("{"), http.StatusBadRequest, "INVALID_JSON"},
		{"unknown property", mimeJSON, []byte(`{"statusInfo":{"resourceStatus":"RELEASED"},"bogus":1}`),
			http.StatusBadRequest, "INVALID_JSON"},
		{"missing statusInfo", mimeJSON, []byte(`{}`), http.StatusBadRequest, "MISSING_STATUS_INFO"},
		{"missing resourceStatus", mimeJSON, []byte(`{"statusInfo":{}}`),
			http.StatusBadRequest, "MISSING_RESOURCE_STATUS"},
		{"invalid resourceStatus", mimeJSON, []byte(`{"statusInfo":{"resourceStatus":"GONE"}}`),
			http.StatusBadRequest, "INVALID_RESOURCE_STATUS"},
		{"unsupported field", mimeJSON,
			[]byte(`{"statusInfo":{"resourceStatus":"RELEASED"},"ddnFailureStatus":true}`),
			http.StatusBadRequest, "UNSUPPORTED_FIELD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := postStatus(t, peerURL, testSUPI, "1", tc.contentType, tc.body)
			assertProblem(t, resp, body, tc.wantStatus, tc.wantCause)
		})
	}
	if s, _ := p.Session(testSUPI, 1); s.SMContextStatus != nil {
		t.Fatalf("rejected notification mutated the session: %+v", s.SMContextStatus)
	}
}

func TestSMContextStatusBeforeBindIsBuffered(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	resp, body := postStatus(t, peerURL, testSUPI, "1", mimeJSON, releasedNotification(t))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("buffered status = %d body=%s", resp.StatusCode, body)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated, "http://smf/x"); err != nil {
		t.Fatal(err)
	}
	s, _ := p.Session(testSUPI, 1)
	if s.SMContextStatus == nil || s.SMContextStatus.ResourceStatus != resourceStatusReleased {
		t.Fatalf("buffered status not attached: %+v", s.SMContextStatus)
	}
}

func TestSMContextStatusUnchangedKeepsSessionUsable(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)
	body := mustMarshal(t, map[string]any{
		"statusInfo": map[string]any{"resourceStatus": resourceStatusUnchanged},
	})
	if resp, rb := postStatus(t, peerURL, testSUPI, "1", mimeJSON, body); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", resp.StatusCode, rb)
	}
	s, _ := p.Session(testSUPI, 1)
	if s.State != stateSMContextBound {
		t.Fatalf("UNCHANGED status changed the session state to %s", s.State)
	}
	// The session is still usable for a normal N1N2 transfer.
	if _, _, _, err := p.acceptN1N2(testSUPI, 1, &N1N2Event{
		NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2001, QosFlowIDs: []uint8{1},
	}); err != nil {
		t.Fatalf("transfer after UNCHANGED: %v", err)
	}
}
