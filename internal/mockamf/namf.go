package mockamf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/nasmsg"
)

// namfRejection is a protocol-correct refusal of a Namf N1N2MessageTransfer
// request. Status, cause and body shape are chosen from the pinned TS 29.518
// OpenAPI, not invented.
type namfRejection struct {
	Status int
	Cause  string
	Detail string
	// TransferError selects N1N2MessageTransferError (409) instead of
	// ProblemDetails.
	TransferError bool
}

func (r *namfRejection) Error() string {
	return fmt.Sprintf("%s: %s", r.Cause, r.Detail)
}

func rejectf(status int, cause, format string, args ...any) *namfRejection {
	return &namfRejection{Status: status, Cause: cause, Detail: fmt.Sprintf(format, args...)}
}

// ueContextIDPattern is the TS 29.518 ueContextId pattern, restricted to the
// identities this peer can correlate. Anything else is rejected rather than
// guessed.
var ueContextIDPattern = regexp.MustCompile(`^imsi-[0-9]{5,15}$`)

const (
	ngapIeTypeSetupRequest  = "PDU_RES_SETUP_REQ"
	ngapIeTypeModifyRequest = "PDU_RES_MOD_REQ"
	n2InformationClassSM    = "SM"
	n1MessageClassSM        = "SM"
)

// handleNamfN1N2 serves POST
// /namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages.
func (p *Peer) handleNamfN1N2(w http.ResponseWriter, r *http.Request) {
	rawUEContextID := r.PathValue("ueContextId")
	contentType := r.Header.Get("Content-Type")

	audit := map[string]any{
		"method":      r.Method,
		"route":       r.Pattern,
		"path":        safeRequestPath(r.URL.Path),
		"httpProto":   r.Proto,
		"contentType": contentType,
	}
	if r.TLS != nil {
		audit["tls"] = true
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, int64(p.cfg.MaxBodyBytes)+1))
	if err != nil {
		p.record(Event{Type: "namf.n1n2.request_received", Detail: audit})
		p.rejectNamf(w, "", 0, rejectf(http.StatusBadRequest, "INVALID_REQUEST", "reading body: %v", err))
		return
	}
	audit["bodyBytes"] = len(body)
	audit["bodySha256"] = sha256Hex(body)
	ueContextID, unescapeErr := url.PathUnescape(rawUEContextID)
	if unescapeErr != nil {
		ueContextID = rawUEContextID
	}
	if ueContextID != "" {
		audit["ueContextIdHash"] = hashIdentifier(ueContextID)
	}
	p.record(Event{Type: "namf.n1n2.request_received", SUPI: ueContextID, Detail: audit})

	if len(body) > p.cfg.MaxBodyBytes {
		p.rejectNamf(w, ueContextID, 0, rejectf(http.StatusRequestEntityTooLarge,
			"BODY_TOO_LARGE", "request body %d exceeds limit %d", len(body), p.cfg.MaxBodyBytes))
		return
	}
	if unescapeErr != nil || !ueContextIDPattern.MatchString(ueContextID) {
		p.rejectNamf(w, ueContextID, 0, rejectf(http.StatusBadRequest, "INVALID_UE_CONTEXT_ID",
			"ueContextId is not a supported SUPI wire identity"))
		return
	}

	req, rej := p.parseN1N2Request(ueContextID, contentType, body)
	if rej != nil {
		p.rejectNamf(w, ueContextID, 0, rej)
		return
	}
	p.record(Event{Type: "namf.n1n2.parsed", SUPI: ueContextID, PSI: req.PSI, Detail: req.auditDetail()})

	ev := &N1N2Event{
		ReceivedAt: p.now(),
		NGAPIEType: req.NGAPIEType,
		ContentID:  req.N2.ContentID,
		FailureURI: req.FailureURI,
		N2Digest:   req.N2.digest(),
	}
	if req.N2Modify != nil {
		ev.UPFAddress = req.N2Modify.ULAddress.String()
		ev.UPFTeid = req.N2Modify.ULTeid
		ev.QosFlowIDs = req.N2Modify.QosFlowIDs
	} else {
		ev.UPFAddress = req.N2Transfer.UPFAddress.String()
		ev.UPFTeid = req.N2Transfer.UPFTeid
		ev.QosFlowIDs = req.N2Transfer.QosFlowIDs
	}
	if req.N1 != nil {
		ev.N1Digest = req.N1.digest()
		ev.n1 = append([]byte(nil), req.N1.Data...)
	}
	disposition, status, cause, acceptErr := p.acceptN1N2(ueContextID, req.PSI, ev)
	if acceptErr != nil {
		rejStatus := status
		if rejStatus == 0 {
			rejStatus = http.StatusConflict
		}
		causeCode := "SESSION_CONFLICT"
		switch {
		case errors.Is(acceptErr, ErrNotFound):
			causeCode = "SM_CONTEXT_NOT_FOUND"
		case errors.Is(acceptErr, ErrCorrelation):
			causeCode = "STALE_SM_CONTEXT"
		case errors.Is(acceptErr, ErrAmbiguous):
			causeCode = "AMBIGUOUS_TRANSACTION"
		}
		p.rejectNamf(w, ueContextID, req.PSI, &namfRejection{
			Status:        rejStatus,
			Cause:         causeCode,
			Detail:        acceptErr.Error(),
			TransferError: rejStatus == http.StatusConflict,
		})
		return
	}

	p.record(Event{Type: "namf.n1n2.accepted", SUPI: ueContextID, PSI: req.PSI, Detail: map[string]any{
		"status": status, "cause": cause, "disposition": disposition, "transactionId": ev.TransactionID,
	}})
	if disposition == dispositionConsumed && ev.NGAPIEType == ngapIeTypeModifyRequest && len(ev.n1) > 0 {
		if evErr := p.recordNamfModifyCommand(ueContextID, req.PSI, *ev); evErr != nil {
			p.record(Event{Type: "namf.ue_modify.command_rejected", SUPI: ueContextID, PSI: req.PSI,
				Detail: map[string]any{"error": evErr.Error()}})
			p.rejectNamf(w, ueContextID, req.PSI, rejectf(http.StatusConflict,
				"MODIFY_COMMAND_CORRELATION_FAILED", "%v", evErr))
			return
		}
	}
	writeN1N2Response(w, status, cause, ev.MsgDataURI)
	// The response must be on the wire before a caller (for example the
	// failure-notification step) can observe the accepted transfer.
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	p.signalSession(ueContextID, req.PSI)
}

