package mockamf

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

// Issue #105 (SR-019 AC-019-02, SR-019 v0.2.15) fixes the joint N1/N2
// continuation, the private X-CA-Request-Id retry matrix and the
// generation/identity separation fixtures. The fixture set is pinned to the
// source SHA below; the tests are component evidence only. They do not run a
// real NF or claim AC-019-03.
const (
	issue105FixtureDir   = "testdata/issue-105"
	issue105SourceRepo   = "odango-chan/env-5gc-sim"
	issue105SourceSHA    = "6ba1dc47049013e19d93222fb308ffead7eb4c0e"
	issue105SourceTree   = "18bd61763ae20080d7f7f4c7334f5ea5d752639b"
	issue105NextSHA      = "93f1389e7c5968cd30e8a74137207094864ecca0"
	issue105SRVersion    = "0.2.15"
	issue105F06Version   = "0.3.1"
	issue105OwnerRef     = "env-openamsm:artifacts/acceptance/20261122-scheme-c-ue-release/normal/run-manifest.json#ownerOutcome"
	issue105MultipartCT  = `multipart/related; type="application/json"; boundary=issue105boundary`
	issue105N1ContentID  = "5gnas-sm"
	issue105N2ContentID  = "ngap-sm"
	issue105RequestKeyUC = "update-setup-response"
)

func issue105Fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(issue105FixtureDir, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func runIssue105Scenario(t *testing.T, sc Scenario, identityAware bool) (*Peer, *fakeSMF, *RunResult) {
	t.Helper()
	smf := newFakeSMF(t)
	smf.identityAware = identityAware
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	t.Cleanup(closeSMF)
	p, peerURL, closePeer := startPeerForTest(t, Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	})
	t.Cleanup(closePeer)
	smf.peerURL = peerURL
	smf.selfURL = smfURL
	res, err := p.RunScenario(t.Context(), sc)
	if err != nil {
		t.Fatalf("RunScenario: %v\nresult=%+v", err, res)
	}
	return p, smf, res
}

