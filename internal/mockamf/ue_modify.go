package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/nasmsg"
)

// UE-requested PDU session modification (TS 23.502 搂4.3.3.2, TS 29.502
// UpdateSMContext):
//
//  1. UE -> AMF -> SMF: UpdateSMContext carrying the 5GSM PDU Session
//     Modification Request (N1 0xc9) with Requested QoS flow descriptions.
//  2. SMF -> AMF: Update answer carrying the 5GSM PDU Session Modification
//     Command (N1 0xcb) and the NGAP PDU Session Resource Modify Request (N2).
//  3. UE -> AMF -> SMF: UpdateSMContext carrying the 5GSM Modification
//     Complete (N1 0xcc).
//  4. RAN -> AMF -> SMF: UpdateSMContext carrying the NGAP
//     PDUSessionResourceModifyResponseTransfer (N2, PDU_RES_MOD_RSP).
//
// Steps 3 and 4 are independent Updates and may arrive in either order. The
// peer only accepts a Complete/N2 response after it observed the real SMF
// Modification Command for this exact session and QFI; it never fabricates the
// Command side of the transaction.

func (p *Peer) buildModificationRequest(ue UEScenario) ([]byte, error) {
	m := ue.Modify
	if m.QFI < 1 || m.QFI > 63 {
		return nil, fmt.Errorf("%w: modify.qfi %d outside 1..63", ErrInvalidInput, m.QFI)
	}
	description := nasmsg.QoSFlowDescription{
		QFI:        m.QFI,
		Operation:  nasmsg.QoSFlowOperationModify,
		ReplaceAll: true,
	}
	if m.FiveQI != 0 {
		description.Parameters = append(description.Parameters, nasmsg.QoSFlowParameter{
			Identifier: nasmsg.QoSFlowParameterFiveQI,
			FiveQI:     m.FiveQI,
		})
	}
	for _, param := range []struct {
		identifier nasmsg.QoSFlowParameterIdentifier
		kbps       uint32
	}{
		{nasmsg.QoSFlowParameterGFBRUplink, m.GFBRUplinkKbps},
		{nasmsg.QoSFlowParameterGFBRDownlink, m.GFBRDownlinkKbps},
		{nasmsg.QoSFlowParameterMFBRUplink, m.MFBRUplinkKbps},
		{nasmsg.QoSFlowParameterMFBRDownlink, m.MFBRDownlinkKbps},
	} {
		if param.kbps == 0 {
			continue
		}
		bitrate, err := nasmsg.QoSFlowBitrateFromKbps(uint64(param.kbps))
		if err != nil {
			return nil, fmt.Errorf("%w: parameter %d: %v", ErrInvalidInput, param.identifier, err)
		}
		description.Parameters = append(description.Parameters, nasmsg.QoSFlowParameter{
			Identifier: param.identifier,
			Bitrate:    bitrate,
		})
	}
	if len(description.Parameters) == 0 {
		return nil, fmt.Errorf("%w: modify request needs at least one QoS parameter", ErrInvalidInput)
	}
	return nasmsg.EncodeModificationRequest(nasmsg.ModificationRequest{
		PduSessionID:        ue.PDUSessionID,
		PTI:                 ue.NAS.PTI,
		QoSFlowDescriptions: []nasmsg.QoSFlowDescription{description},
	})
}

