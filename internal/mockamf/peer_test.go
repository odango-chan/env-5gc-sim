package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/odango-chan/ca-client-tools/protocol/nas5gsm"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

const (
	testSUPI = "imsi-999700000000001"
	// OpenAMSM asn1c-generated APER for UPF 10.10.0.1/2001, IPv4, QFI 1.
	testN2SetupRequest = "000003008b000a01f00a0a0001000007d100860001000088000700010000091c00"
)

type fakeSMF struct {
	t       *testing.T
	peerURL string
	selfURL string
	client  *http.Client

	mu          sync.Mutex
	creates     int
	updates     int
	releases    int
	createN1    []byte
	updateN2    []byte
	updateJSON  map[string]any
	location    string
	createJSON  map[string]any
	namfStatus  int
	namfBody    string
	namfContent string
}

func startH2CServer(t *testing.T, h http.Handler) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := NewH2CServer(h)
	done := make(chan struct{})
	go func() {
		_ = srv.Serve(ln)
		close(done)
	}()
	return "http://" + ln.Addr().String(), func() {
		_ = srv.Shutdown(context.Background())
		<-done
	}
}

func (f *fakeSMF) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts", f.handleCreate)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/modify", f.handleModify)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/release", f.handleRelease)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/release/", f.handleRelease)
	return mux
}

func (f *fakeSMF) handleCreate(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	parts, err := ParseMultipartRelated(r.Header.Get("Content-Type"), body, 1<<20)
	if err != nil {
		f.t.Errorf("fake SMF create multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var root, n1 []byte
	for _, p := range parts {
		switch p.ContentID {
		case "root":
			root = p.Data
		case "n1SmMsg":
			n1 = p.Data
		}
	}
	if root == nil || n1 == nil {
		f.t.Errorf("fake SMF create missing root/N1 part: %+v", parts)
		http.Error(w, "missing part", http.StatusBadRequest)
		return
	}
	var create map[string]any
	if err := json.Unmarshal(root, &create); err != nil {
		f.t.Errorf("fake SMF create JSON: %v", err)
	}
	if _, err := nas5gsm.DecodeEstablishmentRequest(n1); err != nil {
		f.t.Errorf("fake SMF N1 decode: %v", err)
	}
	f.mu.Lock()
	f.creates++
	f.createN1 = append([]byte(nil), n1...)
	f.createJSON = create
	f.location = f.selfURL + "/nsmf-pdusession/v1/sm-contexts/smref-" + fmt.Sprint(f.creates)
	loc := f.location
	f.mu.Unlock()

	w.Header().Set("Location", loc)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{}`))

	// Asynchronously deliver the standard Namf N1N2 transfer, mirroring the
	// real SMF/NW-Agent behavior after Create.
	go f.deliverNamf()
}

func (f *fakeSMF) deliverNamf() {
	root, _ := json.Marshal(map[string]any{
		"n2InfoContainer": map[string]any{
			"n2InformationClass": "SM",
			"smInfo": map[string]any{
				"pduSessionId": 1,
				"n2InfoContent": map[string]any{
					"ngapIeType": "PDU_RES_SETUP_REQ",
					"ngapData":   map[string]any{"contentId": "n2SmInfo"},
				},
			},
		},
		"n1n2FailureTxfNotifURI": "http://" + strings.TrimPrefix(f.peerURL, "http://") + "/failure-notify",
	})
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: "application/json", Data: root},
		{ContentID: "n2SmInfo", ContentType: "application/vnd.3gpp.ngap", Data: mustDecodeHex(f.t, testN2SetupRequest)},
	})
	if err != nil {
		f.t.Errorf("build namf: %v", err)
		return
	}
	req, _ := http.NewRequest(http.MethodPost,
		f.peerURL+"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", ct)
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Errorf("namf delivery: %v", err)
		return
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	f.mu.Lock()
	f.namfStatus = resp.StatusCode
	f.namfBody = string(rb)
	f.namfContent = resp.Header.Get("Content-Type")
	f.mu.Unlock()
}

func (f *fakeSMF) handleModify(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	parts, err := ParseMultipartRelated(r.Header.Get("Content-Type"), body, 1<<20)
	if err != nil {
		f.t.Errorf("fake SMF modify multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var n2 []byte
	for _, p := range parts {
		switch p.ContentID {
		case "root":
			var root map[string]any
			if err := json.Unmarshal(p.Data, &root); err != nil {
				f.t.Errorf("modify JSON: %v", err)
			}
			f.mu.Lock()
			f.updateJSON = root
			f.mu.Unlock()
		case "n2SmInfo":
			n2 = p.Data
		}
	}
	if n2 == nil {
		http.Error(w, "missing n2SmInfo", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.updates++
	f.updateN2 = append([]byte(nil), n2...)
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{}`))
}

