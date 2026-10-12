package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	protocol "github.com/free5gc/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/observability"
	wirepfcp "github.com/odango-chan/ca-5gc-sim/internal/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
	schema "github.com/odango-chan/ca-5gc-sim/schemas/v1alpha1"
)

func TestRetiredStandaloneCommandIsRejected(t *testing.T) {
	err := run([]string{"serve-standalone"})
	if err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("retired command result=%v", err)
	}
}

func TestCheckConfigAcceptsCanonicalLocalTopologyConfig(t *testing.T) {
	if err := checkConfig([]string{"--config", "../../examples/local-topology-v1.json"}); err != nil {
		t.Fatalf("check-config rejected canonical process config: %v", err)
	}
}

func TestCheckConfigRejectsRetiredConfigKind(t *testing.T) {
	raw, err := os.ReadFile("../../examples/local-topology-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(raw), "FiveGCSimProcessConfig", "FiveGCSimStandaloneConfig", 1)
	path := filepath.Join(t.TempDir(), "old-config.json")
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkConfig([]string{"--config", path}); err == nil {
		t.Fatal("retired runtime config kind was accepted")
	}
}

func TestCheckConfigUsesOnlyCanonicalProcessShape(t *testing.T) {
	raw, err := os.ReadFile("../../examples/local-topology-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	spec := doc["spec"].(map[string]any)
	spec["bindings"] = map[string]any{"fabric": map[string]any{"connectionRef": "http://127.0.0.1:9999"}}
	path := filepath.Join(t.TempDir(), "with-fabric.json")
	encoded, _ := json.Marshal(doc)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkConfig([]string{"--config", path}); err == nil {
		t.Fatal("legacy external binding field was accepted")
	}
}

func TestCheckConfigDoesNotDependOnWorkingDirectory(t *testing.T) {
	path, err := filepath.Abs("../../examples/local-topology-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := checkConfig([]string{"--config", path}); err != nil {
		t.Fatal(err)
	}
}

func TestContractInfoReportsCanonicalConfigVersion(t *testing.T) {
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
	var result map[string]any
	if err := json.NewDecoder(read).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result["processConfigKind"] != "FiveGCSimProcessConfig" || result["contractVersion"] != "v2" {
		t.Fatalf("unexpected contract info: %+v", result)
	}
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
	raw := fmt.Sprintf(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"reorder-world","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"]}},"n4":{"smf":{"local":%q,"peer":%q},"upf":{"local":%q},"responseTimeout":"5s"}}}`, smfLocal, relay, upfLocal)
	path := filepath.Join(t.TempDir(), "process.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadProcess(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newProcessApp(cfg, digest, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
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
			req := contract.NewOperationRequest("reorder-world", "g1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "001010000000001", PDUSessionID: id}, contract.SchedulerWaitBudget{SchedulerBindingRef: "simulator-local:g1", LogicalDuration: "4s"})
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
	raw := fmt.Sprintf(`{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimProcessConfig","contractVersion":"v2","spec":{"process":{"listen":"127.0.0.1:0"},"world":{"worldRef":"timeout-world","worldGeneration":"g1","seedProfile":"registered-active-pdu-sessions-v1","seedParameters":{"supis":["001010000000001","001010000000002"]}},"n4":{"smf":{"local":%q,"peer":%q},"upf":{"local":%q},"responseTimeout":"120ms"}}}`, smfLocal, peerConn.LocalAddr().String(), upfLocal)
	path := filepath.Join(t.TempDir(), "process.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, digest, err := config.LoadProcess(path, schema.SchemaLock)
	if err != nil {
		t.Fatal(err)
	}
	logger := &testChannelLogger{events: make(chan observability.Event, 16)}
	a, err := newProcessApp(cfg, digest, schema.SchemaLock, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
	defer a.Drain(context.Background())
	req := contract.NewOperationRequest("timeout-world", "g1", "PDU_SESSION_CREATE", contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "001010000000001", PDUSessionID: 11}, contract.SchedulerWaitBudget{SchedulerBindingRef: "simulator-local:g1", LogicalDuration: "2s"})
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
