package mockamf

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/url"
	"sort"
	"strings"
)

// hashIdentifier returns a stable, non-reversible label for a subscriber
// identity. Operator logs use it so a full SUPI is never written out.
func hashIdentifier(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return "sha256:" + hex.EncodeToString(sum[:6])
}

// sanitizeURI drops userinfo, query and fragment so a logged URI cannot carry
// credentials or opaque references.
func sanitizeURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<invalid-uri>"
	}
	return u.Scheme + "://" + u.Host + u.Path
}

// sanitizeContentType returns a parsed media type, or "<invalid>". A raw
// Content-Type header is client-controlled and may embed arbitrary data, so the
// log projection must never print it verbatim.
func sanitizeContentType(raw string) string {
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return "<invalid>"
	}
	mt = strings.ToLower(mt)
	for _, ch := range mt {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') ||
			ch == '/' || ch == '.' || ch == '+' || ch == '-' {
			continue
		}
		return "<invalid>"
	}
	if len(mt) > 120 {
		return "<invalid>"
	}
	return mt
}

// safeLogDetail projects an event detail onto the keys that are safe to log.
// Everything else is omitted: an event may carry a full SUPI, a 3GPP URI or an
// error string that echoes request data.
func safeLogDetail(detail map[string]any) string {
	if len(detail) == 0 {
		return "detail={}"
	}
	safe := map[string]any{}
	for k, v := range detail {
		switch k {
		case "method", "route", "path", "httpProto", "tls",
			"bodyBytes", "status", "cause", "pduSessionId", "generation",
			"transactionId", "ngapIeType", "upfTeid", "qosFlowIds", "skipInd",
			"lastMsg", "duplicates", "buffered", "partCount", "disposition",
			"allow", "resourceStatus", "oldGeneration", "existingDigest":
			safe[k] = logScalar(v)
		case "contentType":
			if raw, ok := v.(string); ok {
				safe[k] = sanitizeContentType(raw)
			}
		}
	}
	if len(safe) == 0 {
		return "detail={}"
	}
	keys := make([]string, 0, len(safe))
	for k := range safe {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("detail={")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s=%v", k, safe[k])
	}
	b.WriteString("}")
	return b.String()
}

func logScalar(v any) any {
	switch t := v.(type) {
	case string:
		if len(t) > 120 {
			return t[:120] + "..."
		}
		return strings.NewReplacer("\r", " ", "\n", " ").Replace(t)
	case []uint8:
		if len(t) > 16 {
			return "[]"
		}
		return t
	case []any, map[string]any:
		return "[]"
	default:
		return v
	}
}
