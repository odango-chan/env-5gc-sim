package mockamf

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
)

func TestScenarioEstablishSuccess(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := baseScenario()
	sc.Steps = append(sc.Steps, Step{Action: "release", UE: 0})
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := peer.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v\nresult=%+v", err, res)
	}
	if res.Status != "PASS" {
		t.Fatalf("status = %s", res.Status)
	}

	creates, updates, releases := smf.snapshot()
	if creates != 1 || updates != 1 || releases != 1 {
		t.Fatalf("creates=%d updates=%d releases=%d", creates, updates, releases)
	}

	delivery := smf.deliveryFor(t, testSUPI, 1)
	if delivery.Err != nil {
		t.Fatalf("Namf delivery: %v", delivery.Err)
	}
	if delivery.Status != http.StatusOK {
		t.Fatalf("Namf status=%d body=%s", delivery.Status, delivery.Body)
	}
	if delivery.ContentType != mimeJSON {
		t.Fatalf("Namf Content-Type=%q", delivery.ContentType)
	}
	var rsp n1n2Response
	if err := json.Unmarshal(delivery.Body, &rsp); err != nil {
		t.Fatalf("Namf response body %q: %v", delivery.Body, err)
	}
	if rsp.Cause != causeTransferInitiated {
		t.Fatalf("Namf cause=%q body=%s", rsp.Cause, delivery.Body)
	}
	var rawResponse map[string]any
	if err := json.Unmarshal(delivery.Body, &rawResponse); err != nil {
		t.Fatal(err)
	}
	if len(rawResponse) != 1 || rawResponse["cause"] != causeTransferInitiated {
		t.Fatalf("Namf response has non-standard fields: %v", rawResponse)
	}
	if delivery.Location != "" {
		t.Fatalf("synchronous success must not carry Location, got %q", delivery.Location)
	}

	smf.mu.Lock()
	createJSON := smf.createJSON
	createCT := smf.createCT
	createN1 := append([]byte(nil), smf.createN1...)
	updateJSON := smf.updateJSON
	updateN2 := append([]byte(nil), smf.updateN2...)
	updateTarget := smf.updateTarget
	updateDecoded := smf.updateN2Dec
	smf.mu.Unlock()

	if createJSON["supi"] != testSUPI || createJSON["pduSessionId"] != float64(1) {
		t.Fatalf("Create JSON identity = %v", createJSON)
	}
	if createJSON["smContextStatusUri"] != peer.cfg.AMFApiRoot+"/namf-callback/v1/"+testSUPI+"/sm-context-status/1" {
		t.Fatalf("smContextStatusUri = %v", createJSON["smContextStatusUri"])
	}
	n1Ref, _ := createJSON["n1SmMsg"].(map[string]any)
	if n1Ref["contentId"] != contentID5GNAS {
		t.Fatalf("n1SmMsg contentId = %v", n1Ref)
	}
	if !strings.HasPrefix(createCT, multipartMixed) {
		t.Fatalf("Create Content-Type = %q", createCT)
	}
	if len(createN1) < 4 || createN1[0] != codecadapter.EPD5GSM || createN1[1]&0x0f != 1 {
		t.Fatalf("Create N1 header = %x", createN1)
	}
	if updateJSON["n2SmInfoType"] != "PDU_RES_SETUP_RSP" {
		t.Fatalf("update JSON = %v", updateJSON)
	}
	n2Ref, _ := updateJSON["n2SmInfo"].(map[string]any)
	if n2Ref["contentId"] != contentIDNGAP {
		t.Fatalf("n2SmInfo contentId = %v", n2Ref)
	}
	if !strings.HasSuffix(updateTarget, "/modify") {
		t.Fatalf("update target = %s", updateTarget)
	}
	if !updateDecoded.RANAddress.Equal(net.ParseIP("10.10.0.8")) ||
		updateDecoded.RANTeid != 1001 || len(updateDecoded.QosFlowIDs) != 1 || updateDecoded.QosFlowIDs[0] != 1 {
		t.Fatalf("SMF decoded N2 response = %+v", updateDecoded)
	}
	wantN2, err := codecadapter.EncodeSetupResponse(codecadapter.N2SetupResponse{
		RANAddress: net.ParseIP("10.10.0.8"), RANTeid: 1001, QosFlowIDs: []uint8{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(updateN2) != string(wantN2) {
		t.Fatalf("N2 = %x want %x", updateN2, wantN2)
	}

	sess, ok := peer.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateReleased {
		t.Fatalf("session state = %s", sess.State)
	}
	if sess.ReleaseStatus != http.StatusNoContent {
		t.Fatalf("release status = %d", sess.ReleaseStatus)
	}
	if !strings.HasPrefix(sess.LogicalURI, smfURL+"/nsmf-pdusession/v1/sm-contexts/") {
		t.Fatalf("logical URI = %s", sess.LogicalURI)
	}
	if sess.EffectiveURI != strings.TrimRight(sess.LogicalURI, "/")+"/release" {
		t.Fatalf("effective URI = %s", sess.EffectiveURI)
	}
	var routed []string
	for _, ev := range res.Events {
		if ev.Type == "nsmf.routing.bound" {
			routed = append(routed, ev.Detail["effectiveRequestUri"].(string))
		}
	}
	if len(routed) != 2 ||
		!strings.HasSuffix(routed[0], "/modify") ||
		!strings.HasSuffix(routed[1], "/release") {
		t.Fatalf("routing audit = %v", routed)
	}

	var sawRequest, sawParsed, sawAccepted bool
	for _, ev := range res.Events {
		switch ev.Type {
		case "namf.n1n2.request_received":
			sawRequest = true
			if ev.Detail["route"] != "POST /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages" {
				t.Fatalf("Namf route audit = %v", ev.Detail["route"])
			}
			if ev.Detail["httpProto"] != "HTTP/2.0" {
				t.Fatalf("Namf protocol audit = %v", ev.Detail["httpProto"])
			}
			if bytes, ok := ev.Detail["bodyBytes"].(int); !ok || bytes <= 0 {
				t.Fatalf("Namf body size audit = %v", ev.Detail)
			}
			if ev.Detail["bodySha256"] == "" || ev.Detail["bodySha256"] == nil {
				t.Fatalf("Namf digest audit = %v", ev.Detail)
			}
		case "namf.n1n2.parsed":
			sawParsed = true
			if ev.Detail["pduSessionId"] != uint8(1) || ev.Detail["ngapIeType"] != "PDU_RES_SETUP_REQ" {
				t.Fatalf("parse audit = %v", ev.Detail)
			}
			if ev.Detail["upfTeid"] != uint32(2001) {
				t.Fatalf("UPF TEID audit = %v", ev.Detail["upfTeid"])
			}
		case "namf.n1n2.accepted":
			sawAccepted = ev.SUPI == testSUPI && ev.PSI == 1 &&
				ev.Detail["cause"] == causeTransferInitiated &&
				ev.Detail["status"] == http.StatusOK
		}
	}
	if !sawRequest || !sawParsed || !sawAccepted {
		t.Fatalf("Namf audit missing: request=%v parsed=%v accepted=%v", sawRequest, sawParsed, sawAccepted)
	}
}

func TestTwoUEParallelEstablishment(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := Scenario{
		Version: "mock-amf/v1alpha1",
		Name:    "establish-two-ue",
		RunID:   "run-test-two",
		UEs: []UEScenario{
			{
				SUPI: testSUPI, PDUSessionID: 1, DNN: "internet",
				SNSSAI: SNSSAI{SST: 1, SD: "000001"},
				NAS:    NASInput{PTI: 1, PDUSessionType: "IPV4", SSCMode: 1},
				RAN:    RANInput{N3Address: "10.10.0.8", N3Teid: 1001, QosFlowIDs: []uint8{1}},
			},
			{
				SUPI: testSUPI2, PDUSessionID: 2, DNN: "internet",
				SNSSAI: SNSSAI{SST: 1, SD: "000001"},
				NAS:    NASInput{PTI: 2, PDUSessionType: "IPV4", SSCMode: 1},
				RAN:    RANInput{N3Address: "10.10.0.9", N3Teid: 1002, QosFlowIDs: []uint8{1}},
			},
		},
		Steps: []Step{
			{Action: "create", UE: 0},
			{Action: "create", UE: 1},
			{Action: "await-n1n2", UE: 0},
			{Action: "await-n1n2", UE: 1},
			{Action: "update-setup-response", UE: 0},
			{Action: "update-setup-response", UE: 1},
			{Action: "release", UE: 0},
			{Action: "release", UE: 1},
		},
	}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := peer.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v result=%+v", err, res)
	}

	creates, _, _ := smf.snapshot()
	if creates != 2 {
		t.Fatalf("creates = %d", creates)
	}
	for _, tc := range []struct {
		supi string
		psi  uint8
	}{{testSUPI, 1}, {testSUPI2, 2}} {
		delivery := smf.deliveryFor(t, tc.supi, tc.psi)
		if delivery.Err != nil || delivery.Status != http.StatusOK {
			t.Fatalf("%s/%d delivery = %+v", tc.supi, tc.psi, delivery)
		}
		var rsp n1n2Response
		if err := json.Unmarshal(delivery.Body, &rsp); err != nil {
			t.Fatalf("%s/%d response body: %v", tc.supi, tc.psi, err)
		}
		if rsp.Cause != causeTransferInitiated {
			t.Fatalf("%s/%d cause = %q", tc.supi, tc.psi, rsp.Cause)
		}
		sess, ok := peer.Session(tc.supi, tc.psi)
		if !ok {
			t.Fatalf("%s/%d session missing", tc.supi, tc.psi)
		}
		if sess.N1N2 == nil || sess.N1N2.UPFTeid != 2001 {
			t.Fatalf("%s/%d N1N2 = %+v", tc.supi, tc.psi, sess.N1N2)
		}
		if sess.State != stateReleased {
			t.Fatalf("%s/%d state = %s", tc.supi, tc.psi, sess.State)
		}
		if sess.TransactionID == "" {
			t.Fatalf("%s/%d transaction identity missing", tc.supi, tc.psi)
		}
	}
	// Distinct sessions must not share the same transaction or RAN TEID.
	a, _ := peer.Session(testSUPI, 1)
	b, _ := peer.Session(testSUPI2, 2)
	if a.TransactionID == b.TransactionID {
		t.Fatalf("transactions collided: %s", a.TransactionID)
	}
	smf.mu.Lock()
	decoded := smf.updateN2Dec
	smf.mu.Unlock()
	if decoded.RANTeid == 0 {
		t.Fatal("last decoded RAN TEID is zero")
	}
}

func TestN1OptionalEPCOIsEncodedIntoCreate(t *testing.T) {
	// ePCO is the facade's declared projection-only boundary: the representable
	// MS option subset is encoded by the pinned Free5GC value type, but the
	// facade does not project the IE, so the Create N1 decode stays
	// NOT_QUALIFIED even though the bytes re-encode identically.
	for _, tc := range []struct {
		name           string
		epco           []EPCOOption
		wantEPCOWire   []byte
		wantProjection bool
	}{
		{name: "without ePCO", epco: nil, wantEPCOWire: nil},
		{
			name:           "with representable ePCO option",
			epco:           []EPCOOption{{ProtocolID: 0x0003}},
			wantEPCOWire:   []byte{0x7b, 0x00, 0x04, 0x80, 0x00, 0x03, 0x00},
			wantProjection: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			smf := newFakeSMF(t)
			smfURL, closeSMF := startH2CServer(t, smf.handler())
			defer closeSMF()
			sc := baseScenario()
			sc.UEs[0].NAS.EPCO = tc.epco
			sc.Steps = []Step{{Action: "create", UE: 0}, {Action: "release", UE: 0}}
			cfg := Config{
				Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
				Routing: RoutingLocationFollow, Scenario: &sc,
			}
			peer, peerURL, closePeer := startPeerForTest(t, cfg)
			defer closePeer()
			smf.peerURL = peerURL
			smf.selfURL = smfURL
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := peer.RunScenario(ctx, sc); err != nil {
				t.Fatalf("RunScenario: %v", err)
			}
			smf.mu.Lock()
			n1 := append([]byte(nil), smf.createN1...)
			smf.mu.Unlock()
			decoded, outcome, err := codecadapter.DecodeEstablishmentRequest(n1)
			if err != nil {
				t.Fatalf("decode created N1: %v", err)
			}
			if decoded.PduSessionID != 1 || decoded.PTI != 1 {
				t.Fatalf("decoded N1 = %+v", decoded)
			}
			if tc.wantEPCOWire == nil {
				if bytes.Contains(n1, []byte{0x7b}) {
					t.Fatalf("Create N1 unexpectedly carries ePCO: %x", n1)
				}
			} else if !bytes.HasSuffix(n1, tc.wantEPCOWire) {
				t.Fatalf("Create N1 = %x, want ePCO suffix %x", n1, tc.wantEPCOWire)
			}
			if outcome.ProjectionOnly != tc.wantProjection {
				t.Fatalf("projectionOnly = %t, want %t (outcome %+v)",
					outcome.ProjectionOnly, tc.wantProjection, outcome)
			}
			if outcome.ProjectionOnly && outcome.Qualified {
				t.Fatalf("projection-only outcome claimed qualified: %+v", outcome)
			}
		})
	}
}

