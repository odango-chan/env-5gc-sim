package mockamf

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/codecadapter"
)

// StepResult is the honest per-step outcome. Only executed steps can be PASS.
// SubSteps is present only for a `parallel` step and is ordered by declared
// sub-step index, never by completion order.
type StepResult struct {
	Index    int          `json:"index"`
	Action   string       `json:"action"`
	UE       int          `json:"ue"`
	Status   string       `json:"status"` // PASS / FAIL
	Detail   string       `json:"detail,omitempty"`
	SubSteps []StepResult `json:"subSteps,omitempty"`
}

// RunResult is the scenario runner's local report. It is not an E2E PASS or
// Runtime Outcome; the external harness must independently assert real SMF/MAS
// state.
type RunResult struct {
	Scenario string `json:"scenario"`
	// ScenarioLabel is the scenario-local label, never a Host Run identity.
	ScenarioLabel string `json:"scenarioLabel"`
	Status        string `json:"status"` // PASS / FAIL
	// OwnerEvidenceRef is an opaque external reference. The peer records the
	// pointer only and never asserts the Owner outcome itself.
	OwnerEvidenceRef string                  `json:"ownerEvidenceRef,omitempty"`
	Steps            []StepResult            `json:"steps"`
	Sessions         []Session               `json:"sessions"`
	Events           []Event                 `json:"events"`
	ProtocolRequests []ProtocolRequestRecord `json:"protocolRequests,omitempty"`
}

// RunScenario executes the explicit top-level scenario steps sequentially. A
// `parallel` step runs its sub-steps concurrently; that is the only place where
// scenario actions overlap in time.
func (p *Peer) RunScenario(ctx context.Context, s Scenario) (*RunResult, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	res := &RunResult{Scenario: s.Name, ScenarioLabel: s.Label(), OwnerEvidenceRef: s.OwnerEvidenceRef, Status: "FAIL"}
	if s.OwnerEvidenceRef != "" {
		p.record(Event{Type: "scenario.owner_evidence.referenced", Detail: map[string]any{
			"ownerEvidenceRef": s.OwnerEvidenceRef,
			"note":             "reference only; Mock AMF does not own or synthesize the Owner outcome/receipt",
		}})
	}
	for i, step := range s.Steps {
		sr, err := p.executeStep(ctx, s, step, i)
		res.Steps = append(res.Steps, sr)
		if err != nil {
			res.Sessions = p.Sessions()
			res.Events = p.Events()
			res.ProtocolRequests = p.ProtocolRequests()
			return res, fmt.Errorf("step %d (%s): %w", i, step.Action, err)
		}
	}
	res.Status = "PASS"
	res.Sessions = p.Sessions()
	res.Events = p.Events()
	res.ProtocolRequests = p.ProtocolRequests()
	return res, nil
}

func (p *Peer) stepTimeout(step Step) time.Duration {
	if step.Timeout > 0 {
		return step.Timeout.Value()
	}
	return p.cfg.RequestTimeout.Value()
}

// executeStep runs one step under its own context deadline and returns an
// honest StepResult. A parallel step applies its own timeout to the whole
// group; each sub-step additionally applies its own timeout inside it.
func (p *Peer) executeStep(ctx context.Context, s Scenario, step Step, index int) (StepResult, error) {
	sr := StepResult{Index: index, Action: step.Action, UE: step.UE, Status: "PASS"}
	stepCtx, cancel := context.WithTimeout(ctx, p.stepTimeout(step))
	defer cancel()

	var err error
	if step.Action == ParallelAction {
		sr.SubSteps, err = p.runParallel(stepCtx, s, step)
	} else {
		err = p.runStep(stepCtx, s, step)
	}
	if err != nil {
		sr.Status = "FAIL"
		sr.Detail = err.Error()
	}
	return sr, err
}

