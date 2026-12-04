package mockamf

import (
	"bytes"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"testing"
)

func bindSession(t *testing.T, p *Peer, supi string, psi uint8) {
	t.Helper()
	if _, err := p.BeginCreate(supi, psi); err != nil {
		t.Fatalf("BeginCreate: %v", err)
	}
	if _, err := p.BindCreate("run", supi, psi, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/"+supi+"-"+strconv.Itoa(int(psi))); err != nil {
		t.Fatalf("BindCreate: %v", err)
	}
}

type namfCase struct {
	name        string
	supi        string
	contentType string
	body        []byte
	wantStatus  int
	wantCause   string
}

func TestNamfRequestValidation(t *testing.T) {
	_, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()

	jsonBody := func(v any) []byte { return mustMarshal(t, v) }
	multipartCase := func(mutate func(root map[string]any, parts *[]Part)) (string, []byte) {
		return validN1N2Request(t, testSUPI, 1, mutate)
	}
	withRoot := func(mutate func(root map[string]any)) (string, []byte) {
		return multipartCase(func(root map[string]any, _ *[]Part) { mutate(root) })
	}

	cases := []namfCase{
		{
			name: "unsupported content type", supi: testSUPI,
			contentType: "text/plain", body: []byte("{}"),
			wantStatus: http.StatusUnsupportedMediaType, wantCause: "UNSUPPORTED_MEDIA_TYPE",
		},
		{
			name: "non-related multipart", supi: testSUPI,
			contentType: "multipart/form-data; boundary=abc", body: []byte("--abc--"),
			wantStatus: http.StatusUnsupportedMediaType, wantCause: "UNSUPPORTED_MEDIA_TYPE",
		},
		{
			name: "invalid JSON", supi: testSUPI,
			contentType: mimeJSON, body: []byte("{"),
			wantStatus: http.StatusBadRequest, wantCause: "INVALID_JSON",
		},
		{
			name: "unknown JSON property", supi: testSUPI,
			contentType: mimeJSON,
			body:        jsonBody(map[string]any{"pduSessionId": 1, "unknownProperty": true}),
			wantStatus:  http.StatusBadRequest, wantCause: "INVALID_JSON",
		},
		{
			name: "invalid ueContextId", supi: "not-a-supi",
			contentType: mimeJSON, body: jsonBody(map[string]any{"pduSessionId": 1}),
			wantStatus: http.StatusBadRequest, wantCause: "INVALID_UE_CONTEXT_ID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := postNamf(t, peerURL, tc.supi, tc.contentType, tc.body)
			assertProblem(t, resp, body, tc.wantStatus, tc.wantCause)
		})
	}

	containerCases := []struct {
		name   string
		mutate func(root map[string]any)
		cause  string
	}{
		{
			name:   "missing n2 container",
			mutate: func(root map[string]any) { delete(root, "n2InfoContainer") },
			cause:  "MISSING_N2_INFO_CONTAINER",
		},
		{
			name: "unsupported n2 information class",
			mutate: func(root map[string]any) {
				root["n2InfoContainer"].(map[string]any)["n2InformationClass"] = "RAN"
			},
			cause: "UNSUPPORTED_N2_INFORMATION_CLASS",
		},
		{
			name: "missing sm info",
			mutate: func(root map[string]any) {
				delete(root["n2InfoContainer"].(map[string]any), "smInfo")
			},
			cause: "MISSING_SM_INFO",
		},
		{
			name: "missing sm info pdu session id",
			mutate: func(root map[string]any) {
				delete(root["n2InfoContainer"].(map[string]any)["smInfo"].(map[string]any), "pduSessionId")
			},
			cause: "MISSING_PDU_SESSION_ID",
		},
		{
			name: "pdu session id mismatch",
			mutate: func(root map[string]any) {
				root["pduSessionId"] = 9
			},
			cause: "PSI_MISMATCH",
		},
		{
			name: "missing n2 info content",
			mutate: func(root map[string]any) {
				delete(root["n2InfoContainer"].(map[string]any)["smInfo"].(map[string]any), "n2InfoContent")
			},
			cause: "MISSING_N2_INFO_CONTENT",
		},
		{
			name: "missing ngap ie type",
			mutate: func(root map[string]any) {
				delete(smN2InfoContent(root), "ngapIeType")
			},
			cause: "MISSING_NGAP_IE_TYPE",
		},
		{
			name: "unsupported ngap ie type",
			mutate: func(root map[string]any) {
				smN2InfoContent(root)["ngapIeType"] = "PDU_RES_REL_CMD"
			},
			cause: "UNSUPPORTED_NGAP_IE_TYPE",
		},
		{
			name: "missing ngap data",
			mutate: func(root map[string]any) {
				delete(smN2InfoContent(root), "ngapData")
			},
			cause: "MISSING_NGAP_DATA",
		},
		{
			name: "unsupported n1 message class",
			mutate: func(root map[string]any) {
				root["n1MessageContainer"].(map[string]any)["n1MessageClass"] = "5GMM"
			},
			cause: "UNSUPPORTED_N1_MESSAGE_CLASS",
		},
		{
			name: "missing n1 message content",
			mutate: func(root map[string]any) {
				delete(root["n1MessageContainer"].(map[string]any), "n1MessageContent")
			},
			cause: "MISSING_N1_MESSAGE_CONTENT",
		},
		{
			name: "unsupported mtData field",
			mutate: func(root map[string]any) {
				root["mtData"] = map[string]any{"contentId": "mt-data"}
			},
			cause: "UNSUPPORTED_FIELD",
		},
		{
			name: "unsupported smfReallocationInd field",
			mutate: func(root map[string]any) {
				root["smfReallocationInd"] = true
			},
			cause: "UNSUPPORTED_FIELD",
		},
	}
	for _, tc := range containerCases {
		t.Run(tc.name, func(t *testing.T) {
			ct, body := withRoot(tc.mutate)
			resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
			assertProblem(t, resp, responseBody, http.StatusBadRequest, tc.cause)
		})
	}

	t.Run("missing referenced binary part", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			filtered := (*parts)[:0]
			for _, p := range *parts {
				if p.ContentID != "ngap-sm" {
					filtered = append(filtered, p)
				}
			}
			*parts = filtered
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "MISSING_BINARY_PART")
	})

	t.Run("unreferenced binary part", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			*parts = append(*parts, Part{ContentID: "stray", ContentType: mimeNGAP, Data: []byte{1}})
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "UNREFERENCED_BINARY_PART")
	})

	// The N1 part must be a well-formed 5GSM message, not merely a plausible
	// 4-octet header: the lifecycle body is validated through the shared Codec
	// facade, and a C2 with filler body bytes is rejected.
	t.Run("malformed lifecycle N1 body", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			for i := range *parts {
				if (*parts)[i].ContentID == "5gnas-sm" {
					(*parts)[i].Data = []byte{0x2e, 0x01, 0x01, 0xc2, 0x00}
				}
			}
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "INVALID_N1_MESSAGE")
	})

	t.Run("wrong part media type", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			for i := range *parts {
				if (*parts)[i].ContentID == "ngap-sm" {
					(*parts)[i].ContentType = "application/octet-stream"
				}
			}
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusUnsupportedMediaType, "UNSUPPORTED_PART_MEDIA_TYPE")
	})

	t.Run("invalid N2 transfer", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			for i := range *parts {
				if (*parts)[i].ContentID == "ngap-sm" {
					(*parts)[i].Data = []byte{0x00, 0x01, 0x02}
				}
			}
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "INVALID_N2_TRANSFER")
	})

	t.Run("N1 PSI mismatch", func(t *testing.T) {
		ct, body := multipartCase(func(_ map[string]any, parts *[]Part) {
			for i := range *parts {
				if (*parts)[i].ContentID == "5gnas-sm" {
					(*parts)[i].Data = testN1(2)
				}
			}
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "N1_PSI_MISMATCH")
	})

	t.Run("callback host not allowlisted", func(t *testing.T) {
		ct, body := withRoot(func(root map[string]any) {
			root["n1n2FailureTxfNotifURI"] = "http://attacker.example/n1-n2-failure-notify"
		})
		resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
		assertProblem(t, resp, responseBody, http.StatusBadRequest, "INVALID_FAILURE_NOTIFICATION_URI")
	})
}

