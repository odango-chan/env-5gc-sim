package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// headerExternalRequestID is the private, trusted-Demo-peer request identity
// header from Next F06 §4.1. It is not a 3GPP OpenAPI field. The Mock AMF is
// the trusted peer that sends it; the Host owns deduplication and Run
// association. The peer never generates, stores or returns a Host Run,
// responseObligationId, Owner releaseGeneration or Owner receipt identity.
const headerExternalRequestID = "X-CA-Request-Id"

// Protocol request outcomes recorded by this peer. They describe only what the
// peer did with its own request identity and the HTTP result it observed.
const (
	updateOutcomeSent                  = "SENT"
	updateOutcomeRetryReplayed         = "RETRY_REPLAYED"
	updateOutcomeNewLogicalRequest     = "NEW_LOGICAL_REQUEST"
	updateOutcomeSameIDBodyConflict    = "SAME_ID_BODY_CONFLICT_REJECTED"
	updateOutcomeStaleGenerationFenced = "STALE_GENERATION_FENCED"
	updateOutcomeTransportError        = "TRANSPORT_ERROR"
	requestOperationUpdateSMContext    = "UpdateSmContext"
	requestLogKeyFormat                = "%s|%d|%s" // sessionKey|peerLocalGeneration|requestKey
)

// ProtocolRequestRecord is the peer-local evidence for one UpdateSMContext
// request. It intentionally contains no Host Run, responseObligation,
// generation-of-Owner or receipt field: those identities belong to the Host
// and the Owner, not to this test peer.
type ProtocolRequestRecord struct {
	Seq                 uint64    `json:"seq"`
	At                  time.Time `json:"at"`
	ScenarioLabel       string    `json:"scenarioLabel,omitempty"`
	RequestKey          string    `json:"requestKey"`
	OperationID         string    `json:"operationId"`
	SMContextRef        string    `json:"smContextRef"`
	ExternalRequestID   string    `json:"externalRequestId"`
	PeerLocalGeneration uint64    `json:"peerLocalGeneration"`
	SUPI                string    `json:"supi,omitempty"`
	PSI                 uint8     `json:"pduSessionId,omitempty"`
	N1ContentID         string    `json:"n1ContentId,omitempty"`
	N2ContentID         string    `json:"n2ContentId,omitempty"`
	N1MessageType       string    `json:"n1MessageType,omitempty"`
	N2SmInfoType        string    `json:"n2SmInfoType,omitempty"`
	BodyDigest          string    `json:"bodyDigest"`
	BodyBytes           int       `json:"bodyBytes"`
	ResponseStatus      int       `json:"responseStatus"`
	Outcome             string    `json:"outcome"`
	Attempt             int       `json:"attempt"`
	ReusedRequestID     bool      `json:"reusedRequestId,omitempty"`
	OwnerEvidenceRef    string    `json:"ownerEvidenceRef,omitempty"`
}

// storedUpdate is the exact request the peer put on the wire, retained only so
// a deliberate retry can reuse the same externalRequestId and body. It is
// bounded by the tombstone bound and retired with the peer generation.
type storedUpdate struct {
	record      ProtocolRequestRecord
	url         string
	contentType string
	body        []byte
	rootJSON    []byte
	parts       []Part
	attempts    int
}

// updateSendOptions carries the explicit retry identity and the outcome/attempt
// labels. A non-empty externalRequestID means "reuse exactly this id"; an empty
// one allocates a fresh peer-local id for a new logical request.
type updateSendOptions struct {
	externalRequestID string
	outcome           string
	attempt           int
}

// ContinuationRecord is the peer-local projection of one UpdateSMContext
// continuation. It preserves both slots and Content-IDs for a single-request
// N1+N2 dual path.
type ContinuationRecord struct {
	RequestID           string `json:"requestId"`
	N1ContentID         string `json:"n1ContentId,omitempty"`
	N2ContentID         string `json:"n2ContentId,omitempty"`
	N1MessageType       string `json:"n1MessageType,omitempty"`
	N2SmInfoType        string `json:"n2SmInfoType,omitempty"`
	N1Digest            string `json:"n1Digest,omitempty"`
	N2Digest            string `json:"n2Digest,omitempty"`
	ResponseStatus      int    `json:"responseStatus"`
	PeerLocalGeneration uint64 `json:"peerLocalGeneration"`
}

