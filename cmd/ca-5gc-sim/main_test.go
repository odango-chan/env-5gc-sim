package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	protocol "github.com/free5gc/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/app"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/httpapi"
	"github.com/odango-chan/ca-5gc-sim/internal/observability"
	wirepfcp "github.com/odango-chan/ca-5gc-sim/internal/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
	schema "github.com/odango-chan/ca-5gc-sim/schemas/v1alpha1"
)

func TestRetryEstablishRecoversAfterOwnerReadiness(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int32
	done := make(chan struct{})
	go func() {
		retryEstablish(ctx, func(context.Context, string) error {
			if attempts.Add(1) < 3 {
				return context.DeadlineExceeded
			}
			close(done)
			return nil
		}, "http://127.0.0.1:1/internal/fabric/delivery")
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("retryEstablish did not recover after owner became ready")
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts=%d, want 3", got)
	}
}

func TestCheckConfigAcceptsLocalTopologyV1StandaloneConfig(t *testing.T) {
	if err := checkConfig([]string{"--config", "../../examples/local-topology-v1.json"}); err != nil {
		t.Fatalf("check-config rejected local-topology-v1 example: %v", err)
	}
}

func TestRetryEstablishLogsBindingFailureOnceThenReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output bytes.Buffer
	logger := &readySignalLogger{base: observability.NewConsole(&output, observability.Info), ready: make(chan struct{})}
	var attempts atomic.Int32
	done := make(chan struct{})
	go func() {
		retryEstablishLogged(ctx, func(context.Context, string) error {
			if attempts.Add(1) < 4 {
				return context.DeadlineExceeded
			}
			close(done)
			return nil
		}, "http://127.0.0.1:1/internal/fabric/delivery", logger, observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "READY", Fields: observability.Fields("mode", "integrated")})
	}()
	select {
	case <-logger.ready:
	case <-time.After(time.Second):
		t.Fatal("retry did not recover")
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "SIM ! BINDING_UNAVAILABLE") || !strings.Contains(lines[1], "SIM ✓ READY mode=integrated") {
		t.Fatalf("retry console output=%q", output.String())
	}
}

type readySignalLogger struct {
	base  observability.Logger
	ready chan struct{}
}

func (l *readySignalLogger) Emit(e observability.Event) {
	l.base.Emit(e)
	if e.Name == "READY" {
		close(l.ready)
	}
}

