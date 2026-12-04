package mockamf

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
)

// Session lifecycle states. These describe Mock AMF-local protocol progress
// only; the real SM Context always belongs to the target SMF.
const (
	stateCreatePending       = "CREATE_PENDING"
	stateSMContextBound      = "SM_CONTEXT_BOUND"
	stateN1N2Received        = "N1N2_RECEIVED"
	stateN1N2Rejected        = "N1N2_REJECTED"
	stateN1N2PendingAsync    = "N1N2_PENDING_ASYNC"
	stateUpdateAcknowledged  = "UPDATE_ACKNOWLEDGED"
	stateReleaseAcknowledged = "RELEASE_ACKNOWLEDGED"
	stateReleased            = "RELEASED"
	// UE-requested release progress (N1 Release Request -> SMF Release Command
	// -> UE Release Complete / RAN N2 Release Response).
	stateReleaseCommandReceived = "RELEASE_COMMAND_RECEIVED"
	stateN1ReleaseCompleteSent  = "N1_RELEASE_COMPLETE_SENT"
	stateN2ReleaseSent          = "N2_RELEASE_SENT"
	// UE-requested modify progress (N1 Modification Request -> SMF
	// Modification Command -> N1 Modification Complete / RAN N2 Modify
	// Response). MODIFY_COMPLETED returns to an active-session state that
	// permits a subsequent independent modify.
	stateModifyRequestSent     = "MODIFY_REQUEST_SENT"
	stateModifyCommandReceived = "MODIFY_COMMAND_RECEIVED"
	stateN1ModifyCompleteSent  = "N1_MODIFY_COMPLETE_SENT"
	stateN2ModifySent          = "N2_MODIFY_SENT"
	stateModifyCompleted       = "MODIFY_COMPLETED"
)

// N1N2 dispositions recorded on a consumed or rejected transfer.
const (
	dispositionConsumed     = "CONSUMED"
	dispositionRejectedSync = "REJECTED_SYNC"
	dispositionPendingAsync = "PENDING_ASYNC"
)

// ErrAmbiguous reports a wire request that cannot be associated with exactly
// one transaction. It is never resolved by guessing.
var ErrAmbiguous = errors.New("mockamf: ambiguous transaction")

// maxTombstones bounds the retired-key fence. Old keys are retained so that a
// late callback is rejected instead of being mistaken for a new transaction.
const maxTombstones = 1024

type tombstone struct {
	Generation    uint64
	TransactionID string
	Reason        string
}

type pendingCreate struct {
	Key      string
	SUPI     string
	PSI      uint8
	Sequence uint64
	Early    []*N1N2Event
	Status   []*SMContextStatusRecord
}

// N1N2Event is the accepted Namf N1N2MessageTransfer projection.
type N1N2Event struct {
	ReceivedAt     time.Time `json:"receivedAt"`
	TransactionID  string    `json:"transactionId"`
	NGAPIEType     string    `json:"ngapIeType"`
	ContentID      string    `json:"contentId"`
	N2Digest       string    `json:"n2Digest,omitempty"`
	N1Digest       string    `json:"n1Digest,omitempty"`
	n1             []byte
	UPFAddress     string  `json:"upfAddress,omitempty"`
	UPFTeid        uint32  `json:"upfTeid,omitempty"`
	QosFlowIDs     []uint8 `json:"qosFlowIds,omitempty"`
	FailureURI     string  `json:"n1n2FailureTxfNotifUri,omitempty"`
	MsgDataURI     string  `json:"n1n2MsgDataUri,omitempty"`
	ResponseStatus int     `json:"responseStatus"`
	ResponseCause  string  `json:"responseCause"`
	Disposition    string  `json:"disposition"`
}