// TestIssue105JointN1N2ContinuationUsesOneUpdate proves item 1: the N1 0xD4
// Release Complete and the N2 PDU_RES_REL_RSP are carried by ONE UpdateSMContext
// request with both Content-IDs and both discriminators intact.
func TestIssue105JointN1N2ContinuationUsesOneUpdate(t *testing.T) {
	var expected struct {
		RequestKey string `json:"requestKey"`
		N1         struct {
			Slot        string `json:"slot"`
			ContentID   string `json:"contentId"`
			MediaType   string `json:"mediaType"`
			MessageType string `json:"messageType"`
		} `json:"n1"`
		N2 struct {
			Slot         string `json:"slot"`
			ContentID    string `json:"contentId"`
			MediaType    string `json:"mediaType"`
			N2SmInfoType string `json:"n2SmInfoType"`
		} `json:"n2"`
		SingleRequest bool `json:"singleRequest"`
	}
	if err := json.Unmarshal(issue105Fixture(t, "joint-release-continuation.json"), &expected); err != nil {
		t.Fatalf("decode joint fixture: %v", err)
	}
	if !expected.SingleRequest || expected.RequestKey != "ue-release-confirmations" ||
		expected.N1.MessageType != "0xD4" || expected.N2.N2SmInfoType != "PDU_RES_REL_RSP" ||
		expected.N1.ContentID != issue105N1ContentID || expected.N2.ContentID != issue105N2ContentID {
		t.Fatalf("joint fixture expectation drifted: %+v", expected)
	}

	sc := baseScenario()
	sc.OwnerEvidenceRef = issue105OwnerRef
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "ue-release-confirmations", UE: 0})
	p, smf, res := runIssue105Scenario(t, sc, false)

	smf.mu.Lock()
	joint := smf.ueReleaseJoint
	separateComplete := smf.ueReleaseComplete
	separateN2 := smf.ueReleaseN2
	n1 := append([]byte(nil), smf.ueReleaseJointN1...)
	n2 := append([]byte(nil), smf.ueReleaseJointN2...)
	n1CID, n2CID := smf.ueReleaseJointN1CID, smf.ueReleaseJointN2CID
	wireRequestID := smf.ueReleaseJointRequestID
	smf.mu.Unlock()
	if joint != 1 {
		t.Fatalf("joint continuation requests = %d, want 1", joint)
	}
	if separateComplete != 0 || separateN2 != 0 {
		t.Fatalf("joint continuation was split: complete=%d n2=%d", separateComplete, separateN2)
	}
	if n1CID != expected.N1.ContentID || n2CID != expected.N2.ContentID {
		t.Fatalf("wire Content-IDs = %q/%q, want %q/%q", n1CID, n2CID, expected.N1.ContentID, expected.N2.ContentID)
	}
	if !bytes.Equal(n1, []byte{0x2e, 1, 1, 0xd4}) {
		t.Fatalf("joint N1 = %x, want 2e 01 01 d4", n1)
	}
	if !bytes.Equal(n2, n2transfer.EncodeReleaseResponseTransfer()) {
		t.Fatalf("joint N2 = %x", n2)
	}

	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("session missing")
	}
	if sess.State != stateReleased || sess.N1ReleaseCompleteStatus != http.StatusNoContent ||
		sess.N2ReleaseResponseStatus != http.StatusNoContent {
		t.Fatalf("session = %+v", sess)
	}
	if sess.Continuation == nil {
		t.Fatal("joint continuation record missing")
	}
	c := sess.Continuation
	if c.RequestID == "" || c.RequestID != wireRequestID {
		t.Fatalf("continuation request id = %q, wire = %q", c.RequestID, wireRequestID)
	}
	if c.N1ContentID != expected.N1.ContentID || c.N2ContentID != expected.N2.ContentID ||
		c.N1MessageType != expected.N1.MessageType || c.N2SmInfoType != expected.N2.N2SmInfoType {
		t.Fatalf("continuation slots/discriminators = %+v", c)
	}
	if c.N1Digest != sha256Hex(n1) || c.N2Digest != sha256Hex(n2) {
		t.Fatalf("continuation digests = %q/%q", c.N1Digest, c.N2Digest)
	}
	if c.PeerLocalGeneration != sess.Generation {
		t.Fatalf("continuation generation = %d, session = %d", c.PeerLocalGeneration, sess.Generation)
	}

	var jointRecords []ProtocolRequestRecord
	for _, rec := range res.ProtocolRequests {
		if rec.RequestKey == expected.RequestKey {
			jointRecords = append(jointRecords, rec)
		}
	}
	if len(jointRecords) != 1 {
		t.Fatalf("joint request records = %d, want 1", len(jointRecords))
	}
	rec := jointRecords[0]
	if rec.ExternalRequestID != wireRequestID || rec.N1ContentID != expected.N1.ContentID ||
		rec.N2ContentID != expected.N2.ContentID || rec.N1MessageType != expected.N1.MessageType ||
		rec.N2SmInfoType != expected.N2.N2SmInfoType || rec.ResponseStatus != http.StatusNoContent {
		t.Fatalf("joint protocol record = %+v", rec)
	}
	if rec.OwnerEvidenceRef != issue105OwnerRef {
		t.Fatalf("joint record ownerEvidenceRef = %q", rec.OwnerEvidenceRef)
	}
	if strings.Count(rec.ExternalRequestID, "mock-amf-req-") != 1 {
		t.Fatalf("request id %q is not the peer-local private id", rec.ExternalRequestID)
	}
}