func (f *fakeSMF) handleRelease(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	f.releases++
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decodeHex(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func baseScenario() Scenario {
	return Scenario{
		Version: "mock-amf/v1alpha1",
		Name:    "establish-one",
		RunID:   "run-test-1",
		UEs: []UEScenario{{
			SUPI: testSUPI, PDUSessionID: 1, DNN: "internet",
			SNSSAI: SNSSAI{SST: 1, SD: "000001"},
			NAS:    NASInput{PTI: 1, PDUSessionType: "IPV4", SSCMode: 1},
			RAN:    RANInput{N3Address: "10.10.0.8", N3Teid: 1001, QosFlowIDs: []uint8{1}},
		}},
		Steps: []Step{
			{Action: "create", UE: 0},
			{Action: "await-n1n2", UE: 0},
			{Action: "update-setup-response", UE: 0},
		},
	}
}

func startPeerForTest(t *testing.T, cfg Config) (*Peer, string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	actual := ln.Addr().String()
	cfg.Listen = actual
	if u, err := url.Parse(cfg.AMFApiRoot); err == nil && u.Port() == "0" {
		u.Host = actual
		cfg.AMFApiRoot = u.String()
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("config: %v", err)
	}
	peer := NewPeer(cfg, nil)
	srv := NewH2CServer(peer.Handler())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ln); close(done) }()
	return peer, "http://" + actual, func() {
		_ = srv.Shutdown(context.Background())
		<-done
	}
}

func TestScenarioEstablishSuccess(t *testing.T) {
	smf := &fakeSMF{t: t, client: NewH2CClient()}
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0})
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer2, peerURL, closePeer2 := startPeerForTest(t, cfg)
	defer closePeer2()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := peer2.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v\nresult=%+v", err, res)
	}
	if res.Status != "PASS" {
		t.Fatalf("status = %s", res.Status)
	}
	smf.mu.Lock()
	creates, updates, releases, namfStatus := smf.creates, smf.updates, smf.releases, smf.namfStatus
	updateN2 := append([]byte(nil), smf.updateN2...)
	updateJSON := smf.updateJSON
	createJSON := smf.createJSON
	location := smf.location
	smf.mu.Unlock()
	if creates != 1 || updates != 1 || releases != 1 {
		t.Fatalf("creates=%d updates=%d releases=%d", creates, updates, releases)
	}
	if namfStatus != http.StatusOK {
		t.Fatalf("Namf status=%d body=%s", namfStatus, smf.namfBody)
	}
	if updateJSON["n2SmInfoType"] != "PDU_RES_SETUP_RSP" {
		t.Fatalf("update JSON = %v", updateJSON)
	}
	wantN2, _ := n2transfer.EncodeSetupResponseTransfer(n2transfer.SetupResponse{
		RANAddress: net.ParseIP("10.10.0.8"), RANTeid: 1001, QosFlowIDs: []uint8{1},
	})
	if string(updateN2) != string(wantN2) {
		t.Fatalf("N2 = %x want %x", updateN2, wantN2)
	}
	if createJSON["supi"] != testSUPI {
		t.Fatalf("create SUPI = %v", createJSON["supi"])
	}
	_ = location
	sess, ok := peer2.Session(testSUPI, 1)
	if !ok || sess.State != "RELEASE_ACKNOWLEDGED" {
		t.Fatalf("session = %+v", sess)
	}
	if !strings.HasPrefix(sess.LogicalURI, smfURL+"/nsmf-pdusession/v1/sm-contexts/") {
		t.Fatalf("logical URI = %s", sess.LogicalURI)
	}
	if sess.EffectiveURI != sess.LogicalURI+"/release" {
		t.Fatalf("effective URI = %s", sess.EffectiveURI)
	}
	var sawRequest, sawAccepted bool
	for _, ev := range res.Events {
		switch ev.Type {
		case "namf.n1n2.request_received":
			sawRequest = true
			if ev.Detail["route"] != "POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages" {
				t.Fatalf("Namf route audit = %v", ev.Detail["route"])
			}
		case "namf.n1n2.accepted":
			sawAccepted = ev.SUPI == testSUPI && ev.PSI == 1
		}
	}
	if !sawRequest || !sawAccepted {
		t.Fatalf("Namf audit missing: request=%v accepted=%v events=%+v", sawRequest, sawAccepted, res.Events)
	}
}