func TestNamfBodyLimit(t *testing.T) {
	_, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1",
		Routing: RoutingLocationFollow, MaxBodyBytes: 1024,
	})
	defer closePeer()
	ct, body := validN1N2Request(t, testSUPI, 1, func(_ map[string]any, parts *[]Part) {
		for i := range *parts {
			if (*parts)[i].ContentID == "ngap-sm" {
				(*parts)[i].Data = bytes.Repeat([]byte{0x41}, 2048)
			}
		}
	})
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	assertProblem(t, resp, responseBody, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE")
}

func TestNamfMultipartRootMustBeJSONFirst(t *testing.T) {
	_, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	writePart := func(contentID, contentType string, data []byte) {
		h := textproto.MIMEHeader{}
		h.Set("Content-ID", "<"+contentID+">")
		h.Set("Content-Type", contentType)
		w, err := mw.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	writePart("ngap-sm", mimeNGAP, mustDecodeHex(t, testN2SetupRequest))
	writePart("root", mimeJSON, mustMarshal(t, map[string]any{"pduSessionId": 1}))
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	ct := mime.FormatMediaType(multipartMixed, map[string]string{"type": mimeJSON, "boundary": mw.Boundary()})
	resp, body := postNamf(t, peerURL, testSUPI, ct, buf.Bytes())
	assertProblem(t, resp, body, http.StatusBadRequest, "INVALID_MULTIPART")
}

func TestNamfAcceptedResponseIsContractShaped(t *testing.T) {
	p, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	bindSession(t, p, testSUPI, 1)

	ct, body := validN1N2Request(t, testSUPI, 1, nil)
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, responseBody)
	}
	if got := resp.Header.Get("Content-Type"); got != mimeJSON {
		t.Fatalf("Content-Type = %q", got)
	}
	if resp.Header.Get("Location") != "" {
		t.Fatalf("200 response must not carry Location")
	}
	var raw map[string]any
	if err := json.Unmarshal(responseBody, &raw); err != nil {
		t.Fatalf("body %s: %v", responseBody, err)
	}
	if len(raw) != 1 {
		t.Fatalf("response body has extra properties: %v", raw)
	}
	if raw["cause"] != causeTransferInitiated {
		t.Fatalf("cause = %v", raw["cause"])
	}
	// The cause must be a TS 29.518 N1N2MessageTransferCause value.
	if _, ok := syncTransferCauses[causeTransferInitiated]; !ok {
		t.Fatalf("cause %q is not in the contract enum", causeTransferInitiated)
	}
}