// TestIssue105RequestIdentityRetryMatrix proves item 2: retry reuses the same
// private request id and body with no second side effect; the same id with a
// different body is rejected as a conflict; the same body with a new id is a
// new logical request. The fake SMF applies the Host deduplication contract.
func TestIssue105RequestIdentityRetryMatrix(t *testing.T) {
	cases := []struct {
		mode            string
		wantOutcome     string
		wantStatus      int
		wantDeduped     int
		wantConflicts   int
		wantApplied     int
		wantSameID      bool
		wantSameBody    bool
		wantReusedField bool
	}{
		{"retry", updateOutcomeRetryReplayed, http.StatusOK, 1, 0, 1, true, true, true},
		{"conflict", updateOutcomeSameIDBodyConflict, http.StatusConflict, 0, 1, 1, true, false, true},
		{"new", updateOutcomeNewLogicalRequest, http.StatusOK, 0, 0, 2, false, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			sc := baseScenario()
			sc.Steps = append(sc.Steps, Step{Action: "resend-update", Request: issue105RequestKeyUC, RetryMode: tc.mode})
			p, smf, res := runIssue105Scenario(t, sc, true)

			var records []ProtocolRequestRecord
			for _, rec := range res.ProtocolRequests {
				if rec.RequestKey == issue105RequestKeyUC {
					records = append(records, rec)
				}
			}
			if len(records) != 2 {
				t.Fatalf("request records = %d, want 2 (original + %s)", len(records), tc.mode)
			}
			first, second := records[0], records[1]
			if first.Outcome != updateOutcomeSent || first.Attempt != 1 || first.ResponseStatus != http.StatusOK {
				t.Fatalf("original record = %+v", first)
			}
			if second.Outcome != tc.wantOutcome || second.ResponseStatus != tc.wantStatus || second.Attempt != 2 {
				t.Fatalf("resend record = %+v", second)
			}
			if (second.ExternalRequestID == first.ExternalRequestID) != tc.wantSameID {
				t.Fatalf("same id = %v, want %v (%q vs %q)", second.ExternalRequestID == first.ExternalRequestID, tc.wantSameID, first.ExternalRequestID, second.ExternalRequestID)
			}
			if (second.BodyDigest == first.BodyDigest) != tc.wantSameBody {
				t.Fatalf("same body = %v, want %v (%s vs %s)", second.BodyDigest == first.BodyDigest, tc.wantSameBody, first.BodyDigest, second.BodyDigest)
			}
			if second.ReusedRequestID != tc.wantReusedField {
				t.Fatalf("reusedRequestId = %v, want %v", second.ReusedRequestID, tc.wantReusedField)
			}
			if second.ExternalRequestID == "" || first.ExternalRequestID == "" {
				t.Fatal("empty private request id")
			}

			smf.mu.Lock()
			requestIDs := append([]string(nil), smf.identityRequestIDs...)
			digests := append([]string(nil), smf.identityBodyDigests...)
			deduped, conflicts, applied := smf.identityDeduped, smf.identityConflicts, smf.updates
			smf.mu.Unlock()
			if len(requestIDs) != 2 || len(digests) != 2 {
				t.Fatalf("provider saw %d request ids / %d digests, want 2/2", len(requestIDs), len(digests))
			}
			if deduped != tc.wantDeduped || conflicts != tc.wantConflicts || applied != tc.wantApplied {
				t.Fatalf("provider deduped/conflicts/applied = %d/%d/%d, want %d/%d/%d",
					deduped, conflicts, applied, tc.wantDeduped, tc.wantConflicts, tc.wantApplied)
			}
			if (digests[0] == digests[1]) != tc.wantSameBody {
				t.Fatalf("provider body digests equal = %v, want %v", digests[0] == digests[1], tc.wantSameBody)
			}

			sess, ok := p.Session(testSUPI, 1)
			if !ok {
				t.Fatal("session missing")
			}
			if sess.UpdateRequestCount != 2 {
				t.Fatalf("peer update request count = %d, want 2", sess.UpdateRequestCount)
			}
		})
	}
}