// runParallel runs the declared sub-steps truly concurrently. Every sub-step is
// started before any is awaited and all are joined with a WaitGroup, so the
// group never leaks a goroutine.
//
// A failing sub-step cancels the group's derived context (fail fast) but the
// group still waits for every sub-step to return. A parent cancellation is
// inherited by the derived context, so all sub-steps stop. Results are written
// to their declared index slot and the returned slice is ordered by declaration,
// never by completion order.
func (p *Peer) runParallel(ctx context.Context, s Scenario, step Step) ([]StepResult, error) {
	if len(step.Steps) == 0 {
		return nil, fmt.Errorf("%w: parallel step has no sub-steps", ErrInvalidInput)
	}
	groupCtx, cancelGroup := context.WithCancel(ctx)
	defer cancelGroup()

	results := make([]StepResult, len(step.Steps))
	errs := make([]error, len(step.Steps))
	var wg sync.WaitGroup
	var cancelOnce sync.Once
	for i := range step.Steps {
		sub := step.Steps[i]
		wg.Add(1)
		go func(i int, sub Step) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(groupCtx, p.stepTimeout(sub))
			err := p.runStep(subCtx, s, sub)
			cancel()
			sr := StepResult{Index: i, Action: sub.Action, UE: sub.UE, Status: "PASS"}
			if err != nil {
				sr.Status = "FAIL"
				sr.Detail = err.Error()
				errs[i] = err
				cancelOnce.Do(cancelGroup)
			}
			results[i] = sr
		}(i, sub)
	}
	wg.Wait()

	// Prefer a real sub-step failure over a cancellation it caused, then fall
	// back to the first declared failure. Both scans are index-ordered, so the
	// group error is deterministic.
	failIndex := -1
	for i, err := range errs {
		if err == nil || errors.Is(err, context.Canceled) {
			continue
		}
		failIndex = i
		break
	}
	if failIndex < 0 {
		for i, err := range errs {
			if err != nil {
				failIndex = i
				break
			}
		}
	}
	if failIndex < 0 {
		return results, nil
	}
	return results, fmt.Errorf("parallel sub-step %d (%s): %w",
		failIndex, step.Steps[failIndex].Action, errs[failIndex])
}

func (p *Peer) runStep(ctx context.Context, s Scenario, step Step) error {
	if step.UE < 0 || step.UE >= len(s.UEs) {
		return fmt.Errorf("%w: ue index %d", ErrInvalidInput, step.UE)
	}
	ue := s.UEs[step.UE]
	switch step.Action {
	case "create":
		return p.createSMContext(ctx, s, ue)
	case "await-n1n2":
		_, err := p.WaitForN1N2(ctx, ue.SUPI, ue.PDUSessionID, remainingTimeout(ctx))
		return err
	case "update-setup-response":
		return p.updateSetupResponse(ctx, s, ue)
	case "await-n2-modify":
		event, err := p.WaitForN1N2Type(ctx, ue.SUPI, ue.PDUSessionID,
			ngapIeTypeModifyRequest, remainingTimeout(ctx))
		if err != nil {
			return err
		}
		p.record(Event{Type: "namf.n1n2.modify_request_consumed", SUPI: ue.SUPI,
			PSI: ue.PDUSessionID, Detail: map[string]any{
				"ngapIeType": event.NGAPIEType,
				"n2Digest":   event.N2Digest,
				"upfAddress": event.UPFAddress,
				"upfTeid":    event.UPFTeid,
			}})
		return nil
	case "update-modify-response":
		return p.updateModifyResponse(ctx, s, ue)
	case "release":
		return p.releaseSMContext(ctx, s, ue)
	case "ue-release-request":
		return p.ueReleaseRequest(ctx, ue)
	case "ue-release-complete":
		return p.ueReleaseComplete(ctx, ue)
	case "ue-release-n2-response":
		return p.ueReleaseN2Response(ctx, ue)
	case "ue-release-confirmations":
		return p.ueReleaseConfirmations(ctx, ue)
	case "resend-update":
		return p.resendUpdate(ctx, ue, step.RetryMode, step.Request, step.RetryGeneration)
	case "peer-reset":
		p.mu.Lock()
		p.resetLocked()
		if step.ReuseKeys {
			p.tombstones = map[string]tombstone{}
			p.tombstoneOrder = nil
		}
		p.mu.Unlock()
		return nil
	case "ue-modify-request":
		return p.ueModifyRequest(ctx, ue)
	case "ue-modify-complete":
		return p.ueModifyComplete(ctx, ue)
	case "ue-modify-n2-response":
		return p.ueModifyN2Response(ctx, ue)
	case "await-modify-command":
		return p.awaitModifyCommand(ctx, ue)
	case "await-control":
		return p.AwaitControl(ctx)
	case "notify-failure":
		status, err := p.SendFailureNotification(ctx, ue.SUPI, ue.PDUSessionID)
		if err != nil {
			return err
		}
		if status < 200 || status >= 300 {
			return fmt.Errorf("%w: failure notification returned %d", ErrTransport, status)
		}
		return nil
	case "expect-no-n1n2":
		_, err := p.WaitForN1N2(ctx, ue.SUPI, ue.PDUSessionID, remainingTimeout(ctx))
		if err == nil {
			return fmt.Errorf("%w: unexpected N1N2 callback", ErrConflict)
		}
		if errors.Is(err, ErrTimeout) {
			return nil // timeout is the expected outcome
		}
		return err
	default:
		return fmt.Errorf("%w: unsupported step %q", ErrInvalidInput, step.Action)
	}
}