// TestN1UnrepresentableEPCOFailsClosed proves the Mock AMF never hand-encodes an
// ePCO option the shared facade cannot represent: the scenario is rejected at
// validation time, so no Create can be sent.
func TestN1UnrepresentableEPCOFailsClosed(t *testing.T) {
	sc := baseScenario()
	sc.UEs[0].NAS.EPCO = []EPCOOption{{ProtocolID: 0x0001, ValueHex: "01"}}
	err := sc.Validate()
	if err == nil {
		t.Fatal("unrepresentable ePCO was accepted")
	}
	if !strings.Contains(err.Error(), "projection-only") {
		t.Fatalf("error = %v, want the explicit projection-only boundary", err)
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
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1",
		Routing: RoutingLocationFollow,
	}
	p, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BindCreate("run", testSUPI, 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/x"); err != nil {
		t.Fatal(err)
	}

	reset := func(reuse bool) {
		body := []byte(`{"reuseKeys":false}`)
		if reuse {
			body = []byte(`{"reuseKeys":true}`)
		}
		req, _ := http.NewRequest(http.MethodPost, peerURL+"/mock-amf/v1/reset", strings.NewReader(string(body)))
		resp, err := NewH2CClient().Do(req)
		if err != nil {
			t.Fatalf("reset: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("reset status = %d", resp.StatusCode)
		}
	}

	reset(false)
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("stale callback status = %d body=%s", resp.StatusCode, responseBody)
	}
	var problem problemDetails
	if err := json.Unmarshal(responseBody, &problem); err != nil {
		t.Fatal(err)
	}
	if problem.Cause != "STALE_SM_CONTEXT" {
		t.Fatalf("stale callback cause = %q", problem.Cause)
	}
	// A new Create for the retired key is refused: the wire cannot prove which
	// transaction it belongs to.
	if _, err := p.BeginCreate(testSUPI, 1); err == nil {
		t.Fatal("expected ambiguity rejection for a retired key")
	} else if !strings.Contains(err.Error(), "retired key") {
		t.Fatalf("error = %v", err)
	}

	// With an explicit key-reuse reset (the caller has drained/rotated the
	// listener) the same key can be used by a new transaction.
	reset(true)
	if _, err := p.BeginCreate(testSUPI, 1); err != nil {
		t.Fatalf("BeginCreate after reuse reset: %v", err)
	}
	if _, err := p.BindCreate("run-2", testSUPI, 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/y"); err != nil {
		t.Fatalf("BindCreate after reuse reset: %v", err)
	}
	resp, responseBody = postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post-reset callback status = %d body=%s", resp.StatusCode, responseBody)
	}
}

