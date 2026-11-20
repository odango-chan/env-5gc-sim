package mockamf

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"strings"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"
)

// Part is one MIME part of a multipart/related SBI body.
type Part struct {
	ContentID   string
	ContentType string
	Data        []byte
}

// BuildMultipartRelated builds a multipart/related body whose root part is
// expected to be first (JSON) followed by binary N1/N2 parts.
//
// Content-ID is written bare ("5gnas-sm"), not bracketed ("<5gnas-sm>"): that is
// the shape OpenAMSM/Open5GS sends and the only shape its multipart parser
// resolves, because lib/sbi/message.c stores the header verbatim and
// ogs_sbi_find_part_by_content_id() compares it to the JSON contentId string.
func BuildMultipartRelated(parts []Part) (string, []byte, error) {
	if len(parts) == 0 {
		return "", nil, fmt.Errorf("%w: no parts", ErrInvalidInput)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for i, p := range parts {
		if p.ContentID == "" {
			return "", nil, fmt.Errorf("%w: part %d has no Content-ID", ErrInvalidInput, i)
		}
		if strings.ContainsAny(p.ContentID, "<>\r\n") {
			return "", nil, fmt.Errorf("%w: part %d Content-ID %q is invalid", ErrInvalidInput, i, p.ContentID)
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", p.ContentType)
		h.Set("Content-ID", p.ContentID)
		w, err := mw.CreatePart(h)
		if err != nil {
			return "", nil, err
		}
		if _, err := w.Write(p.Data); err != nil {
			return "", nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return "", nil, err
	}
	ct := fmt.Sprintf(`multipart/related; type="application/json"; boundary=%q`, mw.Boundary())
	return ct, buf.Bytes(), nil
}

// ParseMultipartRelated parses a bounded multipart/related body and returns its
// parts in wire order. TS 29.518 SBI binary content is carried as
// multipart/related; other multipart subtypes are rejected rather than treated
// as equivalent. Duplicate Content-IDs, a missing Content-ID on a binary part
// and parts without a media type are rejected.
//
// The first part is the JSON root and is addressed structurally by the request
// body, not by a Content-ID reference, so it may omit Content-ID. Open5GS
// build_multipart() indeed emits only a Content-Type for it and writes the
// remaining parts as "Content-ID: <id>" without angle brackets.
func ParseMultipartRelated(contentType string, body []byte, maxBody int) ([]Part, error) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("%w: content-type: %v", ErrInvalidInput, err)
	}
	if !strings.EqualFold(mediaType, "multipart/related") {
		return nil, fmt.Errorf("%w: content-type %q is not multipart/related", ErrInvalidInput, mediaType)
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, fmt.Errorf("%w: multipart boundary missing", ErrInvalidInput)
	}
	if maxBody > 0 && len(body) > maxBody {
		return nil, fmt.Errorf("%w: body %d exceeds limit %d", ErrInvalidInput, len(body), maxBody)
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	var parts []Part
	seen := map[string]struct{}{}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: multipart: %v", ErrInvalidInput, err)
		}
		data, err := io.ReadAll(io.LimitReader(p, int64(maxBody)+1))
		if err != nil {
			return nil, fmt.Errorf("%w: read part: %v", ErrInvalidInput, err)
		}
		if maxBody > 0 && len(data) > maxBody {
			return nil, fmt.Errorf("%w: part exceeds limit %d", ErrInvalidInput, maxBody)
		}
		partContentType := strings.TrimSpace(p.Header.Get("Content-Type"))
		if partContentType == "" {
			return nil, fmt.Errorf("%w: part %d has no Content-Type", ErrInvalidInput, len(parts))
		}
		cid := strings.Trim(strings.TrimSpace(p.Header.Get("Content-ID")), "<>")
		if cid == "" {
			rootType, _, mtErr := mime.ParseMediaType(partContentType)
			if len(parts) != 0 || mtErr != nil || !isJSONMediaType(rootType) {
				return nil, fmt.Errorf("%w: part %d without Content-ID", ErrInvalidInput, len(parts))
			}
		} else {
			if _, dup := seen[cid]; dup {
				return nil, fmt.Errorf("%w: duplicate Content-ID %q", ErrInvalidInput, cid)
			}
			seen[cid] = struct{}{}
		}
		parts = append(parts, Part{
			ContentID:   cid,
			ContentType: partContentType,
			Data:        data,
		})
	}
	if len(parts) == 0 {
		return nil, fmt.Errorf("%w: empty multipart body", ErrInvalidInput)
	}
	return parts, nil
}

// NewH2CServer wraps a handler with h2c prior-knowledge support.
func NewH2CServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler: h2c.NewHandler(handler, &http2.Server{}),
	}
}

// NewH2CClient returns a client that speaks HTTP/2 cleartext prior knowledge.
func NewH2CClient() *http.Client {
	tr := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: tr}
}

func requireHTTP2(resp *http.Response) error {
	if resp.ProtoMajor != 2 {
		return fmt.Errorf("%w: response used %s, HTTP/2 is required", ErrTransport, resp.Proto)
	}
	return nil
}

func readBounded(resp *http.Response, max int) ([]byte, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		return nil, fmt.Errorf("%w: response body exceeds %d bytes", ErrTransport, max)
	}
	return data, nil
}
