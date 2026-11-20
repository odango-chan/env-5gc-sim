package mockamf

import (
	"strings"
	"testing"
)

// TestBuildMultipartRelatedWritesBareContentID pins the interop shape the real
// OpenAMSM SMF requires: its multipart parser stores the Content-ID header
// verbatim and resolves RefToBinaryData.contentId by string equality
// (lib/sbi/message.c::ogs_sbi_find_part_by_content_id). A bracketed
// "<ngap-sm>" therefore never matches "ngap-sm" and the SMF answers
// 400 "No N2 SM Content".
func TestBuildMultipartRelatedWritesBareContentID(t *testing.T) {
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: mimeJSON, Data: []byte(`{"pduSessionId":6}`)},
		{ContentID: "ngap-sm", ContentType: mimeNGAP, Data: mustDecodeHex(t, testN2SetupRequest)},
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	wire := string(body)
	// Go's multipart writer canonicalizes the field name to "Content-Id";
	// MIME header names are case-insensitive and Open5GS compares them with
	// ogs_strcasecmp, so only the value shape matters here.
	if !strings.Contains(strings.ToLower(wire), "content-id: ngap-sm\r\n") {
		t.Fatalf("Content-ID is not bare in the wire body:\n%s", wire)
	}
	if strings.Contains(wire, "<ngap-sm>") || strings.Contains(wire, "<root>") {
		t.Fatalf("bracketed Content-ID leaked into the wire body:\n%s", wire)
	}
	parts, err := ParseMultipartRelated(ct, body, 1<<20)
	if err != nil {
		t.Fatalf("parse own wire: %v", err)
	}
	if len(parts) != 2 || parts[1].ContentID != "ngap-sm" {
		t.Fatalf("round-trip parts = %+v", parts)
	}
}

// TestParseMultipartRelatedTolerantRootShape confirms the parser accepts both
// the bracketed form (which RFC 2045 allows and some peers send) and the bare
// form, so the peer is not over-fitted to one producer.
func TestParseMultipartRelatedTolerantRootShape(t *testing.T) {
	ct, body := open5gsStyleRequest(t, testSUPI, 6)
	parts, err := ParseMultipartRelated(ct, body, 1<<20)
	if err != nil {
		t.Fatalf("parse open5gs shape: %v", err)
	}
	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3", len(parts))
	}
	if parts[0].ContentID != "" {
		t.Fatalf("root Content-ID = %q, want empty", parts[0].ContentID)
	}
	if parts[1].ContentID != "5gnas-sm" || parts[2].ContentID != "ngap-sm" {
		t.Fatalf("binary Content-IDs = %q,%q", parts[1].ContentID, parts[2].ContentID)
	}
}
