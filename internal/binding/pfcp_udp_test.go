package binding

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"

	protocol "github.com/free5gc/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type eventLogger struct{ events chan observability.Event }

func (l *eventLogger) Emit(e observability.Event) {
	select {
	case l.events <- e:
	default:
	}
}

func reserveUDPAddresses(t *testing.T, count int) []string {
	t.Helper()
	connections := make([]*net.UDPConn, 0, count)
	addresses := make([]string, 0, count)
	for range count {
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			for _, opened := range connections {
				_ = opened.Close()
			}
			t.Fatal(err)
		}
		connections = append(connections, conn)
		addresses = append(addresses, conn.LocalAddr().String())
	}
	for _, conn := range connections {
		_ = conn.Close()
	}
	return addresses
}

func TestPFCPUdpWireContainsNoSimulatorPrivateCorrelation(t *testing.T) {
	addresses := reserveUDPAddresses(t, 3)
	peer, err := net.ListenUDP("udp", mustUDPAddr(t, addresses[2]))
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	smfLocal, upfLocal := addresses[0], addresses[1]
	f, err := NewPFCPUdp(smfLocal, peer.LocalAddr().String(), upfLocal, "100ms")
	if err != nil {
		t.Fatal(err)
	}
	r := endpoint.NewRegistry()
	_ = r.Register("smf", idlePFCPHandler{})
	_ = r.Register("upf", idlePFCPHandler{})
	if err := f.Bind(context.Background(), Context{}, r); err != nil {
		t.Fatal(err)
	}
	defer f.Unbind(context.Background())
	request := pfcp.SessionEstablishmentRequest{TransactionRef: "private-tx-marker", BackendOperationRef: "private-backend-marker", RuntimeInvocationRef: "private-runtime-marker", Fence: world.Fence{WorldRef: "private-world-marker", WorldGeneration: "private-generation-marker"}, SUPI: "private-supi-marker", PDUSessionID: 77, PFCPResourceRef: "private-resource-marker"}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: request}); err != nil {
		t.Fatal(err)
	}
	_ = peer.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 65535)
	n, _, err := peer.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	wire := buf[:n]
	decoded, err := pfcp.DecodeWire(wire)
	if err != nil {
		t.Fatalf("not valid PFCP: %v", err)
	}
	body, ok := decoded.Body.(protocol.PFCPSessionEstablishmentRequest)
	if !ok || body.CPFSEID == nil || len(body.CreatePDR) == 0 || len(body.CreateFAR) == 0 {
		t.Fatalf("missing standard session material: %#v", decoded.Body)
	}
	transactions := f.ProtocolTransactions(request.BackendOperationRef)
	if len(transactions) != 1 {
		t.Fatalf("protocol transaction evidence count=%d want 1", len(transactions))
	}
	transaction := transactions[0]
	if transaction.ProtocolTransactionRef != "pfcp:000001:request" || transaction.Protocol != "PFCP" ||
		transaction.MessageKind != "SESSION_ESTABLISHMENT_REQUEST" || transaction.Direction != "REQUEST" ||
		transaction.SequenceNumber != decoded.Header.SequenceNumber ||
		transaction.SourceEndpoint != f.smfConn.LocalAddr().String() || transaction.DestinationEndpoint != peer.LocalAddr().String() {
		t.Fatalf("protocol transaction evidence does not match emitted datagram: %+v decoded=%+v", transaction, decoded.Header)
	}
	for _, secret := range []string{request.TransactionRef, request.BackendOperationRef, request.RuntimeInvocationRef, request.Fence.WorldRef, request.Fence.WorldGeneration, request.SUPI, request.PFCPResourceRef} {
		if bytes.Contains(wire, []byte(secret)) {
			t.Fatalf("simulator-private value leaked to PFCP bytes: %q", secret)
		}
	}
}

func TestPFCPUdpValidatesResponseWaitBeforeDispatch(t *testing.T) {
	f, err := NewPFCPUdp("127.0.0.1:8806", "127.0.0.1:18806", "127.0.0.1:8807", "5s")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ValidateOperationWait("normal"); err == nil {
		t.Fatal("invalid wait duration accepted")
	}
	if err := f.ValidateOperationWait("5s"); err != nil {
		t.Fatalf("valid response wait rejected: %v", err)
	}
}