// ProtocolRequests returns a copy of the peer-local request identity ledger.
func (p *Peer) ProtocolRequests() []ProtocolRequestRecord {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]ProtocolRequestRecord, len(p.requests))
	copy(out, p.requests)
	return out
}

// validateUpdateEnvelope enforces the sender-side obligations that are
// unambiguous in F06 §4.1: every JSON binary reference must resolve to exactly
// one part, Content-IDs must be unique, and n2SmInfoExt1 has no supported slot
// in this Demo profile. It is a request guard, not an Event classifier.
func validateUpdateEnvelope(root map[string]any, parts []Part) error {
	if _, present := root["n2SmInfoExt1"]; present {
		return fmt.Errorf("%w: n2SmInfoExt1 has no explicitly supported continuation slot", ErrInvalidInput)
	}
	if _, present := root["n1MessageType"]; present {
		return fmt.Errorf("%w: n1MessageType is derived from the NAS bytes, not sent in UpdateSmContext", ErrInvalidInput)
	}
	byID := make(map[string]Part, len(parts))
	for _, part := range parts {
		if part.ContentID == "" {
			return fmt.Errorf("%w: binary part has no Content-ID", ErrInvalidInput)
		}
		if _, dup := byID[part.ContentID]; dup {
			return fmt.Errorf("%w: duplicate binary Content-ID %q", ErrInvalidInput, part.ContentID)
		}
		byID[part.ContentID] = part
	}
	refs := []struct {
		name     string
		rootKey  string
		wantType string
		required bool
	}{
		{name: "n1SmMsg", rootKey: "n1SmMsg", wantType: mime5GNAS, required: hasMap(root, "n1SmMsg")},
		{name: "n2SmInfo", rootKey: "n2SmInfo", wantType: mimeNGAP, required: hasMap(root, "n2SmInfo")},
	}
	for _, ref := range refs {
		obj, _ := root[ref.rootKey].(map[string]any)
		if obj == nil {
			if ref.required {
				return fmt.Errorf("%w: %s is not an object", ErrInvalidInput, ref.rootKey)
			}
			continue
		}
		id, _ := obj["contentId"].(string)
		if id == "" {
			return fmt.Errorf("%w: %s.contentId is empty", ErrInvalidInput, ref.rootKey)
		}
		part, ok := byID[id]
		if !ok {
			return fmt.Errorf("%w: %s references missing Content-ID %q", ErrInvalidInput, ref.rootKey, id)
		}
		mt, _, err := mediaType(part.ContentType)
		if err != nil {
			return fmt.Errorf("%w: part %q Content-Type: %v", ErrInvalidInput, id, err)
		}
		if mt != ref.wantType {
			return fmt.Errorf("%w: part %q media type %q, want %q", ErrInvalidInput, id, mt, ref.wantType)
		}
	}
	if n2Type, present := root["n2SmInfoType"]; present {
		if s, _ := n2Type.(string); strings.TrimSpace(s) == "" {
			return fmt.Errorf("%w: n2SmInfoType is empty", ErrInvalidInput)
		}
		if !hasMap(root, "n2SmInfo") {
			return fmt.Errorf("%w: n2SmInfoType is present without n2SmInfo", ErrInvalidInput)
		}
	}
	return validateUpdateDiscriminators(root, parts)
}

// 5GSM message types this peer sends on UpdateSmContext. The private test peer
// is the trusted Demo peer from Next F06 §4.1: 0xC9/0xD1 start an operation and
// 0xD4 (plus the peer-local 0xCC Modification Complete) only continue one.
const (
	n1TypeModificationRequest  = 0xC9
	n1TypeReleaseRequest       = 0xD1
	n1TypeModificationComplete = 0xCC
	n1TypeReleaseComplete      = 0xD4
)

var (
	updateNewOperationN1Types = map[byte]struct{}{
		n1TypeModificationRequest: {},
		n1TypeReleaseRequest:      {},
	}
	updateContinuationN1Types = map[byte]struct{}{
		n1TypeReleaseComplete:      {},
		n1TypeModificationComplete: {},
	}
	// N2 response discriminators F06 §4.1 names as continuation-only.
	updateContinuationN2Types = map[string]struct{}{
		"PDU_RES_SETUP_RSP": {},
		"PDU_RES_MOD_RSP":   {},
		"PDU_RES_REL_RSP":   {},
	}
)

