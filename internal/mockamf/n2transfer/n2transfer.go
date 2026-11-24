package n2transfer

import (
	"fmt"
	"net"

	"github.com/free5gc/ngap/aper"
	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// Root names used by the facade. They are the qualified ngap.ie type names
// without the package prefix, exactly as the facade's generated root registry
// spells them.
const (
	rootSetupRequest    = "PDUSessionResourceSetupRequestTransfer"
	rootSetupResponse   = "PDUSessionResourceSetupResponseTransfer"
	rootModifyRequest   = "PDUSessionResourceModifyRequestTransfer"
	rootModifyResponse  = "PDUSessionResourceModifyResponseTransfer"
	rootReleaseResponse = "PDUSessionResourceReleaseResponseTransfer"
)

// Rejection is the typed failure returned when the facade refuses a transfer or
// when the decoded values cannot drive the peer's business projection. Callers
// must map Status, never collapse it into a generic decode error.
type Rejection struct {
	Root        string
	Status      codec.Status
	Reason      string
	Diagnostics []codec.Diagnostic
}

func (r *Rejection) Error() string {
	if r.Reason == "" {
		return fmt.Sprintf("n2transfer: %s rejected with status %s", r.Root, r.Status)
	}
	return fmt.Sprintf("n2transfer: %s rejected with status %s: %s", r.Root, r.Status, r.Reason)
}

// IsUnsupported reports whether the rejection is a recognised protocol
// capability gap rather than malformed input.
func (r *Rejection) IsUnsupported() bool {
	switch r.Status {
	case codec.StatusUnsupportedMessage, codec.StatusUnsupportedIE, codec.StatusDuplicateIE:
		return true
	}
	return false
}

// Cause maps a decode/projection failure onto the Namf rejection cause the
// Mock AMF reports. The mapping is exhaustive over the facade statuses so a new
// status can never silently become a generic invalid-input answer.
func Cause(err error) string {
	rejection, ok := err.(*Rejection)
	if !ok {
		return "INVALID_N2_TRANSFER"
	}
	switch rejection.Status {
	case codec.StatusNotQualified:
		return "NOT_QUALIFIED_N2_TRANSFER"
	case codec.StatusUnsupportedMessage, codec.StatusUnsupportedIE, codec.StatusDuplicateIE:
		return "UNSUPPORTED_N2_TRANSFER"
	default:
		return "INVALID_N2_TRANSFER"
	}
}

// Evidence records what the facade proved about one decoded transfer. It is
// carried into the peer's event ledger so acceptance evidence states which
// statuses were actually observed.
type Evidence struct {
	Root             string
	Status           codec.Status
	StructuralParse  bool
	ProjectionValid  bool
	ReencodeVerified bool
	ReencodeEligible bool
	Qualified        bool
	RawLength        int
}

func evidenceOf(root string, result codec.DecodeResult) Evidence {
	return Evidence{
		Root:             root,
		Status:           result.Status,
		StructuralParse:  result.StructuralParse,
		ProjectionValid:  result.ProjectionValid,
		ReencodeVerified: result.ReencodeVerified,
		ReencodeEligible: result.ReencodeEligible,
		Qualified:        result.Qualified,
		RawLength:        result.RawLength,
	}
}

// decode runs the facade decode and enforces the actionable-input gate.
func decode(root string, data []byte) (codec.DecodeResult, Evidence, error) {
	result := codec.DecodeN2Transfer(root, data)
	evidence := evidenceOf(root, result)
	if result.Status != codec.StatusSuccess {
		return result, evidence, &Rejection{
			Root:        root,
			Status:      result.Status,
			Reason:      firstDiagnostic(result.Diagnostics),
			Diagnostics: result.Diagnostics,
		}
	}
	if !result.StructuralParse || !result.ProjectionValid || !result.ReencodeVerified {
		// A SUCCESS without a byte-identical re-encode would mean the typed
		// view cannot be proven to describe the input exactly.
		return result, evidence, &Rejection{
			Root:        root,
			Status:      codec.StatusNotQualified,
			Reason:      "decoded projection is not byte-identical to the input",
			Diagnostics: result.Diagnostics,
		}
	}
	return result, evidence, nil
}

func firstDiagnostic(diagnostics []codec.Diagnostic) string {
	if len(diagnostics) == 0 {
		return ""
	}
	return diagnostics[0].Code + ": " + diagnostics[0].Message
}

// encode runs the facade encoder for one explicit root and enforces SUCCESS.
func encode(root string, value any) ([]byte, error) {
	result, err := codec.EncodeN2Transfer(root, value)
	if err != nil {
		return nil, &Rejection{Root: root, Status: codec.StatusInvalid, Reason: err.Error()}
	}
	if result.Status != codec.StatusSuccess || len(result.Binary) == 0 {
		return nil, &Rejection{
			Root:        root,
			Status:      result.Status,
			Reason:      firstDiagnostic(result.Diagnostics),
			Diagnostics: result.Diagnostics,
		}
	}
	return result.Binary, nil
}

// ---- typed helpers -------------------------------------------------------

func ipFromTransportLayerAddress(value *ie.TransportLayerAddress) (net.IP, error) {
	if value == nil {
		return nil, fmt.Errorf("transport layer address is absent")
	}
	switch value.Value.BitLength {
	case 32:
		if len(value.Value.Bytes) < 4 {
			return nil, fmt.Errorf("IPv4 transport layer address is truncated")
		}
		return net.IP(append([]byte(nil), value.Value.Bytes[:4]...)), nil
	case 128:
		if len(value.Value.Bytes) < 16 {
			return nil, fmt.Errorf("IPv6 transport layer address is truncated")
		}
		return net.IP(append([]byte(nil), value.Value.Bytes[:16]...)), nil
	default:
		return nil, fmt.Errorf("transport layer address length %d is neither 32 nor 128 bits", value.Value.BitLength)
	}
}

func transportLayerAddress(ip net.IP) (*ie.TransportLayerAddress, error) {
	if ip == nil {
		return nil, fmt.Errorf("address is required")
	}
	if v4 := ip.To4(); v4 != nil {
		return &ie.TransportLayerAddress{Value: aper.BitString{Bytes: append([]byte(nil), v4...), BitLength: 32}}, nil
	}
	if v16 := ip.To16(); v16 != nil {
		return &ie.TransportLayerAddress{Value: aper.BitString{Bytes: append([]byte(nil), v16...), BitLength: 128}}, nil
	}
	return nil, fmt.Errorf("address %q is not a valid IP", ip.String())
}

func upTransportLayerInformation(addr net.IP, teid uint32) (*ie.UPTransportLayerInformation, error) {
	tla, err := transportLayerAddress(addr)
	if err != nil {
		return nil, err
	}
	var raw [4]byte
	raw[0] = byte(teid >> 24)
	raw[1] = byte(teid >> 16)
	raw[2] = byte(teid >> 8)
	raw[3] = byte(teid)
	return &ie.UPTransportLayerInformation{Choice: &ie.GTPTunnel{
		TransportLayerAddress: tla,
		GTPTEID:               &ie.GTPTEID{Value: append(aper.OctetString(nil), raw[:]...)},
	}}, nil
}

func decodeGTPTunnel(value *ie.UPTransportLayerInformation) (net.IP, uint32, error) {
	if value == nil {
		return nil, 0, fmt.Errorf("UP transport layer information is absent")
	}
	tunnel, ok := value.Choice.(*ie.GTPTunnel)
	if !ok {
		return nil, 0, fmt.Errorf("UP transport layer information choice is not gTPTunnel")
	}
	if tunnel.GTPTEID == nil {
		return nil, 0, fmt.Errorf("GTP-TEID is absent")
	}
	if len(tunnel.GTPTEID.Value) != 4 {
		return nil, 0, fmt.Errorf("GTP-TEID is %d octets, want 4", len(tunnel.GTPTEID.Value))
	}
	addr, err := ipFromTransportLayerAddress(tunnel.TransportLayerAddress)
	if err != nil {
		return nil, 0, err
	}
	teid := uint32(tunnel.GTPTEID.Value[0])<<24 | uint32(tunnel.GTPTEID.Value[1])<<16 |
		uint32(tunnel.GTPTEID.Value[2])<<8 | uint32(tunnel.GTPTEID.Value[3])
	if teid == 0 {
		return nil, 0, fmt.Errorf("GTP-TEID is zero")
	}
	return addr, teid, nil
}

func qosFlowIdentifier(qfi uint8) (*ie.QosFlowIdentifier, error) {
	if qfi < 1 || qfi > 63 {
		return nil, fmt.Errorf("QFI %d is outside 1..63", qfi)
	}
	return &ie.QosFlowIdentifier{Value: int64(qfi)}, nil
}

func decodeQosFlowIdentifier(value *ie.QosFlowIdentifier) (uint8, error) {
	if value == nil {
		return 0, fmt.Errorf("QoS flow identifier is absent")
	}
	if value.Value < 1 || value.Value > 63 {
		return 0, fmt.Errorf("QFI %d is outside 1..63", value.Value)
	}
	return uint8(value.Value), nil
}

// protocolIEs returns the container list of a standalone transfer root, or nil
// when the root is not a ProtocolIE container.
func setupRequestIEs(value *ie.PDUSessionResourceSetupRequestTransfer) []ie.PDUSessionResourceSetupRequestTransferIEs {
	if value == nil || value.ProtocolIEs == nil {
		return nil
	}
	return value.ProtocolIEs.List
}

func modifyRequestIEs(value *ie.PDUSessionResourceModifyRequestTransfer) []ie.PDUSessionResourceModifyRequestTransferIEs {
	if value == nil || value.ProtocolIEs == nil {
		return nil
	}
	return value.ProtocolIEs.List
}