// parseN1N2Request validates the SBI body against TS 29.518 and returns the
// resolved binary content. Every rejection names the exact violated rule.
func (p *Peer) parseN1N2Request(supi, contentType string, body []byte) (*resolvedN1N2, *namfRejection) {
	mt, params, err := mediaType(contentType)
	if err != nil {
		return nil, rejectf(http.StatusBadRequest, "INVALID_CONTENT_TYPE", "parsing Content-Type %q: %v", contentType, err)
	}

	var (
		jsonBody []byte
		parts    []Part
	)
	switch {
	case mt == multipartMixed:
		parts, err = ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
		if err != nil {
			return nil, rejectf(http.StatusBadRequest, "INVALID_MULTIPART", "%v", err)
		}
		if mtParam, ok := params["type"]; ok && !strings.EqualFold(mtParam, mimeJSON) {
			return nil, rejectf(http.StatusBadRequest, "INVALID_MULTIPART", `multipart/related type=%q is not %q`, mtParam, mimeJSON)
		}
		rootMT, _, err := mediaType(parts[0].ContentType)
		if err != nil || !isJSONMediaType(rootMT) {
			return nil, rejectf(http.StatusBadRequest, "INVALID_MULTIPART",
				"first multipart part must be the application/json root, got %q", parts[0].ContentType)
		}
		jsonBody = parts[0].Data
	case isJSONMediaType(mt):
		jsonBody = body
	default:
		return nil, rejectf(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE",
			"Content-Type %q is not application/json or multipart/related", mt)
	}

	var msg n1n2MessageTransfer
	if err := decodeStrictJSON(jsonBody, &msg); err != nil {
		return nil, rejectf(http.StatusBadRequest, "INVALID_JSON", "%v", err)
	}

	out := &resolvedN1N2{SUPI: supi, Parts: parts}
	if msg.SkipInd != nil {
		out.SkipInd = *msg.SkipInd
	}
	if msg.LastMsgIndication != nil {
		out.LastMsgIndication = *msg.LastMsgIndication
	}
	// Fields that are accepted but do not change this peer's behaviour are
	// recorded so nothing is dropped silently.
	if msg.SkipInd != nil {
		out.NotActedOn = append(out.NotActedOn, "skipInd")
	}
	if msg.LastMsgIndication != nil {
		out.NotActedOn = append(out.NotActedOn, "lastMsgIndication")
	}
	if msg.PPI != nil {
		out.NotActedOn = append(out.NotActedOn, "ppi")
	}
	if msg.ARP != nil {
		out.NotActedOn = append(out.NotActedOn, "arp")
	}
	if msg.FiveQI != nil {
		out.NotActedOn = append(out.NotActedOn, "5qi")
	}
	if msg.SupportedFeatures != nil {
		out.NotActedOn = append(out.NotActedOn, "supportedFeatures")
	}

	// Reject request semantics this peer does not implement instead of ignoring
	// them: silently dropping a field the SMF relies on would fabricate success.
	if err := checkUnsupportedN1N2Fields(&msg); err != nil {
		return nil, err
	}

	// N2 information container (required for the supported SM setup flow).
	n2c := msg.N2InfoContainer
	if n2c == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_N2_INFO_CONTAINER",
			"n2InfoContainer is required")
	}
	if n2c.N2InformationClass == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_N2_INFORMATION_CLASS",
			"n2InfoContainer.n2InformationClass is required")
	}
	if *n2c.N2InformationClass != n2InformationClassSM {
		return nil, rejectf(http.StatusBadRequest, "UNSUPPORTED_N2_INFORMATION_CLASS",
			"n2InformationClass %q is not supported; only SM is implemented", *n2c.N2InformationClass)
	}
	if len(n2c.RANInfo) > 0 || len(n2c.NRPPaInfo) > 0 || len(n2c.PWSInfo) > 0 || len(n2c.V2XInfo) > 0 {
		return nil, rejectf(http.StatusBadRequest, "UNSUPPORTED_N2_INFORMATION",
			"n2InformationClass SM must not carry ranInfo/nrppaInfo/pwsInfo/v2xInfo")
	}
	sm := n2c.SMInfo
	if sm == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_SM_INFO",
			"n2InfoContainer.smInfo is required for n2InformationClass SM")
	}
	if sm.PDUSessionID == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_PDU_SESSION_ID",
			"n2InfoContainer.smInfo.pduSessionId is required")
	}
	smPSI := *sm.PDUSessionID
	if sm.N2InfoContent == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_N2_INFO_CONTENT",
			"n2InfoContainer.smInfo.n2InfoContent is required")
	}
	nic := sm.N2InfoContent
	if nic.NGAPIEType == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_NGAP_IE_TYPE",
			"n2InfoContent.ngapIeType is required")
	}
	switch *nic.NGAPIEType {
	case ngapIeTypeSetupRequest, ngapIeTypeModifyRequest:
	default:
		return nil, rejectf(http.StatusBadRequest, "UNSUPPORTED_NGAP_IE_TYPE",
			"ngapIeType %q is not supported; implemented: %s, %s",
			*nic.NGAPIEType, ngapIeTypeSetupRequest, ngapIeTypeModifyRequest)
	}
	out.NGAPIEType = *nic.NGAPIEType
	if nic.NGAPData == nil || nic.NGAPData.contentID() == "" {
		return nil, rejectf(http.StatusBadRequest, "MISSING_NGAP_DATA",
			"n2InfoContent.ngapData.contentId is required")
	}

	// N1 container is optional for this flow, but if present it must be a
	// resolvable 5GSM SM message.
	var n1ContentID string
	if n1c := msg.N1MessageContainer; n1c != nil {
		if n1c.N1MessageClass == nil {
			return nil, rejectf(http.StatusBadRequest, "MISSING_N1_MESSAGE_CLASS",
				"n1MessageContainer.n1MessageClass is required")
		}
		if *n1c.N1MessageClass != n1MessageClassSM {
			return nil, rejectf(http.StatusBadRequest, "UNSUPPORTED_N1_MESSAGE_CLASS",
				"n1MessageClass %q is not supported; only SM is implemented", *n1c.N1MessageClass)
		}
		if n1c.N1MessageContent == nil || n1c.N1MessageContent.contentID() == "" {
			return nil, rejectf(http.StatusBadRequest, "MISSING_N1_MESSAGE_CONTENT",
				"n1MessageContainer.n1MessageContent.contentId is required")
		}
		n1ContentID = n1c.N1MessageContent.contentID()
	}

	// PDU session identity consistency: root and SM info must agree.
	if msg.PDUSessionID == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_PDU_SESSION_ID",
			"pduSessionId is required")
	}
	psi := *msg.PDUSessionID
	if psi != smPSI {
		return nil, rejectf(http.StatusBadRequest, "PSI_MISMATCH",
			"pduSessionId %d does not match n2InfoContainer.smInfo.pduSessionId %d", psi, smPSI)
	}
	if psi < 1 || psi > 15 {
		return nil, rejectf(http.StatusBadRequest, "UNSUPPORTED_PDU_SESSION_ID",
			"pduSessionId %d is outside the 1..15 5GS PDU session range", psi)
	}
	out.PSI = uint8(psi)

	if msg.FailureTxfNotifURI != nil {
		uri := strings.TrimSpace(*msg.FailureTxfNotifURI)
		if uri == "" {
			return nil, rejectf(http.StatusBadRequest, "INVALID_FAILURE_NOTIFICATION_URI",
				"n1n2FailureTxfNotifURI is present but empty")
		}
		if err := p.checkCallbackHost(uri); err != nil {
			return nil, rejectf(http.StatusBadRequest, "INVALID_FAILURE_NOTIFICATION_URI", "%v", err)
		}
		out.FailureURI = uri
	}

	if parts == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_BINARY_PART",
			"the request references binary content but the body is not multipart/related")
	}

	// Resolve the N2 part and its media type.
	n2Part, rej := resolveBinaryPart(parts, nic.NGAPData.contentID(), mimeNGAP)
	if rej != nil {
		return nil, rej
	}
	out.N2 = n2Part

	if n1ContentID != "" {
		n1Part, rej := resolveBinaryPart(parts, n1ContentID, mime5GNAS)
		if rej != nil {
			return nil, rej
		}
		out.N1 = n1Part
		n1Header, n1Evidence, err := nasmsg.DecodeHeader(n1Part.Data)
		if err != nil {
			return nil, rejectf(http.StatusBadRequest, "INVALID_N1_MESSAGE", "%v", err)
		}
		out.N1Evidence = n1Evidence
		if n1Header.PDUSessionID != out.PSI {
			return nil, rejectf(http.StatusBadRequest, "N1_PSI_MISMATCH",
				"N1 5GSM PDU session identity %d does not match pduSessionId %d", n1Header.PDUSessionID, out.PSI)
		}
	}

	// Every multipart part must be the JSON root or a part referenced by the
	// JSON body; an unreferenced part would be silently dropped otherwise.
	// Index 0 is the root and is addressed structurally, so it is allowed to
	// carry no Content-ID at all.
	referenced := map[string]struct{}{n2Part.ContentID: {}}
	if out.N1 != nil {
		referenced[out.N1.ContentID] = struct{}{}
	}
	for i, part := range parts {
		if i == 0 {
			continue
		}
		if _, ok := referenced[part.ContentID]; !ok {
			return nil, rejectf(http.StatusBadRequest, "UNREFERENCED_BINARY_PART",
				"multipart part %q is not referenced by the JSON body", part.ContentID)
		}
	}

	if out.NGAPIEType == ngapIeTypeModifyRequest {
		transfer, evidence, err := n2transfer.DecodeModifyRequestTransfer(out.N2.Data)
		if err != nil {
			return nil, rejectf(http.StatusBadRequest, n2transfer.Cause(err), "%v", err)
		}
		out.N2Modify = &transfer
		out.N2ModifyEv = evidence
		return out, nil
	}
	transfer, evidence, err := n2transfer.DecodeSetupRequestTransfer(out.N2.Data)
	if err != nil {
		return nil, rejectf(http.StatusBadRequest, n2transfer.Cause(err), "%v", err)
	}
	out.N2Transfer = transfer
	out.N2TransferEv = evidence
	return out, nil
}