// UEModifyRecord is the peer-observed evidence for one UE-requested
// modification: the exact N1 bytes sent, the real SMF Modification Command
// that answered it, and the authorized values decoded from that command. It is
// protocol handshake evidence, not an SMF/PFCP state assertion.
type UEModifyRecord struct {
	ExternalRequestID         string `json:"externalRequestId,omitempty"`
	RequestDigest             string `json:"requestDigest"`
	RequestBytes              int    `json:"requestBytes"`
	CommandStatus             int    `json:"commandStatus"`
	CommandPTI                uint8  `json:"commandPti"`
	CommandDigest             string `json:"commandDigest"`
	CommandBytes              int    `json:"commandBytes"`
	N2CommandBytes            int    `json:"n2CommandBytes"`
	N2CommandDigest           string `json:"n2CommandDigest"`
	QFI                       uint8  `json:"qfi"`
	AuthorizedFiveQI          uint8  `json:"authorizedFiveQI,omitempty"`
	AuthorizedGFBRUplinkBps   uint64 `json:"authorizedGfbrUplinkBps"`
	AuthorizedGFBRDownlinkBps uint64 `json:"authorizedGfbrDownlinkBps"`
	AuthorizedMFBRUplinkBps   uint64 `json:"authorizedMfbrUplinkBps"`
	AuthorizedMFBRDownlinkBps uint64 `json:"authorizedMfbrDownlinkBps"`
	// The codec outcomes are peer-local evidence of how the observed Command
	// and N2 Modify Request were decoded. They are unexported on purpose: the
	// peer's JSON session projection publishes digests and values, not codec
	// internals, and these fields feed the event ledger only.
	commandCodec   codecadapter.Outcome
	n2CommandCodec codecadapter.Outcome
}

// SMContextStatusRecord is one validated SmContextStatusNotification.
type SMContextStatusRecord struct {
	ReceivedAt     time.Time `json:"receivedAt"`
	TransactionID  string    `json:"transactionId"`
	ResourceStatus string    `json:"resourceStatus"`
	Cause          string    `json:"cause,omitempty"`
	AnType         string    `json:"anType,omitempty"`
	Duplicate      bool      `json:"duplicate"`
}

// FailureNotificationRecord is one outbound N1N2MsgTxfrFailureNotification.
type FailureNotificationRecord struct {
	SentAt        time.Time `json:"sentAt"`
	TransactionID string    `json:"transactionId"`
	Cause         string    `json:"cause"`
	MsgDataURI    string    `json:"n1n2MsgDataUri"`
	Target        string    `json:"target"`
	Status        int       `json:"status"`
}

// Session is Mock AMF-local protocol state. It is never authoritative SMF state.
type Session struct {
	Key string `json:"key"`
	// ScenarioLabel is the scenario's local label. It is not a Host Run
	// identity; this peer never generates, holds or returns one.
	ScenarioLabel string `json:"scenarioLabel,omitempty"`
	// Generation is the peer-local reset generation. It is not an Owner
	// releaseGeneration and cannot stand in for one.
	Generation          uint64              `json:"peerLocalGeneration"`
	TransactionID       string              `json:"transactionId"`
	LastUpdateRequestID string              `json:"lastUpdateRequestId,omitempty"`
	UpdateRequestCount  int                 `json:"updateRequestCount,omitempty"`
	Continuation        *ContinuationRecord `json:"continuation,omitempty"`
	SUPI                string              `json:"supi"`
	PSI                 uint8               `json:"pduSessionId"`
	State               string              `json:"state"`
	LogicalURI          string              `json:"logicalSmContextUri,omitempty"`
	EffectiveURI        string              `json:"effectiveRequestUri,omitempty"`
	CreateStatus        int                 `json:"createStatus,omitempty"`
	N1N2                *N1N2Event          `json:"n1n2,omitempty"`
	// SetupN1N2 pins the original establishment transfer. A later Modify
	// Request replaces N1N2 but must not erase the Setup Response correlation.
	SetupN1N2                 *N1N2Event                 `json:"setupN1N2,omitempty"`
	N1N2Delivered             bool                       `json:"n1n2Delivered"`
	N1N2Duplicates            int                        `json:"n1n2Duplicates"`
	N1N2Ambiguous             int                        `json:"n1n2Ambiguous"`
	Failure                   *FailureNotificationRecord `json:"failureNotification,omitempty"`
	SMContextStatus           *SMContextStatusRecord     `json:"smContextStatus,omitempty"`
	SMContextStatusDuplicates int                        `json:"smContextStatusDuplicates"`
	UpdateStatus              int                        `json:"updateStatus,omitempty"`
	ReleaseStatus             int                        `json:"releaseStatus,omitempty"`
	Modify                    *UEModifyRecord            `json:"ueModify,omitempty"`
	ModifyCompleteStatus      int                        `json:"modifyCompleteStatus,omitempty"`
	N2ModifyResponseStatus    int                        `json:"n2ModifyResponseStatus,omitempty"`
	// UE-requested release projection. ReleaseMode distinguishes the two
	// TS 23.502 procedures for the same session.
	ReleaseMode             string `json:"releaseMode,omitempty"`
	ReleaseCommandStatus    int    `json:"releaseCommandStatus,omitempty"`
	ReleaseCommandDigest    string `json:"releaseCommandDigest,omitempty"`
	ReleaseN2CommandDigest  string `json:"releaseN2CommandDigest,omitempty"`
	N1ReleaseCompleteStatus int    `json:"n1ReleaseCompleteStatus,omitempty"`
	N2ReleaseResponseStatus int    `json:"n2ReleaseResponseStatus,omitempty"`
}