func TestRoutingOverrideRetargetsHostKeepsPath(t *testing.T) {
	cfg := Config{NsmfApiRoot: "http://agent.example:8091/", Routing: RoutingOpenAMSMStepOverride}
	p := NewPeer(cfg, nil)
	got, err := p.effectiveURL("http://smf.internal:7777/nsmf-pdusession/v1/sm-contexts/abc/")
	if err != nil {
		t.Fatal(err)
	}
	if got != "http://agent.example:8091/nsmf-pdusession/v1/sm-contexts/abc/" {
		t.Fatalf("effective = %s", got)
	}
}

func TestDocumentedRoutingMismatchIsExplicit(t *testing.T) {
	// A direct-SMF 403 is surfaced as a transport failure, not silently treated
	// as success.
	smfURL, closeSMF := startH2CServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusForbidden, "AGENT_STEP_NSMF_REJECTED", "plan_provider=agent_step rejects Nsmf Create")
	}))
	defer closeSMF()
	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0})
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:1", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	p, _, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := p.RunScenario(ctx, sc)
	if err == nil {
		t.Fatalf("expected failure, result=%+v", res)
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "AGENT_STEP_NSMF_REJECTED") {
		t.Fatalf("error = %v", err)
	}
}

func TestResetRejectsStaleCallback(t *testing.T) {
	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0})
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:1", NsmfApiRoot: "http://127.0.0.1:2",
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	p, _, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	if _, err := p.BindCreate(sc.RunID, testSUPI, 1, http.StatusCreated, "http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatalf("bind: %v", err)
	}
	p.mu.Lock()
	p.generation++
	for key, s := range p.sessions {
		p.tombstones[key] = s.Generation
		delete(p.sessions, key)
	}
	p.mu.Unlock()
	err := p.acceptN1N2(testSUPI, 1, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ"})
	if err == nil {
		t.Fatal("expected stale rejection")
	}
}


func TestNamfN1N2MalformedRequestIsAudited(t *testing.T) {
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0",
		NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()

	body := "not-a-multipart-body"
	req, err := http.NewRequest(http.MethodPost,
		peerURL+"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages",
		strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "multipart/related; boundary=broken")
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatalf("POST Namf: %v", err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", resp.StatusCode, responseBody)
	}

	var sawRequest, sawRejected bool
	for _, ev := range peer.Events() {
		switch ev.Type {
		case "namf.n1n2.request_received":
			sawRequest = true
			if ev.Detail["route"] != "POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages" {
				t.Fatalf("route=%v", ev.Detail["route"])
			}
			if ev.Detail["bodyBytes"] != len(body) || ev.Detail["bodySha256"] == "" {
				t.Fatalf("request evidence=%v", ev.Detail)
			}
		case "namf.n1n2.rejected":
			sawRejected = true
			if ev.Detail["status"] != http.StatusBadRequest || ev.Detail["cause"] != "INVALID_MULTIPART" {
				t.Fatalf("rejection evidence=%v", ev.Detail)
			}
		}
	}
	if !sawRequest || !sawRejected {
		t.Fatalf("audit missing: request=%v rejected=%v events=%+v", sawRequest, sawRejected, peer.Events())
	}
}

func TestUnmatchedNamfPathIsAudited(t *testing.T) {
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0",
		NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()

	req, err := http.NewRequest(http.MethodPost,
		peerURL+"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-message",
		strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatalf("POST unmatched Namf path: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", resp.StatusCode)
	}

	events := peer.Events()
	if len(events) != 1 || events[0].Type != "sbi.unmatched_request" {
		t.Fatalf("unmatched request audit=%+v", events)
	}
	if events[0].Detail["path"] != "/namf-comm/v1/ue-contexts/{id}/n1-n2-message" {
		t.Fatalf("unmatched path audit=%v", events[0].Detail["path"])
	}
}
