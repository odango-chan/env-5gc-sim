package binding

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	protocol "github.com/free5gc/pfcp"
	"github.com/free5gc/pfcp/pfcpType"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
)

type localPFCPTransaction struct {
	sequence    uint32
	cpSEID      uint64
	upSEID      uint64
	request     endpoint.MessageCandidate
	route       *net.UDPAddr
	done        chan struct{}
	doneOnce    sync.Once
	handled     bool
	resolving   bool
	requestSeen bool
	waitExpired bool
}
type localPFCPSession struct{ cpSEID, upSEID uint64 }
type responseKey struct {
	sequence    uint32
	messageType protocol.MessageType
	seid        uint64
}

// PFCPUdp provides independent SMF and UPF UDP sockets. Its in-memory
// table carries simulator-only context; only protocol-native PFCP is serialized.
type PFCPUdp struct {
	smfLocal, smfPeer, upfLocal string
	peerAddr                    *net.UDPAddr
	smfAddr                     *net.UDPAddr
	upfAddr                     *net.UDPAddr
	responseTimeout             time.Duration
	logger                      observability.Logger
	mu                          sync.Mutex
	bound                       bool
	ctx                         context.Context
	cancel                      context.CancelFunc
	smfConn, upfConn            *net.UDPConn
	registry                    *endpoint.Registry
	wg                          sync.WaitGroup
	sequence                    uint32
	seid                        uint64
	pending                     map[uint32]*localPFCPTransaction
	pendingResponses            map[responseKey]*localPFCPTransaction
	byTransaction               map[string]*localPFCPTransaction
	sessions                    map[string]localPFCPSession
	completed                   map[string]bool
	protocolTransactions        map[string][]endpoint.ProtocolTransaction
}

func NewPFCPUdp(smfLocal, smfPeer, upfLocal, responseTimeout string, loggers ...observability.Logger) (*PFCPUdp, error) {
	timeout, err := time.ParseDuration(responseTimeout)
	if err != nil || timeout <= 0 {
		return nil, fmt.Errorf("invalid N4 response timeout")
	}
	resolved := map[string]*net.UDPAddr{}
	for label, value := range map[string]string{"SMF local": smfLocal, "SMF peer": smfPeer, "UPF local": upfLocal} {
		addr, err := net.ResolveUDPAddr("udp", value)
		if err != nil {
			return nil, fmt.Errorf("invalid %s: %w", label, err)
		}
		if addr.IP == nil || addr.IP.To4() == nil {
			return nil, fmt.Errorf("%s must use an IPv4 literal", label)
		}
		resolved[label] = addr
	}
	var logger observability.Logger = observability.NopLogger{}
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &PFCPUdp{smfLocal: smfLocal, smfPeer: smfPeer, upfLocal: upfLocal, peerAddr: resolved["SMF peer"], smfAddr: resolved["SMF local"], upfAddr: resolved["UPF local"], responseTimeout: timeout, logger: logger,
		pending: map[uint32]*localPFCPTransaction{}, pendingResponses: map[responseKey]*localPFCPTransaction{}, byTransaction: map[string]*localPFCPTransaction{}, sessions: map[string]localPFCPSession{}, completed: map[string]bool{}, protocolTransactions: map[string][]endpoint.ProtocolTransaction{}}, nil
}