// checkUnsupportedN1N2Fields rejects modelled-but-unimplemented semantics and
// records the fields that are accepted without changing peer behaviour.
func checkUnsupportedN1N2Fields(msg *n1n2MessageTransfer) *namfRejection {
	unsupported := make([]string, 0, 8)
	if msg.MTData != nil {
		unsupported = append(unsupported, "mtData")
	}
	if msg.LCSCorrelationID != nil {
		unsupported = append(unsupported, "lcsCorrelationId")
	}
	if len(msg.AreaOfValidity) > 0 {
		unsupported = append(unsupported, "areaOfValidity")
	}
	if len(msg.OldGuami) > 0 {
		unsupported = append(unsupported, "oldGuami")
	}
	if msg.MAAcceptedInd != nil {
		unsupported = append(unsupported, "maAcceptedInd")
	}
	if msg.ExtBufSupport != nil {
		unsupported = append(unsupported, "extBufSupport")
	}
	if msg.TargetAccess != nil {
		unsupported = append(unsupported, "targetAccess")
	}
	if msg.SMFReallocationInd != nil {
		unsupported = append(unsupported, "smfReallocationInd")
	}
	if len(unsupported) > 0 {
		return rejectf(http.StatusBadRequest, "UNSUPPORTED_FIELD",
			"request fields %s are not implemented by this peer", strings.Join(unsupported, ","))
	}
	return nil
}

