package codecadapter

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// Sentinel errors preserve the Mock AMF's existing errors.Is contract while the
// underlying decision now comes from the shared Codec facade.
var (
	// ErrMalformed reports a structurally invalid protocol element.
	ErrMalformed = errors.New("codecadapter: malformed message")
	// ErrUnsupported reports a message type, IE or transfer variant outside the
	// qualified or implemented scope of the shared facade.
	ErrUnsupported = errors.New("codecadapter: unsupported protocol element")
	// ErrInvalidField reports invalid caller-side input.
	ErrInvalidField = errors.New("codecadapter: invalid field")
)

// Outcome is the facade's closed result vocabulary as observed by the peer.
//
// Status is exactly one of the facade's codec.Status values. Qualified,
// ReencodeVerified and ExtensionRisk are copied from the facade's
// FamilyQualification; this adapter never upgrades them.
//
// ProjectionOnly is set when the facade parsed the message structurally and
// produced a usable typed projection but did not qualify it. Such a decode is
// accepted by the peer, and the flag is what stops that acceptance from being
// reported as a qualified round trip.
type Outcome struct {
	Family           string
	Kind             string
	Status           string
	Qualified        bool
	ReencodeVerified bool
	ExtensionRisk    bool
	ProjectionOnly   bool
	Diagnostics      []string
}

// Detail renders the outcome as a stable event-ledger payload.
func (o Outcome) Detail() map[string]any {
	detail := map[string]any{
		"family":           o.Family,
		"kind":             o.Kind,
		"status":           o.Status,
		"qualified":        o.Qualified,
		"reencodeVerified": o.ReencodeVerified,
		"extensionRisk":    o.ExtensionRisk,
		"projectionOnly":   o.ProjectionOnly,
	}
	if len(o.Diagnostics) > 0 {
		detail["diagnostics"] = append([]string(nil), o.Diagnostics...)
	}
	return detail
}

// String renders one human-readable boundary line for error messages.
func (o Outcome) String() string {
	var b strings.Builder
	b.WriteString("codec ")
	b.WriteString(o.Family)
	if o.Kind != "" {
		b.WriteString(" ")
		b.WriteString(o.Kind)
	}
	b.WriteString(" status=")
	b.WriteString(o.Status)
	b.WriteString(fmt.Sprintf(" qualified=%t projectionOnly=%t extensionRisk=%t",
		o.Qualified, o.ProjectionOnly, o.ExtensionRisk))
	if len(o.Diagnostics) > 0 {
		b.WriteString(" diagnostics=[")
		b.WriteString(strings.Join(o.Diagnostics, ","))
		b.WriteString("]")
	}
	return b.String()
}

// diagnosticCodes renders the facade diagnostics as "CODE:message" strings in a
// stable order. The facade emits them deterministically; sorting keeps recorded
// evidence stable across refactors that reorder append calls.
func diagnosticStrings(diagnostics []codec.Diagnostic) []string {
	out := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		entry := diagnostic.Code
		if diagnostic.Message != "" {
			entry += ":" + diagnostic.Message
		}
		out = append(out, entry)
	}
	sort.Strings(out)
	return out
}

// statusError classifies a rejected facade status as a sentinel error.
func statusError(sentinel error, outcome Outcome) error {
	return fmt.Errorf("%w: %s", sentinel, outcome.String())
}

// acceptNAS maps a NAS family result onto an Outcome. It accepts SUCCESS and the
// structurally usable NOT_QUALIFIED projection; every other status is a hard
// failure with the exact status and diagnostics preserved.
func acceptNAS(result codec.NASFamilyResult) (Outcome, error) {
	outcome := Outcome{
		Family:           codec.FamilyNAS,
		Kind:             result.MessageType,
		Status:           string(result.Status),
		Qualified:        result.Qualification.Qualified,
		ReencodeVerified: result.Qualification.ReencodeVerified,
		ExtensionRisk:    result.Qualification.ExtensionRisk,
		Diagnostics:      diagnosticStrings(result.Diagnostics),
	}
	switch result.Status {
	case codec.StatusSuccess:
		if !result.Qualification.StructuralParse || result.Header == nil {
			return outcome, statusError(ErrMalformed, outcome)
		}
		return outcome, nil
	case codec.StatusNotQualified:
		// A projection-only outcome is only usable when the message really was
		// parsed and the facade can reproduce the exact input bytes. Without a
		// byte-identical re-encode the typed projection cannot be proven to
		// describe the input, so the boundary is a hard failure instead.
		if !result.Qualification.StructuralParse || result.Header == nil {
			return outcome, statusError(ErrMalformed, outcome)
		}
		if !result.Qualification.ReencodeVerified {
			return outcome, statusError(ErrMalformed, outcome)
		}
		outcome.ProjectionOnly = true
		return outcome, nil
	case codec.StatusInvalid, codec.StatusPartial:
		return outcome, statusError(ErrMalformed, outcome)
	default:
		return outcome, statusError(ErrUnsupported, outcome)
	}
}

// acceptN2 maps an N2 family result onto an Outcome using the same rule.
func acceptN2(result codec.N2FamilyResult) (Outcome, error) {
	outcome := Outcome{
		Family:           codec.FamilyN2,
		Kind:             result.Root,
		Status:           string(result.Status),
		Qualified:        result.Qualification.Qualified,
		ReencodeVerified: result.Qualification.ReencodeVerified,
		ExtensionRisk:    result.Qualification.ExtensionRisk,
		Diagnostics:      diagnosticStrings(result.Diagnostics),
	}
	switch result.Status {
	case codec.StatusSuccess:
		if !result.Qualification.StructuralParse {
			return outcome, statusError(ErrMalformed, outcome)
		}
		return outcome, nil
	case codec.StatusNotQualified:
		if !result.Qualification.StructuralParse {
			return outcome, statusError(ErrMalformed, outcome)
		}
		if !result.Qualification.ReencodeVerified {
			return outcome, statusError(ErrMalformed, outcome)
		}
		outcome.ProjectionOnly = true
		return outcome, nil
	case codec.StatusInvalid, codec.StatusPartial:
		return outcome, statusError(ErrMalformed, outcome)
	default:
		return outcome, statusError(ErrUnsupported, outcome)
	}
}
