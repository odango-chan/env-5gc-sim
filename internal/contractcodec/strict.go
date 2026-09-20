package contractcodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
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

func ParseYAML(data []byte) (any, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	if len(root.Content) != 1 {
		return nil, fmt.Errorf("expected one YAML document")
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("multiple YAML documents are not allowed")
		}
		return nil, err
	}
	return yamlNodeToJSON(root.Content[0])
}

func yamlNodeToJSON(n *yaml.Node) (any, error) {
	if n.Anchor != "" || n.Alias != nil || n.Kind == yaml.AliasNode {
		return nil, fmt.Errorf("YAML anchors/aliases are not allowed")
	}
	switch n.Kind {
	case yaml.MappingNode:
		if len(n.Content)%2 != 0 {
			return nil, fmt.Errorf("invalid YAML mapping")
		}
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return nil, fmt.Errorf("YAML mapping key must be a string")
			}
			if k.Value == "<<" {
				return nil, fmt.Errorf("YAML merge keys are not allowed")
			}
			if _, exists := out[k.Value]; exists {
				return nil, fmt.Errorf("duplicate YAML mapping key %q", k.Value)
			}
			v, err := yamlNodeToJSON(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[k.Value] = v
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			v, err := yamlNodeToJSON(child)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return n.Value, nil
		case "!!bool":
			return strconv.ParseBool(strings.ToLower(n.Value))
		case "!!null":
			return nil, nil
		case "!!int":
			if strings.ContainsAny(n.Value, "_xXoObB") || strings.HasPrefix(n.Value, "+") {
				return nil, fmt.Errorf("non-canonical YAML integer %q", n.Value)
			}
			if _, err := strconv.ParseInt(n.Value, 10, 64); err != nil {
				return nil, fmt.Errorf("unsupported YAML integer %q: %w", n.Value, err)
			}
			return json.Number(n.Value), nil
		case "!!float", "!!timestamp", "!!binary":
			return nil, fmt.Errorf("unsupported non-JSON YAML scalar tag %s", n.Tag)
		default:
			return nil, fmt.Errorf("unsupported YAML scalar tag %s", n.Tag)
		}
	default:
		return nil, fmt.Errorf("unsupported YAML node kind %d", n.Kind)
	}
}
