package mockamf

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
)

const (
	testSUPI  = "imsi-999700000000001"
	testSUPI2 = "imsi-999700000000002"
	// OpenAMSM asn1c-generated APER for PDUSessionResourceSetupRequestTransfer
	// (UPF 10.10.0.1/2001, IPv4, QFI 1).
	testN2SetupRequest = "000003008b000a01f00a0a0001000007d100860001000088000700010000091c00"
)

// testN2ReleaseCommandTransfer is the OpenAMSM asn1c APER for
// PDUSessionResourceReleaseCommandTransfer: one Cause IE (radio-network). The
// Mock AMF consumes this root through the shared Codec facade, so the fixture
// must be a real transfer rather than a filler octet.
var testN2ReleaseCommandTransfer = []byte{0x10}

// testN1EstablishmentAccept is the provider's independent C2 evidence vector
// (NAS-C2-OPENAMSM-ENC-001). The peer validates the N1 header and, with the
// single shared Codec facade, the whole message, so test N1 content must be a
// real 5GSM message rather than a bare header.
var testN1EstablishmentAccept = func() []byte {
	raw, err := hex.DecodeString("2e0101c211000901000631310101ff01060261a80261a82905010a0a0008220401000001")
	if err != nil {
		panic(err)
	}
	return raw
}()

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := decodeHex(s)
	if err != nil {
		t.Fatalf("hex: %v", err)
	}
	return b
}

// testN1 builds a valid 5GSM PDU Session Establishment Accept for a PDU session.
func testN1(psi uint8) []byte {
	raw := append([]byte(nil), testN1EstablishmentAccept...)
	raw[1] = psi & 0x0f
	return raw
}

// mustEncodeReleaseResponse encodes the N2 PDU_RES_REL_RSP through the shared
// Codec facade, exactly as production does.
func mustEncodeReleaseResponse(t *testing.T) []byte {
	t.Helper()
	raw, err := codecadapter.EncodeReleaseResponse()
	if err != nil {
		t.Fatalf("encode N2 release response: %v", err)
	}
	return raw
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

func startPeerForTest(t *testing.T, cfg Config) (*Peer, string, func()) {
	return startPeerForTestWithLogger(t, cfg, nil)
}

// startPeerForTestWithLogger starts a peer whose protocol log goes to logBuf.
func startPeerForTestWithLogger(t *testing.T, cfg Config, logBuf *strings.Builder) (*Peer, string, func()) {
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
	var logger *log.Logger
	if logBuf != nil {
		logger = log.New(logBuf, "", 0)
	}
	peer := NewPeer(cfg, logger)
	srv := NewH2CServer(peer.Handler())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ln); close(done) }()
	return peer, "http://" + actual, func() {
		_ = srv.Shutdown(context.Background())
		<-done
	}
}

// validN1N2Request builds a contract-shaped N1N2MessageTransfer request. The
// mutate callback may adjust the JSON root and/or the binary parts before the
// multipart body is assembled.
func validN1N2Request(t *testing.T, supi string, psi uint8, mutate func(root map[string]any, parts *[]Part)) (string, []byte) {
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
	parts := []Part{
		{ContentID: "5gnas-sm", ContentType: mime5GNAS, Data: testN1(psi)},
		{ContentID: "ngap-sm", ContentType: mimeNGAP, Data: mustDecodeHex(t, testN2SetupRequest)},
	}
	if mutate != nil {
		mutate(root, &parts)
	}
	all := append([]Part{{ContentID: "root", ContentType: mimeJSON, Data: mustMarshal(t, root)}}, parts...)
	ct, body, err := BuildMultipartRelated(all)
	if err != nil {
		t.Fatalf("build multipart: %v", err)
	}
	return ct, body
}

// namfDelivery is one Namf N1N2MessageTransfer response observed by the fake
// SMF, i.e. the Mock AMF's own answer.
type namfDelivery struct {
	SUPI        string
	PSI         uint8
	Status      int
	ContentType string
	Body        []byte
	Location    string
	Err         error
}

// failureNotify is one N1N2MsgTxfrFailureNotification received by the fake SMF.
type failureNotify struct {
	Body          n1n2MsgTxfrFailureNotification
	Raw           []byte
	MatchedTarget string
	Status        int
}

