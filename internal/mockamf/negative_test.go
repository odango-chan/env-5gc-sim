package mockamf

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestNamfRejectsPartWithoutContentID(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "application/json")
	w, _ := mw.CreatePart(h)
	_, _ = w.Write([]byte(`{"pduSessionId":1}`))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost,
		"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Content-ID") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestDuplicateN1N2RecordedWithoutSecondConsumption(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated, "http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}
	first := &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2001, QosFlowIDs: []uint8{1}}
	second := &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 9999, QosFlowIDs: []uint8{1}}
	if err := p.acceptN1N2(testSUPI, 1, first); err != nil {
		t.Fatal(err)
	}
	if err := p.acceptN1N2(testSUPI, 1, second); err != nil {
		t.Fatal(err)
	}
	s, _ := p.Session(testSUPI, 1)
	if s.N1N2 == nil || s.N1N2.UPFTeid != 2001 {
		t.Fatalf("first event replaced: %+v", s.N1N2)
	}
	if s.N1N2Duplicates != 1 {
		t.Fatalf("duplicates = %d", s.N1N2Duplicates)
	}
}

func TestEarlyN1N2BufferedThenAttached(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	ev := &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2001, QosFlowIDs: []uint8{1}}
	if err := p.acceptN1N2(testSUPI, 1, ev); err != nil {
		t.Fatalf("early accept: %v", err)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated, "http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}
	s, _ := p.Session(testSUPI, 1)
	if s.N1N2 == nil || s.N1N2.UPFTeid != 2001 {
		t.Fatalf("buffered event not attached: %+v", s.N1N2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := p.WaitForN1N2(ctx, testSUPI, 1, time.Second); err != nil {
		t.Fatalf("wait: %v", err)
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
	_, _, _, err := p.doHTTP(ctx, http.MethodPost, srv.URL+"/x", "application/json", []byte(`{}`))
	if err == nil {
		t.Fatal("expected HTTP/1.1 rejection")
	}
	if !strings.Contains(err.Error(), "HTTP/2") && !strings.Contains(err.Error(), "transport failure") {
		t.Fatalf("error = %v", err)
	}
}