func TestNamfMalformedRequestIsAudited(t *testing.T) {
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
	if resp.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("problem content type = %q", resp.Header.Get("Content-Type"))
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
			if ev.Detail["httpProto"] != "HTTP/2.0" {
				t.Fatalf("protocol evidence=%v", ev.Detail)
			}
		case "namf.n1n2.rejected":
			sawRejected = true
			if ev.Detail["status"] != http.StatusBadRequest || ev.Detail["cause"] != "INVALID_MULTIPART" {
				t.Fatalf("rejection evidence=%v", ev.Detail)
			}
		}
	}
	if !sawRequest || !sawRejected {
		t.Fatalf("audit missing: request=%v rejected=%v", sawRequest, sawRejected)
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
	req.Header.Set("Content-Type", mimeJSON)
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
	if events[0].Detail["path"] != "/namf-comm/v1/ue-contexts/{id}/{id}" {
		t.Fatalf("unmatched path audit=%v", events[0].Detail["path"])
	}
}

func TestWrongMethodIsAuditedAsMethodNotAllowed(t *testing.T) {
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0",
		NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()

	req, err := http.NewRequest(http.MethodGet,
		peerURL+"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatalf("GET Namf path: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d, want 405", resp.StatusCode)
	}
	if resp.Header.Get("Allow") != http.MethodPost {
		t.Fatalf("Allow = %q", resp.Header.Get("Allow"))
	}
	events := peer.Events()
	if len(events) != 1 || events[0].Type != "sbi.method_not_allowed" {
		t.Fatalf("method audit=%+v", events)
	}
}