// validateUpdateDiscriminators enforces the Update-only F06 §4.1 rule: every
// Update carries at least one recognized discriminator, a new-operation
// discriminator (0xC9/0xD1) may not be mixed with a continuation one, and the
// N1 discriminator is derived from the real 5GSM bytes rather than trusted from
// the JSON root. Missing, unknown, truncated and conflicting discriminators
// fail closed.
func validateUpdateDiscriminators(root map[string]any, parts []Part) error {
	n1Type, hasN1, err := updateN1Discriminator(root, parts)
	if err != nil {
		return err
	}
	n2Type, hasN2 := "", hasMap(root, "n2SmInfo")
	if n2Type, _ = root["n2SmInfoType"].(string); hasN2 && n2Type == "" {
		return fmt.Errorf("%w: n2SmInfo has no n2SmInfoType discriminator", ErrInvalidInput)
	}
	if !hasN1 && !hasN2 {
		return fmt.Errorf("%w: Update has no N1 or N2 discriminator", ErrInvalidInput)
	}
	n1New, n1Continuation := false, false
	if hasN1 {
		if _, ok := updateNewOperationN1Types[n1Type]; ok {
			n1New = true
		} else if _, ok := updateContinuationN1Types[n1Type]; ok {
			n1Continuation = true
		} else {
			return fmt.Errorf("%w: unknown N1 message type discriminator 0x%02X", ErrInvalidInput, n1Type)
		}
	}
	n2Continuation := false
	if hasN2 {
		if _, ok := updateContinuationN2Types[n2Type]; !ok {
			return fmt.Errorf("%w: unsupported N2 continuation discriminator %q", ErrInvalidInput, n2Type)
		}
		n2Continuation = true
	}
	if n1New && (n1Continuation || n2Continuation) {
		return fmt.Errorf("%w: Update mixes a new-operation N1 0x%02X with a continuation discriminator",
			ErrInvalidInput, n1Type)
	}
	return nil
}

// updateN1Discriminator derives the N1 message type from the 5GSM header. It
// rejects a missing part, a truncated message and a non-5GSM EPD instead of
// trusting a JSON field the OpenAPI Update does not define.
func updateN1Discriminator(root map[string]any, parts []Part) (byte, bool, error) {
	ref, ok := root["n1SmMsg"].(map[string]any)
	if !ok {
		return 0, false, nil
	}
	id, _ := ref["contentId"].(string)
	part, ok := findPart(parts, id)
	if !ok {
		return 0, false, fmt.Errorf("%w: n1SmMsg references missing Content-ID %q", ErrInvalidInput, id)
	}
	mt, _, err := mediaType(part.ContentType)
	if err != nil || mt != mime5GNAS {
		return 0, false, fmt.Errorf("%w: n1SmMsg part %q is not %s", ErrInvalidInput, id, mime5GNAS)
	}
	if len(part.Data) < 4 {
		return 0, false, fmt.Errorf("%w: N1 message type discriminator is truncated (%d octets)",
			ErrInvalidInput, len(part.Data))
	}
	hdr, _, err := parseNAS5GSMHeader(part.Data)
	if err != nil {
		return 0, false, fmt.Errorf("%w: N1 discriminator: %v", ErrInvalidInput, err)
	}
	return hdr.MessageType, true, nil
}

func hasMap(root map[string]any, key string) bool {
	obj, ok := root[key].(map[string]any)
	return ok && obj != nil
}

func n1MessageTypeHex(data []byte) string {
	if len(data) < 4 {
		return ""
	}
	return fmt.Sprintf("0x%02X", data[3])
}

func requestReferences(rootJSON []byte, parts []Part) (n1ID, n2ID, n2Type string) {
	var root map[string]any
	if err := json.Unmarshal(rootJSON, &root); err != nil {
		return "", "", ""
	}
	if ref, ok := root["n1SmMsg"].(map[string]any); ok {
		n1ID, _ = ref["contentId"].(string)
	}
	if ref, ok := root["n2SmInfo"].(map[string]any); ok {
		n2ID, _ = ref["contentId"].(string)
	}
	n2Type, _ = root["n2SmInfoType"].(string)
	return n1ID, n2ID, n2Type
}

func findPart(parts []Part, contentID string) (Part, bool) {
	for _, part := range parts {
		if part.ContentID == contentID {
			return part, true
		}
	}
	return Part{}, false
}

