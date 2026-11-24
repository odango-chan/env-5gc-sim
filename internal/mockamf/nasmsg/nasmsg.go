// Package nasmsg projects the 5GSM NAS messages the Mock AMF test peer needs.
//
// Wire encoding and decoding are provided by the CA unified codec facade
// (github.com/odango-chan/ca-client-tools/protocol/codec) over the pinned
// Free5GC nas/message and nas/ie types. This package keeps only the peer's
// business projection: PDU session identity, PTI, PDU session / SSC mode, the
// QoS flow descriptions it must build or correlate, and the release cause.
//
// One capability is deliberately outside the facade: encoding an N1 PDU Session
// Establishment Request that carries an ePCO option body. The Phase B facade
// refuses to encode a message whose ePCO is present because the pinned Free5GC
// ePCO projection is structured and its re-encode is lossy, and the Mock AMF
// scenario carries ePCO as an opaque octet string. That single path keeps the
// scoped protocol/nas5gsm encoder and is tracked for removal in
// ca-client-tools#42; every other 5GSM message here is facade-only.
package nasmsg

import (
	"fmt"

	"github.com/free5gc/nas/message"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// ExtendedProtocolDiscriminator5GSM is the 5GSM extended protocol discriminator.
const ExtendedProtocolDiscriminator5GSM = 0x2e

// 5GSM message types (TS 24.501 鎼?.3.1).
const (
	MessageTypePDUSessionEstablishmentRequest  = 0xc1
	MessageTypePDUSessionEstablishmentAccept   = 0xc2
	MessageTypePDUSessionEstablishmentReject   = 0xc3
	MessageTypePDUSessionModificationRequest   = 0xc9
	MessageTypePDUSessionModificationReject    = 0xca
	MessageTypePDUSessionModificationCommand   = 0xcb
	MessageTypePDUSessionModificationComplete  = 0xcc
	MessageTypePDUSessionModificationCmdReject = 0xcd
	MessageTypePDUSessionReleaseRequest        = 0xd1
	MessageTypePDUSessionReleaseReject         = 0xd2
	MessageTypePDUSessionReleaseCommand        = 0xd3
	MessageTypePDUSessionReleaseComplete       = 0xd4
)

// PduSessionType is the TS 24.501 鎼?.11.4.11 PDU session type value.
type PduSessionType uint8

const (
	PduSessionTypeIPv4         PduSessionType = 1
	PduSessionTypeIPv6         PduSessionType = 2
	PduSessionTypeIPv4v6       PduSessionType = 3
	PduSessionTypeUnstructured PduSessionType = 4
	PduSessionTypeEthernet     PduSessionType = 5
)

func (t PduSessionType) Valid() bool {
	switch t {
	case PduSessionTypeIPv4, PduSessionTypeIPv6, PduSessionTypeIPv4v6,
		PduSessionTypeUnstructured, PduSessionTypeEthernet:
		return true
	}
	return false
}

func (t PduSessionType) String() string {
	switch t {
	case PduSessionTypeIPv4:
		return "IPV4"
	case PduSessionTypeIPv6:
		return "IPV6"
	case PduSessionTypeIPv4v6:
		return "IPV4V6"
	case PduSessionTypeUnstructured:
		return "UNSTRUCTURED"
	case PduSessionTypeEthernet:
		return "ETHERNET"
	default:
		return fmt.Sprintf("PduSessionType(%d)", uint8(t))
	}
}

// SSCMode is the TS 24.501 鎼?.11.4.16 SSC mode value (1..3).
type SSCMode uint8

func (m SSCMode) Valid() bool { return m >= 1 && m <= 3 }

func (m SSCMode) String() string { return fmt.Sprintf("SSCMode(%d)", uint8(m)) }

// QoSFlowOperation is the TS 24.501 鎼?.11.4.12 QoS flow description operation
// code.
type QoSFlowOperation uint8

const (
	QoSFlowOperationCreate QoSFlowOperation = 1
	QoSFlowOperationDelete QoSFlowOperation = 2
	QoSFlowOperationModify QoSFlowOperation = 3
)

func (o QoSFlowOperation) Valid() bool {
	return o == QoSFlowOperationCreate || o == QoSFlowOperationDelete || o == QoSFlowOperationModify
}

func (o QoSFlowOperation) String() string {
	switch o {
	case QoSFlowOperationCreate:
		return "CREATE"
	case QoSFlowOperationDelete:
		return "DELETE"
	case QoSFlowOperationModify:
		return "MODIFY"
	default:
		return fmt.Sprintf("QoSFlowOperation(%d)", uint8(o))
	}
}

// QoSFlowParameterIdentifier is the TS 24.501 鎼?.11.4.12 parameter identifier.
type QoSFlowParameterIdentifier uint8

const (
	QoSFlowParameterFiveQI       QoSFlowParameterIdentifier = 1
	QoSFlowParameterGFBRUplink   QoSFlowParameterIdentifier = 2
	QoSFlowParameterGFBRDownlink QoSFlowParameterIdentifier = 3
	QoSFlowParameterMFBRUplink   QoSFlowParameterIdentifier = 4
	QoSFlowParameterMFBRDownlink QoSFlowParameterIdentifier = 5
)

// QoSFlowBitrate is one TS 24.501 鎼?.11.4.12 bitrate parameter value: a
// 2-octet value multiplied by the unit.
type QoSFlowBitrate struct {
	Value uint16
	Unit  uint8
}

// bitrateUnitScale returns the bits-per-second multiplier for a TS 24.501
// bitrate unit (unit 1 = 1 Kbps and each further unit multiplies by four).
func bitrateUnitScale(unit uint8) (uint64, bool) {
	if unit < 1 || unit > 25 {
		return 0, false
	}
	return uint64(1000) << (2 * (uint64(unit) - 1)), true
}

// QoSFlowBitrateFromKbps builds a bitrate parameter from a value in Kbps. It
// picks the smallest supported unit that represents the value exactly, so the
// projection is canonical and the original value round-trips.
func QoSFlowBitrateFromKbps(kbps uint64) (QoSFlowBitrate, error) {
	if kbps == 0 {
		return QoSFlowBitrate{}, fmt.Errorf("bitrate must be greater than zero")
	}
	unit := uint64(1)
	value := kbps
	for value > 0xffff {
		value = (value + 3) / 4
		unit++
	}
	if unit > 25 {
		return QoSFlowBitrate{}, fmt.Errorf("bitrate %d Kbps exceeds the supported range", kbps)
	}
	scale, _ := bitrateUnitScale(uint8(unit))
	if value*scale != kbps*1000 {
		return QoSFlowBitrate{}, fmt.Errorf("bitrate %d Kbps is not exactly representable", kbps)
	}
	return QoSFlowBitrate{Value: uint16(value), Unit: uint8(unit)}, nil
}

// BitsPerSecond converts the parameter back to bits per second.
func (b QoSFlowBitrate) BitsPerSecond() uint64 {
	scale, ok := bitrateUnitScale(b.Unit)
	if !ok {
		return 0
	}
	return uint64(b.Value) * scale
}

// String renders the parameter in the form the Free5GC NAS encoder parses. The
// value is expressed in Kbps, which is exact for every representable unit.
func (b QoSFlowBitrate) String() string {
	bps := b.BitsPerSecond()
	return fmt.Sprintf("%d Kbps", bps/1000)
}

// QoSFlowParameter is one parameter of a QoS flow description. Exactly the
// field matching Identifier is used.
type QoSFlowParameter struct {
	Identifier QoSFlowParameterIdentifier
	FiveQI     uint8
	Bitrate    QoSFlowBitrate
}

// QoSFlowDescription is a TS 24.501 鎼?.11.4.12 QoS flow description. For the
// modify operation ReplaceAll selects replacement (E=1) or extension (E=0) of
// the previously provided parameters.
type QoSFlowDescription struct {
	QFI        uint8
	Operation  QoSFlowOperation
	ReplaceAll bool
	Parameters []QoSFlowParameter
}

// MaxQoSFlowParameters is the TS 24.501 parameter-list bound used by the peer.
const MaxQoSFlowParameters = 8

// Evidence records what the facade proved about one decoded NAS message.
type Evidence struct {
	Status           codec.Status
	MessageType      uint8
	Complete         bool
	IEToDo           []uint8
	ReencodeVerified bool
	ReencodeEligible bool
	Qualified        bool
	Diagnostics      []codec.Diagnostic
}

// Rejection is the typed failure returned when the facade refuses a NAS message
// or the projection is not the message type the caller asked for.
type Rejection struct {
	Status      codec.Status
	Reason      string
	Diagnostics []codec.Diagnostic
}

func (r *Rejection) Error() string {
	if r.Reason == "" {
		return fmt.Sprintf("nasmsg: rejected with status %s", r.Status)
	}
	return fmt.Sprintf("nasmsg: rejected with status %s: %s", r.Status, r.Reason)
}

func rejection(status codec.Status, reason string, diagnostics []codec.Diagnostic) *Rejection {
	return &Rejection{Status: status, Reason: reason, Diagnostics: diagnostics}
}

// requireDecoded enforces the actionable-input gate for a NAS projection.
//
// PARTIAL means the upstream decoder reported an IE it did not parse
// (IEToDoList); a projection built from such a message is incomplete, so it is
// rejected instead of being trusted. DUPLICATE_IE, UNSUPPORTED_IE, INVALID and
// UNSUPPORTED_MESSAGE are rejected for the same reason. ReencodeVerified is
// reported but not required: the pinned Free5GC encoder re-encodes some
// semantically equal inputs differently (bitrate unit selection, ePCO), and the
// peer never substitutes a re-encoded NAS for the original bytes.
func requireDecoded(result codec.DecodeResult) (Evidence, error) {
	evidence := Evidence{
		Status:           result.Status,
		Complete:         result.Complete,
		IEToDo:           append([]uint8(nil), result.IEToDo...),
		ReencodeVerified: result.ReencodeVerified,
		ReencodeEligible: result.ReencodeEligible,
		Qualified:        result.Qualified,
		Diagnostics:      result.Diagnostics,
	}
	switch result.Status {
	case codec.StatusSuccess:
		return evidence, nil
	case codec.StatusPartial:
		return evidence, rejection(codec.StatusPartial,
			"upstream decoder reported unimplemented IEIs; the projection is incomplete", result.Diagnostics)
	default:
		return evidence, rejection(result.Status, "upstream decoder rejected the message", result.Diagnostics)
	}
}

// encode enforces that the facade produced a binary.
func encode(value message.GSMMessage) ([]byte, error) {
	result, err := codec.EncodeNAS(value)
	if err != nil {
		return nil, rejection(codec.StatusInvalid, err.Error(), nil)
	}
	if result.Status != codec.StatusSuccess || len(result.Binary) == 0 {
		return nil, rejection(result.Status, "upstream encoder refused the message", result.Diagnostics)
	}
	return result.Binary, nil
}