func (f *PFCPUdp) Bind(ctx context.Context, b Context, registry *endpoint.Registry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if registry == nil {
		return fmt.Errorf("PFCP endpoints are not registered")
	}
	if _, ok := registry.Resolve("smf"); !ok {
		return fmt.Errorf("SMF endpoint is not registered")
	}
	if _, ok := registry.Resolve("upf"); !ok {
		return fmt.Errorf("UPF endpoint is not registered")
	}
	smfAddr, err := net.ResolveUDPAddr("udp", f.smfLocal)
	if err != nil {
		return err
	}
	upfAddr, err := net.ResolveUDPAddr("udp", f.upfLocal)
	if err != nil {
		return err
	}
	smfConn, err := net.ListenUDP("udp", smfAddr)
	if err != nil {
		return fmt.Errorf("bind SMF PFCP socket: %w", err)
	}
	upfConn, err := net.ListenUDP("udp", upfAddr)
	if err != nil {
		_ = smfConn.Close()
		return fmt.Errorf("bind UPF PFCP socket: %w", err)
	}
	f.mu.Lock()
	if f.bound {
		f.mu.Unlock()
		_ = smfConn.Close()
		_ = upfConn.Close()
		return fmt.Errorf("PFCP sockets already bound")
	}
	runCtx, cancel := context.WithCancel(ctx)
	f.ctx, f.cancel = runCtx, cancel
	f.smfConn, f.upfConn, f.registry, f.bound = smfConn, upfConn, registry, true
	f.mu.Unlock()
	f.wg.Add(3)
	go f.readLoop(smfConn, true)
	go f.readLoop(upfConn, false)
	go func() { defer f.wg.Done(); <-runCtx.Done(); _ = smfConn.Close(); _ = upfConn.Close() }()
	return nil
}