// recordNamfModifyCommand consumes an N1 Modification Command delivered in a
// Namf N1N2MessageTransfer (Scheme C), correlates it with the session and the
// N2 QFI list, and records it as the observed command for this transaction.
func (p *Peer) recordNamfModifyCommand(supi string, psi uint8, ev N1N2Event) error {
	cmd, cmdEvidence, err := nasmsg.DecodeModificationCommand(ev.n1)
	if err != nil {
		return fmt.Errorf("%w: N1 modification command: %v", ErrCorrelation, err)
	}
	if cmd.PduSessionID != psi {
		return fmt.Errorf("%w: command PSI %d, want %d", ErrCorrelation, cmd.PduSessionID, psi)
	}
	p.record(Event{Type: "n1.modification_command.codec", SUPI: supi, PSI: psi,
		Detail: nasEvidenceDetail(cmdEvidence)})
	record := UEModifyRecord{
		CommandStatus:   ev.ResponseStatus,
		CommandPTI:      cmd.PTI,
		CommandDigest:   ev.N1Digest,
		CommandBytes:    len(ev.n1),
		N2CommandDigest: ev.N2Digest,
	}
	var authorized *nasmsg.QoSFlowDescription
	for i := range cmd.AuthorizedQoSFlowDescriptions {
		d := &cmd.AuthorizedQoSFlowDescriptions[i]
		if containsQFI(ev.QosFlowIDs, d.QFI) {
			authorized = d
			record.QFI = d.QFI
			break
		}
	}
	if authorized == nil {
		return fmt.Errorf("%w: command has no authorized flow matching N2 QFIs %v", ErrCorrelation, ev.QosFlowIDs)
	}
	for _, param := range authorized.Parameters {
		switch param.Identifier {
		case nasmsg.QoSFlowParameterFiveQI:
			record.AuthorizedFiveQI = param.FiveQI
		case nasmsg.QoSFlowParameterGFBRUplink:
			record.AuthorizedGFBRUplinkBps = param.Bitrate.BitsPerSecond()
		case nasmsg.QoSFlowParameterGFBRDownlink:
			record.AuthorizedGFBRDownlinkBps = param.Bitrate.BitsPerSecond()
		case nasmsg.QoSFlowParameterMFBRUplink:
			record.AuthorizedMFBRUplinkBps = param.Bitrate.BitsPerSecond()
		case nasmsg.QoSFlowParameterMFBRDownlink:
			record.AuthorizedMFBRDownlinkBps = param.Bitrate.BitsPerSecond()
		}
	}
	p.MarkUEModifyCommand(supi, psi, record.CommandStatus, record)
	return nil
}