func sessionKey(supi string, psi uint8) string {
	return fmt.Sprintf("%s/%d", supi, psi)
}

// BeginCreate fences a CreateSMContext that is about to be sent. Only while
// this fence exists may an N1N2 transfer arrive before the session is bound.
func (p *Peer) BeginCreate(supi string, psi uint8) (string, error) {
	if supi == "" || psi < 1 {
		return "", fmt.Errorf("%w: supi and pduSessionId are required", ErrInvalidInput)
	}
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, live := p.sessions[key]; live {
		return "", fmt.Errorf("%w: session %s is already bound", ErrConflict, key)
	}
	if _, pending := p.pending[key]; pending {
		return "", fmt.Errorf("%w: a Create for %s is already in flight", ErrConflict, key)
	}
	if _, tomb := p.tombstones[key]; tomb {
		// The previous transaction for this key is retired. A new wire request
		// cannot prove which transaction it belongs to, so opening a second one
		// without an explicit reset would make association a guess.
		return "", fmt.Errorf("%w: %s is a retired key; reset the peer before reusing it",
			ErrAmbiguous, key)
	}
	p.pending[key] = &pendingCreate{Key: key, SUPI: supi, PSI: psi, Sequence: p.seq}
	p.event(Event{Type: "nsmf.create.pending", SUPI: supi, PSI: psi, Detail: map[string]any{"key": key}})
	return key, nil
}

// AbortCreate drops a Create fence after a failed CreateSMContext.
func (p *Peer) AbortCreate(supi string, psi uint8) {
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()
	if pending, ok := p.pending[key]; ok {
		delete(p.pending, key)
		p.event(Event{Type: "nsmf.create.aborted", SUPI: supi, PSI: psi,
			Detail: map[string]any{"bufferedN1N2": len(pending.Early)}})
	}
}

// BindCreate associates an SM Context Location with a session after Create.
// scenarioLabel is the local scenario label, never a Host Run identity.
func (p *Peer) BindCreate(scenarioLabel, supi string, psi uint8, status int, location string, detail ...map[string]any) (*Session, error) {
	if supi == "" || psi < 1 || location == "" {
		return nil, fmt.Errorf("%w: supi, pduSessionId and Location are required", ErrInvalidInput)
	}
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.sessions[key]; exists {
		return nil, fmt.Errorf("%w: session %s already bound", ErrConflict, key)
	}
	pending, ok := p.pending[key]
	if !ok {
		return nil, fmt.Errorf("%w: no Create fence for %s", ErrConflict, key)
	}
	delete(p.pending, key)
	p.generation++
	gen := p.generation
	p.txCounter++
	tx := fmt.Sprintf("tx-%d-%d", gen, p.txCounter)
	p.tombstonesDelete(key)
	s := &Session{
		Key: key, ScenarioLabel: scenarioLabel, Generation: gen, TransactionID: tx, SUPI: supi, PSI: psi,
		State: stateSMContextBound, LogicalURI: location, CreateStatus: status,
	}
	p.sessions[key] = s
	createDetail := map[string]any{
		"status": status, "location": location, "peerLocalGeneration": gen, "transactionId": tx,
	}
	for _, d := range detail {
		for k, v := range d {
			createDetail[k] = v
		}
	}
	p.event(Event{Type: "nsmf.create.bound", SUPI: supi, PSI: psi, Detail: createDetail})
	if len(pending.Early) > 0 {
		// Exactly one early transfer may exist; more than one is ambiguous and
		// was already rejected at arrival time.
		ev := pending.Early[0]
		ev.TransactionID = tx
		// The transfer was accepted with N1_N2_TRANSFER_INITIATED when it
		// arrived; binding the SM Context is what consumes it. Leaving the
		// buffered marker in place would make the setup response unreachable
		// for a session whose callback simply arrived before the 201.
		ev.Disposition = dispositionConsumed
		s.N1N2 = ev
		if ev.NGAPIEType != ngapIeTypeModifyRequest {
			s.SetupN1N2 = ev
		}
		s.State = stateN1N2Received
		p.event(Event{Type: "namf.n1n2.attached_from_buffer", SUPI: supi, PSI: psi,
			Detail: map[string]any{"transactionId": tx, "disposition": dispositionConsumed}})
		p.signalLocked(key)
	}
	if len(pending.Status) > 0 {
		record := pending.Status[0]
		record.TransactionID = tx
		s.SMContextStatus = record
		if record.ResourceStatus == resourceStatusReleased {
			s.State = stateReleased
		}
		p.event(Event{Type: "namf.sm_context_status.attached_from_buffer", SUPI: supi, PSI: psi,
			Detail: map[string]any{"transactionId": tx, "resourceStatus": record.ResourceStatus}})
	}
	return s, nil
}