func TestServeStandaloneStartsReadyWithoutExternalOwners(t *testing.T) {
	freeUDP := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	smfLocal, upfLocal := freeUDP(), freeUDP()
	upfAddr, err := net.ResolveUDPAddr("udp", upfLocal)
	if err != nil {
		t.Fatal(err)
	}
	relayAddr, stopRelay := startOpaqueUDPRelay(t, upfAddr)
	defer stopRelay()
	raw := fmt.Sprintf(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimStandaloneConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"world-standalone","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}},"n4":{"smf":{"local":%q,"peer":%q},"upf":{"local":%q},"responseTimeout":"5s"}}}`, smfLocal, relayAddr, upfLocal)
	path := filepath.Join(t.TempDir(), "standalone.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadStandalone(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	var console bytes.Buffer
	logger := observability.NewConsole(&console, observability.Info)
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatalf("local Establish: %v", err)
	}
	defer a.Drain(context.Background())
	if !a.Ready() || a.Identity().Spec.ProcessProfile != config.ProcessProfileStandalone {
		t.Fatalf("standalone process not READY/profiled: health=%+v identity=%+v", a.Health(), a.Identity())
	}
	if health := a.Health(); health.Spec.Bindings["fabric"].Status != "UNAVAILABLE" || health.Spec.Bindings["n4"].Status != "READY" {
		t.Fatalf("standalone health must expose N4 readiness separately from Fabric: %+v", health.Spec.Bindings)
	}
	handler := httpapi.New(a).Handler()
	for _, route := range []string{"/identity", "/healthz", "/v1/world"} {
		t.Run(route, func(t *testing.T) {
			repetitions := 1
			if route == "/healthz" {
				repetitions = 5
			}
			for i := 0; i < repetitions; i++ {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s status=%d body=%s", route, rec.Code, rec.Body.String())
				}
			}
		})
	}
	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("health poll %d status=%d", i, rec.Code)
		}
	}
	factRequest := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"readMode":{"mode":"CURRENT"}}}`
	factResponse := httptest.NewRecorder()
	handler.ServeHTTP(factResponse, httptest.NewRequest(http.MethodPost, "/v1/facts/read", strings.NewReader(factRequest)))
	var fact contract.FactReadResult
	if factResponse.Code != http.StatusOK || json.Unmarshal(factResponse.Body.Bytes(), &fact) != nil || fact.Spec.Resolution != "FOUND" || fact.Spec.SourceFact == nil {
		t.Fatalf("standalone C2 fact read status=%d body=%s", factResponse.Code, factResponse.Body.String())
	}
	if console.Len() != 0 {
		t.Fatalf("read-only health/world/fact calls polluted INFO console: %s", console.String())
	}
	operation := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000000"}},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(operation)))
	var result contract.OperationResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("standalone C6 operation status=%d body=%s", rec.Code, rec.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(console.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("PDU create emitted %d console lines, want API/N4/N4/API exactly once:\n%s", len(lines), console.String())
	}
	wantFragments := []string{" 001010000000001 API <- PDU_SESSION_CREATE pdu=11", " 001010000000001 N4 -> PFCP SessionEstablishmentRequest", " 001010000000001 N4 <- PFCP SessionEstablishmentResponse", " 001010000000001 API -> PDU_SESSION_CREATE result=COMPLETED"}
	var requestTx, responseTx string
	for i, fragment := range wantFragments {
		if !strings.Contains(lines[i], fragment) {
			t.Fatalf("line %d=%q, want fragment %q", i, lines[i], fragment)
		}
		if i == 1 {
			requestTx = fieldValue(lines[i], "tx")
		}
		if i == 2 {
			responseTx = fieldValue(lines[i], "tx")
		}
	}
	if requestTx == "" || requestTx != responseTx {
		t.Fatalf("PFCP transaction refs differ: request=%q response=%q", requestTx, responseTx)
	}
	beforeOwnerOnly := len(lines)
	registration := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"UE_REGISTRATION_ENSURE","subjectRef":{"kind":"UE","supi":"001010000000001"},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	regResponse := httptest.NewRecorder()
	handler.ServeHTTP(regResponse, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(registration)))
	if regResponse.Code != http.StatusOK {
		t.Fatalf("owner-state operation status=%d body=%s", regResponse.Code, regResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	ownerLines := lines[beforeOwnerOnly:]
	for _, line := range ownerLines {
		if strings.Contains(line, " N4 ") || strings.Contains(line, "NAS") || strings.Contains(line, "N11") {
			t.Fatalf("owner-state registration fabricated protocol log: %q", line)
		}
	}
	if len(ownerLines) != 3 || !strings.Contains(ownerLines[1], " OP ✓ UE_REGISTRATION_ENSURE execution=OWNER_STATE") {
		t.Fatalf("owner-state flow output=%q", ownerLines)
	}
	beforeRelease := len(lines)
	release := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"world-standalone","worldGeneration":"g1","operationSemantic":"PDU_SESSION_RELEASE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},"responseWaitBudget":{"schedulerBindingRef":"standalone-local-scheduler:g1","logicalDuration":"5s"}}}`
	releaseResponse := httptest.NewRecorder()
	handler.ServeHTTP(releaseResponse, httptest.NewRequest(http.MethodPost, "/v1/operations", strings.NewReader(release)))
	var releaseResult contract.OperationResult
	if releaseResponse.Code != http.StatusOK || json.Unmarshal(releaseResponse.Body.Bytes(), &releaseResult) != nil || releaseResult.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("release status=%d body=%s", releaseResponse.Code, releaseResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	releaseLines := lines[beforeRelease:]
	if len(releaseLines) != 4 || !strings.Contains(releaseLines[1], "N4 -> PFCP SessionDeletionRequest") || !strings.Contains(releaseLines[2], "N4 <- PFCP SessionDeletionResponse") {
		t.Fatalf("release PFCP log flow=%q", releaseLines)
	}
	if tx1, tx2 := fieldValue(releaseLines[1], "tx"), fieldValue(releaseLines[2], "tx"); tx1 == "" || tx1 != tx2 {
		t.Fatalf("release transaction refs differ: %q %q", tx1, tx2)
	}
	reset := `{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimWorldResetRequest","contractVersion":"v1","spec":{"expectedWorldRef":"world-standalone","expectedWorldGeneration":"g1","newWorldGeneration":"g2","newSchedulerBindingRef":"standalone-local-scheduler:g2","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"],"networkPolicy":{"dnn":"internet","sst":1,"sd":"000000","pduSessionId":10,"fiveQi":9}}}}`
	beforeReset := len(lines)
	resetResponse := httptest.NewRecorder()
	handler.ServeHTTP(resetResponse, httptest.NewRequest(http.MethodPost, "/internal/v1/world/reset", strings.NewReader(reset)))
	var resetResult contract.WorldResetResult
	if resetResponse.Code != http.StatusOK || json.Unmarshal(resetResponse.Body.Bytes(), &resetResult) != nil || resetResult.Spec.World.Spec.WorldGeneration != "g2" || resetResult.Spec.World.Spec.SchedulerBindingRef != "standalone-local-scheduler:g2" || resetResult.Spec.World.Spec.WorldRevision != "0" || !resetResult.Spec.Health.Spec.Ready {
		t.Fatalf("standalone reset status=%d body=%s", resetResponse.Code, resetResponse.Body.String())
	}
	lines = strings.Split(strings.TrimSpace(console.String()), "\n")
	resetLines := lines[beforeReset:]
	if len(resetLines) != 3 || !strings.Contains(resetLines[0], " SYSTEM API <- WORLD_RESET") || !strings.Contains(resetLines[1], " SYSTEM SIM ✓ WORLD_RESET") || !strings.Contains(resetLines[2], " SYSTEM API -> WORLD_RESET result=COMPLETED") {
		t.Fatalf("reset log flow=%q", resetLines)
	}
}