// TestIssue105LateReleaseCompleteFromOldGenerationIsFenced proves item 3: an
// N1 0xD4 retained from peer-local generation 0 cannot reach the new Run's
// generation 1, and peer-local generation is not an Owner releaseGeneration.
func TestIssue105LateReleaseCompleteFromOldGenerationIsFenced(t *testing.T) {
	sc := baseScenario()
	sc.Steps = append(sc.Steps,
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "ue-release-complete", UE: 0},
		Step{Action: "peer-reset", ReuseKeys: true},
		Step{Action: "create", UE: 0},
		Step{Action: "await-n1n2", UE: 0},
		Step{Action: "update-setup-response", UE: 0},
		Step{Action: "ue-release-request", UE: 0},
		Step{Action: "resend-update", UE: 0, Request: "ue-release-complete", RetryMode: "stale", RetryGeneration: 0},
	)
	p, smf, res := runIssue105Scenario(t, sc, false)

	if got := p.currentGeneration(); got != 3 {
		t.Fatalf("peer generation = %d, want 3 (two Creates plus one reset)", got)
	}
	sess, ok := p.Session(testSUPI, 1)
	if !ok {
		t.Fatal("new-generation session missing")
	}
	if sess.Generation != 3 {
		t.Fatalf("new session generation = %d, want 3", sess.Generation)
	}
	if sess.State != stateReleaseCommandReceived {
		t.Fatalf("new generation session state = %s, want %s (late 0xD4 must not release it)",
			sess.State, stateReleaseCommandReceived)
	}
	smf.mu.Lock()
	complete, request, joint := smf.ueReleaseComplete, smf.ueReleaseRequest, smf.ueReleaseJoint
	smf.mu.Unlock()
	if complete != 1 || request != 2 || joint != 0 {
		t.Fatalf("provider complete/request/joint = %d/%d/%d; old 0xD4 was re-sent", complete, request, joint)
	}

	var fenced []ProtocolRequestRecord
	for _, rec := range res.ProtocolRequests {
		if rec.RequestKey == "ue-release-complete" {
			fenced = append(fenced, rec)
		}
	}
	if len(fenced) != 2 {
		t.Fatalf("release-complete ledger records = %d, want original generation 0 and fenced replay", len(fenced))
	}
	if fenced[0].PeerLocalGeneration != 1 || fenced[1].PeerLocalGeneration != 1 {
		t.Fatalf("release-complete generations = %d/%d, want the retired generation 1",
			fenced[0].PeerLocalGeneration, fenced[1].PeerLocalGeneration)
	}
	last := fenced[1]
	if last.Outcome != updateOutcomeStaleGenerationFenced || last.ResponseStatus != 0 || last.Attempt != 2 {
		t.Fatalf("fenced record = %+v", last)
	}
	if last.ExternalRequestID == "" {
		t.Fatal("fenced record lost the original request id")
	}

	foundEvent := false
	for _, ev := range res.Events {
		if ev.Type == "nsmf.update.stale_generation_fenced" {
			foundEvent = true
			if ev.Detail["oldPeerLocalGeneration"] != float64(1) && ev.Detail["oldPeerLocalGeneration"] != uint64(1) {
				t.Fatalf("stale event old generation = %v", ev.Detail["oldPeerLocalGeneration"])
			}
			if ev.Detail["newPeerLocalGeneration"] != float64(3) && ev.Detail["newPeerLocalGeneration"] != uint64(3) {
				t.Fatalf("stale event new generation = %v", ev.Detail["newPeerLocalGeneration"])
			}
			if sent, _ := ev.Detail["sent"].(bool); sent {
				t.Fatal("stale generation event says the request was sent")
			}
		}
	}
	if !foundEvent {
		t.Fatal("missing nsmf.update.stale_generation_fenced event")
	}
}

