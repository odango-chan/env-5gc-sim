package binding

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"

	protocol "github.com/free5gc/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/observability"
	"github.com/odango-chan/ca-5gc-sim/internal/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

type eventLogger struct{ events chan observability.Event }

func (l *eventLogger) Emit(e observability.Event) {
	select {
	case l.events <- e:
	default:
	}
}

func TestPFCPUdpWireContainsNoSimulatorPrivateCorrelation(t *testing.T) {
	local := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	peer, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	smfLocal, upfLocal := local(), local()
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
	if transaction.ProtocolTransactionRef != request.TransactionRef || transaction.Protocol != "PFCP" ||
		transaction.MessageKind != "PFCP_SESSION_ESTABLISHMENT_REQUEST" || transaction.Direction != "REQUEST" ||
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

func TestPFCPUdpCancellationClosesBothSockets(t *testing.T) {
	free := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	smf, upf, peer := free(), free(), free()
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

func TestPFCPUdpEndpointRejectsMalformedUnsupportedUnknownAndDuplicateResponse(t *testing.T) {
	free := func() string {
		c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	smf := free()
	dst, err := net.ResolveUDPAddr("udp", smf)
	if err != nil {
		t.Fatal(err)
	}
	sender, err := net.DialUDP("udp", nil, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	upf := free()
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