func (p *Peer) ueModifyRequest(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	switch sess.State {
	case stateUpdateAcknowledged, stateModifyCompleted:
	default:
		return fmt.Errorf("%w: a UE modify needs %s or %s, session %s is %s",
			ErrConflict, stateUpdateAcknowledged, stateModifyCompleted, sess.Key, sess.State)
	}
	if ue.Modify.QFI == 0 {
		return fmt.Errorf("%w: scenario modify.qfi is not configured", ErrInvalidInput)
	}
	n1, err := p.buildModificationRequest(ue)
	if err != nil {
		return err
	}
	// Verify the generated request decodes back to the scenario semantics
	// before spending it on a real SMF.
	decoded, requestEvidence, err := nasmsg.DecodeModificationRequest(n1)
	if err != nil {
		return fmt.Errorf("%w: generated N1 modification request does not decode: %v", ErrInvalidInput, err)
	}
	if decoded.PduSessionID != ue.PDUSessionID || decoded.PTI != ue.NAS.PTI ||
		len(decoded.QoSFlowDescriptions) != 1 || decoded.QoSFlowDescriptions[0].QFI != ue.Modify.QFI {
		return fmt.Errorf("%w: generated N1 modification request lost its PSI/PTI/QFI", ErrInvalidInput)
	}
	p.record(Event{Type: "n1.modification_request.codec", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
		Detail: nasEvidenceDetail(requestEvidence)})
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	root, err := json.Marshal(map[string]any{
		"n1SmMsg": map[string]any{"contentId": contentID5GNAS},
	})
	if err != nil {
		return err
	}
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: mimeJSON, Data: root},
		{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: n1},
	})
	if err != nil {
		return err
	}
	status, header, respBody, err := p.doHTTP(ctx, http.MethodPost, updateURL, ct, body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		p.record(Event{Type: "nsmf.ue_modify.rejected", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
			Detail: map[string]any{"effectiveRequestUri": updateURL, "status": status, "problem": problemDetail(respBody)}})
		return fmt.Errorf("%w: UE modification request returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	mt, _, mtErr := mediaType(header.Get("Content-Type"))
	if len(respBody) == 0 || mtErr != nil || mt != multipartMixed {
		p.MarkUEModifyRequestSent(ue.SUPI, ue.PDUSessionID, map[string]any{
			"status": status, "effectiveRequestUri": updateURL,
			"requestDigest": sha256Hex(n1), "requestBytes": len(n1),
			"commandSource": "namf_expected",
		})
		return nil
	}
	record, err := p.parseUEModifyResponse(header.Get("Content-Type"), respBody, ue)
	if err != nil {
		return err
	}
	record.RequestDigest = sha256Hex(n1)
	record.RequestBytes = len(n1)
	record.CommandStatus = status
	p.MarkUEModifyCommand(ue.SUPI, ue.PDUSessionID, status, record)
	return nil
}

// parseUEModifyResponse validates the SMF's Update answer for a UE
// Modification Request and returns the correlation record. The answer must
// carry the N1 Modification Command and the N2 PDU_RES_MOD_REQ for exactly this
// session/QFI; any mismatch fails closed.
func (p *Peer) parseUEModifyResponse(contentType string, body []byte, ue UEScenario) (UEModifyRecord, error) {
	var record UEModifyRecord
	parts, err := ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
	if err != nil {
		return record, err
	}
	var root map[string]any
	byID := map[string][]byte{}
	for _, part := range parts {
		if isJSONMediaType(part.ContentType) {
			if err := json.Unmarshal(part.Data, &root); err != nil {
				return record, fmt.Errorf("%w: modification answer JSON: %v", ErrCorrelation, err)
			}
		}
		if part.ContentID != "" {
			byID[part.ContentID] = part.Data
		}
	}
	if root == nil {
		return record, fmt.Errorf("%w: modification answer has no JSON root", ErrCorrelation)
	}
	n1Ref, _ := root["n1SmMsg"].(map[string]any)
	n1ID, _ := n1Ref["contentId"].(string)
	if n1ID == "" {
		return record, fmt.Errorf("%w: modification answer has no n1SmMsg.contentId", ErrCorrelation)
	}
	n1 := byID[n1ID]
	cmd, cmdEvidence, err := nasmsg.DecodeModificationCommand(n1)
	if err != nil {
		return record, fmt.Errorf("%w: modification command: %v", ErrCorrelation, err)
	}
	p.record(Event{Type: "n1.modification_command.codec", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
		Detail: nasEvidenceDetail(cmdEvidence)})
	if cmd.PduSessionID != ue.PDUSessionID {
		return record, fmt.Errorf("%w: modification command PSI %d, want %d", ErrCorrelation, cmd.PduSessionID, ue.PDUSessionID)
	}
	if cmd.PTI != ue.NAS.PTI {
		return record, fmt.Errorf("%w: modification command PTI %d, want %d", ErrCorrelation, cmd.PTI, ue.NAS.PTI)
	}
	authorized, ok := findAuthorizedFlow(cmd.AuthorizedQoSFlowDescriptions, ue.Modify.QFI)
	if !ok {
		return record, fmt.Errorf("%w: modification command has no authorized description for QFI %d",
			ErrCorrelation, ue.Modify.QFI)
	}
	if authorized.Operation != nasmsg.QoSFlowOperationModify {
		return record, fmt.Errorf("%w: authorized QFI %d operation %s, want MODIFY",
			ErrCorrelation, ue.Modify.QFI, authorized.Operation)
	}
	record.QFI = ue.Modify.QFI
	record.CommandPTI = cmd.PTI
	record.CommandDigest = sha256Hex(n1)
	record.CommandBytes = len(n1)
	if err := compareAuthorizedParameters(ue.Modify, authorized, &record); err != nil {
		return record, err
	}
	if got, _ := root["n2SmInfoType"].(string); got != "PDU_RES_MOD_REQ" {
		return record, fmt.Errorf("%w: modification answer n2SmInfoType %q, want PDU_RES_MOD_REQ", ErrCorrelation, got)
	}
	n2Ref, _ := root["n2SmInfo"].(map[string]any)
	n2ID, _ := n2Ref["contentId"].(string)
	n2 := byID[n2ID]
	if len(n2) == 0 {
		return record, fmt.Errorf("%w: modification answer has no N2 modify request part %q", ErrCorrelation, n2ID)
	}
	n2request, n2Evidence, err := n2transfer.DecodeModifyRequestTransfer(n2)
	if err != nil {
		return record, fmt.Errorf("%w: N2 modify request: %v", ErrCorrelation, err)
	}
	p.record(Event{Type: "n2.modification_request.codec", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
		Detail: evidenceDetail(n2Evidence)})
	if !containsQFI(n2request.QosFlowIDs, ue.Modify.QFI) {
		return record, fmt.Errorf("%w: N2 modify request QFIs %v do not contain requested QFI %d",
			ErrCorrelation, n2request.QosFlowIDs, ue.Modify.QFI)
	}
	record.N2CommandBytes = len(n2)
	record.N2CommandDigest = sha256Hex(n2)
	return record, nil
}

func findAuthorizedFlow(descriptions []nasmsg.QoSFlowDescription, qfi uint8) (nasmsg.QoSFlowDescription, bool) {
	for _, d := range descriptions {
		if d.QFI == qfi {
			return d, true
		}
	}
	return nasmsg.QoSFlowDescription{}, false
}

// compareAuthorizedParameters requires the real command to authorize every
// parameter the UE requested, with the exact requested value. Missing or
// different authorized values are a correlation failure, never a silent pass.
func compareAuthorizedParameters(m ModifyInput, authorized nasmsg.QoSFlowDescription, record *UEModifyRecord) error {
	want := []struct {
		identifier nasmsg.QoSFlowParameterIdentifier
		kbps       uint32
		field      *uint64
	}{
		{nasmsg.QoSFlowParameterGFBRUplink, m.GFBRUplinkKbps, &record.AuthorizedGFBRUplinkBps},
		{nasmsg.QoSFlowParameterGFBRDownlink, m.GFBRDownlinkKbps, &record.AuthorizedGFBRDownlinkBps},
		{nasmsg.QoSFlowParameterMFBRUplink, m.MFBRUplinkKbps, &record.AuthorizedMFBRUplinkBps},
		{nasmsg.QoSFlowParameterMFBRDownlink, m.MFBRDownlinkKbps, &record.AuthorizedMFBRDownlinkBps},
	}
	for _, expectation := range want {
		var found *nasmsg.QoSFlowParameter
		for i := range authorized.Parameters {
			if authorized.Parameters[i].Identifier == expectation.identifier {
				found = &authorized.Parameters[i]
				break
			}
		}
		if expectation.kbps == 0 {
			if found != nil {
				*expectation.field = found.Bitrate.BitsPerSecond()
			}
			continue
		}
		if found == nil {
			return fmt.Errorf("%w: authorized description for QFI %d omits parameter %d",
				ErrCorrelation, authorized.QFI, expectation.identifier)
		}
		got := found.Bitrate.BitsPerSecond()
		*expectation.field = got
		if got != uint64(expectation.kbps)*1000 {
			return fmt.Errorf("%w: authorized parameter %d is %d bps, want %d bps",
				ErrCorrelation, expectation.identifier, got, uint64(expectation.kbps)*1000)
		}
	}
	if m.FiveQI != 0 {
		var got uint8
		for _, p := range authorized.Parameters {
			if p.Identifier == nasmsg.QoSFlowParameterFiveQI {
				got = p.FiveQI
				break
			}
		}
		if got != m.FiveQI {
			return fmt.Errorf("%w: authorized 5QI %d, want %d", ErrCorrelation, got, m.FiveQI)
		}
		record.AuthorizedFiveQI = got
	} else {
		for _, p := range authorized.Parameters {
			if p.Identifier == nasmsg.QoSFlowParameterFiveQI {
				record.AuthorizedFiveQI = p.FiveQI
				break
			}
		}
	}
	return nil
}

func containsQFI(qfis []uint8, qfi uint8) bool {
	for _, candidate := range qfis {
		if candidate == qfi {
			return true
		}
	}
	return false
}

// awaitModifyCommand waits for a Namf-delivered N1 Modification Command and
// validates it against the scenario request before any Complete is sent.
func (p *Peer) awaitModifyCommand(ctx context.Context, ue UEScenario) error {
	deadline := time.NewTimer(remainingTimeout(ctx))
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
		if ok && sess.Modify != nil && sess.State == stateModifyCommandReceived {
			if err := verifyModifyRecord(ue.Modify, sess.Modify); err != nil {
				return err
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("%w: waiting for the SMF Modification Command on %s/%d", ErrTimeout, ue.SUPI, ue.PDUSessionID)
		case <-tick.C:
		}
	}
}

func verifyModifyRecord(m ModifyInput, record *UEModifyRecord) error {
	if record.QFI != m.QFI {
		return fmt.Errorf("%w: command QFI %d, want %d", ErrCorrelation, record.QFI, m.QFI)
	}
	for _, e := range []struct {
		kbps uint32
		got  uint64
	}{
		{m.GFBRUplinkKbps, record.AuthorizedGFBRUplinkBps},
		{m.GFBRDownlinkKbps, record.AuthorizedGFBRDownlinkBps},
		{m.MFBRUplinkKbps, record.AuthorizedMFBRUplinkBps},
		{m.MFBRDownlinkKbps, record.AuthorizedMFBRDownlinkBps},
	} {
		if e.kbps == 0 {
			continue
		}
		if e.got != uint64(e.kbps)*1000 {
			return fmt.Errorf("%w: authorized bitrate %d bps, want %d bps", ErrCorrelation, e.got, e.kbps*1000)
		}
	}
	if m.FiveQI != 0 && record.AuthorizedFiveQI != m.FiveQI {
		return fmt.Errorf("%w: authorized 5QI %d, want %d", ErrCorrelation, record.AuthorizedFiveQI, m.FiveQI)
	}
	return nil
}

func (p *Peer) ueModifyComplete(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.State != stateModifyCommandReceived && sess.State != stateN2ModifySent {
		return fmt.Errorf("%w: UE modification complete needs %s or %s, session %s is %s",
			ErrConflict, stateModifyCommandReceived, stateN2ModifySent, sess.Key, sess.State)
	}
	if sess.Modify == nil || sess.Modify.QFI != ue.Modify.QFI {
		return fmt.Errorf("%w: no observed modification command for QFI %d on %s",
			ErrConflict, ue.Modify.QFI, sess.Key)
	}
	n1, err := nasmsg.EncodeModificationComplete(nasmsg.ModificationComplete{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 modification complete: %v", ErrInvalidInput, err)
	}
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	status, _, respBody, err := p.postUpdate(ctx, updateURL, map[string]any{
		"n1SmMsg": map[string]any{"contentId": contentID5GNAS},
	}, Part{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: n1})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("%w: UE modification complete returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUEModifyComplete(ue.SUPI, ue.PDUSessionID, status)
	return nil
}

func (p *Peer) ueModifyN2Response(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.State != stateModifyCommandReceived && sess.State != stateN1ModifyCompleteSent {
		return fmt.Errorf("%w: N2 modify response needs %s or %s, session %s is %s",
			ErrConflict, stateModifyCommandReceived, stateN1ModifyCompleteSent, sess.Key, sess.State)
	}
	if sess.Modify == nil {
		return fmt.Errorf("%w: no observed modification command on %s", ErrConflict, sess.Key)
	}
	n2, err := n2transfer.EncodeModifyResponseTransfer(n2transfer.ModifyResponse{
		DLAddress:  net.ParseIP(ue.RAN.N3Address),
		DLTeid:     ranTeid(sess.RunID, ue),
		QosFlowIDs: []uint8{sess.Modify.QFI},
	})
	if err != nil {
		return fmt.Errorf("%w: encode N2 modify response: %v", ErrInvalidInput, err)
	}
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	status, _, respBody, err := p.postUpdate(ctx, updateURL, map[string]any{
		"n2SmInfoType": "PDU_RES_MOD_RSP",
		"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
	}, Part{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("%w: N2 modify response returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUEModifyN2(ue.SUPI, ue.PDUSessionID, status)
	return nil
}
