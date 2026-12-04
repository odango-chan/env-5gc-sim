package codecadapter

import (
	"encoding/hex"
	"fmt"
	"net"
)

// projectionUint reads one unsigned integer out of the facade's typed
// projection. The facade publishes Go-native numeric values (int, int64, uint8,
// uint64), so all integer widths are accepted and negative values are rejected.
func projectionUint(object map[string]any, key string) (uint64, bool) {
	value, ok := object[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case uint8:
		return uint64(typed), true
	case uint16:
		return uint64(typed), true
	case uint32:
		return uint64(typed), true
	case uint64:
		return typed, true
	case uint:
		return uint64(typed), true
	case int:
		if typed < 0 {
			return 0, false
		}
		return uint64(typed), true
	case int8:
		if typed < 0 {
			return 0, false
		}
		return uint64(typed), true
	case int16:
		if typed < 0 {
			return 0, false
		}
		return uint64(typed), true
	case int32:
		if typed < 0 {
			return 0, false
		}
		return uint64(typed), true
	case int64:
		if typed < 0 {
			return 0, false
		}
		return uint64(typed), true
	default:
		return 0, false
	}
}

// projectionMap reads one nested projection object.
func projectionMap(object map[string]any, key string) (map[string]any, bool) {
	value, ok := object[key]
	if !ok {
		return nil, false
	}
	typed, ok := value.(map[string]any)
	return typed, ok
}

// projectionList reads one projected list of objects.
func projectionList(object map[string]any, key string) ([]map[string]any, bool) {
	value, ok := object[key]
	if !ok {
		return nil, false
	}
	switch typed := value.(type) {
	case []map[string]any:
		return typed, true
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for _, entry := range typed {
			item, ok := entry.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, item)
		}
		return out, true
	default:
		return nil, false
	}
}

// projectionIP decodes the facade's hex encoding of a transport-layer address.
// The facade publishes the address octets without their bit length, so an
// address that is neither a complete IPv4 nor a complete IPv6 value is refused
// instead of being padded or trimmed.
func projectionIP(object map[string]any, key string) (net.IP, error) {
	raw, ok := object[key].(string)
	if !ok || raw == "" {
		return nil, fmt.Errorf("%w: transport layer address %q is absent", ErrMalformed, key)
	}
	octets, err := hex.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: transport layer address %q is not hex: %v", ErrMalformed, key, err)
	}
	switch len(octets) {
	case net.IPv4len:
		return net.IP(octets), nil
	case net.IPv6len:
		return net.IP(octets), nil
	default:
		return nil, fmt.Errorf("%w: transport layer address %q has %d octets; only 32-bit and 128-bit addresses are supported",
			ErrUnsupported, key, len(octets))
	}
}

// projectionTEID decodes the facade's hex encoding of a 4-octet GTP-TEID.
func projectionTEID(object map[string]any, key string) (uint32, error) {
	raw, ok := object[key].(string)
	if !ok || raw == "" {
		return 0, fmt.Errorf("%w: GTP-TEID %q is absent", ErrMalformed, key)
	}
	octets, err := hex.DecodeString(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: GTP-TEID %q is not hex: %v", ErrMalformed, key, err)
	}
	if len(octets) != 4 {
		return 0, fmt.Errorf("%w: GTP-TEID %q has %d octets, want 4", ErrMalformed, key, len(octets))
	}
	return uint32(octets[0])<<24 | uint32(octets[1])<<16 | uint32(octets[2])<<8 | uint32(octets[3]), nil
}

// qfiList projects a list's qfi entries in declaration order.
func qfiList(entries []map[string]any, label string) ([]uint8, error) {
	values := make([]uint8, 0, len(entries))
	seen := make(map[uint8]bool, len(entries))
	for index, entry := range entries {
		qfi, ok := projectionUint(entry, "qfi")
		if !ok || qfi < 1 || qfi > 63 {
			return nil, fmt.Errorf("%w: %s[%d] has no valid qfi", ErrMalformed, label, index)
		}
		if seen[uint8(qfi)] {
			return nil, fmt.Errorf("%w: %s carries duplicate qfi %d", ErrMalformed, label, qfi)
		}
		seen[uint8(qfi)] = true
		values = append(values, uint8(qfi))
	}
	return values, nil
}