func TestNamfUnsupportedN2InformationIsRejected(t *testing.T) {
	_, peerURL, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	ct, body := validN1N2Request(t, testSUPI, 1, func(root map[string]any, _ *[]Part) {
		root["n2InfoContainer"].(map[string]any)["ranInfo"] = map[string]any{"n2RanInformation": "x"}
	})
	resp, responseBody := postNamf(t, peerURL, testSUPI, ct, body)
	assertProblem(t, resp, responseBody, http.StatusBadRequest, "UNSUPPORTED_N2_INFORMATION")
}

func smN2InfoContent(root map[string]any) map[string]any {
	return root["n2InfoContainer"].(map[string]any)["smInfo"].(map[string]any)["n2InfoContent"].(map[string]any)
}

func assertProblem(t *testing.T, resp *http.Response, body []byte, wantStatus int, wantCause string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", resp.StatusCode, wantStatus, body)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("Content-Type = %q", got)
	}
	var problem problemDetails
	if err := json.Unmarshal(body, &problem); err != nil {
		t.Fatalf("problem body %s: %v", body, err)
	}
	if problem.Status != wantStatus {
		t.Fatalf("problem.status = %d, want %d", problem.Status, wantStatus)
	}
	if problem.Cause != wantCause {
		t.Fatalf("problem.cause = %q, want %q (detail=%q)", problem.Cause, wantCause, problem.Detail)
	}
	if problem.Detail == "" {
		t.Fatalf("problem.detail is empty")
	}
}