func resolveBinaryPart(parts []Part, contentID, wantMediaType string) (*binaryPart, *namfRejection) {
	var found *Part
	for i := range parts {
		if parts[i].ContentID == contentID {
			found = &parts[i]
			break
		}
	}
	if found == nil {
		return nil, rejectf(http.StatusBadRequest, "MISSING_BINARY_PART",
			"referenced Content-ID %q has no multipart part", contentID)
	}
	mt, _, err := mediaType(found.ContentType)
	if err != nil {
		return nil, rejectf(http.StatusBadRequest, "INVALID_PART_MEDIA_TYPE",
			"part %q Content-Type %q: %v", contentID, found.ContentType, err)
	}
	if mt != wantMediaType {
		return nil, &namfRejection{
			Status: http.StatusUnsupportedMediaType,
			Cause:  "UNSUPPORTED_PART_MEDIA_TYPE",
			Detail: fmt.Sprintf("part %q has media type %q, want %q", contentID, mt, wantMediaType),
		}
	}
	if len(found.Data) == 0 {
		return nil, rejectf(http.StatusBadRequest, "EMPTY_BINARY_PART",
			"part %q is empty", contentID)
	}
	return &binaryPart{ContentID: found.ContentID, ContentType: found.ContentType, Data: found.Data}, nil
}