// startOpaqueUDPRelay forwards datagrams by source socket only; it does not
// decode PFCP, inspect sequence values, or know simulator correlation data.
func startOpaqueUDPRelay(t *testing.T, upf *net.UDPAddr) (string, func()) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var client *net.UDPAddr
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 65535)
		for {
			n, addr, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			packet := append([]byte(nil), buf[:n]...)
			if addr.String() == upf.String() {
				if client != nil {
					_, _ = conn.WriteToUDP(packet, client)
				}
			} else {
				client = addr
				_, _ = conn.WriteToUDP(packet, upf)
			}
			select {
			case <-ctx.Done():
				return
			default:
			}
		}
	}()
	return conn.LocalAddr().String(), func() { cancel(); _ = conn.Close(); <-done }
}

func startReorderingUDPRelay(t *testing.T, upf *net.UDPAddr) (string, <-chan struct{}, <-chan struct{}, <-chan struct{}, chan<- struct{}, func()) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	requests := make(chan struct{}, 2)
	firstResponse := make(chan struct{}, 1)
	secondResponse := make(chan struct{}, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 65535)
		var client *net.UDPAddr
		var responses [][]byte
		for {
			n, addr, readErr := conn.ReadFromUDP(buf)
			if readErr != nil {
				return
			}
			packet := append([]byte(nil), buf[:n]...)
			if addr.String() != upf.String() {
				client = addr
				_, _ = conn.WriteToUDP(packet, upf)
				requests <- struct{}{}
				continue
			}
			responses = append(responses, packet)
			if len(responses) == 1 {
				firstResponse <- struct{}{}
				continue
			}
			_, _ = conn.WriteToUDP(responses[1], client)
			secondResponse <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
			_, _ = conn.WriteToUDP(responses[0], client)
			responses = nil
		}
	}()
	return conn.LocalAddr().String(), requests, firstResponse, secondResponse, release, func() { cancel(); _ = conn.Close(); <-done }
}