// TestIssue105UpdateEnvelopeFailClosed proves item 4: missing/unknown/conflicting
// discriminators, truncated N1, Content-ID mismatch, duplicate Content-ID,
// unsupported media types and n2SmInfoExt1 all fail closed.
func TestIssue105UpdateEnvelopeFailClosed(t *testing.T) {
	validN1 := func(mt byte) []byte { return []byte{0x2e, 1, 1, mt} }
	n1 := func(mt byte) Part {
		return Part{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: validN1(mt)}
	}
	n2 := func() Part { return Part{ContentID: issue105N2ContentID, ContentType: mimeNGAP, Data: []byte{0x00}} }

	root := func(n1Ref, n2Type string) map[string]any {
		m := map[string]any{}
		if n1Ref != "" {
			m["n1SmMsg"] = map[string]any{"contentId": n1Ref}
		}
		if n2Type != "" {
			m["n2SmInfo"] = map[string]any{"contentId": issue105N2ContentID}
			m["n2SmInfoType"] = n2Type
		}
		return m
	}

	cases := []struct {
		name    string
		root    map[string]any
		parts   []Part
		wantErr bool
	}{
		{"joint D4 + N2 response allowed", root(issue105N1ContentID, "PDU_RES_REL_RSP"), []Part{n1(0xd4), n2()}, false},
		{"new operation D1 allowed", root(issue105N1ContentID, ""), []Part{n1(0xd1)}, false},
		{"N2-only continuation allowed", root("", "PDU_RES_SETUP_RSP"), []Part{n2()}, false},
		{"missing discriminator", map[string]any{}, nil, true},
		{"unknown N1 type", root(issue105N1ContentID, ""), []Part{n1(0xaa)}, true},
		{"unknown N2 type", root("", "PDU_RES_REL_CMD"), []Part{n2()}, true},
		{"conflicting new op and continuation", root(issue105N1ContentID, "PDU_RES_REL_RSP"), []Part{n1(0xc9), n2()}, true},
		{"truncated N1", root(issue105N1ContentID, ""), []Part{{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: []byte{0x2e, 1, 1}}}, true},
		{"N1 Content-ID mismatch", root("n1-other", ""), []Part{n1(0xd4)}, true},
		{"duplicate Content-ID", root(issue105N1ContentID, ""), []Part{n1(0xd4), n1(0xd4)}, true},
		{"N1 wrong media type", root(issue105N1ContentID, ""), []Part{{ContentID: issue105N1ContentID, ContentType: mimeNGAP, Data: validN1(0xd4)}}, true},
		{"N2 wrong media type", root("", "PDU_RES_REL_RSP"), []Part{{ContentID: issue105N2ContentID, ContentType: mime5GNAS, Data: []byte{0x00}}}, true},
		{"N2 reference missing part", root("", "PDU_RES_REL_RSP"), []Part{}, true},
		{"n2SmInfoType without n2SmInfo", map[string]any{"n2SmInfoType": "PDU_RES_REL_RSP"}, nil, true},
		{"N1 EPD not 5GSM", root(issue105N1ContentID, ""), []Part{{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: []byte{0x7e, 1, 1, 0xd4}}}, true},
		{"N1 PSI zero", root(issue105N1ContentID, ""), []Part{{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: []byte{0x2e, 0, 1, 0xd4}}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUpdateEnvelope(tc.root, tc.parts)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("error %v is not ErrInvalidInput", err)
			}
		})
	}
}