// auditDetail is the sanitized parse summary recorded in the event ledger.
func (r *resolvedN1N2) auditDetail() map[string]any {
	detail := map[string]any{
		"pduSessionId": r.PSI,
		"partCount":    len(r.Parts),
		"ngapIeType":   r.NGAPIEType,
		"n2ContentId":  r.N2.ContentID,
		"n2Bytes":      len(r.N2.Data),
		"n2Digest":     r.N2.digest(),
		"skipInd":      r.SkipInd,
		"lastMsg":      r.LastMsgIndication,
	}
	/*
	 * A modify transfer must be projected from N2Modify, not the setup
	 * decoder; otherwise the ledger reports PDU_RES_SETUP_REQ and an empty
	 * QFI list for a valid PDU_RES_MOD_REQ.
	 */
	if r.N2Modify != nil {
		detail["upfAddress"] = r.N2Modify.ULAddress.String()
		detail["upfTeid"] = r.N2Modify.ULTeid
		detail["qosFlowIds"] = r.N2Modify.QosFlowIDs
		detail["n2Codec"] = evidenceDetail(r.N2ModifyEv)
	} else {
		detail["upfAddress"] = r.N2Transfer.UPFAddress.String()
		detail["upfTeid"] = r.N2Transfer.UPFTeid
		detail["qosFlowIds"] = r.N2Transfer.QosFlowIDs
		detail["n2Codec"] = evidenceDetail(r.N2TransferEv)
	}
	if r.N1 != nil {
		detail["n1ContentId"] = r.N1.ContentID
		detail["n1Bytes"] = len(r.N1.Data)
		detail["n1Digest"] = r.N1.digest()
		detail["n1Codec"] = map[string]any{
			"status":           string(r.N1Evidence.Status),
			"messageType":      r.N1Evidence.MessageType,
			"complete":         r.N1Evidence.Complete,
			"reencodeVerified": r.N1Evidence.ReencodeVerified,
			"qualified":        r.N1Evidence.Qualified,
		}
	}
	if r.FailureURI != "" {
		detail["failureNotificationTarget"] = sanitizeURI(r.FailureURI)
	}
	if len(r.NotActedOn) > 0 {
		detail["notActedOn"] = r.NotActedOn
	}
	return detail
}