func (p *Peer) tombstonesDelete(key string) {
	delete(p.tombstones, key)
	for i, k := range p.tombstoneOrder {
		if k == key {
			p.tombstoneOrder = append(p.tombstoneOrder[:i], p.tombstoneOrder[i+1:]...)
			break
		}
	}
}

func (p *Peer) isTerminalState(state string) bool {
	switch state {
	case stateReleaseAcknowledged, stateReleased:
		return true
	default:
		return false
	}
}

// isUEReleaseInProgress reports the intermediate states of a UE-requested
// release. A network-requested Release cannot be layered on top of them.
func (p *Peer) isUEReleaseInProgress(state string) bool {
	switch state {
	case stateReleaseCommandReceived, stateN1ReleaseCompleteSent, stateN2ReleaseSent:
		return true
	default:
		return false
	}
}

// acceptN1N2 decides how an inbound N1N2 transfer is handled for the current
// session state. It returns the disposition and the protocol response to send.
func (p *Peer) acceptN1N2(supi string, psi uint8, ev *N1N2Event) (string, int, string, error) {
	key := sessionKey(supi, psi)
	policy := p.cfg.policyFor(supi, psi)

	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[key]
	if !ok {
		if pending, pendingOK := p.pending[key]; pendingOK {
			if len(pending.Early) > 0 {
				p.event(Event{Type: "namf.n1n2.ambiguous", SUPI: supi, PSI: psi,
					Detail: map[string]any{"reason": "second N1N2 before Create completed"}})
				return "", http.StatusConflict, "", fmt.Errorf(
					"%w: a second N1N2 transfer arrived for %s before the SM Context was bound", ErrAmbiguous, key)
			}
			ev.Disposition = "BUFFERED"
			pending.Early = append(pending.Early, ev)
			p.event(Event{Type: "namf.n1n2.buffered", SUPI: supi, PSI: psi,
				Detail: map[string]any{"ngapIeType": ev.NGAPIEType}})
			return "BUFFERED", http.StatusOK, causeTransferInitiated, nil
		}
		if tomb, tombOK := p.tombstones[key]; tombOK {
			p.event(Event{Type: "namf.n1n2.stale", SUPI: supi, PSI: psi, Detail: map[string]any{
				"oldGeneration": tomb.Generation, "oldTransactionId": tomb.TransactionID, "reason": tomb.Reason,
			}})
			return "", http.StatusNotFound, "", fmt.Errorf("%w: %s belongs to a retired transaction", ErrCorrelation, key)
		}
		p.event(Event{Type: "namf.n1n2.unknown_context", SUPI: supi, PSI: psi})
		return "", http.StatusNotFound, "", fmt.Errorf("%w: no SM Context for %s", ErrNotFound, key)
	}
	// A Modify Request is a new N1N2 transaction on an already-acknowledged
	// session. It replaces the consumed establishment transfer instead of being
	// rejected as a duplicate.
	modify := ev.NGAPIEType == ngapIeTypeModifyRequest
	modifyReady := modify && (s.State == stateUpdateAcknowledged ||
		s.State == stateModifyRequestSent)
	if s.N1N2 != nil && !modifyReady {
		s.N1N2Duplicates++
		p.event(Event{Type: "namf.n1n2.duplicate", SUPI: supi, PSI: psi, Detail: map[string]any{
			"duplicates": s.N1N2Duplicates, "transactionId": s.TransactionID,
			"existingDigest": s.N1N2.N2Digest,
		}})
		return "", http.StatusConflict, "", fmt.Errorf(
			"%w: %s already holds an N1N2 transfer for transaction %s", ErrConflict, key, s.TransactionID)
	}
	if p.isTerminalState(s.State) {
		p.event(Event{Type: "namf.n1n2.stale", SUPI: supi, PSI: psi, Detail: map[string]any{
			"state": s.State, "transactionId": s.TransactionID,
		}})
		return "", http.StatusNotFound, "", fmt.Errorf(
			"%w: SM Context for %s is %s", ErrCorrelation, key, s.State)
	}
	if s.State != stateSMContextBound && !modifyReady {
		p.event(Event{Type: "namf.n1n2.wrong_state", SUPI: supi, PSI: psi, Detail: map[string]any{"state": s.State}})
		return "", http.StatusConflict, "", fmt.Errorf("%w: %s is in state %s", ErrConflict, key, s.State)
	}
	if modifyReady {
		prior := s.State
		s.N1N2 = nil
		s.N1N2Delivered = false
		p.event(Event{Type: "namf.n1n2.modify_transaction", SUPI: supi, PSI: psi,
			Detail: map[string]any{"priorState": prior}})
	}

	ev.TransactionID = s.TransactionID
	switch policy.Disposition {
	case N1N2RejectSync:
		ev.Disposition = dispositionRejectedSync
		ev.ResponseStatus = http.StatusOK
		ev.ResponseCause = policy.failureCause()
		s.N1N2 = ev
		s.State = stateN1N2Rejected
		p.event(Event{Type: "namf.n1n2.rejected_sync", SUPI: supi, PSI: psi, Detail: map[string]any{
			"cause": ev.ResponseCause, "transactionId": s.TransactionID, "ngapIeType": ev.NGAPIEType,
		}})
		return dispositionRejectedSync, http.StatusOK, ev.ResponseCause, nil
	case N1N2RejectAsync:
		p.txCounter++
		transferID := fmt.Sprintf("%d", p.txCounter)
		s.N1N2 = ev
		s.State = stateN1N2PendingAsync
		ev.Disposition = dispositionPendingAsync
		ev.ResponseStatus = http.StatusAccepted
		ev.ResponseCause = causeAttemptingToReachUE
		ev.MsgDataURI = p.n1n2MsgDataURI(ev.TransactionID, transferID)
		p.event(Event{Type: "namf.n1n2.pending_async", SUPI: supi, PSI: psi, Detail: map[string]any{
			"cause": ev.ResponseCause, "transactionId": s.TransactionID, "n1n2MsgDataUri": ev.MsgDataURI,
		}})
		return dispositionPendingAsync, http.StatusAccepted, ev.ResponseCause, nil
	default:
		ev.Disposition = dispositionConsumed
		ev.ResponseStatus = http.StatusOK
		ev.ResponseCause = causeTransferInitiated
		s.N1N2 = ev
		if !modify {
			s.SetupN1N2 = ev
		}
		s.State = stateN1N2Received
		p.event(Event{Type: "namf.n1n2.received", SUPI: supi, PSI: psi, Detail: map[string]any{
			"ngapIeType": ev.NGAPIEType, "n2Digest": ev.N2Digest, "n1Digest": ev.N1Digest,
			"upfTeid": ev.UPFTeid, "qosFlowIds": ev.QosFlowIDs, "contentId": ev.ContentID,
			"transactionId": s.TransactionID,
		}})
		return dispositionConsumed, http.StatusOK, causeTransferInitiated, nil
	}
}

