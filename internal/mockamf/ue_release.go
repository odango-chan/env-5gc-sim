package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/odango-chan/ca-client-tools/protocol/nas5gsm"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

// UE-requested PDU session release (TS 23.502 §4.3.4.2, TS 29.502
// UpdateSMContext):
//
//  1. UE -> AMF -> SMF: UpdateSMContext carrying the 5GSM PDU Session Release
//     Request (N1).
//  2. SMF -> AMF: Update answer carrying the 5GSM PDU Session Release Command
//     (N1) and the NGAP PDU Session Resource Release Command (N2).
//  3. AMF -> SMF: UpdateSMContext carrying the 5GSM Release Complete (N1).
//  4. RAN -> AMF -> SMF: UpdateSMContext carrying the NGAP
//     PDUSessionResourceReleaseResponseTransfer (N2, PDU_RES_REL_RSP).
//
// Steps 3 and 4 are independent Updates (the SMF's update handler dispatches
// N1 and N2 separately) and may arrive in either order. The peer models only
// this narrow control-plane exchange; it is not a UE or a RAN.

func (p *Peer) ueReleaseRequest(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	// A UE may release an active session after an earlier modification; the
	// modify completion leaves the peer session in stateModifyCompleted.
	if sess.State != stateUpdateAcknowledged && sess.State != stateModifyCompleted {
		return fmt.Errorf("%w: a UE release needs %s or %s, session %s is %s",
			ErrConflict, stateUpdateAcknowledged, stateModifyCompleted,
			sess.Key, sess.State)
	}
	n1, err := nas5gsm.EncodeReleaseRequest(nas5gsm.ReleaseRequest{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 release request: %v", ErrInvalidInput, err)
	}
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	status, header, respBody, requestID, err := p.postUpdate(ctx, ue, "ue-release-request", map[string]any{
		"n1SmMsg": map[string]any{"contentId": contentID5GNAS},
	}, Part{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: n1})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		p.record(Event{Type: "nsmf.ue_release.rejected", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
			Detail: map[string]any{"effectiveRequestUri": updateURL, "status": status, "problem": problemDetail(respBody)}})
		return fmt.Errorf("%w: UE release request returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	cmd, n1cmd, n2, err := p.parseUECommandResponse(header.Get("Content-Type"), respBody, ue)
	if err != nil {
		return err
	}
	p.MarkUEReleaseCommand(ue.SUPI, ue.PDUSessionID, status, map[string]any{
		"effectiveRequestUri":        updateURL,
		"releaseRequestDigest":       sha256Hex(n1),
		"releaseRequestBytes":        len(n1),
		"releaseCommandPduSessionId": cmd.PduSessionID,
		"releaseCommandPti":          cmd.PTI,
		"releaseCommandDigest":       sha256Hex(n1cmd),
		"releaseN2CommandBytes":      len(n2),
		"releaseN2CommandDigest":     sha256Hex(n2),
		"externalRequestId":          requestID,
	})
	return nil
}

func (p *Peer) ueReleaseComplete(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.State != stateReleaseCommandReceived && sess.State != stateN2ReleaseSent {
		return fmt.Errorf("%w: UE release complete needs %s or %s, session %s is %s",
			ErrConflict, stateReleaseCommandReceived, stateN2ReleaseSent, sess.Key, sess.State)
	}
	n1, err := nas5gsm.EncodeReleaseComplete(nas5gsm.ReleaseComplete{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 release complete: %v", ErrInvalidInput, err)
	}
	status, _, respBody, _, err := p.postUpdate(ctx, ue, "ue-release-complete", map[string]any{
		"n1SmMsg": map[string]any{"contentId": contentID5GNAS},
	}, Part{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: n1})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("%w: UE release complete returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUEReleaseComplete(ue.SUPI, ue.PDUSessionID, status)
	return nil
}

func (p *Peer) ueReleaseN2Response(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.State != stateReleaseCommandReceived && sess.State != stateN1ReleaseCompleteSent {
		return fmt.Errorf("%w: N2 release response needs %s or %s, session %s is %s",
			ErrConflict, stateReleaseCommandReceived, stateN1ReleaseCompleteSent, sess.Key, sess.State)
	}
	n2 := n2transfer.EncodeReleaseResponseTransfer()
	status, _, respBody, _, err := p.postUpdate(ctx, ue, "ue-release-n2-response", map[string]any{
		"n2SmInfoType": "PDU_RES_REL_RSP",
		"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
	}, Part{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("%w: N2 release response returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUEReleaseN2(ue.SUPI, ue.PDUSessionID, status)
	return nil
}

func (p *Peer) updateURL(ue UEScenario, sess Session) (string, error) {
	eff, err := p.effectiveURL(sess.LogicalURI)
	if err != nil {
		return "", err
	}
	updateURL := strings.TrimRight(eff, "/") + "/modify"
	p.SetEffectiveURI(ue.SUPI, ue.PDUSessionID, updateURL)
	return updateURL, nil
}

// ueReleaseConfirmations sends the N1 Release Complete (0xD4) and the N2
// PDU_RES_REL_RSP in ONE UpdateSMContext multipart request. F06 §4.1 allows
// both continuation slots in the same request; the peer must preserve both
// Content-IDs and both discriminators instead of modelling two separate
// postUpdate actions.
func (p *Peer) ueReleaseConfirmations(ctx context.Context, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.State != stateReleaseCommandReceived {
		return fmt.Errorf("%w: joint N1/N2 release confirmations need %s, session %s is %s",
			ErrConflict, stateReleaseCommandReceived, sess.Key, sess.State)
	}
	n1, err := nas5gsm.EncodeReleaseComplete(nas5gsm.ReleaseComplete{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 release complete: %v", ErrInvalidInput, err)
	}
	n2 := n2transfer.EncodeReleaseResponseTransfer()
	status, _, respBody, requestID, err := p.postUpdate(ctx, ue, "ue-release-confirmations", map[string]any{
		"n1SmMsg":      map[string]any{"contentId": contentID5GNAS},
		"n2SmInfoType": "PDU_RES_REL_RSP",
		"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
	}, Part{ContentID: contentID5GNAS, ContentType: mime5GNAS, Data: n1},
		Part{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("%w: joint release confirmations returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUEReleaseConfirmations(ue.SUPI, ue.PDUSessionID, status, ContinuationRecord{
		RequestID:           requestID,
		N1ContentID:         contentID5GNAS,
		N2ContentID:         contentIDNGAP,
		N1MessageType:       n1MessageTypeHex(n1),
		N2SmInfoType:        "PDU_RES_REL_RSP",
		N1Digest:            sha256Hex(n1),
		N2Digest:            sha256Hex(n2),
		ResponseStatus:      status,
		PeerLocalGeneration: sess.Generation,
	})
	return nil
}

// parseUECommandResponse validates the SMF's Update answer for a UE Release
// Request: the root JSON references an N1 Release Command and an N2
// PDU_RES_REL_CMD part.
func (p *Peer) parseUECommandResponse(contentType string, body []byte, ue UEScenario) (nas5gsm.ReleaseCommand, []byte, []byte, error) {
	parts, err := ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
	if err != nil {
		return nas5gsm.ReleaseCommand{}, nil, nil, err
	}
	var root map[string]any
	byID := map[string][]byte{}
	for _, part := range parts {
		if isJSONMediaType(part.ContentType) {
			if err := json.Unmarshal(part.Data, &root); err != nil {
				return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer JSON: %v", ErrCorrelation, err)
			}
		}
		if part.ContentID != "" {
			byID[part.ContentID] = part.Data
		}
	}
	if root == nil {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no JSON root", ErrCorrelation)
	}
	n1Ref, _ := root["n1SmMsg"].(map[string]any)
	n1ID, _ := n1Ref["contentId"].(string)
	if n1ID == "" {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no n1SmMsg.contentId", ErrCorrelation)
	}
	n1 := byID[n1ID]
	cmd, err := nas5gsm.DecodeReleaseCommand(n1)
	if err != nil {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command: %v", ErrCorrelation, err)
	}
	if cmd.PduSessionID != ue.PDUSessionID {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command PSI %d, want %d",
			ErrCorrelation, cmd.PduSessionID, ue.PDUSessionID)
	}
	if cmd.PTI != ue.NAS.PTI {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command PTI %d, want %d",
			ErrCorrelation, cmd.PTI, ue.NAS.PTI)
	}
	if got, _ := root["n2SmInfoType"].(string); got != "PDU_RES_REL_CMD" {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer n2SmInfoType %q, want PDU_RES_REL_CMD",
			ErrCorrelation, got)
	}
	n2Ref, _ := root["n2SmInfo"].(map[string]any)
	n2ID, _ := n2Ref["contentId"].(string)
	n2 := byID[n2ID]
	if len(n2) == 0 {
		return nas5gsm.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no N2 command part %q", ErrCorrelation, n2ID)
	}
	return cmd, n1, n2, nil
}