// evidenceDetail renders the codec evidence of one N2 transfer for the ledger.
// reencodeVerified and qualified are reported separately: a byte-identical
// re-encode never implies CA qualification.
func evidenceDetail(evidence n2transfer.Evidence) map[string]any {
	return map[string]any{
		"root":             evidence.Root,
		"status":           string(evidence.Status),
		"structuralParse":  evidence.StructuralParse,
		"projectionValid":  evidence.ProjectionValid,
		"reencodeVerified": evidence.ReencodeVerified,
		"qualified":        evidence.Qualified,
		"rawBytes":         evidence.RawLength,
	}
}

// nasEvidenceDetail renders the codec evidence of one N1 5GSM message for the
// ledger. reencodeVerified and qualified are separate facts: the peer never
// treats a byte-identical re-encode as qualification, and it never substitutes a
// re-encoded NAS for the original bytes.
func nasEvidenceDetail(evidence nasmsg.Evidence) map[string]any {
	return map[string]any{
		"status":           string(evidence.Status),
		"messageType":      evidence.MessageType,
		"complete":         evidence.Complete,
		"ieToDo":           evidence.IEToDo,
		"reencodeVerified": evidence.ReencodeVerified,
		"reencodeEligible": evidence.ReencodeEligible,
		"qualified":        evidence.Qualified,
	}
}

func (p *Peer) rejectNamf(w http.ResponseWriter, supi string, psi uint8, rej *namfRejection) {
	p.record(Event{Type: "namf.n1n2.rejected", SUPI: supi, PSI: psi, Detail: map[string]any{
		"status": rej.Status, "cause": rej.Cause, "detail": rej.Detail,
	}})
	if rej.TransferError {
		writeJSON(w, rej.Status, n1n2TransferError{Error: problemDetails{
			Title:  http.StatusText(rej.Status),
			Status: rej.Status,
			Cause:  rej.Cause,
			Detail: rej.Detail,
		}})
		return
	}
	writeProblem(w, rej.Status, rej.Cause, rej.Detail)
}

func writeN1N2Response(w http.ResponseWriter, status int, cause, location string) {
	if location != "" {
		w.Header().Set("Location", location)
	}
	writeJSON(w, status, n1n2Response{Cause: cause})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeProblem(w http.ResponseWriter, status int, cause, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problemDetails{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Cause:  cause,
		Detail: detail,
	})
}
