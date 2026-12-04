package codecadapter

import (
	"fmt"
	"math"
	"strconv"

	"github.com/free5gc/nas/ie"
	"github.com/free5gc/nas/message"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// PduSessionType is the 3-bit TS 24.501 PDU session type value.
type PduSessionType uint8

const (
	PduSessionTypeAbsent       PduSessionType = 0
	PduSessionTypeIPv4         PduSessionType = 1
	PduSessionTypeIPv6         PduSessionType = 2
	PduSessionTypeIPv4v6       PduSessionType = 3
	PduSessionTypeUnstructured PduSessionType = 4
	PduSessionTypeEthernet     PduSessionType = 5
)

// Valid reports whether the value is a defined PDU session type (or absent).
func (t PduSessionType) Valid() bool { return t <= PduSessionTypeEthernet }

func (t PduSessionType) String() string {
	switch t {
	case PduSessionTypeAbsent:
		return "ABSENT"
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

// QoSFlowOperation is the TS 24.501 §9.11.4.12 QoS flow description operation.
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

// QoSFlowParameterIdentifier is the TS 24.501 §9.11.4.12 parameter identifier.
type QoSFlowParameterIdentifier uint8

const (
	QoSFlowParameterFiveQI       QoSFlowParameterIdentifier = 1
	QoSFlowParameterGFBRUplink   QoSFlowParameterIdentifier = 2
	QoSFlowParameterGFBRDownlink QoSFlowParameterIdentifier = 3
	QoSFlowParameterMFBRUplink   QoSFlowParameterIdentifier = 4
	QoSFlowParameterMFBRDownlink QoSFlowParameterIdentifier = 5
)

// MaxQoSFlowParameters mirrors OGS_NAS_MAX_NUM_OF_QOS_FLOW_PARAMETER.
const MaxQoSFlowParameters = 8

const (
	bitrateUnitFirstKbps = uint64(1)
	bitrateUnitLast      = uint64(25)
)

// QoSFlowBitrate is one TS 24.501 §9.11.4.12 bitrate parameter value. It is
// stored in bits per second and always represents a value the pinned encoder can
// write exactly; construct it through BitrateFromKbps or bitrateFromBps.
type QoSFlowBitrate struct {
	bps uint64
}

// BitrateFromKbps builds a bitrate parameter from a value in Kbps. It picks the
// smallest OpenAMSM unit that can represent the value exactly, so an inexact
// value fails closed instead of being silently rounded by the pinned encoder.
func BitrateFromKbps(kbps uint64) (QoSFlowBitrate, error) {
	if kbps == 0 {
		return QoSFlowBitrate{}, fmt.Errorf("%w: bitrate must be greater than zero", ErrInvalidField)
	}
	unit := bitrateUnitFirstKbps
	value := kbps
	for value > 0xffff {
		value = (value + 3) / 4
		unit++
	}
	if unit > bitrateUnitLast {
		return QoSFlowBitrate{}, fmt.Errorf("%w: bitrate %d Kbps exceeds the supported range", ErrInvalidField, kbps)
	}
	if value*(uint64(1)<<(2*(unit-1))) != kbps {
		return QoSFlowBitrate{}, fmt.Errorf("%w: bitrate %d Kbps is not exactly representable", ErrInvalidField, kbps)
	}
	if kbps > math.MaxUint64/1000 {
		return QoSFlowBitrate{}, fmt.Errorf("%w: bitrate %d Kbps exceeds the bits-per-second range", ErrInvalidField, kbps)
	}
	return QoSFlowBitrate{bps: kbps * 1000}, nil
}

// bitrateFromBps rebuilds a bitrate parameter from a decoded bits-per-second
// value. A value that is not an exact multiple of 1000 cannot come from this
// encoding and is rejected rather than normalized.
func bitrateFromBps(bps uint64) (QoSFlowBitrate, error) {
	if bps == 0 || bps%1000 != 0 {
		return QoSFlowBitrate{}, fmt.Errorf("%w: bitrate %d bps is not a representable parameter", ErrMalformed, bps)
	}
	return BitrateFromKbps(bps / 1000)
}

// BitsPerSecond returns the exact value encoded for this parameter.
func (b QoSFlowBitrate) BitsPerSecond() uint64 { return b.bps }

// Kbps returns the value in Kbps.
func (b QoSFlowBitrate) Kbps() uint64 { return b.bps / 1000 }

// free5gcString renders the value for the pinned Free5GC value type, which
// parses a "<value> <unit>" bitrate string.
func (b QoSFlowBitrate) free5gcString() string {
	return strconv.FormatUint(b.Kbps(), 10) + " Kbps"
}

// QoSFlowParameter is one parameter of a QoS flow description.
type QoSFlowParameter struct {
	Identifier QoSFlowParameterIdentifier
	FiveQI     uint8
	Bitrate    QoSFlowBitrate
}

// QoSFlowDescription is a TS 24.501 §9.11.4.12 QoS flow description.
type QoSFlowDescription struct {
	QFI        uint8
	Operation  QoSFlowOperation
	ReplaceAll bool
	Parameters []QoSFlowParameter
}

// EstablishmentRequest is the Mock AMF input for a PDU Session Establishment
// Request (0xC1). EPCO holds the raw option list (16-bit protocol id, 8-bit
// length, value); it is validated and translated into the value the pinned
// Free5GC type can represent.
type EstablishmentRequest struct {
	PduSessionID   uint8
	PTI            uint8
	PduSessionType PduSessionType
	SSCMode        uint8
	EPCO           []byte
}

// EstablishmentRequestView is the projection of a decoded 0xC1.
type EstablishmentRequestView struct {
	PduSessionID   uint8
	PTI            uint8
	PduSessionType PduSessionType
	SSCMode        uint8
}

// ModificationRequest is the Mock AMF input for a PDU Session Modification
// Request (0xC9) carrying requested QoS flow descriptions.
type ModificationRequest struct {
	PduSessionID        uint8
	PTI                 uint8
	QoSFlowDescriptions []QoSFlowDescription
}

// ModificationRequestView is the projection of a decoded 0xC9.
type ModificationRequestView struct {
	PduSessionID        uint8
	PTI                 uint8
	QoSFlowDescriptions []QoSFlowDescription
}

// ModificationCommand is the test-integration input for a PDU Session
// Modification Command (0xCB) carrying authorized QoS flow descriptions. The
// Mock AMF production path never authors a Command; the fake SMF does, so tests
// exercise the same facade encoder instead of patching a message type byte.
type ModificationCommand struct {
	PduSessionID                  uint8
	PTI                           uint8
	AuthorizedQoSFlowDescriptions []QoSFlowDescription
}

// ModificationCommandView is the projection of a decoded 0xCB.
type ModificationCommandView struct {
	PduSessionID                  uint8
	PTI                           uint8
	AuthorizedQoSFlowDescriptions []QoSFlowDescription
}

// CompleteRequest is the header-only input shared by 0xCC and 0xD4.
type CompleteRequest struct {
	PduSessionID uint8
	PTI          uint8
}

// ReleaseRequest is the header-only input for a PDU Session Release Request
// (0xD1).
type ReleaseRequest struct {
	PduSessionID uint8
	PTI          uint8
}

// ReleaseCommand is the test-integration input for a PDU Session Release Command
// (0xD3). Cause5GSM is mandatory on the wire; zero selects the protocol-error
// cause used by the OpenAMSM evidence vector.
type ReleaseCommand struct {
	PduSessionID uint8
	PTI          uint8
	Cause5GSM    uint8
}

// ReleaseCommandView is the projection of a decoded 0xD3.
type ReleaseCommandView struct {
	PduSessionID uint8
	PTI          uint8
	Cause5GSM    uint8
}

const (
	integrityProtectionMaximumDataRateFull = 0xff
	// defaultReleaseCause is the 5GSM cause the OpenAMSM D3 evidence vector
	// carries. It is only a test-integration default, never a runtime decision.
	defaultReleaseCause = 0x24
)

func validateHeader(pduSessionID, pti uint8) error {
	if pduSessionID < 1 || pduSessionID > 15 {
		return fmt.Errorf("%w: pduSessionId %d outside 1..15", ErrInvalidField, pduSessionID)
	}
	if pti < 1 || pti > 254 {
		return fmt.Errorf("%w: pti %d outside 1..254", ErrInvalidField, pti)
	}
	return nil
}

func validateQoSFlowDescriptions(descriptions []QoSFlowDescription) error {
	if len(descriptions) == 0 {
		return fmt.Errorf("%w: at least one qos flow description is required", ErrInvalidField)
	}
	seenQFI := make(map[uint8]bool, len(descriptions))
	for _, description := range descriptions {
		if description.QFI < 1 || description.QFI > 63 {
			return fmt.Errorf("%w: qfi %d outside 1..63", ErrInvalidField, description.QFI)
		}
		if seenQFI[description.QFI] {
			return fmt.Errorf("%w: duplicate qfi %d", ErrMalformed, description.QFI)
		}
		seenQFI[description.QFI] = true
		if !description.Operation.Valid() {
			return fmt.Errorf("%w: qos flow operation %d", ErrInvalidField, description.Operation)
		}
		if len(description.Parameters) > MaxQoSFlowParameters {
			return fmt.Errorf("%w: %d qos flow parameters exceed %d",
				ErrInvalidField, len(description.Parameters), MaxQoSFlowParameters)
		}
		switch description.Operation {
		case QoSFlowOperationDelete:
			if len(description.Parameters) != 0 || description.ReplaceAll {
				return fmt.Errorf("%w: delete qos flow description must not carry parameters", ErrInvalidField)
			}
		case QoSFlowOperationCreate:
			if len(description.Parameters) == 0 || !description.ReplaceAll {
				return fmt.Errorf("%w: create qos flow description requires E=1 and a parameter list", ErrInvalidField)
			}
		}
		seenID := make(map[QoSFlowParameterIdentifier]bool, len(description.Parameters))
		for _, parameter := range description.Parameters {
			if seenID[parameter.Identifier] {
				return fmt.Errorf("%w: duplicate qos flow parameter identifier %d",
					ErrMalformed, parameter.Identifier)
			}
			seenID[parameter.Identifier] = true
			switch parameter.Identifier {
			case QoSFlowParameterFiveQI:
				if parameter.FiveQI < 1 {
					return fmt.Errorf("%w: 5qi %d", ErrInvalidField, parameter.FiveQI)
				}
			case QoSFlowParameterGFBRUplink, QoSFlowParameterGFBRDownlink,
				QoSFlowParameterMFBRUplink, QoSFlowParameterMFBRDownlink:
				if parameter.Bitrate.BitsPerSecond() == 0 {
					return fmt.Errorf("%w: bitrate parameter %d has no value", ErrInvalidField, parameter.Identifier)
				}
			default:
				return fmt.Errorf("%w: qos flow parameter identifier %d", ErrUnsupported, parameter.Identifier)
			}
		}
	}
	return nil
}

// qosFlowDescs builds the pinned Free5GC value for one QoS flow description
// list. It is a value constructor only; the facade's encoder owns the wire
// layout.
func qosFlowDescs(descriptions []QoSFlowDescription) (*ie.QosFlowDescs, error) {
	if err := validateQoSFlowDescriptions(descriptions); err != nil {
		return nil, err
	}
	out := &ie.QosFlowDescs{Descs: make([]ie.QosFlowDesc, 0, len(descriptions))}
	for _, description := range descriptions {
		desc := ie.QosFlowDesc{
			QFI:    description.QFI,
			OpCode: ie.QfdOpCode(description.Operation),
		}
		if description.ReplaceAll {
			desc.EBit = ie.QfdEbit_ReplacePrevParam
		}
		for _, parameter := range description.Parameters {
			switch parameter.Identifier {
			case QoSFlowParameterFiveQI:
				desc.FiveQI = parameter.FiveQI
			case QoSFlowParameterGFBRUplink:
				desc.GFBRUplink = parameter.Bitrate.free5gcString()
			case QoSFlowParameterGFBRDownlink:
				desc.GFBRDownlink = parameter.Bitrate.free5gcString()
			case QoSFlowParameterMFBRUplink:
				desc.MFBRUplink = parameter.Bitrate.free5gcString()
			case QoSFlowParameterMFBRDownlink:
				desc.MFBRDownlink = parameter.Bitrate.free5gcString()
			}
		}
		out.Descs = append(out.Descs, desc)
	}
	return out, nil
}

// EncodeEstablishmentRequest encodes a 0xC1 through the shared Codec facade.
func EncodeEstablishmentRequest(in EstablishmentRequest) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	if !in.PduSessionType.Valid() {
		return nil, fmt.Errorf("%w: pduSessionType %d", ErrInvalidField, in.PduSessionType)
	}
	if in.SSCMode > 3 {
		return nil, fmt.Errorf("%w: sscMode %d", ErrInvalidField, in.SSCMode)
	}
	msg := &message.PDUSessEstReq{
		PDUSessId: in.PduSessionID,
		PTI:       in.PTI,
		IntegrityProtectionMaxDataRate: &ie.IntegrityProtectionMaxDataRate{
			Uplink:   integrityProtectionMaximumDataRateFull,
			Downlink: integrityProtectionMaximumDataRateFull,
		},
	}
	if in.PduSessionType != PduSessionTypeAbsent {
		msg.PDUSessType = &ie.PDUSessType{Value: uint8(in.PduSessionType)}
	}
	if in.SSCMode != 0 {
		msg.SSCMode = &ie.SSCMode{Mode: in.SSCMode}
	}
	if len(in.EPCO) > 0 {
		opts, err := epcoFromRaw(in.EPCO)
		if err != nil {
			return nil, err
		}
		msg.ExtendedProtCfgOpts = opts
	}
	encoded, err := codec.EncodeNAS5GSM(msg)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModificationRequest encodes a 0xC9 through the shared Codec facade.
func EncodeModificationRequest(in ModificationRequest) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	descs, err := qosFlowDescs(in.QoSFlowDescriptions)
	if err != nil {
		return nil, err
	}
	msg := &message.PDUSessModReq{
		PDUSessId:       in.PduSessionID,
		PTI:             in.PTI,
		ReqQosFlowDescs: descs,
	}
	encoded, err := codec.EncodeNAS5GSM(msg)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModificationCommand encodes a 0xCB through the shared Codec facade. It
// exists for test integration (the fake SMF side of a UE-requested
// modification); the Mock AMF never authors a Command at runtime.
func EncodeModificationCommand(in ModificationCommand) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	descs, err := qosFlowDescs(in.AuthorizedQoSFlowDescriptions)
	if err != nil {
		return nil, err
	}
	msg := &message.PDUSessModCmd{
		PDUSessId:         in.PduSessionID,
		PTI:               in.PTI,
		AuthoQosFlowDescs: descs,
	}
	encoded, err := codec.EncodeNAS5GSM(msg)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModificationComplete encodes a 0xCC through the shared Codec facade.
func EncodeModificationComplete(in CompleteRequest) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	encoded, err := codec.EncodeNAS5GSM(&message.PDUSessModComplete{PDUSessId: in.PduSessionID, PTI: in.PTI})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeReleaseRequest encodes a header-only 0xD1 through the shared Codec
// facade.
func EncodeReleaseRequest(in ReleaseRequest) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	encoded, err := codec.EncodeNAS5GSM(&message.PDUSessRelReq{PDUSessId: in.PduSessionID, PTI: in.PTI})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeReleaseComplete encodes a header-only 0xD4 through the shared Codec
// facade.
func EncodeReleaseComplete(in CompleteRequest) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	encoded, err := codec.EncodeNAS5GSM(&message.PDUSessRelComplete{PDUSessId: in.PduSessionID, PTI: in.PTI})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeReleaseCommand encodes a 0xD3 through the shared Codec facade. It exists
// for test integration (the fake SMF side); the Mock AMF never authors a Release
// Command at runtime.
func EncodeReleaseCommand(in ReleaseCommand) ([]byte, error) {
	if err := validateHeader(in.PduSessionID, in.PTI); err != nil {
		return nil, err
	}
	cause := in.Cause5GSM
	if cause == 0 {
		cause = defaultReleaseCause
	}
	encoded, err := codec.EncodeNAS5GSM(&message.PDUSessRelCmd{
		PDUSessId: in.PduSessionID,
		PTI:       in.PTI,
		Cause5GSM: &ie.Cause5GSM{Value: cause},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// DecodeEstablishmentRequest decodes a 0xC1 through the shared Codec facade.
func DecodeEstablishmentRequest(data []byte) (EstablishmentRequestView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	outcome, err := acceptNAS(result)
	if err != nil {
		return EstablishmentRequestView{}, outcome, err
	}
	if result.MessageTypeCode != codec.NASMessageCodeEstablishmentRequest {
		return EstablishmentRequestView{}, outcome, statusError(ErrUnsupported, outcome)
	}
	view := EstablishmentRequestView{
		PduSessionID: uint8(result.Header.PDUSessionIdentity),
		PTI:          uint8(result.Header.ProcedureTransactionIdentity),
	}
	if value, ok := projectionUint(result.Projection, "pduSessionType"); ok {
		view.PduSessionType = PduSessionType(value)
	}
	if value, ok := projectionUint(result.Projection, "sscMode"); ok {
		view.SSCMode = uint8(value)
	}
	return view, outcome, nil
}

// DecodeModificationRequest decodes a 0xC9 through the shared Codec facade.
func DecodeModificationRequest(data []byte) (ModificationRequestView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	outcome, err := acceptNAS(result)
	if err != nil {
		return ModificationRequestView{}, outcome, err
	}
	if result.MessageTypeCode != codec.NASMessageCodeModificationRequest {
		return ModificationRequestView{}, outcome, statusError(ErrUnsupported, outcome)
	}
	flows, err := decodeQoSFlows(result.Projection, "requestedQosFlows")
	if err != nil {
		return ModificationRequestView{}, outcome, err
	}
	return ModificationRequestView{
		PduSessionID:        uint8(result.Header.PDUSessionIdentity),
		PTI:                 uint8(result.Header.ProcedureTransactionIdentity),
		QoSFlowDescriptions: flows,
	}, outcome, nil
}

// DecodeModificationCommand decodes a 0xCB through the shared Codec facade.
func DecodeModificationCommand(data []byte) (ModificationCommandView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	outcome, err := acceptNAS(result)
	if err != nil {
		return ModificationCommandView{}, outcome, err
	}
	if result.MessageTypeCode != codec.NASMessageCodeModificationCommand {
		return ModificationCommandView{}, outcome, statusError(ErrUnsupported, outcome)
	}
	flows, err := decodeQoSFlows(result.Projection, "authorizedQosFlows")
	if err != nil {
		return ModificationCommandView{}, outcome, err
	}
	return ModificationCommandView{
		PduSessionID:                  uint8(result.Header.PDUSessionIdentity),
		PTI:                           uint8(result.Header.ProcedureTransactionIdentity),
		AuthorizedQoSFlowDescriptions: flows,
	}, outcome, nil
}

// EPD5GSM is the TS 24.501 §9.2 5GSM extended protocol discriminator.
const EPD5GSM = 0x2e

// NASHeaderView is a validated TS 24.501 §8.3.1 5GSM header.
type NASHeaderView struct {
	ExtendedProtocolDiscriminator uint8
	PduSessionID                  uint8
	PTI                           uint8
	MessageType                   uint8
}

// DecodeNASHeader validates a 5GSM message through the shared Codec facade and
// returns its mandatory header fields plus the closed outcome. A message whose
// body the facade parses and rejects (INVALID/PARTIAL/UNSUPPORTED_IE/
// DUPLICATE_IE) fails closed here too: having a syntactically plausible 4-octet
// header is not enough for the peer to accept N1 that it also forwards and
// correlates.
//
// A 5GSM message type outside the twelve-message lifecycle family is the one
// tolerated case: the facade reports UNSUPPORTED_MESSAGE without parsing the
// body, so for those types only the header is proven and the outcome says so.
func DecodeNASHeader(data []byte) (NASHeaderView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	outcome := outcomeOf(result)
	if result.Header == nil {
		return NASHeaderView{}, outcome, statusError(ErrMalformed, outcome)
	}
	switch result.Status {
	case codec.StatusSuccess:
		// Accepted; the caller records the outcome.
	case codec.StatusNotQualified:
		// The facade could not qualify the message. For the N1 transfer path only
		// the header and its PSI are consumed, so the message is still accepted,
		// but the outcome is marked projection-only and never qualified. Unlike a
		// full business decode this header gate does not require a byte-identical
		// re-encode: a real SMF may legally reorder optional IEs, and rejecting
		// such an N1 part here would be stricter than the transfer contract.
		outcome.ProjectionOnly = true
	case codec.StatusUnsupportedMessage:
		// A 5GSM type outside the twelve-message lifecycle family; the facade
		// does not parse the body for it, so only the header is proven.
	default:
		if result.Status == codec.StatusInvalid || result.Status == codec.StatusPartial {
			return NASHeaderView{}, outcome, statusError(ErrMalformed, outcome)
		}
		return NASHeaderView{}, outcome, statusError(ErrUnsupported, outcome)
	}
	return NASHeaderView{
		ExtendedProtocolDiscriminator: uint8(result.Header.ExtendedProtocolDiscriminator),
		PduSessionID:                  uint8(result.Header.PDUSessionIdentity),
		PTI:                           uint8(result.Header.ProcedureTransactionIdentity),
		MessageType:                   uint8(result.MessageTypeCode),
	}, outcome, nil
}

// DecodeLifecycle decodes any one of the twelve NAS 5GSM PDU Session lifecycle
// message types through the shared Codec facade and returns its header plus the
// closed outcome. It exists so lifecycle coverage can be asserted for the whole
// message family with one entry point; the Mock AMF's own business paths use the
// type-specific decoders above.
func DecodeLifecycle(data []byte) (NASHeaderView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	if result.Header == nil {
		failure := outcomeOf(result)
		return NASHeaderView{}, failure, statusError(ErrMalformed, failure)
	}
	header := NASHeaderView{
		ExtendedProtocolDiscriminator: uint8(result.Header.ExtendedProtocolDiscriminator),
		PduSessionID:                  uint8(result.Header.PDUSessionIdentity),
		PTI:                           uint8(result.Header.ProcedureTransactionIdentity),
		MessageType:                   uint8(result.MessageTypeCode),
	}
	switch result.Status {
	case codec.StatusSuccess, codec.StatusNotQualified:
		outcome, err := acceptNAS(result)
		return header, outcome, err
	default:
		failure := outcomeOf(result)
		return header, failure, statusError(ErrUnsupported, failure)
	}
}

// DecodeReleaseCommand decodes a 0xD3 through the shared Codec facade.
func DecodeReleaseCommand(data []byte) (ReleaseCommandView, Outcome, error) {
	result := codec.DecodeNAS5GSM(data)
	outcome, err := acceptNAS(result)
	if err != nil {
		return ReleaseCommandView{}, outcome, err
	}
	if result.MessageTypeCode != codec.NASMessageCodeReleaseCommand {
		return ReleaseCommandView{}, outcome, statusError(ErrUnsupported, outcome)
	}
	view := ReleaseCommandView{
		PduSessionID: uint8(result.Header.PDUSessionIdentity),
		PTI:          uint8(result.Header.ProcedureTransactionIdentity),
	}
	if value, ok := projectionUint(result.Projection, "cause5gsm"); ok {
		view.Cause5GSM = uint8(value)
	}
	return view, outcome, nil
}

func outcomeOf(result codec.NASFamilyResult) Outcome {
	return Outcome{
		Family:           codec.FamilyNAS,
		Kind:             result.MessageType,
		Status:           string(result.Status),
		Qualified:        result.Qualification.Qualified,
		ReencodeVerified: result.Qualification.ReencodeVerified,
		ExtensionRisk:    result.Qualification.ExtensionRisk,
		Diagnostics:      diagnosticStrings(result.Diagnostics),
	}
}

// decodeQoSFlows projects the facade's QoS flow list into business descriptions.
func decodeQoSFlows(projection map[string]any, key string) ([]QoSFlowDescription, error) {
	entries, ok := projectionList(projection, key)
	if !ok {
		return nil, fmt.Errorf("%w: projection has no %s list", ErrMalformed, key)
	}
	flows := make([]QoSFlowDescription, 0, len(entries))
	seen := make(map[uint8]bool, len(entries))
	for index, entry := range entries {
		qfi, ok := projectionUint(entry, "qfi")
		if !ok || qfi < 1 || qfi > 63 {
			return nil, fmt.Errorf("%w: %s[%d] has no valid qfi", ErrMalformed, key, index)
		}
		if seen[uint8(qfi)] {
			return nil, fmt.Errorf("%w: %s carries duplicate qfi %d", ErrMalformed, key, qfi)
		}
		seen[uint8(qfi)] = true
		description := QoSFlowDescription{QFI: uint8(qfi)}
		if operation, ok := projectionUint(entry, "operation"); ok {
			description.Operation = QoSFlowOperation(operation)
		}
		// Requested QoS publishes an explicitly non-authorized 5QI key; an
		// authorized list publishes fiveQi. Both are preserved verbatim.
		if fiveQI, ok := projectionUint(entry, "fiveQi"); ok {
			description.Parameters = append(description.Parameters,
				QoSFlowParameter{Identifier: QoSFlowParameterFiveQI, FiveQI: uint8(fiveQI)})
		} else if fiveQI, ok := projectionUint(entry, "fiveQiWithoutAuthorization"); ok {
			description.Parameters = append(description.Parameters,
				QoSFlowParameter{Identifier: QoSFlowParameterFiveQI, FiveQI: uint8(fiveQI)})
		}
		for _, rate := range []struct {
			key        string
			identifier QoSFlowParameterIdentifier
		}{
			{"gfbrUplinkBps", QoSFlowParameterGFBRUplink},
			{"gfbrDownlinkBps", QoSFlowParameterGFBRDownlink},
			{"mfbrUplinkBps", QoSFlowParameterMFBRUplink},
			{"mfbrDownlinkBps", QoSFlowParameterMFBRDownlink},
		} {
			bps, ok := projectionUint(entry, rate.key)
			if !ok {
				continue
			}
			bitrate, err := bitrateFromBps(bps)
			if err != nil {
				return nil, fmt.Errorf("%s[%d].%s: %w", key, index, rate.key, err)
			}
			description.Parameters = append(description.Parameters,
				QoSFlowParameter{Identifier: rate.identifier, Bitrate: bitrate})
		}
		flows = append(flows, description)
	}
	return flows, nil
}