func (f *PFCPUdp) Unbind(ctx context.Context) error {
	f.mu.Lock()
	if !f.bound {
		f.mu.Unlock()
		return nil
	}
	cancel, smfConn, upfConn := f.cancel, f.smfConn, f.upfConn
	f.bound = false
	f.cancel = nil
	f.smfConn = nil
	f.upfConn = nil
	f.registry = nil
	for seq, tx := range f.pending {
		delete(f.pending, seq)
		delete(f.pendingResponses, expectedResponse(tx))
		delete(f.byTransaction, transactionRef(tx.request.Message))
		tx.doneOnce.Do(func() { close(tx.done) })
	}
	f.sessions = map[string]localPFCPSession{}
	f.completed = map[string]bool{}
	f.protocolTransactions = map[string][]endpoint.ProtocolTransaction{}
	f.mu.Unlock()
	cancel()
	_ = smfConn.Close()
	_ = upfConn.Close()
	done := make(chan struct{})
	go func() { f.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (f *PFCPUdp) Ready() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bound && f.smfConn != nil && f.upfConn != nil && f.ctx != nil && f.ctx.Err() == nil
}

func (f *PFCPUdp) Send(ctx context.Context, candidate endpoint.MessageCandidate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch msg := candidate.Message.(type) {
	case pfcp.SessionEstablishmentRequest:
		if candidate.SourceRef != "smf" {
			return fmt.Errorf("establishment request must originate at SMF")
		}
		return f.sendEstablishment(ctx, candidate, msg)
	case pfcp.SessionDeletionRequest:
		if candidate.SourceRef != "smf" {
			return fmt.Errorf("deletion request must originate at SMF")
		}
		return f.sendDeletion(ctx, candidate, msg)
	case pfcp.SessionEstablishmentResponse:
		return f.sendEstablishmentResponse(ctx, candidate, msg)
	case pfcp.SessionDeletionResponse:
		return f.sendDeletionResponse(ctx, candidate, msg)
	default:
		return fmt.Errorf("unsupported simulator PFCP message %T", candidate.Message)
	}
}
func (f *PFCPUdp) nextSequenceLocked() (uint32, error) {
	for i := uint32(0); i < pfcp.MaxSequence; i++ {
		f.sequence = f.sequence%pfcp.MaxSequence + 1
		if _, exists := f.pending[f.sequence]; !exists {
			return f.sequence, nil
		}
	}
	return 0, fmt.Errorf("PFCP sequence space exhausted")
}
func (f *PFCPUdp) nextSEIDLocked() uint64 {
	f.seid++
	if f.seid == 0 {
		f.seid++
	}
	return f.seid
}
func (f *PFCPUdp) reserve(c endpoint.MessageCandidate, cp, up uint64) (*localPFCPTransaction, *net.UDPConn, *net.UDPAddr, error) {
	peer, err := net.ResolveUDPAddr("udp", f.smfPeer)
	if err != nil {
		return nil, nil, nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.bound || f.smfConn == nil {
		return nil, nil, nil, fmt.Errorf("SMF PFCP socket unavailable")
	}
	seq, err := f.nextSequenceLocked()
	if err != nil {
		return nil, nil, nil, err
	}
	tx := &localPFCPTransaction{sequence: seq, cpSEID: cp, upSEID: up, request: c, done: make(chan struct{})}
	f.pending[seq] = tx
	f.pendingResponses[expectedResponse(tx)] = tx
	f.byTransaction[transactionRef(c.Message)] = tx
	return tx, f.smfConn, peer, nil
}
func transactionRef(m pfcp.Message) string {
	switch v := m.(type) {
	case pfcp.SessionEstablishmentRequest:
		return v.TransactionRef
	case pfcp.SessionDeletionRequest:
		return v.TransactionRef
	case pfcp.SessionEstablishmentResponse:
		return v.TransactionRef
	case pfcp.SessionDeletionResponse:
		return v.TransactionRef
	}
	return ""
}
func expectedResponse(tx *localPFCPTransaction) responseKey {
	typ := protocol.PFCP_SESSION_ESTABLISHMENT_RESPONSE
	if _, ok := tx.request.Message.(pfcp.SessionDeletionRequest); ok {
		typ = protocol.PFCP_SESSION_DELETION_RESPONSE
	}
	return responseKey{sequence: tx.sequence, messageType: typ, seid: tx.cpSEID}
}
func (f *PFCPUdp) sendEstablishment(ctx context.Context, c endpoint.MessageCandidate, m pfcp.SessionEstablishmentRequest) error {
	f.mu.Lock()
	cp := f.nextSEIDLocked()
	f.mu.Unlock()
	host, _, _ := net.SplitHostPort(f.smfLocal)
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return fmt.Errorf("PFCP currently requires IPv4 SMF local address")
	}
	tx, conn, peer, err := f.reserve(c, cp, 0)
	if err != nil {
		return err
	}
	msg, err := pfcp.WireEstablishmentRequest(tx.sequence, cp, ip)
	if err == nil {
		var wire []byte
		wire, err = pfcp.MarshalWire(msg)
		if err == nil {
			_, err = conn.WriteToUDP(wire, peer)
		}
	}
	if err != nil {
		f.drop(tx)
		return err
	}
	f.recordProtocolTransaction(tx, conn, peer, "SESSION_ESTABLISHMENT_REQUEST", "REQUEST")
	f.emitPFCP(c.Message, observability.Egress, tx.sequence, 0, 0, "smf->upf")
	return nil
}
func (f *PFCPUdp) sendDeletion(ctx context.Context, c endpoint.MessageCandidate, m pfcp.SessionDeletionRequest) error {
	f.mu.Lock()
	session, ok := f.sessions[m.PFCPResourceRef]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown local PFCP session resource")
	}
	tx, conn, peer, err := f.reserve(c, session.cpSEID, session.upSEID)
	if err != nil {
		return err
	}
	wire, err := pfcp.MarshalWire(pfcp.WireDeletionRequest(tx.sequence, session.upSEID))
	if err == nil {
		_, err = conn.WriteToUDP(wire, peer)
	}
	if err != nil {
		f.drop(tx)
		return err
	}
	f.recordProtocolTransaction(tx, conn, peer, "SESSION_DELETION_REQUEST", "REQUEST")
	f.emitPFCP(c.Message, observability.Egress, tx.sequence, session.upSEID, 0, "smf->upf")
	return nil
}

func (f *PFCPUdp) recordProtocolTransaction(tx *localPFCPTransaction, conn *net.UDPConn, peer *net.UDPAddr, messageKind, direction string) {
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local == nil || peer == nil {
		return
	}
	backend := operationBackend(tx.request.Message)
	if backend == "" {
		return
	}
	refDirection := "request"
	if direction == "RESPONSE" {
		refDirection = "response"
	}
	evidence := endpoint.ProtocolTransaction{
		ProtocolTransactionRef: fmt.Sprintf("pfcp:%06x:%s", tx.sequence, refDirection),
		Protocol:               "PFCP",
		MessageKind:            messageKind,
		Direction:              direction,
		SequenceNumber:         tx.sequence,
		SourceEndpoint:         local.String(),
		DestinationEndpoint:    peer.String(),
	}
	if direction == "RESPONSE" {
		evidence.SourceEndpoint = peer.String()
		evidence.DestinationEndpoint = local.String()
	}
	f.mu.Lock()
	f.protocolTransactions[backend] = append(f.protocolTransactions[backend], evidence)
	f.mu.Unlock()
}