func (p *Peer) n1n2MsgDataURI(transactionID, transferID string) string {
	return fmt.Sprintf("%s/namf-comm/v1/n1n2-transfers/%s/%s",
		trimSlash(p.cfg.AMFApiRoot), transactionID, transferID)
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// Session returns a copy by key.
func (p *Peer) Session(supi string, psi uint8) (Session, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return Session{}, false
	}
	return *s, true
}

// WaitForN1N2 waits until the session has an N1N2 transfer that no earlier wait
// has consumed. Consumption is fenced: a replay cannot satisfy the next step.
func (p *Peer) WaitForN1N2(ctx context.Context, supi string, psi uint8, timeout time.Duration) (N1N2Event, error) {
	key := sessionKey(supi, psi)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var own chan struct{}
	defer func() {
		if own == nil {
			return
		}
		p.mu.Lock()
		if p.waiters[key] == own {
			delete(p.waiters, key)
		}
		p.mu.Unlock()
	}()
	for {
		p.mu.Lock()
		if s, ok := p.sessions[key]; ok && s.N1N2 != nil && !s.N1N2Delivered {
			ev := *s.N1N2
			s.N1N2Delivered = true
			p.mu.Unlock()
			return ev, nil
		}
		ch, ok := p.waiters[key]
		if !ok {
			ch = make(chan struct{}, 1)
			p.waiters[key] = ch
			own = ch
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return N1N2Event{}, ctx.Err()
		case <-deadline.C:
			return N1N2Event{}, fmt.Errorf("%w: waiting for N1N2 for %s", ErrTimeout, key)
		case <-ch:
		}
	}
}