func remainingTimeout(ctx context.Context) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		d := time.Until(dl)
		if d > 0 {
			return d
		}
	}
	return time.Millisecond
}

func (p *Peer) buildN1(ue UEScenario) ([]byte, error) {
	pst, err := ParsePDUSessionType(ue.NAS.PDUSessionType)
	if err != nil {
		return nil, err
	}
	epco, err := nas5gsmEPCO(ue.NAS.EPCO)
	if err != nil {
		return nil, err
	}
	return codecadapter.EncodeEstablishmentRequest(codecadapter.EstablishmentRequest{
		PduSessionID:   ue.PDUSessionID,
		PTI:            ue.NAS.PTI,
		PduSessionType: pst,
		SSCMode:        ue.NAS.SSCMode,
		EPCO:           epco,
	})
}

func (p *Peer) createJSON(s Scenario, ue UEScenario) map[string]any {
	plmn := map[string]any{"mcc": "999", "mnc": "70"}
	return map[string]any{
		"supi":           ue.SUPI,
		"pduSessionId":   ue.PDUSessionID,
		"dnn":            ue.DNN,
		"sNssai":         map[string]any{"sst": ue.SNSSAI.SST, "sd": ue.SNSSAI.SD},
		"servingNfId":    "mock-amf-" + s.Label(),
		"guami":          map[string]any{"plmnId": plmn, "amfId": "010203"},
		"servingNetwork": plmn,
		"anType":         "3GPP_ACCESS",
		"ratType":        "NR",
		"requestType":    "INITIAL_REQUEST",
		"smContextStatusUri": strings.TrimRight(p.cfg.AMFApiRoot, "/") + "/namf-callback/v1/" +
			url.PathEscape(ue.SUPI) + "/sm-context-status/" + fmt.Sprint(ue.PDUSessionID),
		"ueLocation": map[string]any{
			"nrLocation": map[string]any{
				"tai":  map[string]any{"plmnId": plmn, "tac": "000001"},
				"ncgi": map[string]any{"plmnId": plmn, "nrCellId": "000000001"},
			},
		},
		"n1SmMsg": map[string]any{"contentId": contentID5GNAS},
	}
}

// Binary Content-IDs follow the pinned OpenAMSM/Open5GS SBI constants so the
// wire shape matches a real AMF.
const (
	contentID5GNAS = "5gnas-sm"
	contentIDNGAP  = "ngap-sm"
)