// postUpdate is the single UpdateSMContext send path. It reuses the exact
// request identity only for an explicit retry; every new logical request gets
// a fresh private X-CA-Request-Id. It returns the request id so callers can
// record it without generating another identity.
func (p *Peer) postUpdate(ctx context.Context, ue UEScenario, requestKey string, root map[string]any, parts ...Part) (int, http.Header, []byte, string, error) {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return 0, nil, nil, "", fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return 0, nil, nil, "", err
	}
	rootJSON, err := json.Marshal(root)
	if err != nil {
		return 0, nil, nil, "", err
	}
	all := append([]Part{{ContentID: "root", ContentType: mimeJSON, Data: rootJSON}}, parts...)
	contentType, body, err := BuildMultipartRelated(all)
	if err != nil {
		return 0, nil, nil, "", err
	}
	return p.sendPreparedUpdate(ctx, sess, requestKey, updateURL, contentType, rootJSON, parts, body, updateSendOptions{})
}

func (p *Peer) sendPreparedUpdate(ctx context.Context, sess Session, requestKey, updateURL, contentType string, rootJSON []byte, parts []Part, body []byte, opts updateSendOptions) (int, http.Header, []byte, string, error) {
	var root map[string]any
	if err := json.Unmarshal(rootJSON, &root); err != nil {
		return 0, nil, nil, "", fmt.Errorf("%w: Update root JSON: %v", ErrInvalidInput, err)
	}
	if err := validateUpdateEnvelope(root, parts); err != nil {
		return 0, nil, nil, "", err
	}
	externalRequestID := opts.externalRequestID
	if externalRequestID == "" {
		p.mu.Lock()
		p.requestSeq++
		externalRequestID = fmt.Sprintf("mock-amf-req-%d-%06d", sess.Generation, p.requestSeq)
		p.mu.Unlock()
	}
	headers := http.Header{}
	headers.Set(headerExternalRequestID, externalRequestID)
	status, header, respBody, err := p.doHTTPWithHeaders(ctx, http.MethodPost, updateURL, contentType, body, headers)

	outcome := opts.outcome
	if outcome == "" {
		outcome = updateOutcomeSent
	}
	attempt := opts.attempt
	if attempt == 0 {
		attempt = 1
	}
	n1ID, n2ID, n2Type := requestReferences(rootJSON, parts)
	n1MsgType := ""
	if n1Part, ok := findPart(parts, n1ID); ok {
		n1MsgType = n1MessageTypeHex(n1Part.Data)
	}
	record := ProtocolRequestRecord{
		At:                  p.now(),
		ScenarioLabel:       p.scenarioLabelLocked(),
		RequestKey:          requestKey,
		OperationID:         requestOperationUpdateSMContext,
		SMContextRef:        sess.LogicalURI,
		ExternalRequestID:   externalRequestID,
		PeerLocalGeneration: sess.Generation,
		SUPI:                sess.SUPI,
		PSI:                 sess.PSI,
		N1ContentID:         n1ID,
		N2ContentID:         n2ID,
		N1MessageType:       n1MsgType,
		N2SmInfoType:        n2Type,
		BodyDigest:          sha256Hex(body),
		BodyBytes:           len(body),
		ResponseStatus:      status,
		Outcome:             outcome,
		Attempt:             attempt,
		ReusedRequestID:     opts.externalRequestID != "",
		OwnerEvidenceRef:    p.ownerEvidenceRef(),
	}
	if err != nil {
		record.Outcome = updateOutcomeTransportError
	}

	p.mu.Lock()
	record.Seq = uint64(len(p.requests))
	p.requests = append(p.requests, record)
	s := p.sessions[sess.Key]
	if s != nil {
		s.UpdateRequestCount++
		if s.LastUpdateRequestID == "" || !record.ReusedRequestID {
			s.LastUpdateRequestID = externalRequestID
		}
	}
	key := fmt.Sprintf(requestLogKeyFormat, sess.Key, sess.Generation, requestKey)
	if outcome == updateOutcomeSameIDBodyConflict {
		// A conflict attempt is evidence only. Keep the originally stored
		// canonical request (body/digest/parts) so a later retry replays the
		// logical request rather than the mutated conflict bytes; only advance
		// the attempt counter shared with that canonical entry.
		if previous, exists := p.updates[key]; exists {
			previous.attempts = attempt
		}
	} else {
		stored := &storedUpdate{
			record:      record,
			url:         updateURL,
			contentType: contentType,
			body:        append([]byte(nil), body...),
			rootJSON:    append([]byte(nil), rootJSON...),
			parts:       append([]Part(nil), parts...),
			attempts:    attempt,
		}
		if previous, exists := p.updates[key]; exists {
			stored.attempts = previous.attempts + 1
		}
		p.updates[key] = stored
		if record.PeerLocalGeneration != p.generation || p.sessions[sess.Key] == nil {
			p.retireUpdateLocked(stored)
		} else {
			p.updateHistory = append(p.updateHistory, stored)
			p.trimUpdateHistoryLocked()
		}
	}
	p.event(Event{Type: "nsmf.update.request", SUPI: sess.SUPI, PSI: sess.PSI, Detail: map[string]any{
		"requestKey":          requestKey,
		"externalRequestId":   externalRequestID,
		"peerLocalGeneration": sess.Generation,
		"n1ContentId":         n1ID,
		"n2ContentId":         n2ID,
		"n1MessageType":       n1MsgType,
		"n2SmInfoType":        n2Type,
		"bodyDigest":          record.BodyDigest,
		"responseStatus":      status,
		"outcome":             record.Outcome,
		"ownerEvidenceRef":    record.OwnerEvidenceRef,
	}})
	p.mu.Unlock()

	if err != nil {
		return status, header, respBody, externalRequestID, err
	}
	if status < 200 || status >= 300 {
		return status, header, respBody, externalRequestID, fmt.Errorf("%w: UpdateSMContext %s returned %d: %s",
			ErrTransport, requestKey, status, problemDetail(respBody))
	}
	return status, header, respBody, externalRequestID, nil
}