func (f *PFCPUdp) ProtocolTransactions(backend string) []endpoint.ProtocolTransaction {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := f.protocolTransactions[backend]
	return append([]endpoint.ProtocolTransaction(nil), items...)
}
func (f *PFCPUdp) drop(tx *localPFCPTransaction) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pending[tx.sequence] == tx {
		delete(f.pending, tx.sequence)
		delete(f.pendingResponses, expectedResponse(tx))
		delete(f.byTransaction, transactionRef(tx.request.Message))
		tx.doneOnce.Do(func() { close(tx.done) })
	}
}
func (f *PFCPUdp) sendEstablishmentResponse(ctx context.Context, c endpoint.MessageCandidate, m pfcp.SessionEstablishmentResponse) error {
	f.mu.Lock()
	tx := f.byTransaction[m.TransactionRef]
	conn := f.upfConn
	var route *net.UDPAddr
	if tx != nil {
		route = tx.route
	}
	f.mu.Unlock()
	if tx == nil || conn == nil {
		return fmt.Errorf("stale PFCP establishment context")
	}
	if route == nil {
		return fmt.Errorf("UPF response route unavailable")
	}
	host, _, _ := net.SplitHostPort(f.upfLocal)
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return fmt.Errorf("PFCP currently requires IPv4 UPF local address")
	}
	accepted := m.Accepted
	var fseid uint64
	if accepted {
		f.mu.Lock()
		fseid = f.nextSEIDLocked()
		f.mu.Unlock()
	}
	wire, err := pfcp.MarshalWire(pfcp.WireEstablishmentResponse(tx.sequence, tx.cpSEID, fseid, ip, accepted))
	if err != nil {
		return err
	}
	f.mu.Lock()
	if accepted {
		request, ok := tx.request.Message.(pfcp.SessionEstablishmentRequest)
		if !ok || request.PFCPResourceRef == "" {
			f.mu.Unlock()
			return fmt.Errorf("establishment response has no exact PFCP resource identity")
		}
		// The UPF has already committed this resource and generated its F-SEID.
		// Keep the owner-local mapping before sending the response so exact
		// cleanup can still emit a valid PFCP deletion if Fabric drops it.
		f.sessions[request.PFCPResourceRef] = localPFCPSession{cpSEID: tx.cpSEID, upSEID: fseid}
		tx.upSEID = fseid
	}
	f.mu.Unlock()
	_, err = conn.WriteToUDP(wire, route)
	return err
}
func (f *PFCPUdp) sendDeletionResponse(ctx context.Context, c endpoint.MessageCandidate, m pfcp.SessionDeletionResponse) error {
	f.mu.Lock()
	tx := f.byTransaction[m.TransactionRef]
	conn := f.upfConn
	f.mu.Unlock()
	if tx == nil || conn == nil {
		return fmt.Errorf("stale PFCP deletion context")
	}
	f.mu.Lock()
	route := tx.route
	f.mu.Unlock()
	if route == nil {
		return fmt.Errorf("UPF response route unavailable")
	}
	wire, err := pfcp.MarshalWire(pfcp.WireDeletionResponse(tx.sequence, tx.cpSEID, m.Accepted))
	if err != nil {
		return err
	}
	_, err = conn.WriteToUDP(wire, route)
	return err
}

