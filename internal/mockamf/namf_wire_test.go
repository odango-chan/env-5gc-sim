package mockamf

import (
	"net/http"
	"strings"
	"testing"
)

// strictProbe is a minimal target used to exercise decodeStrictJSON directly.
type strictProbe struct {
	PDUSessionID int `json:"pduSessionId"`
}

// TestDecodeStrictJSONRequiresOneCompleteValue pins the whole-input rule: one
// JSON value, then nothing but whitespace. A JSON document that continues with
// a second value or with octets that are not JSON at all is malformed, not
// "clean trailing whitespace".
func TestDecodeStrictJSONRequiresOneCompleteValue(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{name: "single object", in: `{"pduSessionId":7}`},
		{name: "single object with leading white", in: " \n\t" + `{"pduSessionId":7}`},
		{name: "single object with trailing newline", in: `{"pduSessionId":7}` + "\n"},
		{name: "single object with trailing whitespace", in: `{"pduSessionId":7}` + " \t\r\n  "},

		{name: "second object", in: `{"pduSessionId":7}{"pduSessionId":8}`, wantErr: true},
		{name: "second object separated", in: `{"pduSessionId":7} {"pduSessionId":8}`, wantErr: true},
		{name: "second scalar number", in: `{"pduSessionId":7} 42`, wantErr: true},
		{name: "second scalar string", in: `{"pduSessionId":7} "extra"`, wantErr: true},
		{name: "second scalar null", in: `{"pduSessionId":7} null`, wantErr: true},
		{name: "second scalar bool", in: `{"pduSessionId":7} true`, wantErr: true},
		{name: "second empty array", in: `{"pduSessionId":7} []`, wantErr: true},

		{name: "illegal trailing bytes", in: `{"pduSessionId":7}xyz`, wantErr: true},
		{name: "illegal trailing byte after space", in: `{"pduSessionId":7} x`, wantErr: true},
		{name: "trailing stray close brace", in: `{"pduSessionId":7}}`, wantErr: true},
		{name: "trailing stray close bracket", in: `{"pduSessionId":7}]`, wantErr: true},
		{name: "trailing stray colon", in: `{"pduSessionId":7}:`, wantErr: true},
		{name: "trailing comma", in: `{"pduSessionId":7},`, wantErr: true},
		{name: "trailing NUL octet", in: "{\"pduSessionId\":7}\x00", wantErr: true},
		{name: "trailing invalid UTF-8 octet", in: "{\"pduSessionId\":7}\xff", wantErr: true},
		{name: "comment after object", in: `{"pduSessionId":7}// note`, wantErr: true},

		{name: "unknown property", in: `{"pduSessionId":7,"unknown":1}`, wantErr: true},
		{name: "empty body", in: ``, wantErr: true},
		{name: "whitespace only", in: " \n\t ", wantErr: true},
		{name: "unterminated object", in: `{"pduSessionId":7`, wantErr: true},
		{name: "array instead of object", in: `[{"pduSessionId":7}]`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got strictProbe
			err := decodeStrictJSON([]byte(tc.in), &got)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("decodeStrictJSON(%q) = nil error, want rejection", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("decodeStrictJSON(%q) = %v, want acceptance", tc.in, err)
			}
			if got.PDUSessionID != 7 {
				t.Fatalf("decoded pduSessionId = %d, want 7", got.PDUSessionID)
			}
		})
	}
}

// buildRawRootRequest assembles a contract-shaped N1N2MessageTransfer request
// whose application/json root part is exactly rootJSON, so the ingress
// validation of a hostile root can be observed end to end.
func buildRawRootRequest(t *testing.T, rootJSON string) (string, []byte) {
	t.Helper()
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: mimeJSON, Data: []byte(rootJSON)},
		{ContentID: "5gnas-sm", ContentType: mime5GNAS, Data: testN1(1)},
		{ContentID: "ngap-sm", ContentType: mimeNGAP, Data: mustDecodeHex(t, testN2SetupRequest)},
	})
	if err != nil {
		t.Fatalf("build multipart: %v", err)
	}
	return ct, body
}

// TestNamfRejectsRootJSONWithTrailingValue is the ingress-level regression for
// the same rule: a well-formed transfer body whose root part is followed by a
// second JSON value must be rejected with a ProblemDetails 400, never parsed as
// if the extra value were absent.
func TestNamfRejectsRootJSONWithTrailingValue(t *testing.T) {
	tests := []struct {
		name  string
		sufix string
	}{
		{name: "second object", sufix: `{"pduSessionId":1}`},
		{name: "second scalar", sufix: ` 2`},
		{name: "illegal bytes", sufix: `garbage`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, peerURL, closePeer := startPeerForTest(t, Config{
				AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
			})
			defer closePeer()
			if _, err := p.BeginCreate(testSUPI, 1); err != nil {
				t.Fatal(err)
			}
			root := `{"pduSessionId":1,"n1MessageContainer":{"n1MessageClass":"SM","n1MessageContent":{"contentId":"5gnas-sm"}},"n2InfoContainer":{"n2InformationClass":"SM","smInfo":{"pduSessionId":1,"n2InfoContent":{"ngapIeType":"PDU_RES_SETUP_REQ","ngapData":{"contentId":"ngap-sm"}}}}}`
			ct, requestBody := buildRawRootRequest(t, root+tc.sufix)
			resp, responseBody := postNamf(t, peerURL, testSUPI, ct, requestBody)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", resp.StatusCode, responseBody)
			}
			if !strings.Contains(string(responseBody), "INVALID_JSON") {
				t.Fatalf("body = %s, want an INVALID_JSON ProblemDetails", responseBody)
			}
		})
	}
}
