package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
)

// asn1c-generated PDUSessionResourceSetupRequestTransfer (UPF 10.10.0.1/2001,
// IPv4, QFI 1) used as the real SMF's N2 SM information.
const processTestN2SetupRequest = "000003008b000a01f00a0a0001000007d100860001000088000700010000091c00"

// processTestN1EstablishmentAccept is the provider's independent C2 evidence
// vector (NAS-C2-OPENAMSM-ENC-001). The process fake SMF sends a real 5GSM
// Establishment Accept as the N1 part; the PSI byte is patched per session.
var processTestN1EstablishmentAccept = func() []byte {
	raw, err := hex.DecodeString("2e0101c211000901000631310101ff01060261a80261a82905010a0a0008220401000001")
	if err != nil {
		panic(err)
	}
	return raw
}()

type processFakeSMF struct {
	t        *testing.T
	client   *http.Client
	selfURL  string
	mu       sync.Mutex
	creates  int
	updates  int
	releases int
	n2       []byte
	namf     chan namfOutcome
	failures []map[string]any
	paging   string
}

type namfOutcome struct {
	status int
	body   []byte
	loc    string
}

func newProcessFakeSMF(t *testing.T) *processFakeSMF {
	return &processFakeSMF{t: t, client: mockamf.NewH2CClient(), namf: make(chan namfOutcome, 4)}
}

func (f *processFakeSMF) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts", f.handleCreate)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/modify", f.handleModify)
	mux.HandleFunc("POST /nsmf-pdusession/v1/sm-contexts/{ref}/release", f.handleRelease)
	mux.HandleFunc("POST /nsmf-callback/v1/n1-n2-failure-notify", f.handleFailure)
	return mux
}