func TestPFCPResponsesMayArriveOutOfOrderWithoutCrossCompletingOperations(t *testing.T) {
	freeUDP := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	smfLocal, upfLocal := freeUDP(), freeUDP()
	upfAddr, err := net.ResolveUDPAddr("udp", upfLocal)
	if err != nil {
		t.Fatal(err)
	}
	relay, requestSeen, firstResponse, secondResponse, releaseResponse, stop := startReorderingUDPRelay(t, upfAddr)
	defer stop()
	raw := fmt.Sprintf(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimStandaloneConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"reorder-world","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"]}},"n4":{"smf":{"local":%q,"peer":%q},"upf":{"local":%q},"responseTimeout":"5s"}}}`, smfLocal, relay, upfLocal)
	path := filepath.Join(t.TempDir(), "standalone.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadStandalone(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Drain(context.Background())
	type outcome struct {
		id         int
		result     contract.OperationResult
		acceptance *contract.OperationAcceptanceError
		process    *contract.ProcessError
	}
	out := make(chan outcome, 2)
	startOperation := func(id int) {
		go func() {
			req := contract.NewOperationRequest("reorder-world", "g1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "001010000000001", PDUSessionID: id}, contract.SchedulerWaitBudget{SchedulerBindingRef: "standalone-local-scheduler:g1", LogicalDuration: "4s"})
			req.Spec.Params = &contract.OperationParams{DNN: "internet", SNSSAI: &contract.SNSSAI{SST: 1, SD: "000000"}}
			result, acceptance, process := a.Execute(context.Background(), req)
			out <- outcome{id, result, acceptance, process}
		}()
	}
	startOperation(11)
	select {
	case <-requestSeen:
	case <-time.After(time.Second):
		t.Fatal("first request did not reach relay")
	}
	select {
	case <-firstResponse:
	case <-time.After(time.Second):
		t.Fatal("relay did not hold response A")
	}
	startOperation(12)
	select {
	case <-requestSeen:
	case <-time.After(time.Second):
		t.Fatal("second request did not reach relay")
	}
	select {
	case <-secondResponse:
	case <-time.After(time.Second):
		t.Fatal("relay did not return response B first")
	}
	first := <-out
	if first.id != 12 || first.acceptance != nil || first.process != nil || first.result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("response B completed the wrong operation first: %+v", first)
	}
	select {
	case unexpected := <-out:
		t.Fatalf("operation %d completed before its own response was released", unexpected.id)
	default:
	}
	releaseResponse <- struct{}{}
	second := <-out
	if second.id != 11 || second.acceptance != nil || second.process != nil || second.result.Spec.ResultCode != "COMPLETED" {
		t.Fatalf("response A completed the wrong operation second: %+v", second)
	}
	state := a.Store().Snapshot().State
	for _, id := range []int{11, 12} {
		session, ok := state.Sessions[world.SessionKey{SUPI: "001010000000001", PDUSessionID: id}]
		if !ok || session.Lifecycle != world.SessionEstablished {
			t.Fatalf("session %d did not reach established state: %+v", id, session)
		}
		resources := world.ResourcesFor(state, world.SessionKey{SUPI: "001010000000001", PDUSessionID: id})
		if len(resources) != 1 || resources[0].Lifecycle != world.ResourceEstablished {
			t.Fatalf("session %d resource mismatch: %+v", id, resources)
		}
	}
}

func TestPFCPResponseDeadlineReturnsWaitExpired(t *testing.T) {
	freeUDP := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	smfLocal, upfLocal := freeUDP(), freeUDP()
	peerConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer peerConn.Close()
	type receivedRequest struct {
		wire   []byte
		source *net.UDPAddr
	}
	received := make(chan receivedRequest, 1)
	go func() {
		buf := make([]byte, 65535)
		n, source, err := peerConn.ReadFromUDP(buf)
		if err == nil {
			received <- receivedRequest{append([]byte(nil), buf[:n]...), source}
		}
	}()
	raw := fmt.Sprintf(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimStandaloneConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"timeout-world","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"]}},"n4":{"smf":{"local":%q,"peer":%q},"upf":{"local":%q},"responseTimeout":"120ms"}}}`, smfLocal, peerConn.LocalAddr().String(), upfLocal)
	path := filepath.Join(t.TempDir(), "standalone.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadStandalone(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	logger := &testChannelLogger{events: make(chan observability.Event, 16)}
	a, err := newStandaloneApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer a.Drain(context.Background())
	req := contract.NewOperationRequest("timeout-world", "g1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "001010000000001", PDUSessionID: 11}, contract.SchedulerWaitBudget{SchedulerBindingRef: "standalone-local-scheduler:g1", LogicalDuration: "2s"})
	req.Spec.Params = &contract.OperationParams{DNN: "internet", SNSSAI: &contract.SNSSAI{SST: 1, SD: "000000"}}
	started := time.Now()
	result, acceptance, process := a.Execute(context.Background(), req)
	elapsed := time.Since(started)
	if acceptance != nil || process != nil || result.Spec.ResultCode != "WAIT_EXPIRED" || result.Spec.ReasonCode != "PROTOCOL_RESPONSE_DEADLINE_EXPIRED" {
		t.Fatalf("timeout was not reported honestly: result=%+v acceptance=%+v process=%+v", result.Spec, acceptance, process)
	}
	if elapsed < 100*time.Millisecond || elapsed > time.Second {
		t.Fatalf("response deadline elapsed unexpectedly: %s", elapsed)
	}
	var request receivedRequest
	select {
	case request = <-received:
	case <-time.After(time.Second):
		t.Fatal("peer did not receive the PFCP request")
	}
	decoded, err := wirepfcp.DecodeWire(request.wire)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := decoded.Body.(protocol.PFCPSessionEstablishmentRequest)
	if !ok || body.CPFSEID == nil {
		t.Fatalf("unexpected request: %#v", decoded.Body)
	}
	late, err := wirepfcp.MarshalWire(wirepfcp.WireEstablishmentResponse(decoded.Header.SequenceNumber, body.CPFSEID.Seid, 0xfeed, net.ParseIP("127.0.0.1"), true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peerConn.WriteToUDP(late, request.source); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-logger.events:
		for event.Name != "PFCP_UNKNOWN_OR_STALE_RESPONSE" {
			select {
			case event = <-logger.events:
			case <-time.After(time.Second):
				t.Fatal("late PFCP response was not diagnosed")
			}
		}
	case <-time.After(time.Second):
		t.Fatal("late PFCP response was not diagnosed")
	}
	state := a.Store().Snapshot().State
	if state.Sessions[world.SessionKey{SUPI: "001010000000001", PDUSessionID: 11}].Lifecycle != world.SessionCreating || len(world.ResourcesFor(state, world.SessionKey{SUPI: "001010000000001", PDUSessionID: 11})) != 0 {
		t.Fatal("missing N4 response created a phantom UPF resource or completed the session")
	}
}

type testChannelLogger struct{ events chan observability.Event }

func (l *testChannelLogger) Emit(e observability.Event) {
	select {
	case l.events <- e:
	default:
	}
}

func fieldValue(line, key string) string {
	for _, part := range strings.Fields(line) {
		if strings.HasPrefix(part, key+"=") {
			return strings.TrimPrefix(part, key+"=")
		}
	}
	return ""
}

func TestIntegratedServeStillRequiresExternalBindings(t *testing.T) {
	cfg := config.Config{APIVersion: "connectionagent.io/v1alpha1", Kind: "FiveGCSimProcessConfig", ContractVersion: "v1", Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:0"},
		World:   config.WorldSpec{WorldRef: "world-integrated", WorldGeneration: "g1", SchedulerBindingRef: "sched-g1", SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "001010000000001"}},
		Bindings: config.BindingsSpec{
			Scheduler: config.SchedulerAdapterSpec{Adapter: "c1-owner", BindingRef: "sched-g1", ConnectionRef: "http://127.0.0.1:1", EnvironmentRef: "env-1", ConsumerRef: "ca-5gc-sim/test"},
			Fabric:    config.FabricAdapterSpec{Adapter: "c3-owner", ConnectionRef: "http://127.0.0.1:1", EnvironmentRef: "env-1"},
		},
	}}
	catalog := catalog()
	sched, err := catalog.Scheduler(cfg.Spec.Bindings.Scheduler.Adapter, cfg.Spec.Bindings.Scheduler.BindingRef, cfg.Spec.Bindings.Scheduler.ConnectionRef)
	if err != nil {
		t.Fatal(err)
	}
	fabric, err := catalog.Fabric(cfg.Spec.Bindings.Fabric.Adapter, cfg.Spec.Bindings.Fabric.ConnectionRef)
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.New(cfg, "sha256:0000000000000000000000000000000000000000000000000000000000000000", sched, fabric, mustSchemaLock(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err == nil {
		t.Fatal("integrated serve established without external C1 owner")
	}
	if a.Ready() || a.Identity().Spec.ProcessProfile != config.ProcessProfileIntegratedReference {
		t.Fatalf("integrated serve fell back or reported ready: health=%+v identity=%+v", a.Health(), a.Identity())
	}
}

func mustSchemaLock(t *testing.T) *config.SchemaLock {
	t.Helper()
	lock, err := config.ParseSchemaLock(schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

func TestCheckConfigDoesNotDependOnWorkingDirectory(t *testing.T) {
	d := t.TempDir()
	cfg := map[string]any{
		"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimProcessConfig", "contractVersion": "v1",
		"spec": map[string]any{
			"process":   map[string]any{"listen": "127.0.0.1:0"},
			"world":     map[string]any{"worldRef": "w", "worldGeneration": "g1", "schedulerBindingRef": "sched", "seedProfile": "first-slice-registered-ue-v1", "seedParameters": map[string]any{"supi": "imsi-001"}},
			"bindings":  map[string]any{"scheduler": map[string]any{"adapter": "c1-owner", "bindingRef": "sched", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1", "consumerRef": "ca-5gc-sim/test"}, "fabric": map[string]any{"adapter": "c3-owner", "connectionRef": "http://127.0.0.1:8788", "environmentRef": "env-1"}},
			"contracts": map[string]any{"apiProfile": "connectionagent.io/v1alpha1", "schemaLockDigest": config.SchemaLockDigest(schema.SchemaLock)},
		},
	}
	raw, _ := json.Marshal(cfg)
	path := filepath.Join(d, "config.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err := os.Chdir(d); err != nil {
		t.Fatal(err)
	}
	if err := checkConfig([]string{"--config", path}); err != nil {
		t.Fatal(err)
	}
}

func TestContractInfoMatchesEmbeddedSchemaLock(t *testing.T) {
	old := os.Stdout
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = write
	defer func() { os.Stdout = old }()
	if err := contractInfo(nil); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(read); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["apiProfile"] != "connectionagent.io/v1alpha1" ||
		got["processConfigKind"] != "FiveGCSimProcessConfig" ||
		got["contractVersion"] != "v1" ||
		got["schemaLockDigest"] != config.SchemaLockDigest(schema.SchemaLock) {
		t.Fatalf("contract-info=%+v", got)
	}
}