// WaitForN1N2Type waits for the next undelivered N1N2 transfer of one exact
// NGAP IE type. A transfer of a different type is left untouched and fails the
// wait instead of being silently consumed.
func (p *Peer) WaitForN1N2Type(ctx context.Context, supi string, psi uint8,
	ngapIEType string, timeout time.Duration) (N1N2Event, error) {
	key := sessionKey(supi, psi)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var own chan struct{}
	defer func() {
		if own == nil {
			return
		}
		p.mu.Lock()
		if p.waiters[key] == own {
			delete(p.waiters, key)
		}
		p.mu.Unlock()
	}()
	for {
		p.mu.Lock()
		if s, ok := p.sessions[key]; ok && s.N1N2 != nil && !s.N1N2Delivered {
			ev := *s.N1N2
			if ev.NGAPIEType != ngapIEType {
				p.mu.Unlock()
				return N1N2Event{}, fmt.Errorf("%w: next N1N2 for %s is %s, want %s",
					ErrCorrelation, key, ev.NGAPIEType, ngapIEType)
			}
			s.N1N2Delivered = true
			p.mu.Unlock()
			return ev, nil
		}
		ch, ok := p.waiters[key]
		if !ok {
			ch = make(chan struct{}, 1)
			p.waiters[key] = ch
			own = ch
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return N1N2Event{}, ctx.Err()
		case <-deadline.C:
			return N1N2Event{}, fmt.Errorf("%w: waiting for %s on %s", ErrTimeout, ngapIEType, key)
		case <-ch:
		}
	}
}

// SetEffectiveURI records the routing result for evidence.
func (p *Peer) SetEffectiveURI(supi string, psi uint8, effective string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[sessionKey(supi, psi)]; ok {
		s.EffectiveURI = effective
		detail := map[string]any{
			"logicalSmContextUri": s.LogicalURI,
			"effectiveRequestUri": effective,
			"routingProfile":      p.cfg.Routing,
			"userAgent":           p.cfg.UserAgent,
		}
		if p.cfg.SBITargetAPIRoot != "" {
			detail["sbiTargetApiRoot"] = p.cfg.SBITargetAPIRoot
			detail["indirectCommunication"] = true
		}
		p.event(Event{Type: "nsmf.routing.bound", SUPI: supi, PSI: psi, Detail: detail})
	}
}

// MarkUpdate / MarkRelease update local protocol state and ledger. The optional
// detail carries the bytes this peer actually put on the wire for the update so
// the artifact can pin them to a digest.
func (p *Peer) MarkUpdate(supi string, psi uint8, status int, detail map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[sessionKey(supi, psi)]; ok {
		s.UpdateStatus = status
		s.State = stateUpdateAcknowledged
		d := map[string]any{"status": status, "transactionId": s.TransactionID}
		for k, v := range detail {
			d[k] = v
		}
		p.event(Event{Type: "nsmf.update", SUPI: supi, PSI: psi, Detail: d})
	}
}

func (p *Peer) MarkRelease(supi string, psi uint8, status int, detail ...map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.ReleaseStatus = status
	s.ReleaseMode = "network_requested"
	s.State = stateReleased
	d := map[string]any{"status": status, "transactionId": s.TransactionID}
	for _, extra := range detail {
		for k, v := range extra {
			d[k] = v
		}
	}
	p.event(Event{Type: "nsmf.release", SUPI: supi, PSI: psi, Detail: d})
}

// MarkUEReleaseCommand records the SMF's N1 Release Command answer to the UE
// Release Request. Only a UE-requested release reaches this state.
func (p *Peer) MarkUEReleaseCommand(supi string, psi uint8, status int, detail map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.ReleaseMode = "ue_requested"
	s.ReleaseCommandStatus = status
	s.State = stateReleaseCommandReceived
	d := map[string]any{"status": status, "transactionId": s.TransactionID}
	for k, v := range detail {
		d[k] = v
	}
	p.event(Event{Type: "nsmf.ue_release.command", SUPI: supi, PSI: psi, Detail: d})
}

// MarkUEReleaseComplete records the UE's N1 Release Complete. The session is
// released once the RAN's N2 Release Response has also been sent (order
// independent, as TS 29.502 allows either order).
func (p *Peer) MarkUEReleaseComplete(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.N1ReleaseCompleteStatus = status
	if s.State == stateN2ReleaseSent {
		s.State = stateReleased
	} else {
		s.State = stateN1ReleaseCompleteSent
	}
	p.event(Event{Type: "nsmf.ue_release.complete", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": status, "transactionId": s.TransactionID,
	}})
}

