package mockamf

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// open5gsStyleRequest rebuilds the multipart body exactly the way the real
// OpenAMSM SMF does it (lib/sbi/message.c::build_multipart): the JSON root part
// carries only a Content-Type, and the binary parts carry a bare Content-ID
// without angle brackets.
func open5gsStyleRequest(t *testing.T, supi string, psi uint8) (string, []byte) {
	t.Helper()
	root := map[string]any{
		"pduSessionId": psi,
		"n1MessageContainer": map[string]any{
			"n1MessageClass":   "SM",
			"n1MessageContent": map[string]any{"contentId": "5gnas-sm"},
		},
		"n2InfoContainer": map[string]any{
			"n2InformationClass": "SM",
			"smInfo": map[string]any{
				"pduSessionId": psi,
				"n2InfoContent": map[string]any{
					"ngapIeType": "PDU_RES_SETUP_REQ",
					"ngapData":   map[string]any{"contentId": "ngap-sm"},
				},
			},
		},
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	rootHeader := textproto.MIMEHeader{}
	rootHeader.Set("Content-Type", mimeJSON)
	rootPart, err := mw.CreatePart(rootHeader)
	if err != nil {
		t.Fatalf("root part: %v", err)
	}
	if _, err := rootPart.Write(mustMarshal(t, root)); err != nil {
		t.Fatalf("root write: %v", err)
	}
	for _, bin := range []struct {
		cid  string
		ct   string
		data []byte
	}{
		{"5gnas-sm", mime5GNAS, testN1(psi)},
		{"ngap-sm", mimeNGAP, mustDecodeHex(t, testN2SetupRequest)},
	} {
		h := textproto.MIMEHeader{}
		h.Set("Content-ID", bin.cid)
		h.Set("Content-Type", bin.ct)
		part, err := mw.CreatePart(h)
		if err != nil {
			t.Fatalf("part %s: %v", bin.cid, err)
		}
		if _, err := part.Write(bin.data); err != nil {
			t.Fatalf("part %s write: %v", bin.cid, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return `multipart/related; type="application/json"; boundary=` + mw.Boundary(), buf.Bytes()
}

// TestNamfAcceptsOpen5GSStyleMultipartRootWithoutContentID pins the interop
// rule: a real SMF root part has no Content-ID, because the root is addressed
// structurally by the JSON body. Rejecting it made every real N1N2 transfer a
// 400 and stopped the establishment at the first protocol step.
func TestNamfAcceptsOpen5GSStyleMultipartRootWithoutContentID(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}
	ct, body := open5gsStyleRequest(t, testSUPI, 1)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, responseBody)
	}
	if !strings.Contains(string(responseBody), causeTransferInitiated) {
		t.Fatalf("body = %s, want cause %s", responseBody, causeTransferInitiated)
	}
	if s, _ := p.Session(testSUPI, 1); s.N1N2 == nil || s.N1N2.Disposition != dispositionConsumed {
		t.Fatalf("transfer not consumed: %+v", s.N1N2)
	}
}

func TestNamfRejectsPartWithoutContentID(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	rootHeader := textproto.MIMEHeader{}
	rootHeader.Set("Content-Type", mimeJSON)
	rootPart, _ := mw.CreatePart(rootHeader)
	_, _ = rootPart.Write([]byte(`{"pduSessionId":1,"n2InfoContainer":{"n2InformationClass":"SM","smInfo":{"pduSessionId":1,"n2InfoContent":{"ngapIeType":"PDU_RES_SETUP_REQ","ngapData":{"contentId":"ngap-sm"}}}}}`))
	// A binary part that is referenced by the JSON body but carries no
	// Content-ID can never be resolved; it must be rejected.
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", mimeNGAP)
	w, _ := mw.CreatePart(h)
	_, _ = w.Write(mustDecodeHex(t, testN2SetupRequest))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost,
		"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages", &buf)
	req.Header.Set("Content-Type", multipartMixed+"; type=\""+mimeJSON+"\"; boundary="+mw.Boundary())
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Content-ID") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestDuplicateN1N2IsConflictWithoutSecondConsumption(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d body=%s", resp.StatusCode, responseBody)
	}
	resp, responseBody = postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate status = %d body=%s", resp.StatusCode, responseBody)
	}
	var transferErr n1n2TransferError
	if err := json.Unmarshal(responseBody, &transferErr); err != nil {
		t.Fatalf("duplicate body %s: %v", responseBody, err)
	}
	if transferErr.Error.Status != http.StatusConflict || transferErr.Error.Cause != "SESSION_CONFLICT" {
		t.Fatalf("duplicate error body = %+v", transferErr)
	}
	s, ok := p.Session(testSUPI, 1)
	if !ok || s.N1N2 == nil {
		t.Fatalf("session = %+v", s)
	}
	if s.N1N2.UPFTeid != 2001 || s.N1N2Duplicates != 1 {
		t.Fatalf("duplicate mutated the consumed transfer: %+v dup=%d", s.N1N2, s.N1N2Duplicates)
	}
}