// fakeSMF mirrors the real OpenAMSM SMF SBI surface this peer talks to. It
// deliberately reproduces the real handler rules that matter here:
//   - Create requires a multipart/related body with a resolvable N1 part;
//   - Update requires n2SmInfoType=PDU_RES_SETUP_RSP and decodes the N2 Transfer;
//   - a failure notification is only accepted when its n1n2MsgDataUri equals the
//     Location the AMF returned on the 202 response (smf/namf-handler.c
//     smf_sess_find_by_paging_n1n2message_location).
type fakeSMF struct {
	t       *testing.T
	peerURL string
	selfURL string
	client  *http.Client

	mu           sync.Mutex
	creates      int
	updates      int
	releases     int
	createJSON   map[string]any
	createN1     []byte
	createCT     string
	createRaw    []byte
	location     string
	updateJSON   map[string]any
	updateN2     []byte
	updateTarget string
	updateN2Dec  codecadapter.N2SetupResponse
	deliveries   []namfDelivery
	paging       map[string]string
	failures     []failureNotify
	n1Part       bool
	n2Part       bool
	omitFailure  bool
	// createBodyN1N2 makes the fake SMF return the native CreateSMContext
	// body (N1 + N2 setup request parts) instead of a Namf transfer.
	createBodyN1N2 bool
	// omitNamfDelivery suppresses the asynchronous Namf N1N2 transfer after a
	// successful Create. Tests that assert the pre-transfer session state need
	// it, otherwise the assertion races the delivery goroutine (same ordering
	// class as env-5gc-sim#84).
	omitNamfDelivery bool
	// deliverAfterBind makes the fake SMF initiate the N1N2 transfer only once
	// the peer has bound the SM Context returned by Create. Tests that assert a
	// per-UE rejection policy need that ordering: the peer's early-callback path
	// answers 200 N1_N2_TRANSFER_INITIATED and later attaches the buffered
	// transfer as CONSUMED, which is correct for a callback that beat the 201 but
	// cannot express a rejection policy. See issue #88.
	deliverAfterBind bool
	// Release request capture and deterministic response control.
	releaseTarget    string
	releaseContent   string
	releaseBody      []byte
	releaseUserAgent string
	releaseStatus    int
	releaseResponse  []byte
	releaseDelay     time.Duration
	// UE-requested release exchange.
	ueReleaseRequest  int
	ueReleaseComplete int
	ueReleaseN2       int
	ueCommandN1       []byte
	ueRequestN1       []byte
	ueReleaseN2Part   []byte
	// Joint N1 0xD4 + N2 PDU_RES_REL_RSP continuation captured from ONE update.
	ueReleaseJoint          int
	ueReleaseJointN1        []byte
	ueReleaseJointN2        []byte
	ueReleaseJointN1CID     string
	ueReleaseJointN2CID     string
	ueReleaseJointRequestID string
	// ueReleaseN2Payload overrides the PDU_RES_REL_CMD transfer the fake SMF
	// returns, so a test can assert the peer's fail-closed handling of an
	// invalid release-command container.
	ueReleaseN2Payload []byte
	// identityAware applies the Host/Plugin X-CA-Request-Id deduplication
	// contract: same id+same body replays the original status without a second
	// side effect, same id+different body conflicts, and a new id is a new
	// logical request.
	identityAware       bool
	seenRequestIDs      map[string]requestIdentitySeen
	identityRequestIDs  []string
	identityBodyDigests []string
	identityDeduped     int
	identityConflicts   int
	// UE-requested modify exchange.
	ueModifyRequest    int
	ueModifyComplete   int
	ueModifyN2         int
	ueModifyRequestN1  []byte
	ueModifyCommandN1  []byte
	ueModifyN2Part     []byte
	commandPSIOverride uint8
	commandPTIOverride uint8
	commandQFIOverride uint8
	// Indirect-communication headers observed on the Nsmf facade requests.
	createUserAgent     string
	createTargetAPIRoot string
	updateUserAgent     string
	updateTargetAPIRoot string
	userAgentsOnFailure string
}

func newFakeSMF(t *testing.T) *fakeSMF {
	return &fakeSMF{
		t:              t,
		client:         NewH2CClient(),
		paging:         map[string]string{},
		n1Part:         true,
		n2Part:         true,
		seenRequestIDs: map[string]requestIdentitySeen{},
	}
}