func (f *processFakeSMF) handleCreate(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	parts, err := mockamf.ParseMultipartRelated(r.Header.Get("Content-Type"), body, 1<<20)
	if err != nil {
		f.t.Errorf("create multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var root map[string]any
	byID := map[string][]byte{}
	for _, p := range parts {
		byID[p.ContentID] = p.Data
		if strings.HasPrefix(p.ContentType, "application/json") {
			if err := json.Unmarshal(p.Data, &root); err != nil {
				f.t.Errorf("create JSON: %v", err)
			}
		}
	}
	if root == nil {
		http.Error(w, "missing root", http.StatusBadRequest)
		return
	}
	supi, _ := root["supi"].(string)
	psi := uint8(root["pduSessionId"].(float64))
	n1Ref, _ := root["n1SmMsg"].(map[string]any)
	if len(byID[n1Ref["contentId"].(string)]) == 0 {
		f.t.Errorf("create: N1 part missing")
		http.Error(w, "missing N1", http.StatusBadRequest)
		return
	}
	statusURI, _ := root["smContextStatusUri"].(string)
	amfRoot := ""
	if i := strings.Index(statusURI, "/namf-callback/"); i > 0 {
		amfRoot = statusURI[:i]
	}
	if amfRoot == "" {
		f.t.Errorf("create: smContextStatusUri %q has no AMF apiRoot", statusURI)
		http.Error(w, "bad status uri", http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	f.creates++
	location := fmt.Sprintf("%s/nsmf-pdusession/v1/sm-contexts/ref-%d", f.selfURL, f.creates)
	f.mu.Unlock()

	w.Header().Set("Location", location)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{}`))

	go f.deliverNamf(amfRoot, supi, psi)
}

func (f *processFakeSMF) deliverNamf(amfRoot, supi string, psi uint8) {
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
		"n1n2FailureTxfNotifURI": f.selfURL + "/nsmf-callback/v1/n1-n2-failure-notify",
	}
	rootJSON, err := json.Marshal(root)
	if err != nil {
		f.t.Errorf("namf root: %v", err)
		return
	}
	n2, err := hex.DecodeString(processTestN2SetupRequest)
	if err != nil {
		f.t.Errorf("namf n2: %v", err)
		return
	}
	accept := append([]byte(nil), processTestN1EstablishmentAccept...)
	accept[1] = psi & 0x0f
	ct, body, err := mockamf.BuildMultipartRelated([]mockamf.Part{
		{ContentID: "root", ContentType: "application/json", Data: rootJSON},
		{ContentID: "5gnas-sm", ContentType: "application/vnd.3gpp.5gnas", Data: accept},
		{ContentID: "ngap-sm", ContentType: "application/vnd.3gpp.ngap", Data: n2},
	})
	if err != nil {
		f.t.Errorf("namf multipart: %v", err)
		return
	}
	req, err := http.NewRequest(http.MethodPost,
		amfRoot+"/namf-comm/v1/ue-contexts/"+supi+"/n1-n2-messages", strings.NewReader(string(body)))
	if err != nil {
		f.t.Errorf("namf request: %v", err)
		return
	}
	req.Header.Set("Content-Type", ct)
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Errorf("namf delivery: %v", err)
		return
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	outcome := namfOutcome{status: resp.StatusCode, body: responseBody, loc: resp.Header.Get("Location")}
	if resp.StatusCode == http.StatusAccepted && outcome.loc != "" {
		f.mu.Lock()
		f.paging = outcome.loc
		f.mu.Unlock()
	}
	f.namf <- outcome
}

func (f *processFakeSMF) handleModify(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	parts, err := mockamf.ParseMultipartRelated(r.Header.Get("Content-Type"), body, 1<<20)
	if err != nil {
		f.t.Errorf("modify multipart: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var n2 []byte
	for _, p := range parts {
		if p.ContentID == "ngap-sm" {
			n2 = p.Data
		}
	}
	if n2 == nil {
		http.Error(w, "missing ngap-sm", http.StatusBadRequest)
		return
	}
	if _, _, err := codecadapter.DecodeSetupResponse(n2); err != nil {
		f.t.Errorf("modify N2 decode: %v", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.updates++
	f.n2 = n2
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{}`))
}

func (f *processFakeSMF) handleRelease(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	f.releases++
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (f *processFakeSMF) handleFailure(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	status := http.StatusNoContent
	f.mu.Lock()
	matched := payload["n1n2MsgDataUri"]
	known := matched == f.paging
	f.mu.Unlock()
	if payload["cause"] == nil || matched == nil {
		status = http.StatusNotFound
	} else if !known {
		// The 202 response may still be in flight on this side when the
		// notification arrives; wait for the paging URI, bounded.
		deadline := time.Now().Add(2 * time.Second)
		for !known && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
			f.mu.Lock()
			known = matched == f.paging
			f.mu.Unlock()
		}
		if !known {
			status = http.StatusNotFound
		}
	}
	f.mu.Lock()
	f.failures = append(f.failures, payload)
	f.mu.Unlock()
	w.WriteHeader(status)
}

func writeConfigAndScenario(t *testing.T, dir, nsmfRoot string, scenario string) (string, string) {
	t.Helper()
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := fmt.Sprintf(`version: mock-amf/v1alpha1
listen: 127.0.0.1:0
amfApiRoot: http://127.0.0.1:0
nsmfApiRoot: %s
routing: location_follow
requestTimeout: 3s
scenarioTimeout: 15s
maxBodyBytes: 1048576
maxEvents: 500
`, nsmfRoot)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	scenarioPath := filepath.Join(dir, "scenario.yaml")
	if err := os.WriteFile(scenarioPath, []byte(scenario), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath, scenarioPath
}

// startAndRun starts the real binary in run mode and returns its exit code and
// stdout/stderr. The process must terminate on its own after the scenario.
func startAndRun(t *testing.T, bin, cfgPath, scenarioPath string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "run", "--config", cfgPath, "--scenario", scenarioPath)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("process did not exit: stdout=%s stderr=%s", stdout.String(), stderr.String())
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v\nstderr=%s", err, stderr.String())
	}
	return code, stdout.String(), stderr.String()
}

func TestProcessRunEstablishScenarioOverH2C(t *testing.T) {
	bin := buildBinary(t)
	smf := newProcessFakeSMF(t)
	smfURL, closeSMF := startProcessH2CServer(t, smf.handler())
	defer closeSMF()
	smf.selfURL = smfURL

	dir := t.TempDir()
	scenario := `version: mock-amf/v1alpha1
name: process-establish
runId: run-process-1
ues:
  - supi: imsi-999700000000001
    pduSessionId: 1
    dnn: internet
    sNssai: {sst: 1, sd: "000001"}
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001, qosFlowIds: [1]}
steps:
  - {action: create, ue: 0}
  - {action: await-n1n2, ue: 0}
  - {action: update-setup-response, ue: 0}
  - {action: release, ue: 0}
`
	cfgPath, scenarioPath := writeConfigAndScenario(t, dir, smfURL, scenario)
	code, stdout, stderr := startAndRun(t, bin, cfgPath, scenarioPath)
	if code != 0 {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "SCENARIO process-establish status=PASS") {
		t.Fatalf("stdout missing PASS:\n%s", stdout)
	}

	select {
	case outcome := <-smf.namf:
		if outcome.status != http.StatusOK {
			t.Fatalf("Namf status = %d body=%s", outcome.status, outcome.body)
		}
		var rsp struct {
			Cause string `json:"cause"`
		}
		if err := json.Unmarshal(outcome.body, &rsp); err != nil {
			t.Fatalf("Namf body %s: %v", outcome.body, err)
		}
		if rsp.Cause != "N1_N2_TRANSFER_INITIATED" {
			t.Fatalf("Namf cause = %q", rsp.Cause)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no Namf delivery")
	}

	smf.mu.Lock()
	creates, updates, releases, n2 := smf.creates, smf.updates, smf.releases, append([]byte(nil), smf.n2...)
	smf.mu.Unlock()
	if creates != 1 || updates != 1 || releases != 1 {
		t.Fatalf("creates=%d updates=%d releases=%d", creates, updates, releases)
	}
	decoded, _, err := codecadapter.DecodeSetupResponse(n2)
	if err != nil {
		t.Fatalf("decode N2: %v", err)
	}
	if decoded.RANTeid != 1001 || len(decoded.QosFlowIDs) != 1 || decoded.QosFlowIDs[0] != 1 {
		t.Fatalf("decoded N2 = %+v", decoded)
	}
}

// TestProcessRunReleaseLifecycleWithControlBarrier drives the real binary
// through the full real-world lifecycle shape: the scenario stops at an
// explicit await-control barrier after the Update, the harness reads the peer's
// independent state, then releases the barrier and the Release is sent.
func TestProcessRunReleaseLifecycleWithControlBarrier(t *testing.T) {
	bin := buildBinary(t)
	smf := newProcessFakeSMF(t)
	smfURL, closeSMF := startProcessH2CServer(t, smf.handler())
	defer closeSMF()
	smf.selfURL = smfURL

	dir := t.TempDir()
	scenario := `version: mock-amf/v1alpha1
name: process-release-lifecycle
runId: run-process-release
ues:
  - supi: imsi-999700000000001
    pduSessionId: 6
    dnn: internet
    sNssai: {sst: 1, sd: "000001"}
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001, qosFlowIds: [1]}
steps:
  - {action: create, ue: 0}
  - {action: await-n1n2, ue: 0}
  - {action: update-setup-response, ue: 0}
  - {action: await-control, ue: 0, timeout: 10s}
  - {action: release, ue: 0}
`
	cfgPath, scenarioPath := writeConfigAndScenario(t, dir, smfURL, scenario)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "run", "--config", cfgPath, "--scenario", scenarioPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	listen := ""
	deadline := time.After(10 * time.Second)
	for listen == "" {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("stdout ended before MOCK_AMF_READY\nstderr=%s", stderr.String())
			}
			if strings.HasPrefix(line, "MOCK_AMF_READY ") {
				for _, field := range strings.Fields(line) {
					if v, ok := strings.CutPrefix(field, "listen=http://"); ok {
						listen = v
					}
				}
			}
		case <-deadline:
			t.Fatalf("timeout waiting for MOCK_AMF_READY\nstderr=%s", stderr.String())
		}
	}
	peerBase := "http://" + listen
	client := mockamf.NewH2CClient()

	// Wait until the peer is established and parked at the barrier.
	barrier := time.Now().Add(10 * time.Second)
	for {
		resp, err := client.Get(peerBase + "/mock-amf/v1/sessions")
		if err == nil {
			var body struct {
				Sessions []struct {
					State string `json:"state"`
				} `json:"sessions"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&body)
			resp.Body.Close()
			if len(body.Sessions) == 1 && body.Sessions[0].State == "UPDATE_ACKNOWLEDGED" {
				break
			}
		}
		if time.Now().After(barrier) {
			t.Fatalf("peer never reached UPDATE_ACKNOWLEDGED\nstderr=%s", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	smf.mu.Lock()
	releasesBefore := smf.releases
	smf.mu.Unlock()
	if releasesBefore != 0 {
		t.Fatalf("Release was sent before the barrier: %d", releasesBefore)
	}

	resp, err := client.Post(peerBase+"/mock-amf/v1/continue", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("continue status = %d", resp.StatusCode)
	}

	// Drain the remaining stdout (the scenario result) and wait for the exit.
	var result strings.Builder
	for line := range lines {
		if !strings.HasPrefix(line, "MOCK_AMF_READY ") {
			result.WriteString(line)
			result.WriteString("\n")
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("exit: %v\nstdout=%s\nstderr=%s", err, result.String(), stderr.String())
	}
	if !strings.Contains(result.String(), "SCENARIO process-release-lifecycle status=PASS") {
		t.Fatalf("stdout missing PASS:\n%s\nstderr=%s", result.String(), stderr.String())
	}
	smf.mu.Lock()
	releases, updates := smf.releases, smf.updates
	smf.mu.Unlock()
	if releases != 1 || updates != 1 {
		t.Fatalf("SMF saw updates=%d releases=%d, want 1/1", updates, releases)
	}
}

func TestProcessRunFailureNotificationScenario(t *testing.T) {
	bin := buildBinary(t)
	smf := newProcessFakeSMF(t)
	smfURL, closeSMF := startProcessH2CServer(t, smf.handler())
	defer closeSMF()
	smf.selfURL = smfURL

	dir := t.TempDir()
	scenario := `version: mock-amf/v1alpha1
name: process-reject-async
runId: run-process-2
ues:
  - supi: imsi-999700000000001
    pduSessionId: 1
    dnn: internet
    sNssai: {sst: 1, sd: "000001"}
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001, qosFlowIds: [1]}
    n1n2: {disposition: reject_async}
steps:
  - {action: create, ue: 0}
  - {action: await-n1n2, ue: 0}
  - {action: notify-failure, ue: 0}
`
	cfgPath, scenarioPath := writeConfigAndScenario(t, dir, smfURL, scenario)
	code, stdout, stderr := startAndRun(t, bin, cfgPath, scenarioPath)
	if code != 0 {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "SCENARIO process-reject-async status=PASS") {
		t.Fatalf("stdout missing PASS:\n%s", stdout)
	}

	select {
	case outcome := <-smf.namf:
		if outcome.status != http.StatusAccepted {
			t.Fatalf("Namf status = %d body=%s", outcome.status, outcome.body)
		}
		if outcome.loc == "" {
			t.Fatal("202 response has no Location")
		}
		var rsp struct {
			Cause string `json:"cause"`
		}
		if err := json.Unmarshal(outcome.body, &rsp); err != nil {
			t.Fatal(err)
		}
		if rsp.Cause != "ATTEMPTING_TO_REACH_UE" {
			t.Fatalf("Namf cause = %q", rsp.Cause)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no Namf delivery")
	}

	smf.mu.Lock()
	failures := append([]map[string]any(nil), smf.failures...)
	smf.mu.Unlock()
	if len(failures) != 1 {
		t.Fatalf("failure notifications = %d", len(failures))
	}
	if failures[0]["cause"] != "N1_MSG_NOT_TRANSFERRED" {
		t.Fatalf("failure cause = %v", failures[0]["cause"])
	}
}

func startProcessH2CServer(t *testing.T, h http.Handler) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := mockamf.NewH2CServer(h)
	done := make(chan struct{})
	go func() { _ = srv.Serve(ln); close(done) }()
	return "http://" + ln.Addr().String(), func() {
		_ = srv.Shutdown(context.Background())
		<-done
	}
}

func TestProcessHealthLineIsMachineReadable(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	cfgPath, _ := writeConfigAndScenario(t, dir, "http://127.0.0.1:1", `version: mock-amf/v1alpha1
name: noop
ues:
  - supi: imsi-999700000000001
    pduSessionId: 1
    dnn: internet
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001}
steps:
  - {action: create, ue: 0}
`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "serve", "--config", cfgPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
	}()
	sc := bufio.NewScanner(stdout)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("timeout waiting for MOCK_AMF_READY")
		default:
		}
		if !sc.Scan() {
			t.Fatalf("stdout ended before MOCK_AMF_READY")
		}
		if strings.HasPrefix(sc.Text(), "MOCK_AMF_READY ") {
			if !strings.Contains(sc.Text(), "routing=location_follow") {
				t.Fatalf("ready line = %s", sc.Text())
			}
			return
		}
	}
}

// TestProcessServeHealthResetAndGracefulShutdown is the SR-019 AC-019-03
// process acceptance path: the real binary starts, answers health, survives two
// resets with a monotonically increasing peer-local generation, and (on hosts
// that can deliver console signals) shuts down gracefully with exit code 0.
func TestProcessServeHealthResetAndGracefulShutdown(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	cfgPath, _ := writeConfigAndScenario(t, dir, "http://127.0.0.1:1", `version: mock-amf/v1alpha1
name: noop
ues:
  - supi: imsi-999700000000001
    pduSessionId: 1
    dnn: internet
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001}
steps:
  - {action: create, ue: 0}
`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "serve", "--config", cfgPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := false
	defer func() {
		if !exited {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}()

	sc := bufio.NewScanner(stdout)
	listen := ""
	deadline := time.After(10 * time.Second)
	for listen == "" {
		select {
		case <-deadline:
			t.Fatalf("timeout waiting for MOCK_AMF_READY\nstderr=%s", stderr.String())
		default:
		}
		if !sc.Scan() {
			t.Fatalf("stdout ended before MOCK_AMF_READY\nstderr=%s", stderr.String())
		}
		if line := sc.Text(); strings.HasPrefix(line, "MOCK_AMF_READY ") {
			for _, field := range strings.Fields(line) {
				if v, ok := strings.CutPrefix(field, "listen=http://"); ok {
					listen = v
				}
			}
		}
	}
	base := "http://" + listen
	client := mockamf.NewH2CClient()

	healthGeneration := func() int {
		t.Helper()
		resp, err := client.Get(base + "/mock-amf/v1/healthz")
		if err != nil {
			t.Fatalf("health: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("health status = %d", resp.StatusCode)
		}
		var body struct {
			Status     string `json:"status"`
			Generation uint64 `json:"peerLocalGeneration"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("health JSON: %v", err)
		}
		if body.Status != "ok" {
			t.Fatalf("health body status = %q", body.Status)
		}
		return int(body.Generation)
	}
	if got := healthGeneration(); got != 0 {
		t.Fatalf("initial generation = %d, want 0", got)
	}
	for want := 1; want <= 2; want++ {
		resp, err := client.Post(base+"/mock-amf/v1/reset", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("reset %d: %v", want, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("reset %d status = %d", want, resp.StatusCode)
		}
		if got := healthGeneration(); got != want {
			t.Fatalf("generation after reset %d = %d", want, got)
		}
	}

	if runtime.GOOS == "windows" {
		// Windows cannot deliver SIGINT to a console child process here; the
		// graceful path is asserted on the Linux CI runner.
		t.Log("graceful shutdown is asserted on non-Windows runners")
		return
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		exited = true
		if err != nil {
			t.Fatalf("graceful shutdown exited with %v\nstderr=%s", err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("process did not exit after SIGINT\nstderr=%s", stderr.String())
	}
}
