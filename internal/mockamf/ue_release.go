package mockamf

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
	"github.com/odango-chan/env-5gc-sim/internal/mockamf/nasmsg"
)

// UE-requested PDU session release (TS 23.502 搂4.3.4.2, TS 29.502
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
	n1, err := nasmsg.EncodeReleaseRequest(nasmsg.ReleaseRequest{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 release request: %v", ErrInvalidInput, err)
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
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	status, header, respBody, err := p.doHTTP(ctx, http.MethodPost, updateURL, ct, body)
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
	n1, err := nasmsg.EncodeReleaseComplete(nasmsg.ReleaseComplete{
		PduSessionID: ue.PDUSessionID,
		PTI:          ue.NAS.PTI,
	})
	if err != nil {
		return fmt.Errorf("%w: encode N1 release complete: %v", ErrInvalidInput, err)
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
	n2, err := n2transfer.EncodeReleaseResponseTransfer()
	if err != nil {
		return fmt.Errorf("%w: encode N2 release response: %v", ErrInvalidInput, err)
	}
	updateURL, err := p.updateURL(ue, sess)
	if err != nil {
		return err
	}
	status, _, respBody, err := p.postUpdate(ctx, updateURL, map[string]any{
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

func (p *Peer) postUpdate(ctx context.Context, updateURL string, root map[string]any, part Part) (int, http.Header, []byte, error) {
	rootJSON, err := json.Marshal(root)
	if err != nil {
		return 0, nil, nil, err
	}
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: mimeJSON, Data: rootJSON},
		part,
	})
	if err != nil {
		return 0, nil, nil, err
	}
	return p.doHTTP(ctx, http.MethodPost, updateURL, ct, body)
}

// parseUECommandResponse validates the SMF's Update answer for a UE Release
// Request: the root JSON references an N1 Release Command and an N2
// PDU_RES_REL_CMD part.
func (p *Peer) parseUECommandResponse(contentType string, body []byte, ue UEScenario) (nasmsg.ReleaseCommand, []byte, []byte, error) {
	parts, err := ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
	if err != nil {
		return nasmsg.ReleaseCommand{}, nil, nil, err
	}
	var root map[string]any
	byID := map[string][]byte{}
	for _, part := range parts {
		if isJSONMediaType(part.ContentType) {
			if err := json.Unmarshal(part.Data, &root); err != nil {
				return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer JSON: %v", ErrCorrelation, err)
			}
		}
		if part.ContentID != "" {
			byID[part.ContentID] = part.Data
		}
	}
	if root == nil {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no JSON root", ErrCorrelation)
	}
	n1Ref, _ := root["n1SmMsg"].(map[string]any)
	n1ID, _ := n1Ref["contentId"].(string)
	if n1ID == "" {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no n1SmMsg.contentId", ErrCorrelation)
	}
	n1 := byID[n1ID]
	cmd, cmdEvidence, err := nasmsg.DecodeReleaseCommand(n1)
	if err != nil {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command: %v", ErrCorrelation, err)
	}
	p.record(Event{Type: "n1.release_command.codec", SUPI: ue.SUPI, PSI: ue.PDUSessionID,
		Detail: nasEvidenceDetail(cmdEvidence)})
	if cmd.PduSessionID != ue.PDUSessionID {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command PSI %d, want %d",
			ErrCorrelation, cmd.PduSessionID, ue.PDUSessionID)
	}
	if cmd.PTI != ue.NAS.PTI {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release command PTI %d, want %d",
			ErrCorrelation, cmd.PTI, ue.NAS.PTI)
	}
	if got, _ := root["n2SmInfoType"].(string); got != "PDU_RES_REL_CMD" {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer n2SmInfoType %q, want PDU_RES_REL_CMD",
			ErrCorrelation, got)
	}
	n2Ref, _ := root["n2SmInfo"].(map[string]any)
	n2ID, _ := n2Ref["contentId"].(string)
	n2 := byID[n2ID]
	if len(n2) == 0 {
		return nasmsg.ReleaseCommand{}, nil, nil, fmt.Errorf("%w: release answer has no N2 command part %q", ErrCorrelation, n2ID)
	}
	return cmd, n1, n2, nil
}