func TestPFCPUdpCancellationClosesBothSockets(t *testing.T) {
	addresses := reserveUDPAddresses(t, 3)
	smf, upf, peer := addresses[0], addresses[1], addresses[2]
	f, err := NewPFCPUdp(smf, peer, upf, "1s")
	if err != nil {
		t.Fatal(err)
	}
	r := endpoint.NewRegistry()
	_ = r.Register("smf", idlePFCPHandler{})
	_ = r.Register("upf", idlePFCPHandler{})
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.Bind(ctx, Context{}, r); err != nil {
		t.Fatal(err)
	}
	if !f.Ready() {
		t.Fatal("bound sockets not ready")
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		smfConn, smfErr := net.ListenUDP("udp", mustUDPAddr(t, smf))
		upfConn, upfErr := net.ListenUDP("udp", mustUDPAddr(t, upf))
		if smfErr == nil && upfErr == nil {
			_ = smfConn.Close()
			_ = upfConn.Close()
			if err := f.Unbind(context.Background()); err != nil {
				t.Fatal(err)
			}
			return
		}
		if smfConn != nil {
			_ = smfConn.Close()
		}
		if upfConn != nil {
			_ = upfConn.Close()
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("context cancellation did not release both PFCP UDP sockets")
}

func mustUDPAddr(t *testing.T, value string) *net.UDPAddr {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", value)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

type idlePFCPHandler struct{}

func (idlePFCPHandler) Handle(context.Context, pfcp.Message) error { return nil }

type pfcpHandlerFunc func(context.Context, pfcp.Message) error

func (f pfcpHandlerFunc) Handle(ctx context.Context, message pfcp.Message) error {
	return f(ctx, message)
}

func TestPFCPUdpCallerWaitExpiryRetainsOriginalTransactionForLateResponse(t *testing.T) {
	addresses := reserveUDPAddresses(t, 2)
	smfLocal, upfLocal := addresses[0], addresses[1]
	f, err := NewPFCPUdp(smfLocal, upfLocal, upfLocal, "1s")
	if err != nil {
		t.Fatal(err)
	}
	allowResponse := make(chan struct{})
	responseSent := make(chan struct{})
	r := endpoint.NewRegistry()
	if err := r.Register("smf", idlePFCPHandler{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("upf", pfcpHandlerFunc(func(ctx context.Context, message pfcp.Message) error {
		request := message.(pfcp.SessionEstablishmentRequest)
		<-allowResponse
		err := f.Send(ctx, endpoint.MessageCandidate{SourceRef: "upf", DestinationRef: "smf", Message: pfcp.SessionEstablishmentResponse{TransactionRef: request.TransactionRef, BackendOperationRef: request.BackendOperationRef, RuntimeInvocationRef: request.RuntimeInvocationRef, Fence: request.Fence, SUPI: request.SUPI, PDUSessionID: request.PDUSessionID, PFCPResourceRef: request.PFCPResourceRef, Accepted: true}})
		close(responseSent)
		return err
	})); err != nil {
		t.Fatal(err)
	}
	if err := f.Bind(context.Background(), Context{}, r); err != nil {
		t.Fatal(err)
	}
	defer f.Unbind(context.Background())
	request := pfcp.SessionEstablishmentRequest{TransactionRef: "private-local-tx", BackendOperationRef: "backend-late", RuntimeInvocationRef: "runtime-private", Fence: world.Fence{WorldRef: "world-private", WorldGeneration: "g1"}, SUPI: "001010000000001", PDUSessionID: 10, PFCPResourceRef: "resource-private"}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: request}); err != nil {
		t.Fatal(err)
	}
	terminal, err := f.WaitOperation(context.Background(), request.BackendOperationRef, "5ms")
	if err != nil || terminal {
		t.Fatalf("first wait terminal=%v err=%v", terminal, err)
	}
	close(allowResponse)
	select {
	case <-responseSent:
	case <-time.After(time.Second):
		t.Fatal("late response was not sent")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		transactions := f.ProtocolTransactions(request.BackendOperationRef)
		if len(transactions) == 2 {
			if transactions[0].ProtocolTransactionRef == transactions[1].ProtocolTransactionRef || transactions[1].Direction != "RESPONSE" {
				t.Fatalf("wire transaction refs/direction invalid: %+v", transactions)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("late response did not retain protocol evidence: %+v", f.ProtocolTransactions(request.BackendOperationRef))
}

func TestPFCPUdpExactCleanupRetainsUPFSEIDWhenEstablishmentResponseIsLost(t *testing.T) {
	addresses := reserveUDPAddresses(t, 3)
	smfLocal, upfLocal := addresses[0], addresses[1]
	fabricPeer, err := net.ListenUDP("udp", mustUDPAddr(t, addresses[2]))
	if err != nil {
		t.Fatal(err)
	}
	defer fabricPeer.Close()
	f, err := NewPFCPUdp(smfLocal, fabricPeer.LocalAddr().String(), upfLocal, "1s")
	if err != nil {
		t.Fatal(err)
	}
	r := endpoint.NewRegistry()
	if err := r.Register("smf", idlePFCPHandler{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("upf", pfcpHandlerFunc(func(ctx context.Context, message pfcp.Message) error {
		request := message.(pfcp.SessionEstablishmentRequest)
		response := pfcp.SessionEstablishmentResponse{
			TransactionRef: request.TransactionRef, BackendOperationRef: request.BackendOperationRef,
			RuntimeInvocationRef: request.RuntimeInvocationRef, Fence: request.Fence,
			SUPI: request.SUPI, PDUSessionID: request.PDUSessionID,
			PFCPResourceRef: request.PFCPResourceRef, Accepted: true,
		}
		return f.Send(ctx, endpoint.MessageCandidate{SourceRef: "upf", DestinationRef: "smf", Message: response})
	})); err != nil {
		t.Fatal(err)
	}
	if err := f.Bind(context.Background(), Context{}, r); err != nil {
		t.Fatal(err)
	}
	defer f.Unbind(context.Background())

	request := pfcp.SessionEstablishmentRequest{
		TransactionRef: "lost-establishment-response", BackendOperationRef: "backend-establish",
		Fence: world.Fence{WorldRef: "world", WorldGeneration: "generation-1"},
		SUPI:  "001010000000001", PDUSessionID: 10, PFCPResourceRef: "pfcp-resource-exact",
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: request}); err != nil {
		t.Fatal(err)
	}

	buffer := make([]byte, 65535)
	_ = fabricPeer.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err := fabricPeer.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read establishment request at Fabric peer: %v", err)
	}
	establishmentRequest := append([]byte(nil), buffer[:n]...)
	if _, err := fabricPeer.WriteToUDP(establishmentRequest, mustUDPAddr(t, upfLocal)); err != nil {
		t.Fatalf("forward establishment request to UPF socket: %v", err)
	}

	_ = fabricPeer.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err = fabricPeer.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read establishment response at Fabric peer: %v", err)
	}
	establishmentResponse, err := pfcp.DecodeWire(buffer[:n])
	if err != nil {
		t.Fatalf("decode establishment response at Fabric peer: %v", err)
	}
	responseBody, ok := establishmentResponse.Body.(protocol.PFCPSessionEstablishmentResponse)
	if !ok || responseBody.UPFSEID == nil || responseBody.UPFSEID.Seid == 0 {
		t.Fatalf("accepted response missing UP F-SEID: %#v", establishmentResponse.Body)
	}
	// Deliberately discard this response instead of forwarding it to the SMF.

	deletion := pfcp.SessionDeletionRequest{
		TransactionRef: "exact-cleanup-after-response-loss", BackendOperationRef: "backend-cleanup",
		Fence: request.Fence, SUPI: request.SUPI, PDUSessionID: request.PDUSessionID,
		PFCPResourceRef: request.PFCPResourceRef,
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: deletion}); err != nil {
		t.Fatalf("exact cleanup could not use the UPF generated session identity: %v", err)
	}
	_ = fabricPeer.SetReadDeadline(time.Now().Add(time.Second))
	n, _, err = fabricPeer.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read exact cleanup request at Fabric peer: %v", err)
	}
	deletionRequest, err := pfcp.DecodeWire(buffer[:n])
	if err != nil {
		t.Fatalf("decode exact cleanup request: %v", err)
	}
	if deletionRequest.Header.MessageType != protocol.PFCP_SESSION_DELETION_REQUEST || deletionRequest.Header.SEID != responseBody.UPFSEID.Seid {
		t.Fatalf("cleanup did not target the exact UPF session: request=%+v UPFSEID=%+v", deletionRequest.Header, responseBody.UPFSEID)
	}
}

func TestPFCPUdpCorrelatesReorderedResponsesBySequenceAndSession(t *testing.T) {
	addresses := reserveUDPAddresses(t, 2)
	smfLocal, upfLocal := addresses[0], addresses[1]
	f, err := NewPFCPUdp(smfLocal, upfLocal, upfLocal, "1s")
	if err != nil {
		t.Fatal(err)
	}
	aRequest := make(chan pfcp.SessionEstablishmentRequest, 1)
	responseOrder := make(chan string, 2)
	r := endpoint.NewRegistry()
	if err := r.Register("smf", pfcpHandlerFunc(func(_ context.Context, msg pfcp.Message) error {
		responseOrder <- msg.(pfcp.SessionEstablishmentResponse).BackendOperationRef
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("upf", pfcpHandlerFunc(func(ctx context.Context, msg pfcp.Message) error {
		request := msg.(pfcp.SessionEstablishmentRequest)
		if request.BackendOperationRef == "backend-A" {
			aRequest <- request
			return nil
		}
		var first pfcp.SessionEstablishmentRequest
		select {
		case first = <-aRequest:
		case <-time.After(time.Second):
			return context.DeadlineExceeded
		}
		for _, item := range []pfcp.SessionEstablishmentRequest{request, first} {
			response := pfcp.SessionEstablishmentResponse{TransactionRef: item.TransactionRef, BackendOperationRef: item.BackendOperationRef, RuntimeInvocationRef: item.RuntimeInvocationRef, Fence: item.Fence, SUPI: item.SUPI, PDUSessionID: item.PDUSessionID, PFCPResourceRef: item.PFCPResourceRef, Accepted: true}
			if err := f.Send(ctx, endpoint.MessageCandidate{SourceRef: "upf", DestinationRef: "smf", Message: response}); err != nil {
				return err
			}
		}
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := f.Bind(context.Background(), Context{}, r); err != nil {
		t.Fatal(err)
	}
	defer f.Unbind(context.Background())
	for _, item := range []pfcp.SessionEstablishmentRequest{
		{TransactionRef: "local-A", BackendOperationRef: "backend-A", Fence: world.Fence{WorldRef: "w", WorldGeneration: "g1"}, SUPI: "001010000000001", PDUSessionID: 10, PFCPResourceRef: "resource-A"},
		{TransactionRef: "local-B", BackendOperationRef: "backend-B", Fence: world.Fence{WorldRef: "w", WorldGeneration: "g1"}, SUPI: "001010000000002", PDUSessionID: 10, PFCPResourceRef: "resource-B"},
	} {
		if err := f.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: item}); err != nil {
			t.Fatal(err)
		}
	}
	for _, expected := range []string{"backend-B", "backend-A"} {
		select {
		case got := <-responseOrder:
			if got != expected {
				t.Fatalf("response mapped to %s, want %s", got, expected)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing response for %s", expected)
		}
	}
	for _, backend := range []string{"backend-A", "backend-B"} {
		terminal, err := f.WaitOperation(context.Background(), backend, "1s")
		if err != nil || !terminal {
			t.Fatalf("%s terminal=%v err=%v", backend, terminal, err)
		}
		wire := f.ProtocolTransactions(backend)
		if len(wire) != 2 || wire[0].SequenceNumber != wire[1].SequenceNumber || wire[0].ProtocolTransactionRef == wire[1].ProtocolTransactionRef {
			t.Fatalf("bad per-backend PFCP mapping for %s: %+v", backend, wire)
		}
	}
}

func TestPFCPUdpEndpointRejectsMalformedUnsupportedUnknownAndDuplicateResponse(t *testing.T) {
	addresses := reserveUDPAddresses(t, 2)
	smf := addresses[0]
	dst, err := net.ResolveUDPAddr("udp", smf)
	if err != nil {
		t.Fatal(err)
	}
	sender, err := net.DialUDP("udp", nil, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	upf := addresses[1]
	logger := &eventLogger{events: make(chan observability.Event, 16)}
	f, err := NewPFCPUdp(smf, sender.LocalAddr().String(), upf, "100ms", logger)
	if err != nil {
		t.Fatal(err)
	}
	r := endpoint.NewRegistry()
	if err := r.Register("smf", idlePFCPHandler{}); err != nil {
		t.Fatal(err)
	}
	if err := r.Register("upf", idlePFCPHandler{}); err != nil {
		t.Fatal(err)
	}
	if err := f.Bind(context.Background(), Context{}, r); err != nil {
		t.Fatal(err)
	}
	defer f.Unbind(context.Background())
	unsupported := make([]byte, 16)
	unsupported[0] = 0x21
	unsupported[1] = byte(protocol.PFCP_HEARTBEAT_REQUEST)
	binary.BigEndian.PutUint16(unsupported[2:4], 12)
	unsupported[15] = 1
	unknown, err := pfcp.MarshalWire(pfcp.WireDeletionResponse(0x123, 99, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, packet := range [][]byte{{1, 2, 3}, unsupported, unknown, unknown} {
		if _, err := sender.Write(packet); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]int{"PFCP_DATAGRAM_REJECTED": 2, "PFCP_UNKNOWN_OR_STALE_RESPONSE": 2}
	deadline := time.After(time.Second)
	for len(want) > 0 {
		select {
		case event := <-logger.events:
			if count := want[event.Name]; count > 0 {
				if count == 1 {
					delete(want, event.Name)
				} else {
					want[event.Name] = count - 1
				}
			}
		case <-deadline:
			t.Fatalf("missing diagnostics: %v", want)
		}
	}
}