// MarkUEReleaseN2 records the RAN's N2 PDU Session Resource Release Response.
func (p *Peer) MarkUEReleaseN2(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.N2ReleaseResponseStatus = status
	if s.State == stateN1ReleaseCompleteSent {
		s.State = stateReleased
	} else {
		s.State = stateN2ReleaseSent
	}
	p.event(Event{Type: "nsmf.ue_release.n2_response", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": status, "transactionId": s.TransactionID,
	}})
}

// MarkUEReleaseConfirmations records one UpdateSMContext that carries both
// continuation slots (N1 0xD4 + N2 PDU_RES_REL_RSP). Both Content-IDs and
// discriminators come from the same request; the peer does not model them as
// two separate actions.
func (p *Peer) MarkUEReleaseConfirmations(supi string, psi uint8, status int, continuation ContinuationRecord) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.N1ReleaseCompleteStatus = status
	s.N2ReleaseResponseStatus = status
	s.Continuation = &continuation
	s.State = stateReleased
	p.event(Event{Type: "nsmf.ue_release.confirmations", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status":              status,
		"transactionId":       s.TransactionID,
		"requestId":           continuation.RequestID,
		"n1ContentId":         continuation.N1ContentID,
		"n2ContentId":         continuation.N2ContentID,
		"n1MessageType":       continuation.N1MessageType,
		"n2SmInfoType":        continuation.N2SmInfoType,
		"peerLocalGeneration": continuation.PeerLocalGeneration,
	}})
}

// AttachCreateN1N2 binds the N1/N2 information a native SMF returns in the
// CreateSMContext response body (SmContextCreatedData) instead of sending a
// separate Namf N1N2MessageTransfer. The event is consumed exactly like an
// accepted Namf transfer so the existing scenario steps work unchanged.
func (p *Peer) AttachCreateN1N2(supi string, psi uint8, ev N1N2Event, detail map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if s.N1N2 != nil {
		return fmt.Errorf("%w: an N1N2 transfer is already attached to %s", ErrConflict, s.Key)
	}
	ev.TransactionID = s.TransactionID
	ev.Disposition = dispositionConsumed
	ev.ResponseStatus = s.CreateStatus
	if ev.ResponseCause == "" {
		ev.ResponseCause = causeTransferInitiated
	}
	s.N1N2 = &ev
	s.SetupN1N2 = &ev
	s.State = stateN1N2Received
	d := map[string]any{
		"transactionId": s.TransactionID,
		"status":        s.CreateStatus,
		"ngapIeType":    ev.NGAPIEType,
		"n1Digest":      ev.N1Digest,
		"n2Digest":      ev.N2Digest,
		"upfAddress":    ev.UPFAddress,
		"upfTeid":       ev.UPFTeid,
		"qosFlowIds":    ev.QosFlowIDs,
		"contentId":     ev.ContentID,
	}
	for k, v := range detail {
		d[k] = v
	}
	p.event(Event{Type: "nsmf.create.n1n2", SUPI: supi, PSI: psi, Detail: d})
	p.signalLocked(sessionKey(supi, psi))
	return nil
}

// MarkUEModifyRequestSent records a UE Modification Request that was accepted
// by the Agent/SMF without an inline N1 command; the real command is expected
// through the Namf relay (Scheme C).
func (p *Peer) MarkUEModifyRequestSent(supi string, psi uint8, detail map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	// A Namf-delivered command may have arrived before the facade response;
	// never overwrite the observed-command state.
	if s.State != stateModifyCommandReceived {
		s.State = stateModifyRequestSent
	}
	d := map[string]any{"transactionId": s.TransactionID}
	for k, v := range detail {
		d[k] = v
	}
	p.event(Event{Type: "nsmf.ue_modify.request_sent", SUPI: supi, PSI: psi, Detail: d})
}

// MarkUEModifyCommand records the SMF's real N1 Modification Command answer to
// the UE Modification Request together with the decoded authorized values.
func (p *Peer) MarkUEModifyCommand(supi string, psi uint8, status int, record UEModifyRecord) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.Modify = &record
	s.State = stateModifyCommandReceived
	detail := map[string]any{
		"status":         status,
		"transactionId":  s.TransactionID,
		"qfi":            record.QFI,
		"fiveQI":         record.AuthorizedFiveQI,
		"requestDigest":  record.RequestDigest,
		"commandDigest":  record.CommandDigest,
		"n2CommandBytes": record.N2CommandBytes,
	}
	if record.commandCodec.Status != "" {
		detail["commandCodec"] = record.commandCodec.Detail()
	}
	if record.n2CommandCodec.Status != "" {
		detail["n2CommandCodec"] = record.n2CommandCodec.Detail()
	}
	p.event(Event{Type: "nsmf.ue_modify.command", SUPI: supi, PSI: psi, Detail: detail})
}