// TestIssue105ScenarioControlValidation proves the test-control switches for
// the retry matrix and reset are rejected when used on the wrong action.
func TestIssue105ScenarioControlValidation(t *testing.T) {
	cases := []struct {
		name    string
		step    Step
		wantErr bool
	}{
		{"valid retry", Step{Action: "resend-update", Request: "update-setup-response", RetryMode: "retry"}, false},
		{"valid stale", Step{Action: "resend-update", Request: "ue-release-complete", RetryMode: "stale", RetryGeneration: 1}, false},
		{"missing request", Step{Action: "resend-update", RetryMode: "retry"}, true},
		{"unknown mode", Step{Action: "resend-update", Request: "x", RetryMode: "replay"}, true},
		{"generation on retry", Step{Action: "resend-update", Request: "x", RetryMode: "retry", RetryGeneration: 1}, true},
		{"reuseKeys on resend", Step{Action: "resend-update", Request: "x", RetryMode: "retry", ReuseKeys: true}, true},
		{"reuseKeys on reset", Step{Action: "peer-reset", ReuseKeys: true}, false},
		{"request on reset", Step{Action: "peer-reset", Request: "x"}, true},
		{"retry fields on create", Step{Action: "create", RetryMode: "retry"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := baseScenario()
			sc.Steps = append(sc.Steps, tc.step)
			err := sc.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

// TestIssue105MalformedMultipartAndFixtures proves the malformed/truncated
// multipart, duplicate Content-ID, fixed joint wire fixture and n2SmInfoExt1
// cases from item 4.
func TestIssue105MalformedMultipartAndFixtures(t *testing.T) {
	t.Run("truncated fixture", func(t *testing.T) {
		if _, err := ParseMultipartRelated(issue105MultipartCT, issue105Fixture(t, "multipart-truncated.bin"), 1<<20); err == nil {
			t.Fatal("truncated multipart was accepted")
		} else if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error %v is not ErrInvalidInput", err)
		}
	})
	t.Run("duplicate Content-ID fixture", func(t *testing.T) {
		if _, err := ParseMultipartRelated(issue105MultipartCT, issue105Fixture(t, "multipart-duplicate-content-id.bin"), 1<<20); err == nil {
			t.Fatal("duplicate Content-ID multipart was accepted")
		} else if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("error %v is not ErrInvalidInput", err)
		}
	})
	t.Run("joint wire fixture preserves both slots", func(t *testing.T) {
		parts, err := ParseMultipartRelated(issue105MultipartCT, issue105Fixture(t, "multipart-joint-continuation.bin"), 1<<20)
		if err != nil {
			t.Fatalf("ParseMultipartRelated: %v", err)
		}
		if len(parts) != 3 {
			t.Fatalf("parts = %d, want root + N1 + N2", len(parts))
		}
		byID := map[string]Part{}
		for _, part := range parts {
			if part.ContentID != "" {
				byID[part.ContentID] = part
			}
		}
		if _, ok := byID[issue105N1ContentID]; !ok {
			t.Fatalf("missing N1 Content-ID %q", issue105N1ContentID)
		}
		if _, ok := byID[issue105N2ContentID]; !ok {
			t.Fatalf("missing N2 Content-ID %q", issue105N2ContentID)
		}
		root := map[string]any{
			"n1SmMsg":      map[string]any{"contentId": issue105N1ContentID},
			"n2SmInfoType": "PDU_RES_REL_RSP",
			"n2SmInfo":     map[string]any{"contentId": issue105N2ContentID},
		}
		if err := validateUpdateEnvelope(root, []Part{byID[issue105N1ContentID], byID[issue105N2ContentID]}); err != nil {
			t.Fatalf("joint fixture failed envelope validation: %v", err)
		}
	})
	t.Run("Content-ID mismatch fixture", func(t *testing.T) {
		var root map[string]any
		if err := json.Unmarshal(issue105Fixture(t, "update-content-id-mismatch.json"), &root); err != nil {
			t.Fatalf("decode mismatch fixture: %v", err)
		}
		parts := []Part{
			{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: []byte{0x2e, 1, 1, 0xd4}},
			{ContentID: issue105N2ContentID, ContentType: mimeNGAP, Data: []byte{0x00}},
		}
		if err := validateUpdateEnvelope(root, parts); err == nil {
			t.Fatal("Content-ID mismatch was accepted")
		}
	})
	t.Run("n2SmInfoExt1 fixture", func(t *testing.T) {
		var root map[string]any
		if err := json.Unmarshal(issue105Fixture(t, "update-n2ext1.json"), &root); err != nil {
			t.Fatalf("decode n2SmInfoExt1 fixture: %v", err)
		}
		parts := []Part{
			{ContentID: issue105N1ContentID, ContentType: mime5GNAS, Data: []byte{0x2e, 1, 1, 0xd4}},
			{ContentID: issue105N2ContentID, ContentType: mimeNGAP, Data: []byte{0x00}},
		}
		err := validateUpdateEnvelope(root, parts)
		if err == nil || !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("n2SmInfoExt1 err = %v, want ErrInvalidInput", err)
		}
	})
}

// TestIssue105OwnerEvidenceIsExternalReferenceOnly proves item 5: the peer
// records an opaque Owner evidence reference, never an Owner outcome, and the
// reference is absent when the operator did not supply one.
func TestIssue105OwnerEvidenceIsExternalReferenceOnly(t *testing.T) {
	t.Run("reference recorded", func(t *testing.T) {
		sc := baseScenario()
		sc.OwnerEvidenceRef = issue105OwnerRef
		p, _, res := runIssue105Scenario(t, sc, false)
		if res.OwnerEvidenceRef != issue105OwnerRef {
			t.Fatalf("RunResult ownerEvidenceRef = %q", res.OwnerEvidenceRef)
		}
		requests := p.ProtocolRequests()
		if len(requests) == 0 {
			t.Fatal("no protocol request recorded")
		}
		for _, rec := range requests {
			if rec.OwnerEvidenceRef != issue105OwnerRef {
				t.Fatalf("request %q ownerEvidenceRef = %q", rec.RequestKey, rec.OwnerEvidenceRef)
			}
		}
		found := false
		for _, ev := range res.Events {
			if ev.Type == "scenario.owner_evidence.referenced" {
				found = true
				if ev.Detail["ownerEvidenceRef"] != issue105OwnerRef {
					t.Fatalf("event reference = %v", ev.Detail["ownerEvidenceRef"])
				}
				if note, _ := ev.Detail["note"].(string); !strings.Contains(note, "does not own") {
					t.Fatalf("event note = %q", note)
				}
			}
		}
		if !found {
			t.Fatal("missing scenario.owner_evidence.referenced event")
		}
	})
	t.Run("absent without operator input", func(t *testing.T) {
		sc := baseScenario()
		sc.OwnerEvidenceRef = ""
		p, _, res := runIssue105Scenario(t, sc, false)
		if res.OwnerEvidenceRef != "" {
			t.Fatalf("RunResult synthesized ownerEvidenceRef = %q", res.OwnerEvidenceRef)
		}
		for _, rec := range p.ProtocolRequests() {
			if rec.OwnerEvidenceRef != "" {
				t.Fatalf("request synthesized ownerEvidenceRef = %q", rec.OwnerEvidenceRef)
			}
		}
		for _, ev := range res.Events {
			if ev.Type == "scenario.owner_evidence.referenced" {
				t.Fatal("peer recorded an Owner evidence reference without operator input")
			}
		}
	})
}

// TestIssue105IdentityBoundaryNames proves item 6: Run identity belongs to the
// Host, Owner generation belongs to the Owner, and the peer's own generation is
// never emitted under those names.
func TestIssue105IdentityBoundaryNames(t *testing.T) {
	sc := baseScenario()
	sc.OwnerEvidenceRef = issue105OwnerRef
	_, _, res := runIssue105Scenario(t, sc, false)

	assertNoHostOrOwnerIdentityKeys(t, "RunResult", res)
	for _, sess := range res.Sessions {
		assertNoHostOrOwnerIdentityKeys(t, "Session", sess)
	}
	for _, rec := range res.ProtocolRequests {
		assertNoHostOrOwnerIdentityKeys(t, "ProtocolRequestRecord", rec)
	}

	// The peer-local label is still available, but only under its own name.
	if res.ScenarioLabel != "run-test-1" {
		t.Fatalf("scenarioLabel = %q", res.ScenarioLabel)
	}
	if len(res.Sessions) != 1 || res.Sessions[0].Generation != 1 {
		t.Fatalf("sessions = %+v", res.Sessions)
	}
	// runId remains only the historical YAML spelling, never a Host Run.
	legacy := baseScenario()
	legacy.ScenarioLabel = ""
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy runId spelling rejected: %v", err)
	}
	if legacy.Label() != "run-test-1" {
		t.Fatalf("legacy Label() = %q", legacy.Label())
	}
	conflict := baseScenario()
	conflict.ScenarioLabel = "scenario-local"
	if err := conflict.Validate(); err == nil {
		t.Fatal("disagreeing scenarioLabel/runId was accepted")
	}
}