func TestRedactedLoggingNeverPrintsFullSUPIOrBody(t *testing.T) {
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0",
		NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	}
	var logBuf strings.Builder
	peer, peerURL, closePeer := startPeerForTestWithLogger(t, cfg, &logBuf)
	defer closePeer()

	// 1. A valid request whose body must not appear in the log.
	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	postNamf(t, peerURL, testSUPI, ct, body)
	_ = peer

	// 2. An unmatched path carrying a synthetic SUPI and an opaque reference.
	const bogusSUPI = "imsi-999700000000777"
	const opaqueRef = "opaqueSessionRefABC123"
	req, err := http.NewRequest(http.MethodGet,
		peerURL+"/namf-comm/v1/ue-contexts/"+bogusSUPI+"/"+opaqueRef+"/n1-n2-messages", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unmatched status = %d", resp.StatusCode)
	}

	// 3. A rejected request whose client-controlled Content-Type embeds a SUPI.
	const headerSUPI = "imsi-999700000000888"
	req, err = http.NewRequest(http.MethodPost,
		peerURL+"/namf-comm/v1/ue-contexts/"+testSUPI+"/n1-n2-messages", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "multipart/related; boundary="+headerSUPI)
	resp, err = NewH2CClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed Content-Type status = %d", resp.StatusCode)
	}

	logged := logBuf.String()
	if logged == "" {
		t.Fatal("expected protocol log lines")
	}
	for _, forbidden := range []string{
		testSUPI, bogusSUPI, headerSUPI, opaqueRef,
		testN2SetupRequest, "bodySha256=sha256:",
	} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("log leaked %q: %s", forbidden, logged)
		}
	}
	if !strings.Contains(logged, "/namf-comm/v1/ue-contexts/{id}/{id}/n1-n2-messages") {
		t.Fatalf("unmatched path was not templated: %s", logged)
	}
	if !strings.Contains(logged, "contentType=multipart/related") {
		t.Fatalf("sanitized media type missing: %s", logged)
	}
}