func (p *Peer) retireUpdateLocked(stored *storedUpdate) {
	// Keep retired requests in a bounded history so an explicit stale fixture
	// can prove the old peer generation cannot mutate the new one.
	p.updateHistory = append(p.updateHistory, stored)
	p.trimUpdateHistoryLocked()
}

func (p *Peer) trimUpdateHistoryLocked() {
	if len(p.updateHistory) > maxTombstones {
		copy(p.updateHistory, p.updateHistory[len(p.updateHistory)-maxTombstones:])
		p.updateHistory = p.updateHistory[:maxTombstones]
	}
}

func (p *Peer) ownerEvidenceRef() string {
	if p.cfg.Scenario == nil {
		return ""
	}
	return p.cfg.Scenario.OwnerEvidenceRef
}

func (p *Peer) findStoredUpdate(sess Session, requestKey string) (*storedUpdate, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	stored, ok := p.updates[fmt.Sprintf(requestLogKeyFormat, sess.Key, sess.Generation, requestKey)]
	return stored, ok
}

func (p *Peer) findHistoricalUpdate(supi string, psi uint8, requestKey string, generation uint64) (*storedUpdate, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var selected *storedUpdate
	for _, stored := range p.updateHistory {
		record := stored.record
		if record.SUPI != supi || record.PSI != psi || record.RequestKey != requestKey {
			continue
		}
		if generation != 0 && record.PeerLocalGeneration != generation {
			continue
		}
		if selected == nil || record.PeerLocalGeneration < selected.record.PeerLocalGeneration {
			selected = stored
		}
	}
	return selected, selected != nil
}

// mutateUpdateBodyForConflict changes one octet of the first binary part. The
// resulting bytes are still shape-valid but have a different digest, which is
// exactly the same-id/different-body conflict the Host/Plugin identity layer
// must reject. An N1 PTI octet is preferred; an N2-only Update mutates its N2
// octet instead.
func mutateUpdateBodyForConflict(parts []Part) ([]Part, error) {
	mutated := append([]Part(nil), parts...)
	mutate := func(i int) ([]Part, error) {
		data := append([]byte(nil), mutated[i].Data...)
		if len(data) == 0 {
			return nil, fmt.Errorf("%w: part %q has no bytes to mutate", ErrInvalidInput, mutated[i].ContentID)
		}
		at := len(data) - 1
		if len(data) >= 3 && strings.HasPrefix(strings.ToLower(mutated[i].ContentType), mime5GNAS) {
			at = 2 // 5GSM PTI
		}
		if data[at] == 0xff {
			data[at] = 1
		} else {
			data[at]++
		}
		mutated[i].Data = data
		return mutated, nil
	}
	for i := range mutated {
		mt, _, err := mediaType(mutated[i].ContentType)
		if err != nil {
			return nil, err
		}
		if mt == mime5GNAS {
			return mutate(i)
		}
	}
	for i := range mutated {
		mt, _, err := mediaType(mutated[i].ContentType)
		if err != nil {
			return nil, err
		}
		if mt == mimeNGAP {
			return mutate(i)
		}
	}
	return nil, fmt.Errorf("%w: request has no N1 or N2 part to mutate", ErrInvalidInput)
}

