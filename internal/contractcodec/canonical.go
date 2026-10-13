package contractcodec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

const (
	SchemaDigestAlgorithm     = "ca-schema-profile-sha256/v1"
	SourceFactDigestAlgorithm = "ca-source-fact-content-sha256/v1"
)

func ParseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeJSONValue(dec)
	if err != nil {
		return nil, err
	}
	if tok, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("trailing JSON token %v", tok)
		}
		return nil, fmt.Errorf("trailing JSON data: %w", err)
	}
	return v, nil
}

func decodeJSONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			out := map[string]any{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("object key is not a string")
				}
				if _, exists := out[key]; exists {
					return nil, fmt.Errorf("duplicate JSON object key %q", key)
				}
				value, err := decodeJSONValue(dec)
				if err != nil {
					return nil, err
				}
				out[key] = value
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim('}') {
				return nil, fmt.Errorf("unterminated JSON object")
			}
			return out, nil
		case '[':
			var out []any
			for dec.More() {
				value, err := decodeJSONValue(dec)
				if err != nil {
					return nil, err
				}
				out = append(out, value)
			}
			end, err := dec.Token()
			if err != nil || end != json.Delim(']') {
				return nil, fmt.Errorf("unterminated JSON array")
			}
			return out, nil
		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %q", t)
		}
	case string, bool, nil, json.Number:
		return t, nil
	default:
		return nil, fmt.Errorf("unsupported JSON token %T", tok)
	}
}

func CanonicalJSON(v any) ([]byte, error) {
	n, err := normalize(v, "")
	if err != nil {
		return nil, err
	}
	return json.Marshal(n)
}

func SemanticCanonicalJSON(v any) ([]byte, error) {
	clone, err := cloneJSON(v)
	if err != nil {
		return nil, err
	}
	stripPresentation(clone)
	return CanonicalJSON(clone)
}

func SHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func SourceFactContentDigest(v any) (string, error) {
	clone, err := cloneJSON(v)
	if err != nil {
		return "", err
	}
	root, ok := clone.(map[string]any)
	if !ok {
		return "", fmt.Errorf("source fact root must be object")
	}
	spec, ok := root["spec"].(map[string]any)
	if !ok {
		return "", fmt.Errorf("source fact spec must be object")
	}
	delete(spec, "materialRef")
	delete(spec, "contentDigest")
	b, err := CanonicalJSON(root)
	if err != nil {
		return "", err
	}
	return SHA256(b), nil
}

func cloneJSON(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return ParseJSON(b)
}

func stripPresentation(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "summary")
		delete(x, "reasonText")
		for _, child := range x {
			stripPresentation(child)
		}
	case []any:
		for _, child := range x {
			stripPresentation(child)
		}
	}
}

func normalize(v any, key string) (any, error) {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, value := range x {
			n, err := normalize(value, k)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, value := range x {
			n, err := normalize(value, "")
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		switch key {
		case "correlationRefs", "callerCorrelationRefs":
			if err := sortExplicitRefs(out); err != nil {
				return nil, err
			}
		case "sourceFactRefs":
			if err := sortUniqueStrings(out); err != nil {
				return nil, err
			}
		case "resources":
			if err := sortResourceRefs(out); err != nil {
				return nil, err
			}
		case "protocolTransactionRefs":
			if err := rejectDuplicateStrings(out); err != nil {
				return nil, err
			}
		case "protocolTransactions":
			if err := sortProtocolTransactions(out); err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		return x, nil
	}
}

func sortProtocolTransactions(items []any) error {
	seen := map[string]struct{}{}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("protocol transaction must be object")
		}
		ref, ok := m["protocolTransactionRef"].(string)
		if !ok || ref == "" {
			return fmt.Errorf("protocol transaction ref missing")
		}
		if _, exists := seen[ref]; exists {
			return fmt.Errorf("duplicate protocol transaction ref %q", ref)
		}
		seen[ref] = struct{}{}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].(map[string]any)["protocolTransactionRef"].(string) < items[j].(map[string]any)["protocolTransactionRef"].(string)
	})
	return nil
}

func sortExplicitRefs(items []any) error {
	seen := map[string]struct{}{}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("explicit ref must be object")
		}
		key := fmt.Sprint(m["authority"]) + "\x00" + fmt.Sprint(m["type"]) + "\x00" + fmt.Sprint(m["ref"])
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate explicit ref")
		}
		seen[key] = struct{}{}
	}
	sort.Slice(items, func(i, j int) bool {
		a := items[i].(map[string]any)
		b := items[j].(map[string]any)
		ak := fmt.Sprint(a["authority"]) + "\x00" + fmt.Sprint(a["type"]) + "\x00" + fmt.Sprint(a["ref"])
		bk := fmt.Sprint(b["authority"]) + "\x00" + fmt.Sprint(b["type"]) + "\x00" + fmt.Sprint(b["ref"])
		return ak < bk
	})
	return nil
}

func sortUniqueStrings(items []any) error {
	if err := rejectDuplicateStrings(items); err != nil {
		return err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].(string) < items[j].(string) })
	return nil
}

func rejectDuplicateStrings(items []any) error {
	seen := map[string]struct{}{}
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return fmt.Errorf("reference collection must contain strings")
		}
		if _, exists := seen[s]; exists {
			return fmt.Errorf("duplicate reference %q", s)
		}
		seen[s] = struct{}{}
	}
	return nil
}

func sortResourceRefs(items []any) error {
	seen := map[string]struct{}{}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("PFCP resource must be object")
		}
		ref, ok := m["pfcpResourceRef"].(string)
		if !ok || ref == "" {
			return fmt.Errorf("PFCP resource ref missing")
		}
		if _, exists := seen[ref]; exists {
			return fmt.Errorf("duplicate PFCP resource ref %q", ref)
		}
		seen[ref] = struct{}{}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].(map[string]any)["pfcpResourceRef"].(string) < items[j].(map[string]any)["pfcpResourceRef"].(string)
	})
	return nil
}