// TestIssue105FixturePathsAndSHAArePinned proves item 7: the fixture paths, the
// env-5gc-sim source SHA/tree and the Next EC07 migration SHA are fixed in the
// test and verified against the checked-in manifest.
func TestIssue105FixturePathsAndSHAArePinned(t *testing.T) {
	var manifest struct {
		Issue         string   `json:"issue"`
		Acceptance    string   `json:"acceptance"`
		SRVersion     string   `json:"srVersion"`
		SourceRepo    string   `json:"sourceRepo"`
		SourceSHA     string   `json:"sourceSHA"`
		SourceTree    string   `json:"sourceTree"`
		SourcePaths   []string `json:"sourcePaths"`
		NextSHA       string   `json:"nextSHA"`
		F06Version    string   `json:"f06Version"`
		NextEC07Paths []string `json:"nextEC07Paths"`
		Fixtures      []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"fixtures"`
	}
	raw := issue105Fixture(t, "manifest.json")
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.Issue != "odango-chan/ca-agent-next#105" || manifest.Acceptance != "AC-019-02" {
		t.Fatalf("manifest issue/acceptance = %q/%q", manifest.Issue, manifest.Acceptance)
	}
	if manifest.SRVersion != issue105SRVersion || manifest.SourceRepo != issue105SourceRepo ||
		manifest.SourceSHA != issue105SourceSHA || manifest.SourceTree != issue105SourceTree ||
		manifest.NextSHA != issue105NextSHA || manifest.F06Version != issue105F06Version {
		t.Fatalf("manifest identity drifted: %+v", manifest)
	}
	if len(manifest.SourcePaths) == 0 || len(manifest.NextEC07Paths) == 0 || len(manifest.Fixtures) == 0 {
		t.Fatal("manifest must list source paths, Next EC07 paths and fixtures")
	}
	for _, path := range manifest.SourcePaths {
		if !strings.HasPrefix(path, "internal/mockamf/") {
			t.Fatalf("unexpected source path %q", path)
		}
		if _, err := os.Stat(filepath.Join("..", "..", path)); err != nil {
			t.Fatalf("fixed source path %q missing: %v", path, err)
		}
	}
	for _, path := range manifest.NextEC07Paths {
		if !strings.HasPrefix(path, "docs/") {
			t.Fatalf("unexpected Next EC07 path %q", path)
		}
	}
	for _, fixture := range manifest.Fixtures {
		clean := filepath.Clean(fixture.Path)
		if clean != fixture.Path || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			t.Fatalf("fixture path %q is not a clean relative path", fixture.Path)
		}
		data, err := os.ReadFile(filepath.Join(issue105FixtureDir, clean))
		if err != nil {
			t.Fatalf("fixture %q missing: %v", fixture.Path, err)
		}
		if got := sha256Hex(data); got != fixture.SHA256 {
			t.Fatalf("fixture %q sha256 = %s, want %s", fixture.Path, got, fixture.SHA256)
		}
	}
	if gotSource, _ := os.ReadFile(filepath.Join("..", "..", "internal/mockamf/request_identity.go")); len(gotSource) == 0 {
		t.Fatal("request_identity.go is empty")
	}
}

// assertNoHostOrOwnerIdentityKeys walks the JSON projection and rejects owner
// names this peer must never hold or emit.
func assertNoHostOrOwnerIdentityKeys(t *testing.T, label string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %s: %v", label, err)
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal %s: %v", label, err)
	}
	banned := map[string]struct{}{
		"runId": {}, "runID": {}, "hostRunId": {}, "responseObligation": {},
		"responseObligationId": {}, "artifactRef": {}, "releaseGeneration": {},
		"releaseTxn": {}, "generationOfOwner": {},
	}
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			for key, child := range n {
				if _, bad := banned[key]; bad {
					t.Fatalf("%s emits forbidden identity key %q", label, key)
				}
				walk(child)
			}
		case []any:
			for _, child := range n {
				walk(child)
			}
		}
	}
	walk(decoded)
}