// ranTeid returns the scenario RAN TEID or a deterministic session-distinct
// value derived from the run identity.
func ranTeid(runID string, ue UEScenario) uint32 {
	if ue.RAN.N3Teid != 0 {
		return ue.RAN.N3Teid
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|ran-n3-teid", runID, ue.SUPI, ue.PDUSessionID)))
	v := binary.BigEndian.Uint32(sum[:4])
	if v == 0 {
		v = 1
	}
	return v
}

func (p *Peer) createSMContext(ctx context.Context, s Scenario, ue UEScenario) error {
	n1, err := p.buildN1(ue)
	if err != nil {
		return err
	}
	// Verify the encoded request decodes back to the scenario semantics before
	// spending it on a real SMF. The projection-only outcome is recorded, not
	// upgraded: a request carrying ePCO decodes as NOT_QUALIFIED because the
	// shared facade does not project that IE.
	decoded, n1Outcome, err := codecadapter.DecodeEstablishmentRequest(n1)
	if err != nil {
		return fmt.Errorf("%w: generated N1 does not decode: %v", ErrInvalidInput, err)
	}
	if decoded.PduSessionID != ue.PDUSessionID || decoded.PTI != ue.NAS.PTI {
		return fmt.Errorf("%w: generated N1 PSI/PTI mismatch", ErrInvalidInput)
	}
	root, err := json.Marshal(p.createJSON(s, ue))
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
	// Fence the Create before it is sent: only an in-flight Create may buffer a
	// callback that arrives before the SM Context is bound.
	if _, err := p.BeginCreate(ue.SUPI, ue.PDUSessionID); err != nil {
		return err
	}
	target := strings.TrimRight(p.cfg.NsmfApiRoot, "/") + "/nsmf-pdusession/v1/sm-contexts"
	status, header, respBody, err := p.doHTTP(ctx, http.MethodPost, target, ct, body)
	if err != nil {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return fmt.Errorf("%w: CreateSMContext returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	location := header.Get("Location")
	if location == "" {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return fmt.Errorf("%w: CreateSMContext returned %d without Location", ErrTransport, status)
	}
	base, err := url.Parse(target)
	if err != nil {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return err
	}
	loc, err := url.Parse(location)
	if err != nil {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return fmt.Errorf("%w: invalid Location %q: %v", ErrTransport, location, err)
	}
	loc = base.ResolveReference(loc)
	if loc.Path == "" || loc.Path == "/" {
		p.AbortCreate(ue.SUPI, ue.PDUSessionID)
		return fmt.Errorf("%w: Location %q has no SM Context path", ErrTransport, location)
	}
	if _, err := p.BindCreate(s.Label(), ue.SUPI, ue.PDUSessionID, status, loc.String(), map[string]any{
		// Retain the exact Create request this peer sent, mirroring the update
		// ledger, so the acceptance artifact can pin the Nsmf Create instead of
		// reconstructing it from the scenario.
		"createRequestDigest":  sha256Hex(body),
		"createRequestHex":     hex.EncodeToString(body),
		"createRequestBytes":   len(body),
		"createContentType":    ct,
		"createTargetUri":      target,
		"createN1Digest":       sha256Hex(n1),
		"createN1Bytes":        len(n1),
		"createN1Codec":        n1Outcome.Detail(),
		"createRoutingProfile": p.cfg.Routing,
	}); err != nil {
		return err
	}
	if err := p.attachCreateBodyN1N2(header.Get("Content-Type"), respBody, ue); err != nil {
		return err
	}
	return nil
}

// attachCreateBodyN1N2 consumes the N1/N2 information a native SMF returns in
// the CreateSMContext response body. A NW-Agent facade in Scheme C returns a
// Location and delivers N1/N2 through Namf instead, so a body without N1/N2 is
// left to the existing transfer path.
func (p *Peer) attachCreateBodyN1N2(contentType string, body []byte, ue UEScenario) error {
	if len(body) == 0 {
		return nil
	}
	mt, _, err := mediaType(contentType)
	if err != nil || mt != multipartMixed {
		return nil
	}
	parts, err := ParseMultipartRelated(contentType, body, p.cfg.MaxBodyBytes)
	if err != nil {
		return fmt.Errorf("%w: Create response multipart: %v", ErrCorrelation, err)
	}
	var root map[string]any
	byID := map[string][]byte{}
	for _, part := range parts {
		if isJSONMediaType(part.ContentType) {
			if err := json.Unmarshal(part.Data, &root); err != nil {
				return fmt.Errorf("%w: Create response JSON: %v", ErrCorrelation, err)
			}
		}
		if part.ContentID != "" {
			byID[part.ContentID] = part.Data
		}
	}
	if root == nil {
		return nil
	}
	n1Ref, _ := root["n1SmMsg"].(map[string]any)
	n1ID, _ := n1Ref["contentId"].(string)
	n2Type, _ := root["n2SmInfoType"].(string)
	n2Ref, _ := root["n2SmInfo"].(map[string]any)
	n2ID, _ := n2Ref["contentId"].(string)
	if n1ID == "" || n2ID == "" || n2Type == "" {
		return nil
	}
	n1, n2 := byID[n1ID], byID[n2ID]
	if len(n1) == 0 || len(n2) == 0 {
		return fmt.Errorf("%w: Create response references missing parts n1=%q n2=%q", ErrCorrelation, n1ID, n2ID)
	}
	if n2Type != ngapIeTypeSetupRequest {
		return fmt.Errorf("%w: Create response n2SmInfoType %q, want %s", ErrCorrelation, n2Type, ngapIeTypeSetupRequest)
	}
	decoded, n2Outcome, err := codecadapter.DecodeSetupRequest(n2)
	if err != nil {
		return fmt.Errorf("%w: Create response N2 setup request: %v", ErrCorrelation, err)
	}
	if !sameQFISet(decoded.QosFlowIDs, ue.RAN.QosFlowIDs) {
		return fmt.Errorf("%w: Create N2 QFIs %v do not match scenario %v",
			ErrCorrelation, decoded.QosFlowIDs, ue.RAN.QosFlowIDs)
	}
	return p.AttachCreateN1N2(ue.SUPI, ue.PDUSessionID, N1N2Event{
		ReceivedAt: p.now(),
		NGAPIEType: n2Type,
		ContentID:  n2ID,
		N1Digest:   sha256Hex(n1),
		N2Digest:   sha256Hex(n2),
		UPFAddress: decoded.UPFAddress.String(),
		UPFTeid:    decoded.UPFTeid,
		QosFlowIDs: decoded.QosFlowIDs,
	}, map[string]any{
		"source":            "create_response",
		"n1Bytes":           len(n1),
		"n2Bytes":           len(n2),
		"n2Codec":           n2Outcome.Detail(),
		"createContentType": contentType,
	})
}

func (p *Peer) effectiveURL(logical string) (string, error) {
	if p.cfg.Routing == RoutingLocationFollow {
		return logical, nil
	}
	lu, err := url.Parse(logical)
	if err != nil {
		return "", err
	}
	base, err := url.Parse(p.cfg.NsmfApiRoot)
	if err != nil {
		return "", err
	}
	lu.Scheme = base.Scheme
	lu.Host = base.Host
	return lu.String(), nil
}

func (p *Peer) updateSetupResponse(ctx context.Context, _ Scenario, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	setup := sess.SetupN1N2
	if setup == nil {
		return fmt.Errorf("%w: no establish N1N2 transfer is pinned for %s/%d",
			ErrNotFound, ue.SUPI, ue.PDUSessionID)
	}
	if setup.Disposition != dispositionConsumed {
		return fmt.Errorf("%w: setup N1N2 disposition is %s; a setup response needs %s",
			ErrCorrelation, setup.Disposition, dispositionConsumed)
	}
	if sess.State != stateN1N2Received {
		return fmt.Errorf("%w: session %s is in state %s, not %s",
			ErrConflict, sess.Key, sess.State, stateN1N2Received)
	}
	teid := ranTeid(sess.ScenarioLabel, ue)
	if !sameQFISet(setup.QosFlowIDs, ue.RAN.QosFlowIDs) {
		return fmt.Errorf("%w: incoming N2 QFIs %v do not match scenario %v",
			ErrCorrelation, setup.QosFlowIDs, ue.RAN.QosFlowIDs)
	}
	n2, err := codecadapter.EncodeSetupResponse(codecadapter.N2SetupResponse{
		RANAddress: net.ParseIP(ue.RAN.N3Address),
		RANTeid:    teid,
		QosFlowIDs: ue.RAN.QosFlowIDs,
	})
	if err != nil {
		return err
	}
	eff, err := p.effectiveURL(sess.LogicalURI)
	if err != nil {
		return err
	}
	updateURL := strings.TrimRight(eff, "/") + "/modify"
	p.SetEffectiveURI(ue.SUPI, ue.PDUSessionID, updateURL)
	updateBody := map[string]any{
		"n2SmInfoType": "PDU_RES_SETUP_RSP",
		"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
	}
	root, err := json.Marshal(updateBody)
	if err != nil {
		return err
	}
	parts := []Part{{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2}}
	ct, body, err := BuildMultipartRelated(append([]Part{{ContentID: "root", ContentType: mimeJSON, Data: root}}, parts...))
	if err != nil {
		return err
	}
	status, _, respBody, requestID, err := p.sendPreparedUpdate(ctx, sess,
		"update-setup-response", updateURL, ct, root, parts, body, updateSendOptions{})
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return fmt.Errorf("%w: UpdateSMContext returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	// Retain the exact bytes this peer sent for the N2 setup response, and the
	// multipart body they travelled in, so the acceptance artifact can pin the
	// consumed transfer to a digest instead of a reconstruction.
	p.MarkUpdate(ue.SUPI, ue.PDUSessionID, status, map[string]any{
		"n2SetupResponseDigest":  sha256Hex(n2),
		"n2SetupResponseHex":     hex.EncodeToString(n2),
		"n2SetupResponseBytes":   len(n2),
		"ranN3Address":           ue.RAN.N3Address,
		"ranN3Teid":              teid,
		"qosFlowIds":             ue.RAN.QosFlowIDs,
		"updateBodyDigest":       sha256Hex(body),
		"updateContentType":      ct,
		"updateSmContextRequest": "PDU_RES_SETUP_RSP",
		"externalRequestId":      requestID,
	})
	return nil
}

// releaseContentType is the TS 29.502 media type for a ReleaseSMContext request
// without binary parts. SmContextReleaseData has no required member, so the
// empty object is a complete representation of an AMF-initiated release.
const (
	releaseContentType = "application/json"
	releaseEmptyBody   = "{}"
)

// updateModifyResponse answers an SMF-initiated N2 PDU Session Resource Modify
// Request with a Modify Response carrying a new RAN downlink tunnel. The peer
// only runs this after await-n2-modify consumed the exact MOD_REQ transfer.
func (p *Peer) updateModifyResponse(ctx context.Context, _ Scenario, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	if sess.N1N2 == nil || sess.N1N2.NGAPIEType != ngapIeTypeModifyRequest {
		return fmt.Errorf("%w: no N2 Modify Request is pending for %s", ErrNotFound, sess.Key)
	}
	if sess.N1N2.Disposition != dispositionConsumed {
		return fmt.Errorf("%w: Modify Request disposition is %s", ErrCorrelation,
			sess.N1N2.Disposition)
	}
	if !sess.N1N2Delivered {
		return fmt.Errorf("%w: Modify Request has not been consumed by the scenario",
			ErrConflict)
	}
	if sess.State != stateN1N2Received {
		return fmt.Errorf("%w: session %s is in state %s, not %s",
			ErrConflict, sess.Key, sess.State, stateN1N2Received)
	}
	/*
	 * Answer the exact QFI set carried by the Modify Request. The initial
	 * Setup Request only covers the flows known at that point; a dedicated
	 * GBR flow added by the Owner afterwards arrives as its own Modify Request
	 * and must be accepted by its own response.
	 */
	acceptedQFI := sess.N1N2.QosFlowIDs
	if len(acceptedQFI) == 0 {
		/* The narrow decoder does not project the QoS-flow list; for the D5
		 * single-flow scenario the configured RAN set is the accepted set. */
		acceptedQFI = ue.RAN.QosFlowIDs
	}
	dlAddress := net.ParseIP(ue.RAN.N3Address)
	if dlAddress == nil {
		return fmt.Errorf("%w: scenario RAN N3 address is invalid", ErrInvalidInput)
	}
	dlTeid := ue.RAN.N3Teid + 1
	if dlTeid == 0 {
		dlTeid = 1
	}
	n2, err := codecadapter.EncodeModifyResponse(codecadapter.N2ModifyResponse{
		DLAddress:  dlAddress,
		DLTeid:     dlTeid,
		QosFlowIDs: acceptedQFI,
	})
	if err != nil {
		return err
	}
	eff, err := p.effectiveURL(sess.LogicalURI)
	if err != nil {
		return err
	}
	updateURL := strings.TrimRight(eff, "/") + "/modify"
	p.SetEffectiveURI(ue.SUPI, ue.PDUSessionID, updateURL)
	updateBody := map[string]any{
		"n2SmInfoType": "PDU_RES_MOD_RSP",
		"n2SmInfo":     map[string]any{"contentId": contentIDNGAP},
	}
	root, err := json.Marshal(updateBody)
	if err != nil {
		return err
	}
	parts := []Part{{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2}}
	ct, body, err := BuildMultipartRelated(append([]Part{{ContentID: "root", ContentType: mimeJSON, Data: root}}, parts...))
	if err != nil {
		return err
	}
	status, _, respBody, requestID, err := p.sendPreparedUpdate(ctx, sess,
		"update-modify-response", updateURL, ct, root, parts, body, updateSendOptions{})
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return fmt.Errorf("%w: UpdateSMContext returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkUpdate(ue.SUPI, ue.PDUSessionID, status, map[string]any{
		"n2ModifyResponseDigest": sha256Hex(n2),
		"n2ModifyResponseBytes":  len(n2),
		"ranN3Address":           ue.RAN.N3Address,
		"ranN3Teid":              dlTeid,
		"qosFlowIds":             acceptedQFI,
		"updateSmContextRequest": "PDU_RES_MOD_RSP",
		"externalRequestId":      requestID,
	})
	return nil
}

func (p *Peer) releaseSMContext(ctx context.Context, _ Scenario, ue UEScenario) error {
	sess, ok := p.Session(ue.SUPI, ue.PDUSessionID)
	if !ok {
		return fmt.Errorf("%w: session not bound", ErrNotFound)
	}
	// A released session is terminal. Replaying the Release would send a second
	// request for an SM Context the SMF already deleted; the peer must report
	// the conflict instead of inventing a successful second release.
	if p.isTerminalState(sess.State) {
		return fmt.Errorf("%w: session %s is already %s; the release is not replayed",
			ErrConflict, sess.Key, sess.State)
	}
	if p.isUEReleaseInProgress(sess.State) {
		return fmt.Errorf("%w: session %s has a UE-requested release in progress (%s); a network release cannot be layered on it",
			ErrConflict, sess.Key, sess.State)
	}
	eff, err := p.effectiveURL(sess.LogicalURI)
	if err != nil {
		return err
	}
	releaseURL := strings.TrimRight(eff, "/") + "/release"
	p.SetEffectiveURI(ue.SUPI, ue.PDUSessionID, releaseURL)
	body := []byte(releaseEmptyBody)
	status, _, respBody, err := p.doHTTP(ctx, http.MethodPost, releaseURL, releaseContentType, body)
	if err != nil {
		// A transport failure or timeout does not prove the SMF left the session
		// established, but it also proves no release result was acknowledged.
		// Keep the session usable for a deliberate retry and record why.
		p.record(Event{Type: "nsmf.release.failed", SUPI: ue.SUPI, PSI: ue.PDUSessionID, Detail: map[string]any{
			"effectiveRequestUri": releaseURL,
			"error":               err.Error(),
		}})
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		p.record(Event{Type: "nsmf.release.rejected", SUPI: ue.SUPI, PSI: ue.PDUSessionID, Detail: map[string]any{
			"effectiveRequestUri": releaseURL,
			"status":              status,
			"problem":             problemDetail(respBody),
		}})
		return fmt.Errorf("%w: ReleaseSMContext returned %d: %s", ErrTransport, status, problemDetail(respBody))
	}
	p.MarkRelease(ue.SUPI, ue.PDUSessionID, status, map[string]any{
		"releaseRequestUri":     releaseURL,
		"releaseRequestDigest":  sha256Hex(body),
		"releaseRequestBytes":   len(body),
		"releaseContentType":    releaseContentType,
		"releaseResponseBytes":  len(respBody),
		"releaseResponseDigest": sha256Hex(respBody),
		"releaseResponseHex":    hex.EncodeToString(respBody),
	})
	return nil
}

func (p *Peer) rejectN1N2(ctx context.Context, ue UEScenario) error {
	status, err := p.SendFailureNotification(ctx, ue.SUPI, ue.PDUSessionID)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%w: failure notification returned %d", ErrTransport, status)
	}
	return nil
}

// applySBIHeaders sets the TS 29.500 headers this peer owes every SBI peer.
// User-Agent is unconditional (the SCP needs it to attribute an indirect
// request to the AMF NF type); 3gpp-Sbi-Target-ApiRoot is added only for the
// Nsmf facade when the operator configured an indirect target, because that is
// the request the SCP must forward to the facade instead of discovering an NF.
func (p *Peer) applySBIHeaders(req *http.Request, facade bool) {
	req.Header.Set("User-Agent", p.cfg.UserAgent)
	if facade && p.cfg.SBITargetAPIRoot != "" {
		req.Header.Set(sbiTargetAPIRootHeader, p.cfg.SBITargetAPIRoot)
	}
}

func (p *Peer) doHTTP(ctx context.Context, method, target, contentType string, body []byte) (int, http.Header, []byte, error) {
	return p.doHTTPWithHeaders(ctx, method, target, contentType, body, nil)
}

// doHTTPWithHeaders is doHTTP plus caller-supplied SBI headers. The private
// X-CA-Request-Id is the only such header this peer sets; it is test-peer
// protocol identity, not a Host Run identity.
func (p *Peer) doHTTPWithHeaders(ctx context.Context, method, target, contentType string, body []byte, extra http.Header) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(string(body)))
	if err != nil {
		return 0, nil, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	for name, values := range extra {
		req.Header[name] = append([]string(nil), values...)
	}
	p.applySBIHeaders(req, true)
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("%w: %v", ErrTransport, err)
	}
	if err := requireHTTP2(resp); err != nil {
		resp.Body.Close()
		return 0, nil, nil, err
	}
	respBody, err := readBounded(resp, p.cfg.MaxBodyBytes)
	return resp.StatusCode, resp.Header, respBody, err
}

func problemDetail(body []byte) string {
	var pd struct {
		Cause  string `json:"cause"`
		Detail string `json:"detail"`
		Title  string `json:"title"`
	}
	if err := json.Unmarshal(body, &pd); err == nil && (pd.Cause != "" || pd.Detail != "") {
		return strings.TrimSpace(pd.Cause + ": " + pd.Detail)
	}
	if len(body) > 256 {
		body = body[:256]
	}
	return string(body)
}

func decodeHex(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	s = strings.TrimPrefix(s, "0x")
	return hex.DecodeString(s)
}

func sameQFISet(a, b []uint8) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[uint8]int, len(a))
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		counts[v]--
		if counts[v] < 0 {
			return false
		}
	}
	return true
}