// resendUpdate executes the private-request-id matrix or the stale-generation
// fence. It never applies a second Local business transition: the caller's
// scenario state is only changed by the original request.
func (p *Peer) resendUpdate(ctx context.Context, ue UEScenario, mode, requestKey string, staleGeneration uint64) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	switch mode {
	case "stale":
		stored, ok := p.findHistoricalUpdate(ue.SUPI, ue.PDUSessionID, requestKey, staleGeneration)
		if !ok {
			return fmt.Errorf("%w: no retained %q request for generation %d", ErrNotFound, requestKey, staleGeneration)
		}
		if stored.record.PeerLocalGeneration >= sess.Generation {
			return fmt.Errorf("%w: retained request generation %d is not older than current %d",
				ErrStaleGeneration, stored.record.PeerLocalGeneration, sess.Generation)
		}
		p.mu.Lock()
		record := stored.record
		record.At = p.now()
		record.Seq = uint64(len(p.requests))
		record.Outcome = updateOutcomeStaleGenerationFenced
		record.ResponseStatus = 0
		record.Attempt++
		p.requests = append(p.requests, record)
		p.mu.Unlock()
		p.record(Event{Type: "nsmf.update.stale_generation_fenced", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
			Detail: map[string]any{
				"requestKey":             requestKey,
				"oldPeerLocalGeneration": record.PeerLocalGeneration,
				"newPeerLocalGeneration": sess.Generation,
				"externalRequestId":      record.ExternalRequestID,
				"ownerEvidenceRef":       record.OwnerEvidenceRef,
				"sent":                   false,
			}})
		return nil
	case "retry", "new", "conflict":
	default:
		return fmt.Errorf("%w: unsupported resend mode %q", ErrInvalidInput, mode)
	}
	stored, ok := p.findStoredUpdate(sess, requestKey)
	if !ok {
		return fmt.Errorf("%w: no retained %q request for generation %d", ErrNotFound, requestKey, sess.Generation)
	}
	switch mode {
	case "retry":
		return p.replayStoredUpdate(ctx, sess, stored, stored.record.ExternalRequestID, updateOutcomeRetryReplayed, stored.record.ResponseStatus)
	case "new":
		return p.replayStoredUpdate(ctx, sess, stored, "", updateOutcomeNewLogicalRequest, stored.record.ResponseStatus)
	case "conflict":
		mutated, err := mutateUpdateBodyForConflict(stored.parts)
		if err != nil {
			return err
		}
		all := append([]Part{{ContentID: "root", ContentType: mimeJSON, Data: stored.rootJSON}}, mutated...)
		contentType, body, err := BuildMultipartRelated(all)
		if err != nil {
			return err
		}
		status, _, _, _, err := p.sendPreparedUpdate(ctx, sess, requestKey, stored.url, contentType, stored.rootJSON, mutated, body, updateSendOptions{
			externalRequestID: stored.record.ExternalRequestID,
			outcome:           updateOutcomeSameIDBodyConflict,
			attempt:           stored.attempts + 1,
		})
		if err != nil && status != http.StatusConflict {
			return err
		}
		if status != http.StatusConflict {
			return fmt.Errorf("%w: same request id with a different body returned %d, want %d",
				ErrConflict, status, http.StatusConflict)
		}
		return nil
	}
	return nil
}

func (p *Peer) replayStoredUpdate(ctx context.Context, sess Session, stored *storedUpdate, externalRequestID, outcome string, wantStatus int) error {
	status, _, _, _, err := p.sendPreparedUpdate(ctx, sess, stored.record.RequestKey, stored.url, stored.contentType, stored.rootJSON, stored.parts, stored.body, updateSendOptions{
		externalRequestID: externalRequestID,
		outcome:           outcome,
		attempt:           stored.attempts + 1,
	})
	if err != nil {
		return err
	}
	if wantStatus != 0 && status != wantStatus {
		return fmt.Errorf("%w: replayed update returned %d, want %d", ErrTransport, status, wantStatus)
	}
	return nil
}
