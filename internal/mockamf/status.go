package mockamf

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// handleSMContextStatus serves the AMF-owned smContextStatusUri callback that
// the Mock AMF supplies in Nsmf CreateSMContext. The SMF posts a TS 29.502
// SmContextStatusNotification here; the notification is correlated to exactly
// one bound (SUPI, pduSessionId) transaction.
func (p *Peer) handleSMContextStatus(w http.ResponseWriter, r *http.Request) {
	rawSUPI := r.PathValue("supi")
	psiText := r.PathValue("psi")
	contentType := r.Header.Get("Content-Type")

	body, err := io.ReadAll(io.LimitReader(r.Body, int64(p.cfg.MaxBodyBytes)+1))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_REQUEST", "reading body failed")
		return
	}
	supi, unescapeErr := url.PathUnescape(rawSUPI)
	if unescapeErr != nil {
		supi = rawSUPI
	}
	audit := map[string]any{
		"path":        safeRequestPath(r.URL.Path),
		"httpProto":   r.Proto,
		"contentType": contentType,
		"bodyBytes":   len(body),
	}
	if supi != "" {
		audit["ueContextIdHash"] = hashIdentifier(supi)
	}
	p.record(Event{Type: "namf.sm_context_status.received", SUPI: supi, Detail: audit})

	if len(body) > p.cfg.MaxBodyBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "request body exceeds limit")
		return
	}
	mt, _, err := mediaType(contentType)
	if err != nil || !isJSONMediaType(mt) {
		writeProblem(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE",
			"SmContextStatusNotification must be application/json")
		return
	}
	psiValue, err := strconv.ParseUint(psiText, 10, 8)
	if err != nil || psiValue < 1 || psiValue > 15 {
		writeProblem(w, http.StatusBadRequest, "INVALID_PDU_SESSION_ID",
			"pduSessionId path segment is not a 5GS PDU session identity")
		return
	}
	psi := uint8(psiValue)

	var notification smContextStatusNotification
	if err := decodeStrictJSON(body, &notification); err != nil {
		writeProblem(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if notification.StatusInfo == nil {
		writeProblem(w, http.StatusBadRequest, "MISSING_STATUS_INFO",
			"statusInfo is required")
		return
	}
	if notification.StatusInfo.ResourceStatus == nil {
		writeProblem(w, http.StatusBadRequest, "MISSING_RESOURCE_STATUS",
			"statusInfo.resourceStatus is required")
		return
	}
	status := strings.TrimSpace(*notification.StatusInfo.ResourceStatus)
	if _, ok := resourceStatusValues[status]; !ok {
		writeProblem(w, http.StatusBadRequest, "INVALID_RESOURCE_STATUS",
			"statusInfo.resourceStatus "+status+" is not a TS 29.502 ResourceStatus value")
		return
	}
	if err := checkUnsupportedStatusFields(&notification); err != nil {
		writeProblem(w, http.StatusBadRequest, "UNSUPPORTED_FIELD", err.Error())
		return
	}

	record := &SMContextStatusRecord{
		ReceivedAt:     p.now(),
		ResourceStatus: status,
	}
	if notification.StatusInfo.Cause != nil {
		record.Cause = *notification.StatusInfo.Cause
	}
	if notification.StatusInfo.AnType != nil {
		record.AnType = *notification.StatusInfo.AnType
	}

	rejStatus, rejCause, rejDetail := p.applySMContextStatus(supi, psi, record)
	detail := map[string]any{
		"resourceStatus": status,
		"pduSessionId":   psi,
		"transactionId":  record.TransactionID,
		"duplicate":      record.Duplicate,
	}
	if rejStatus != 0 {
		p.record(Event{Type: "namf.sm_context_status.rejected", SUPI: supi, PSI: psi, Detail: map[string]any{
			"status": rejStatus, "cause": rejCause, "detail": rejDetail,
		}})
		writeProblem(w, rejStatus, rejCause, rejDetail)
		return
	}
	p.record(Event{Type: "namf.sm_context_status.accepted", SUPI: supi, PSI: psi, Detail: detail})
	w.WriteHeader(http.StatusNoContent)
}

// applySMContextStatus correlates a status notification under the peer lock.
// It returns a non-zero status when the notification must be rejected.
func (p *Peer) applySMContextStatus(supi string, psi uint8, record *SMContextStatusRecord) (int, string, string) {
	key := sessionKey(supi, psi)
	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[key]
	if !ok {
		if pending, pendingOK := p.pending[key]; pendingOK {
			if len(pending.Status) > 0 {
				p.event(Event{Type: "namf.sm_context_status.ambiguous", SUPI: supi, PSI: psi,
					Detail: map[string]any{"reason": "second status notification before Create completed"}})
				return http.StatusConflict, "AMBIGUOUS_TRANSACTION",
					"a second SM Context status notification arrived before the SM Context was bound"
			}
			record.Duplicate = false
			pending.Status = append(pending.Status, record)
			p.event(Event{Type: "namf.sm_context_status.buffered", SUPI: supi, PSI: psi,
				Detail: map[string]any{"resourceStatus": record.ResourceStatus}})
			return 0, "", ""
		}
		if tomb, tombOK := p.tombstones[key]; tombOK {
			p.event(Event{Type: "namf.sm_context_status.stale", SUPI: supi, PSI: psi, Detail: map[string]any{
				"oldGeneration": tomb.Generation, "oldTransactionId": tomb.TransactionID, "reason": tomb.Reason,
			}})
			return http.StatusNotFound, "STALE_SM_CONTEXT",
				"the SM Context for this notification belongs to a retired transaction"
		}
		known := make([]string, 0, 2)
		prefix := supi + "/"
		for k := range p.sessions {
			if strings.HasPrefix(k, prefix) {
				known = append(known, k)
			}
		}
		p.event(Event{Type: "namf.sm_context_status.unknown_context", SUPI: supi, PSI: psi, Detail: map[string]any{
			"knownSessions": len(known),
		}})
		return http.StatusNotFound, "SM_CONTEXT_NOT_FOUND",
			"no SM Context exists for this SUPI and pduSessionId pair"
	}

	record.TransactionID = s.TransactionID
	if s.SMContextStatus != nil {
		record.Duplicate = true
		s.SMContextStatusDuplicates++
		p.event(Event{Type: "namf.sm_context_status.duplicate", SUPI: supi, PSI: psi, Detail: map[string]any{
			"transactionId": s.TransactionID, "resourceStatus": record.ResourceStatus,
			"duplicates": s.SMContextStatusDuplicates,
		}})
		return 0, "", ""
	}
	if p.isTerminalState(s.State) {
		record.TransactionID = s.TransactionID
		p.event(Event{Type: "namf.sm_context_status.stale", SUPI: supi, PSI: psi, Detail: map[string]any{
			"state": s.State, "transactionId": s.TransactionID,
		}})
		return http.StatusNotFound, "STALE_SM_CONTEXT",
			"the SM Context is already " + s.State
	}
	s.SMContextStatus = record
	if record.ResourceStatus == resourceStatusReleased {
		s.State = stateReleased
	}
	p.event(Event{Type: "namf.sm_context_status.bound", SUPI: supi, PSI: psi, Detail: map[string]any{
		"transactionId": s.TransactionID, "resourceStatus": record.ResourceStatus,
	}})
	return 0, "", ""
}

// checkUnsupportedStatusFields rejects notification semantics that this peer
// does not implement instead of silently dropping them.
func checkUnsupportedStatusFields(n *smContextStatusNotification) error {
	unsupported := make([]string, 0, 8)
	if len(n.SmallDataRateStatus) > 0 {
		unsupported = append(unsupported, "smallDataRateStatus")
	}
	if len(n.ApnRateStatus) > 0 {
		unsupported = append(unsupported, "apnRateStatus")
	}
	if n.DDNFailureStatus != nil {
		unsupported = append(unsupported, "ddnFailureStatus")
	}
	if len(n.NotifyCorrelationIDsForDDN) > 0 {
		unsupported = append(unsupported, "notifyCorrelationIdsForddnFailure")
	}
	if n.NewSMFID != nil || n.NewSMFSetID != nil {
		unsupported = append(unsupported, "newSmfId/newSmfSetId")
	}
	if n.OldSMFID != nil || n.OldSMContextRef != nil {
		unsupported = append(unsupported, "oldSmfId/oldSmContextRef")
	}
	if n.AltAnchorSMFURI != nil || n.AltAnchorSMFID != nil {
		unsupported = append(unsupported, "altAnchorSmfUri/altAnchorSmfId")
	}
	if len(unsupported) > 0 {
		return &unsupportedFieldsError{fields: unsupported}
	}
	return nil
}

type unsupportedFieldsError struct{ fields []string }

func (e *unsupportedFieldsError) Error() string {
	return "notification fields " + strings.Join(e.fields, ",") + " are not implemented by this peer"
}