func TestSanitizeContentTypeAndPath(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"multipart/related; type=\"application/json\"; boundary=abc", "multipart/related"},
		{"application/json", "application/json"},
		{"application/vnd.3gpp.ngap", "application/vnd.3gpp.ngap"},
		{"multipart/related; boundary=imsi-999700000000001", "multipart/related"},
		{"text/plain\r\nX-Injected: 1", "<invalid>"},
		{"totally broken", "<invalid>"},
	} {
		if got := sanitizeContentType(tc.raw); got != tc.want {
			t.Fatalf("sanitizeContentType(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	for _, tc := range []struct{ raw, want string }{
		{"/namf-comm/v1/ue-contexts/imsi-999700000000001/n1-n2-messages", "/namf-comm/v1/ue-contexts/{id}/n1-n2-messages"},
		{"/namf-callback/v1/imsi-999700000000001/sm-context-status/1", "/namf-callback/v1/{id}/sm-context-status/{id}"},
		{"/nsmf-pdusession/v1/sm-contexts/ref-1/modify", "/nsmf-pdusession/v1/sm-contexts/{id}/modify"},
		{"/custom/namf-comm/v1/unknown", "/{id}/namf-comm/v1/{id}"},
		{"/", "/"},
		{"", "/"},
	} {
		if got := safeRequestPath(tc.raw); got != tc.want {
			t.Fatalf("safeRequestPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