func TestEarlyN1N2BufferedThenAttached(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	// Only an in-flight Create allows an early transfer to be buffered.
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("early status = %d body=%s", resp.StatusCode, responseBody)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}
	s, _ := p.Session(testSUPI, 1)
	// Binding consumes the buffered transfer: the 200 N1_N2_TRANSFER_INITIATED
	// response was already returned on arrival, so the session must be usable
	// for the setup response once the SM Context exists. Keeping the BUFFERED
	// marker here made every early callback a dead end.
	if s.N1N2 == nil || s.N1N2.UPFTeid != 2001 || s.N1N2.Disposition != dispositionConsumed {
		t.Fatalf("buffered event not attached as consumed: %+v", s.N1N2)
	}
	if s.State != stateN1N2Received {
		t.Fatalf("state after attach = %s, want %s", s.State, stateN1N2Received)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := p.WaitForN1N2(ctx, testSUPI, 1, time.Second); err != nil {
		t.Fatalf("wait: %v", err)
	}
}

// TestBufferedEarlyCallbackCompletesSetupResponse is the end-to-end regression
// for the early-callback ordering a fast real SMF produces: the N1N2 transfer
// arrives while the Create is still in flight, is buffered, and is attached when
// the SM Context binds. The session must then be able to send the setup
// response, which is what advances the real SMF's F-TEID handling.
func TestBufferedEarlyCallbackCompletesSetupResponse(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, stopSMF := startH2CServer(t, smf.handler())
	defer stopSMF()
	smf.selfURL = smfURL

	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL, Routing: RoutingLocationFollow,
	})
	defer closePeer()

	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	if resp, rb := postNamf(t, peerURL, testSUPI, ct, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("early status = %d body=%s", resp.StatusCode, rb)
	}
	loc := smfURL + "/nsmf-pdusession/v1/sm-contexts/early-1"
	if _, err := p.BindCreate("run-early", testSUPI, 1, http.StatusCreated, loc); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := p.WaitForN1N2(ctx, testSUPI, 1, 5*time.Second); err != nil {
		t.Fatalf("wait: %v", err)
	}
	s := baseScenario()
	if err := p.updateSetupResponse(ctx, s, s.UEs[0]); err != nil {
		t.Fatalf("setup response after an early callback: %v", err)
	}
	if _, updates, _ := smf.snapshot(); updates != 1 {
		t.Fatalf("facade saw %d updates, want 1", updates)
	}
	if session, _ := p.Session(testSUPI, 1); session.State != stateUpdateAcknowledged {
		t.Fatalf("session state = %s, want %s", session.State, stateUpdateAcknowledged)
	}
}

func TestSecondEarlyN1N2IsAmbiguous(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	if resp, rb := postNamf(t, peerURL, testSUPI, ct, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("first early status = %d body=%s", resp.StatusCode, rb)
	}
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second early status = %d body=%s", resp.StatusCode, responseBody)
	}
	var transferErr n1n2TransferError
	if err := json.Unmarshal(responseBody, &transferErr); err != nil {
		t.Fatal(err)
	}
	if transferErr.Error.Cause != "AMBIGUOUS_TRANSACTION" {
		t.Fatalf("cause = %q", transferErr.Error.Cause)
	}
}

func TestUnknownSMContextFailsClosed(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	_ = p
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d body=%s", resp.StatusCode, responseBody)
	}
	var problem problemDetails
	if err := json.Unmarshal(responseBody, &problem); err != nil {
		t.Fatal(err)
	}
	if problem.Cause != "SM_CONTEXT_NOT_FOUND" || problem.Status != http.StatusNotFound {
		t.Fatalf("problem = %+v", problem)
	}
}

func TestHTTP11TargetIsNotAccepted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	p := NewPeer(Config{NsmfApiRoot: srv.URL, AMFApiRoot: srv.URL, Routing: RoutingLocationFollow, MaxBodyBytes: 1 << 20}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _, _, err := p.doHTTP(ctx, http.MethodPost, srv.URL+"/x", mimeJSON, []byte(`{}`))
	if err == nil {
		t.Fatal("expected HTTP/1.1 rejection")
	}
	if !strings.Contains(err.Error(), "HTTP/2") && !strings.Contains(err.Error(), "transport failure") {
		t.Fatalf("error = %v", err)
	}
}