func (f *PFCPUdp) readLoop(conn *net.UDPConn, smfSide bool) {
	defer f.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			f.mu.Lock()
			ctx := f.ctx
			f.mu.Unlock()
			if ctx == nil || ctx.Err() != nil {
				return
			}
			f.emit("PFCP_SOCKET_READ_ERROR", "error", 0, 0, err.Error())
			continue
		}
		wire := append([]byte(nil), buf[:n]...)
		msg, err := pfcp.DecodeWire(wire)
		if err != nil {
			f.emit("PFCP_DATAGRAM_REJECTED", "error", 0, 0, err.Error())
			continue
		}
		if smfSide {
			f.handleResponse(msg, addr)
		} else {
			f.handleRequest(msg, addr)
		}
	}
}
func (f *PFCPUdp) handleRequest(msg protocol.Message, addr *net.UDPAddr) {
	if msg.Header.MessageType != protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST && msg.Header.MessageType != protocol.PFCP_SESSION_DELETION_REQUEST {
		f.emit("PFCP_UNSUPPORTED_MESSAGE", "error", msg.Header.SequenceNumber, msg.Header.SEID, "unexpected request type")
		return
	}
	f.mu.Lock()
	tx := f.pending[msg.Header.SequenceNumber]
	registry := f.registry
	if tx == nil {
		f.mu.Unlock()
		f.emit("PFCP_UNKNOWN_REQUEST", "error", msg.Header.SequenceNumber, msg.Header.SEID, "no local transaction context")
		return
	}
	if tx.requestSeen {
		f.mu.Unlock()
		f.emit("PFCP_DUPLICATE_REQUEST", "error", msg.Header.SequenceNumber, msg.Header.SEID, "request sequence already delivered")
		return
	}
	candidate := tx.request
	f.mu.Unlock()
	if !requestMatchesTransaction(msg, candidate.Message, tx, f.smfAddr.IP) {
		f.emit("PFCP_REQUEST_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "request identity does not match reserved local transaction")
		return
	}
	var handler endpoint.Handler
	handler, ok := registry.Resolve("upf")
	if !ok {
		f.emit("PFCP_ENDPOINT_UNAVAILABLE", "error", msg.Header.SequenceNumber, msg.Header.SEID, "UPF handler missing")
		return
	}
	f.mu.Lock()
	if f.pending[tx.sequence] != tx || tx.requestSeen {
		f.mu.Unlock()
		f.emit("PFCP_DUPLICATE_REQUEST", "error", msg.Header.SequenceNumber, msg.Header.SEID, "transaction changed before request dispatch")
		return
	}
	tx.requestSeen = true
	tx.route = addr
	f.mu.Unlock()
	switch msg.Header.MessageType {
	case protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST:
		body, ok := msg.Body.(protocol.PFCPSessionEstablishmentRequest)
		if !ok || body.NodeID == nil || body.CPFSEID == nil || len(body.CreatePDR) == 0 || len(body.CreateFAR) == 0 ||
			body.CreatePDR[0] == nil || body.CreatePDR[0].PDRID == nil || body.CreatePDR[0].Precedence == nil || body.CreatePDR[0].PDI == nil || body.CreatePDR[0].PDI.SourceInterface == nil || body.CreatePDR[0].FARID == nil ||
			body.CreateFAR[0] == nil || body.CreateFAR[0].FARID == nil || body.CreateFAR[0].ApplyAction == nil {
			f.emit("PFCP_REQUEST_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "missing mandatory session establishment IE")
			return
		}
		request, ok := candidate.Message.(pfcp.SessionEstablishmentRequest)
		if !ok || msg.Header.SEID != 0 || body.CPFSEID.Seid != tx.cpSEID {
			f.emit("PFCP_REQUEST_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "establishment correlation mismatch")
			return
		}
		_ = handler.Handle(f.ctx, pfcp.SessionEstablishmentRequest{TransactionRef: request.TransactionRef, BackendOperationRef: request.BackendOperationRef, RuntimeInvocationRef: request.RuntimeInvocationRef, Fence: request.Fence, SUPI: request.SUPI, PDUSessionID: request.PDUSessionID, PFCPResourceRef: request.PFCPResourceRef})
	case protocol.PFCP_SESSION_DELETION_REQUEST:
		request, ok := candidate.Message.(pfcp.SessionDeletionRequest)
		if !ok || msg.Header.SEID != tx.upSEID {
			f.emit("PFCP_REQUEST_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "deletion session mismatch")
			return
		}
		_ = handler.Handle(f.ctx, pfcp.SessionDeletionRequest{TransactionRef: request.TransactionRef, BackendOperationRef: request.BackendOperationRef, RuntimeInvocationRef: request.RuntimeInvocationRef, Fence: request.Fence, SUPI: request.SUPI, PDUSessionID: request.PDUSessionID, PFCPResourceRef: request.PFCPResourceRef, RemoveSessionOnSuccess: request.RemoveSessionOnSuccess})
	}
}

func requestMatchesTransaction(msg protocol.Message, candidate pfcp.Message, tx *localPFCPTransaction, smfIP net.IP) bool {
	switch candidate.(type) {
	case pfcp.SessionEstablishmentRequest:
		body, ok := msg.Body.(protocol.PFCPSessionEstablishmentRequest)
		return ok && msg.Header.MessageType == protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST && msg.Header.SEID == 0 && body.NodeID != nil && body.NodeID.NodeIdType == pfcpType.NodeIdTypeIpv4Address && body.NodeID.IP.Equal(smfIP) && body.CPFSEID != nil && body.CPFSEID.V4 && body.CPFSEID.Ipv4Address.Equal(smfIP) && body.CPFSEID.Seid == tx.cpSEID && len(body.CreatePDR) > 0 && len(body.CreateFAR) > 0 && body.CreatePDR[0] != nil && body.CreatePDR[0].PDRID != nil && body.CreatePDR[0].Precedence != nil && body.CreatePDR[0].PDI != nil && body.CreatePDR[0].PDI.SourceInterface != nil && body.CreatePDR[0].FARID != nil && body.CreateFAR[0] != nil && body.CreateFAR[0].FARID != nil && body.CreateFAR[0].ApplyAction != nil
	case pfcp.SessionDeletionRequest:
		_, ok := msg.Body.(protocol.PFCPSessionDeletionRequest)
		return ok && msg.Header.MessageType == protocol.PFCP_SESSION_DELETION_REQUEST && msg.Header.SEID == tx.upSEID
	default:
		return false
	}
}
func (f *PFCPUdp) handleResponse(msg protocol.Message, source *net.UDPAddr) {
	if source == nil || source.Port != f.peerAddr.Port || !source.IP.Equal(f.peerAddr.IP) {
		f.emit("PFCP_UNEXPECTED_PEER", "error", msg.Header.SequenceNumber, msg.Header.SEID, fmt.Sprintf("response source %v does not match configured UPF peer", source))
		return
	}
	if msg.Header.MessageType != protocol.PFCP_SESSION_ESTABLISHMENT_RESPONSE && msg.Header.MessageType != protocol.PFCP_SESSION_DELETION_RESPONSE {
		f.emit("PFCP_UNSUPPORTED_MESSAGE", "error", msg.Header.SequenceNumber, msg.Header.SEID, "unexpected response type")
		return
	}
	f.mu.Lock()
	tx := f.pendingResponses[responseKey{sequence: msg.Header.SequenceNumber, messageType: msg.Header.MessageType, seid: msg.Header.SEID}]
	registry := f.registry
	late := tx != nil && tx.waitExpired
	f.mu.Unlock()
	if tx == nil {
		f.emit("PFCP_UNKNOWN_OR_STALE_RESPONSE", "error", msg.Header.SequenceNumber, msg.Header.SEID, "no pending local transaction")
		return
	}
	if late {
		f.emit("PFCP_LATE_RESPONSE", "notice", msg.Header.SequenceNumber, msg.Header.SEID, "matching response arrived after caller wait expired; resolving original operation")
	}
	var sem pfcp.Message
	accepted := false
	reason := "PFCP_CAUSE_REJECTED"
	causeValue := uint8(0)
	var sessionUpdate *localPFCPSession
	sessionRemove := ""
	switch body := msg.Body.(type) {
	case protocol.PFCPSessionEstablishmentResponse:
		req, ok := tx.request.Message.(pfcp.SessionEstablishmentRequest)
		if !ok || msg.Header.SEID != tx.cpSEID || body.Cause == nil {
			f.emit("PFCP_RESPONSE_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "establishment response correlation or Cause invalid")
			return
		}
		causeValue = body.Cause.CauseValue
		accepted = causeValue == pfcpType.CauseRequestAccepted
		if accepted {
			reason = ""
			if body.UPFSEID == nil || body.UPFSEID.Seid == 0 || body.NodeID == nil {
				f.emit("PFCP_RESPONSE_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "accepted establishment response missing UP F-SEID")
				return
			}
			value := localPFCPSession{cpSEID: tx.cpSEID, upSEID: body.UPFSEID.Seid}
			sessionUpdate = &value
		}
		sem = pfcp.SessionEstablishmentResponse{TransactionRef: req.TransactionRef, BackendOperationRef: req.BackendOperationRef, RuntimeInvocationRef: req.RuntimeInvocationRef, Fence: req.Fence, SUPI: req.SUPI, PDUSessionID: req.PDUSessionID, PFCPResourceRef: req.PFCPResourceRef, Accepted: accepted, ReasonCode: reason}
	case protocol.PFCPSessionDeletionResponse:
		req, ok := tx.request.Message.(pfcp.SessionDeletionRequest)
		if !ok || msg.Header.SEID != tx.cpSEID || body.Cause == nil {
			f.emit("PFCP_RESPONSE_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "deletion response correlation or Cause invalid")
			return
		}
		causeValue = body.Cause.CauseValue
		accepted = causeValue == pfcpType.CauseRequestAccepted
		if accepted {
			reason = ""
			sessionRemove = req.PFCPResourceRef
		}
		sem = pfcp.SessionDeletionResponse{TransactionRef: req.TransactionRef, BackendOperationRef: req.BackendOperationRef, RuntimeInvocationRef: req.RuntimeInvocationRef, Fence: req.Fence, SUPI: req.SUPI, PDUSessionID: req.PDUSessionID, PFCPResourceRef: req.PFCPResourceRef, Accepted: accepted, ReasonCode: reason, RemoveSessionOnSuccess: req.RemoveSessionOnSuccess}
	default:
		f.emit("PFCP_RESPONSE_REJECTED", "error", msg.Header.SequenceNumber, msg.Header.SEID, "unexpected response body")
		return
	}
	f.mu.Lock()
	if f.pending[tx.sequence] != tx || tx.resolving {
		f.mu.Unlock()
		f.emit("PFCP_UNKNOWN_OR_STALE_RESPONSE", "error", msg.Header.SequenceNumber, msg.Header.SEID, "transaction expired or response duplicated")
		return
	}
	tx.resolving = true
	if sessionUpdate != nil {
		request := tx.request.Message.(pfcp.SessionEstablishmentRequest)
		f.sessions[request.PFCPResourceRef] = *sessionUpdate
	}
	if sessionRemove != "" {
		delete(f.sessions, sessionRemove)
	}
	f.mu.Unlock()
	responseKind := "SESSION_ESTABLISHMENT_RESPONSE"
	if msg.Header.MessageType == protocol.PFCP_SESSION_DELETION_RESPONSE {
		responseKind = "SESSION_DELETION_RESPONSE"
	}
	f.recordProtocolTransaction(tx, f.smfConn, source, responseKind, "RESPONSE")
	var handleErr error
	if handler, ok := registry.Resolve("smf"); ok {
		handleErr = handler.Handle(f.ctx, sem)
	} else {
		handleErr = fmt.Errorf("SMF handler unavailable")
	}
	f.emitPFCP(sem, observability.Ingress, msg.Header.SequenceNumber, msg.Header.SEID, causeValue, "upf->smf")
	f.mu.Lock()
	tx.handled = handleErr == nil
	if f.pending[tx.sequence] == tx {
		delete(f.pending, tx.sequence)
		delete(f.pendingResponses, expectedResponse(tx))
		delete(f.byTransaction, transactionRef(tx.request.Message))
		f.completed[operationBackend(tx.request.Message)] = tx.handled
	}
	f.mu.Unlock()
	tx.doneOnce.Do(func() { close(tx.done) })
}
func (f *PFCPUdp) WaitOperation(ctx context.Context, backend, duration string) (bool, error) {
	limit, err := f.operationWaitLimit(duration)
	if err != nil {
		return false, err
	}
	f.mu.Lock()
	var tx *localPFCPTransaction
	for _, candidate := range f.pending {
		if operationBackend(candidate.request.Message) == backend {
			tx = candidate
			break
		}
	}
	completed := f.completed[backend]
	f.mu.Unlock()
	if tx == nil {
		return completed, nil
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-tx.done:
		f.mu.Lock()
		delete(f.completed, backend)
		f.mu.Unlock()
		return tx.handled, nil
	case <-ctx.Done():
		f.expire(tx)
		return false, ctx.Err()
	case <-timer.C:
		f.expire(tx)
		return false, nil
	}
}

func (f *PFCPUdp) ValidateOperationWait(duration string) error {
	_, err := f.operationWaitLimit(duration)
	return err
}

func (f *PFCPUdp) operationWaitLimit(duration string) (time.Duration, error) {
	limit, err := time.ParseDuration(duration)
	if err != nil || limit <= 0 {
		return 0, fmt.Errorf("invalid response wait duration")
	}
	if limit > f.responseTimeout {
		limit = f.responseTimeout
	}
	return limit, nil
}
func operationBackend(m pfcp.Message) string {
	switch v := m.(type) {
	case pfcp.SessionEstablishmentRequest:
		return v.BackendOperationRef
	case pfcp.SessionDeletionRequest:
		return v.BackendOperationRef
	}
	return ""
}
func (f *PFCPUdp) expire(tx *localPFCPTransaction) {
	f.mu.Lock()
	expired := false
	if f.pending[tx.sequence] == tx {
		tx.waitExpired = true
		expired = true
	}
	f.mu.Unlock()
	if expired {
		f.emit("PFCP_TRANSACTION_TIMEOUT", "notice", tx.sequence, tx.cpSEID, "response deadline expired")
	}
}
func (f *PFCPUdp) emit(name, direction string, sequence uint32, seid uint64, detail string) {
	f.logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerN4, Direction: observability.Direction(direction), Name: name, Fields: observability.Fields("sequence", strconv.FormatUint(uint64(sequence), 10), "seid", strconv.FormatUint(seid, 10), "detail", detail)})
}

func (f *PFCPUdp) emitPFCP(message pfcp.Message, direction observability.Direction, sequence uint32, seid uint64, cause uint8, route string) {
	name, supi, pdu, tx, resource, accepted, reason := observability.PFCPDetails(message)
	fields := []observability.Field{{Key: "route", Value: route}, {Key: "sequence", Value: strconv.FormatUint(uint64(sequence), 10)}, {Key: "seid", Value: strconv.FormatUint(seid, 10)}}
	if pdu > 0 {
		fields = append(fields, observability.Field{Key: "pdu", Value: strconv.Itoa(pdu)})
	}
	if tx != "" {
		fields = append(fields, observability.Field{Key: "tx", Value: tx})
	}
	if resource != "" {
		fields = append(fields, observability.Field{Key: "pfcp", Value: resource})
	}
	if accepted != nil {
		fields = append(fields, observability.Field{Key: "accepted", Value: strconv.FormatBool(*accepted)})
	}
	if cause > 0 {
		fields = append(fields, observability.Field{Key: "cause", Value: strconv.Itoa(int(cause))})
	}
	if reason != "" {
		fields = append(fields, observability.Field{Key: "reason", Value: reason})
	}
	fields = append(fields, observability.Field{Key: "localCorrelation", Value: "true"})
	f.logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{SUPI: supi}, Layer: observability.LayerN4, Direction: direction, Name: "PFCP " + name, Fields: fields})
}

var _ endpoint.MessageTransport = (*PFCPUdp)(nil)
var _ endpoint.OperationWaiter = (*PFCPUdp)(nil)
var _ endpoint.ProtocolTransactionReporter = (*PFCPUdp)(nil)