// requestIdentitySeen is the fake Host dedup state for one X-CA-Request-Id.
type requestIdentitySeen struct {
	digest string
	status int
}

// statusCapture records the status a handler chose while passing the write
// through, so a replay can return the exact original status.
type statusCapture struct {
	http.ResponseWriter
	status int
}

func (s *statusCapture) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusCapture) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (f *fakeSMF) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts", f.handleCreate)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/modify", f.handleModify)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/release", f.handleRelease)
	mux.HandleFunc("POST /nsmf-callback/v1/n1-n2-failure-notify", f.handleFailureNotification)
	return mux
}

func (f *fakeSMF) handleCreate(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	contentType := r.Header.Get("Content-Type")
	parts, err := ParseMultipartRelated(contentType, body, 1<<20)
	if err != nil {
		f.t.Errorf("fake SMF create multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var rootJSON map[string]any
	byID := map[string][]byte{}
	for _, p := range parts {
		byID[p.ContentID] = p.Data
		if strings.HasPrefix(strings.ToLower(p.ContentType), "application/json") {
			if err := json.Unmarshal(p.Data, &rootJSON); err != nil {
				f.t.Errorf("fake SMF create JSON: %v", err)
			}
		}
	}
	if rootJSON == nil {
		http.Error(w, "missing root", http.StatusBadRequest)
		return
	}
	contentID := ""
	if n1, ok := rootJSON["n1SmMsg"].(map[string]any); ok {
		contentID, _ = n1["contentId"].(string)
	}
	n1 := byID[contentID]
	if len(n1) == 0 {
		f.t.Errorf("fake SMF create: N1 part %q missing", contentID)
		http.Error(w, "missing N1", http.StatusBadRequest)
		return
	}
	supi, _ := rootJSON["supi"].(string)
	psiFloat, _ := rootJSON["pduSessionId"].(float64)

	f.mu.Lock()
	f.creates++
	f.createJSON = rootJSON
	f.createN1 = append([]byte(nil), n1...)
	f.createCT = contentType
	f.createRaw = append([]byte(nil), body...)
	f.createUserAgent = r.Header.Get("User-Agent")
	f.createTargetAPIRoot = r.Header.Get(sbiTargetAPIRootHeader)
	f.location = fmt.Sprintf("%s/nsmf-pdusession/v1/sm-contexts/ref-%d", f.selfURL, f.creates)
	location := f.location
	f.mu.Unlock()

	if f.createBodyN1N2 {
		accept := testN1(n1[1])
		accept[2] = n1[2]
		root := mustMarshal(f.t, map[string]any{
			"pduSessionId": psiFloat,
			"n1SmMsg":      map[string]any{"contentId": contentID5GNAS},
			"n2SmInfoType": "PDU_RES_SETUP_REQ",
			"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
		})
		ct, body, err := BuildMultipartRelated([]Part{
			{ContentID: "root", ContentType: mimeJSON, Data: root},
			{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: accept},
			{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: mustDecodeHex(f.t, testN2SetupRequest)},
		})
		if err != nil {
			f.t.Errorf("fake SMF create body: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Location", location)
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
		return
	}

	w.Header().Set("Location", location)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{}`))

	if f.omitNamfDelivery {
		return
	}
	if f.deliverAfterBind {
		go f.deliverNamfAfterBind(supi, uint8(psiFloat))
		return
	}
	go f.deliverNamf(supi, uint8(psiFloat))
}

// deliverNamfAfterBind waits until the peer has bound the SM Context and only
// then initiates the SMF N1N2 transfer. A real SMF starts that transfer inside
// its completed Create procedure; delivering earlier exercises the peer's
// early-callback buffer instead of the configured per-UE policy, so the result
// would depend on goroutine scheduling rather than on the scenario.
func (f *fakeSMF) deliverNamfAfterBind(supi string, psi uint8) {
	ctx, cancel := context.WithTimeout(f.t.Context(), 5*time.Second)
	defer cancel()
	for {
		if f.peerHasBoundSession(ctx, supi, psi) {
			f.deliverNamf(supi, psi)
			return
		}
		select {
		case <-ctx.Done():
			// The test owns the failure when its own context is still live; a
			// finished test must not be logged into from this goroutine.
			if f.t.Context().Err() == nil {
				f.t.Errorf("fake SMF: peer did not bind %s/%d before the N1N2 transfer", supi, psi)
			}
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// peerHasBoundSession reads the peer's public session projection. It is test
// synchronization only; the fake SMF asserts no product state through it.
func (f *fakeSMF) peerHasBoundSession(ctx context.Context, supi string, psi uint8) bool {
	if f.peerURL == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.peerURL+"/mock-amf/v1/sessions", nil)
	if err != nil {
		return false
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Sessions []struct {
			SUPI string `json:"supi"`
			PSI  uint8  `json:"pduSessionId"`
		} `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	for _, s := range payload.Sessions {
		if s.SUPI == supi && s.PSI == psi {
			return true
		}
	}
	return false
}

func (f *fakeSMF) deliverNamf(supi string, psi uint8) {
	f.mu.Lock()
	n1Part, n2Part, omitFailure := f.n1Part, f.n2Part, f.omitFailure
	peerURL := f.peerURL
	selfURL := f.selfURL
	f.mu.Unlock()

	root := map[string]any{
		"pduSessionId": psi,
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
	parts := []Part{{ContentID: "root", ContentType: mimeJSON, Data: mustMarshal(f.t, root)}}
	if n1Part {
		root["n1MessageContainer"] = map[string]any{
			"n1MessageClass":   "SM",
			"n1MessageContent": map[string]any{"contentId": "5gnas-sm"},
		}
		parts[0].Data = mustMarshal(f.t, root)
		parts = append(parts, Part{ContentID: "5gnas-sm", ContentType: mime5GNAS, Data: testN1(psi)})
	}
	if n2Part {
		parts = append(parts, Part{ContentID: "ngap-sm", ContentType: mimeNGAP, Data: mustDecodeHex(f.t, testN2SetupRequest)})
	}
	if !omitFailure {
		root["n1n2FailureTxfNotifURI"] = selfURL + "/nsmf-callback/v1/n1-n2-failure-notify"
		parts[0].Data = mustMarshal(f.t, root)
	}
	ct, body, err := BuildMultipartRelated(parts)
	if err != nil {
		f.t.Errorf("build namf: %v", err)
		return
	}
	req, err := http.NewRequest(http.MethodPost,
		peerURL+"/namf-comm/v1/ue-contexts/"+supi+"/n1-n2-messages", strings.NewReader(string(body)))
	if err != nil {
		f.t.Errorf("namf request: %v", err)
		return
	}
	req.Header.Set("Content-Type", ct)
	delivery := namfDelivery{SUPI: supi, PSI: psi}
	resp, err := f.client.Do(req)
	if err != nil {
		delivery.Err = err
		f.recordDelivery(delivery)
		return
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	delivery.Status = resp.StatusCode
	delivery.Body = responseBody
	delivery.ContentType = resp.Header.Get("Content-Type")
	delivery.Location = resp.Header.Get("Location")
	f.recordDelivery(delivery)

	if resp.StatusCode == http.StatusAccepted && delivery.Location != "" {
		f.mu.Lock()
		f.paging[delivery.Location] = sessionKey(supi, psi)
		f.mu.Unlock()
	}
}

func (f *fakeSMF) recordDelivery(d namfDelivery) {
	f.mu.Lock()
	f.deliveries = append(f.deliveries, d)
	f.mu.Unlock()
}

func (f *fakeSMF) handleModify(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if f.identityAware {
		f.handleIdentityModify(w, r, body)
		return
	}
	f.dispatchModify(w, r, body)
}

// handleIdentityModify is a narrow fake of the Host/Plugin identity layer. It
// deliberately does not apply a second business transition for a replay.
func (f *fakeSMF) handleIdentityModify(w http.ResponseWriter, r *http.Request, body []byte) {
	id := strings.TrimSpace(r.Header.Get(headerExternalRequestID))
	if id == "" {
		f.t.Errorf("identity-aware update has no %s", headerExternalRequestID)
		http.Error(w, "missing request identity", http.StatusBadRequest)
		return
	}
	digest := sha256Hex(body)
	f.mu.Lock()
	f.identityRequestIDs = append(f.identityRequestIDs, id)
	f.identityBodyDigests = append(f.identityBodyDigests, digest)
	previous, seen := f.seenRequestIDs[id]
	f.mu.Unlock()
	if seen {
		if previous.digest != digest {
			f.mu.Lock()
			f.identityConflicts++
			f.mu.Unlock()
			writeProblem(w, http.StatusConflict, "REQUEST_ID_BODY_CONFLICT",
				"same X-CA-Request-Id was sent with a different body")
			return
		}
		f.mu.Lock()
		f.identityDeduped++
		f.mu.Unlock()
		w.WriteHeader(previous.status)
		return
	}
	capture := &statusCapture{ResponseWriter: w}
	f.dispatchModify(capture, r, body)
	status := capture.status
	if status == 0 {
		status = http.StatusOK
	}
	f.mu.Lock()
	f.seenRequestIDs[id] = requestIdentitySeen{digest: digest, status: status}
	f.mu.Unlock()
}

func (f *fakeSMF) dispatchModify(w http.ResponseWriter, r *http.Request, body []byte) {
	parts, err := ParseMultipartRelated(r.Header.Get("Content-Type"), body, 1<<20)
	if err != nil {
		f.t.Errorf("fake SMF modify multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var rootJSON map[string]any
	var n2 []byte
	byID := map[string][]byte{}
	for _, p := range parts {
		byID[p.ContentID] = p.Data
		if strings.HasPrefix(strings.ToLower(p.ContentType), "application/json") {
			if err := json.Unmarshal(p.Data, &rootJSON); err != nil {
				f.t.Errorf("modify JSON: %v", err)
			}
		}
	}

	// UE-requested release: N1 Release Request / Release Complete.
	if ref, ok := rootJSON["n1SmMsg"].(map[string]any); ok {
		cid, _ := ref["contentId"].(string)
		n1 := byID[cid]
		if len(n1) < 4 {
			http.Error(w, "missing n1SmMsg part", http.StatusBadRequest)
			return
		}
		if n1[3] == codec.NASMessageCodeReleaseComplete {
			if n2Type, _ := rootJSON["n2SmInfoType"].(string); n2Type == "PDU_RES_REL_RSP" {
				refN2, _ := rootJSON["n2SmInfo"].(map[string]any)
				n2ID, _ := refN2["contentId"].(string)
				n2 := byID[n2ID]
				if len(n2) == 0 {
					http.Error(w, "missing joint N2 release response", http.StatusBadRequest)
					return
				}
				f.mu.Lock()
				f.ueReleaseJoint++
				f.ueReleaseJointN1 = append([]byte(nil), n1...)
				f.ueReleaseJointN2 = append([]byte(nil), n2...)
				f.ueReleaseJointN1CID = cid
				f.ueReleaseJointN2CID = n2ID
				f.ueReleaseJointRequestID = r.Header.Get(headerExternalRequestID)
				f.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		switch n1[3] {
		case codec.NASMessageCodeReleaseRequest, codec.NASMessageCodeReleaseComplete:
			f.handleUEReleaseUpdate(w, n1)
		case codec.NASMessageCodeModificationRequest, codec.NASMessageCodeModificationComplete:
			f.handleUEModifyUpdate(w, n1)
		default:
			http.Error(w, "unsupported N1 message", http.StatusBadRequest)
		}
		return
	}
	// RAN N2 Modify Response.
	if got, _ := rootJSON["n2SmInfoType"].(string); got == "PDU_RES_MOD_RSP" {
		ref, _ := rootJSON["n2SmInfo"].(map[string]any)
		cid, _ := ref["contentId"].(string)
		if len(byID[cid]) == 0 {
			http.Error(w, "missing N2 modify response", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.ueModifyN2++
		f.ueModifyN2Part = append([]byte(nil), byID[cid]...)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// RAN N2 Release Response.
	if got, _ := rootJSON["n2SmInfoType"].(string); got == "PDU_RES_REL_RSP" {
		ref, _ := rootJSON["n2SmInfo"].(map[string]any)
		cid, _ := ref["contentId"].(string)
		if len(byID[cid]) == 0 {
			http.Error(w, "missing N2 release response", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.ueReleaseN2++
		f.ueReleaseN2Part = append([]byte(nil), byID[cid]...)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if ref, ok := rootJSON["n2SmInfo"].(map[string]any); ok {
		contentID, _ := ref["contentId"].(string)
		n2 = byID[contentID]
	}
	if n2 == nil {
		http.Error(w, "missing n2SmInfo", http.StatusBadRequest)
		return
	}
	decoded, _, err := codecadapter.DecodeSetupResponse(n2)
	if err != nil {
		f.t.Errorf("fake SMF N2 decode: %v", err)
		http.Error(w, "n2 decode: "+err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.updates++
	f.updateJSON = rootJSON
	f.updateN2 = append([]byte(nil), n2...)
	f.updateN2Dec = decoded
	f.updateTarget = r.URL.Path
	f.updateUserAgent = r.Header.Get("User-Agent")
	f.updateTargetAPIRoot = r.Header.Get(sbiTargetAPIRootHeader)
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{}`))
}

// handleUEReleaseUpdate mirrors the real SMF's UE-requested release answers:
// the Release Request returns 200 with the N1 Release Command + N2
// PDU_RES_REL_CMD; the Release Complete is answered with 204.
func (f *fakeSMF) handleUEReleaseUpdate(w http.ResponseWriter, n1 []byte) {
	psi := n1[1]
	pti := n1[2]
	switch n1[3] {
	case codec.NASMessageCodeReleaseRequest:
		f.mu.Lock()
		f.ueReleaseRequest++
		f.ueRequestN1 = append([]byte(nil), n1...)
		if f.commandPSIOverride != 0 {
			psi = f.commandPSIOverride
		}
		cmd, err := codecadapter.EncodeReleaseCommand(codecadapter.ReleaseCommand{
			PduSessionID: psi, PTI: pti, Cause5GSM: 0x24,
		})
		if err != nil {
			f.mu.Unlock()
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f.ueCommandN1 = append([]byte(nil), cmd...)
		f.mu.Unlock()
		root := mustMarshal(f.t, map[string]any{
			"n1SmMsg":      map[string]any{"contentId": contentID5GNAS},
			"n2SmInfoType": "PDU_RES_REL_CMD",
			"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
		})
		n2Command := testN2ReleaseCommandTransfer
		if len(f.ueReleaseN2Payload) > 0 {
			n2Command = f.ueReleaseN2Payload
		}
		ct, body, err := BuildMultipartRelated([]Part{
			{ContentID: "root", ContentType: mimeJSON, Data: root},
			{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: cmd},
			{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2Command},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	case codec.NASMessageCodeReleaseComplete:
		f.mu.Lock()
		f.ueReleaseComplete++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unsupported N1 message", http.StatusBadRequest)
	}
}

// handleUEModifyUpdate mirrors the real SMF's UE-requested modification
// answers: the Modification Request returns 200 with the N1 Modification
// Command and the N2 PDU_RES_MOD_REQ; the Modification Complete is answered
// with 204.
func (f *fakeSMF) handleUEModifyUpdate(w http.ResponseWriter, n1 []byte) {
	psi := n1[1]
	pti := n1[2]
	switch n1[3] {
	case codec.NASMessageCodeModificationRequest:
		req, _, err := codecadapter.DecodeModificationRequest(n1)
		if err != nil || len(req.QoSFlowDescriptions) != 1 {
			http.Error(w, "invalid modification request", http.StatusBadRequest)
			return
		}
		requested := req.QoSFlowDescriptions[0]
		requested.ReplaceAll = true
		if f.commandPTIOverride != 0 {
			pti = f.commandPTIOverride
		}
		if f.commandQFIOverride != 0 {
			requested.QFI = f.commandQFIOverride
		}
		authorized := requested
		authorized.ReplaceAll = true
		hasFiveQI := false
		for _, param := range requested.Parameters {
			if param.Identifier == codecadapter.QoSFlowParameterFiveQI {
				hasFiveQI = true
			}
		}
		if !hasFiveQI {
			authorized.Parameters = append([]codecadapter.QoSFlowParameter{
				{Identifier: codecadapter.QoSFlowParameterFiveQI, FiveQI: 9},
			}, requested.Parameters...)
		}
		encoded, err := codecadapter.EncodeModificationCommand(codecadapter.ModificationCommand{
			PduSessionID:                  psi,
			PTI:                           pti,
			AuthorizedQoSFlowDescriptions: []codecadapter.QoSFlowDescription{authorized},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		n2, err := codecadapter.EncodeModifyRequestQoS(requested.QFI)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f.mu.Lock()
		f.ueModifyRequest++
		f.ueModifyRequestN1 = append([]byte(nil), n1...)
		f.ueModifyCommandN1 = append([]byte(nil), encoded...)
		f.mu.Unlock()
		root := mustMarshal(f.t, map[string]any{
			"n1SmMsg":      map[string]any{"contentId": contentID5GNAS},
			"n2SmInfoType": "PDU_RES_MOD_REQ",
			"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
		})
		ct, body, err := BuildMultipartRelated([]Part{
			{ContentID: "root", ContentType: mimeJSON, Data: root},
			{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: encoded},
			{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	case codec.NASMessageCodeModificationComplete:
		f.mu.Lock()
		f.ueModifyComplete++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unsupported N1 message", http.StatusBadRequest)
	}
}

func (f *fakeSMF) handleRelease(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.releases++
	f.releaseTarget = r.URL.Path
	f.releaseContent = r.Header.Get("Content-Type")
	f.releaseUserAgent = r.Header.Get("User-Agent")
	f.releaseBody = append([]byte(nil), body...)
	status := f.releaseStatus
	respBody := append([]byte(nil), f.releaseResponse...)
	delay := f.releaseDelay
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if status == 0 {
		status = http.StatusNoContent
	}
	if len(respBody) > 0 {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	_, _ = w.Write(respBody)
}

// setReleaseResponse configures the deterministic Release answer.
func (f *fakeSMF) setReleaseResponse(status int, body []byte, delay time.Duration) {
	f.mu.Lock()
	f.releaseStatus = status
	f.releaseResponse = append([]byte(nil), body...)
	f.releaseDelay = delay
	f.mu.Unlock()
}

// lastRelease returns the captured Release request.
func (f *fakeSMF) lastRelease() (target, contentType, userAgent string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.releaseTarget, f.releaseContent, f.releaseUserAgent, append([]byte(nil), f.releaseBody...)
}

func (f *fakeSMF) handleFailureNotification(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var notification n1n2MsgTxfrFailureNotification
	if err := json.Unmarshal(body, &notification); err != nil {
		f.t.Errorf("failure notification JSON: %v", err)
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	status := http.StatusNoContent
	matched := ""
	if notification.Cause == "" || notification.N1N2MsgDataURI == "" {
		status = http.StatusBadRequest
	} else {
		// The notification may arrive while the 202 response is still being
		// processed on this side. Wait for the paging URI to be recorded, with a
		// bounded deadline, exactly as a real SMF would already have done.
		deadline := time.Now().Add(2 * time.Second)
		for {
			f.mu.Lock()
			matched = f.paging[notification.N1N2MsgDataURI]
			f.mu.Unlock()
			if matched != "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if matched == "" {
			status = http.StatusNotFound
		}
	}
	f.mu.Lock()
	f.failures = append(f.failures, failureNotify{
		Body: notification, Raw: body, MatchedTarget: matched, Status: status,
	})
	f.userAgentsOnFailure = r.Header.Get("User-Agent")
	f.mu.Unlock()
	w.WriteHeader(status)
}

func (f *fakeSMF) snapshot() (creates, updates, releases int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.creates, f.updates, f.releases
}

func (f *fakeSMF) lastDelivery(t *testing.T) namfDelivery {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.deliveries) == 0 {
		t.Fatal("no Namf delivery recorded")
	}
	return f.deliveries[len(f.deliveries)-1]
}

func (f *fakeSMF) deliveryFor(t *testing.T, supi string, psi uint8) namfDelivery {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		for _, d := range f.deliveries {
			if d.SUPI == supi && d.PSI == psi {
				f.mu.Unlock()
				return d
			}
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no Namf delivery for %s/%d", supi, psi)
	return namfDelivery{}
}

func (f *fakeSMF) waitFailure(t *testing.T) failureNotify {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		if len(f.failures) > 0 {
			n := f.failures[len(f.failures)-1]
			f.mu.Unlock()
			return n
		}
		f.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no failure notification received")
	return failureNotify{}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// postNamf sends one N1N2MessageTransfer request to the peer and returns the
// response with its body.
func postNamf(t *testing.T, peerURL, supi, contentType string, body []byte) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost,
		peerURL+"/namf-comm/v1/ue-contexts/"+supi+"/n1-n2-messages", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := NewH2CClient().Do(req)
	if err != nil {
		t.Fatalf("POST Namf: %v", err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	return resp, responseBody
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