// MarkUEModifyComplete records the UE's N1 Modification Complete. The session
// reaches MODIFY_COMPLETED once the RAN's N2 Modify Response has also been
// sent (order independent).
func (p *Peer) MarkUEModifyComplete(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.ModifyCompleteStatus = status
	if s.State == stateN2ModifySent {
		s.State = stateModifyCompleted
	} else {
		s.State = stateN1ModifyCompleteSent
	}
	p.event(Event{Type: "nsmf.ue_modify.complete", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": status, "transactionId": s.TransactionID,
	}})
}

// MarkUEModifyN2 records the RAN's N2 PDU Session Resource Modify Response.
func (p *Peer) MarkUEModifyN2(supi string, psi uint8, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[sessionKey(supi, psi)]
	if !ok {
		return
	}
	s.N2ModifyResponseStatus = status
	if s.State == stateN1ModifyCompleteSent {
		s.State = stateModifyCompleted
	} else {
		s.State = stateN2ModifySent
	}
	p.event(Event{Type: "nsmf.ue_modify.n2_response", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": status, "transactionId": s.TransactionID,
	}})
}

// AwaitControl is the explicit `await-control` scenario barrier. It blocks
// until the runner posts /mock-amf/v1/continue or the step deadline expires.
// It is an external event, never a wall-clock sleep, so the runner can read
// independent backend state at a deterministic point in the scenario.
func (p *Peer) AwaitControl(ctx context.Context) error {
	p.mu.Lock()
	if p.controlCh != nil {
		p.mu.Unlock()
		return fmt.Errorf("%w: a scenario control barrier is already armed", ErrConflict)
	}
	ch := make(chan struct{})
	p.controlCh = ch
	p.event(Event{Type: "scenario.await_control"})
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		if p.controlCh == ch {
			p.controlCh = nil
		}
		p.mu.Unlock()
	}()

	select {
	case <-ch:
		p.record(Event{Type: "scenario.continued"})
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: waiting for the runner control signal", ErrTimeout)
	}
}

// ContinueControl releases the armed barrier. It fails closed when nothing is
// waiting, so a stray control request cannot satisfy a later step.
func (p *Peer) ContinueControl() error {
	p.mu.Lock()
	ch := p.controlCh
	if ch == nil {
		p.mu.Unlock()
		return fmt.Errorf("%w: no scenario is awaiting control", ErrConflict)
	}
	p.controlCh = nil
	p.mu.Unlock()
	close(ch)
	p.record(Event{Type: "mock-amf.control.continue"})
	return nil
}

// signalSession wakes waiters after the protocol response has been written and
// flushed. Signaling before the response is on the wire would let a caller act
// on a result the peer has not yet told the requester about.
func (p *Peer) signalSession(supi string, psi uint8) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signalLocked(sessionKey(supi, psi))
}

func (p *Peer) signalLocked(key string) {
	if ch, ok := p.waiters[key]; ok {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// resetLocked rotates the peer generation and fences every known key.
func (p *Peer) resetLocked() uint64 {
	p.generation++
	gen := p.generation
	for key, s := range p.sessions {
		p.tombstones[key] = tombstone{Generation: s.Generation, TransactionID: s.TransactionID, Reason: "peer reset"}
		p.tombstoneOrder = append(p.tombstoneOrder, key)
		delete(p.sessions, key)
	}
	for key, pending := range p.pending {
		p.tombstones[key] = tombstone{Generation: gen, TransactionID: pending.Key, Reason: "create pending at reset"}
		p.tombstoneOrder = append(p.tombstoneOrder, key)
		delete(p.pending, key)
	}
	p.trimTombstonesLocked()
	// Current-generation request lookups cannot survive a reset. Retired
	// requests remain in updateHistory for the explicit stale-generation fence.
	p.updates = map[string]*storedUpdate{}
	p.event(Event{Type: "peer.reset", Detail: map[string]any{"peerLocalGeneration": gen}})
	return gen
}

func (p *Peer) trimTombstonesLocked() {
	for len(p.tombstoneOrder) > maxTombstones {
		old := p.tombstoneOrder[0]
		p.tombstoneOrder = p.tombstoneOrder[1:]
		delete(p.tombstones, old)
	}
}
