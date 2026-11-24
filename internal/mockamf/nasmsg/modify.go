package nasmsg

import (
	"fmt"
	"strconv"
	"strings"

	nasmessage "github.com/free5gc/nas/message"
	nasie "github.com/free5gc/nas/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// ModificationRequest is the UE-side PDU Session Modification Request (0xc9)
// limited to the requested QoS flow descriptions subset that the pinned
// OpenAMSM decoder/handler consumes.
type ModificationRequest struct {
	PduSessionID        uint8
	PTI                 uint8
	QoSFlowDescriptions []QoSFlowDescription
}

// ModificationCommand is the SMF-side PDU Session Modification Command (0xcb)
// projection used to correlate the procedure: the header plus the Authorized
// QoS flow descriptions.
type ModificationCommand struct {
	PduSessionID                  uint8
	PTI                           uint8
	AuthorizedQoSFlowDescriptions []QoSFlowDescription
}

// ModificationComplete is the UE-side PDU Session Modification Complete (0xcc).
// The peer emits and accepts the header-only form.
type ModificationComplete struct {
	PduSessionID uint8
	PTI          uint8
}

// EncodeModificationRequest encodes a PDU Session Modification Request carrying
// the requested QoS flow descriptions.
func EncodeModificationRequest(req ModificationRequest) ([]byte, error) {
	if err := validateHeader(req.PduSessionID, req.PTI); err != nil {
		return nil, err
	}
	if len(req.QoSFlowDescriptions) == 0 {
		return nil, fmt.Errorf("modification request requires at least one QoS flow description")
	}
	descs, err := qosFlowDescs(req.QoSFlowDescriptions)
	if err != nil {
		return nil, err
	}
	msg := &nasmessage.PDUSessModReq{
		PDUSessId:      req.PduSessionID,
		PTI:            req.PTI,
		ReqQosFlowDescs: descs,
	}
	return encode(msg)
}

// DecodeModificationRequest decodes the requested QoS flow descriptions of a
// PDU Session Modification Request.
func DecodeModificationRequest(raw []byte) (ModificationRequest, Evidence, error) {
	var out ModificationRequest
	result := codec.DecodeNAS(raw)
	evidence, err := requireDecoded(result)
	if err != nil {
		return out, evidence, err
	}
	msg, ok := result.Decoded.(*nasmessage.PDUSessModReq)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"decoded message is not a PDU Session Modification Request", result.Diagnostics)
	}
	evidence.MessageType = MessageTypePDUSessionModificationRequest
	if err := validateHeader(msg.PDUSessId, msg.PTI); err != nil {
		return ModificationRequest{}, evidence, err
	}
	descs, err := projectQosFlowDescs(msg.ReqQosFlowDescs)
	if err != nil {
		return ModificationRequest{}, evidence, err
	}
	if len(descs) == 0 {
		return ModificationRequest{}, evidence, fmt.Errorf("modification request has no requested QoS flow descriptions")
	}
	out.PduSessionID, out.PTI, out.QoSFlowDescriptions = msg.PDUSessId, msg.PTI, descs
	return out, evidence, nil
}

// EncodeModificationCommand encodes a PDU Session Modification Command carrying
// the authorized QoS flow descriptions. The Mock AMF itself only decodes this
// message; the encoder exists so its test SMF can answer a UE-requested
// modification with a real 5GSM message instead of patching the message type of
// an encoded request.
func EncodeModificationCommand(cmd ModificationCommand) ([]byte, error) {
	if err := validateHeader(cmd.PduSessionID, cmd.PTI); err != nil {
		return nil, err
	}
	if len(cmd.AuthorizedQoSFlowDescriptions) == 0 {
		return nil, fmt.Errorf("modification command requires at least one QoS flow description")
	}
	descs, err := qosFlowDescs(cmd.AuthorizedQoSFlowDescriptions)
	if err != nil {
		return nil, err
	}
	msg := &nasmessage.PDUSessModCmd{
		PDUSessId:         cmd.PduSessionID,
		PTI:               cmd.PTI,
		AuthoQosFlowDescs: descs,
	}
	return encode(msg)
}

// DecodeModificationCommand decodes a PDU Session Modification Command and
// projects the header plus the Authorized QoS flow descriptions. Other IEs are
// decoded by the facade but are not projected; the peer only needs the
// authorized flows to correlate the transaction.
func DecodeModificationCommand(raw []byte) (ModificationCommand, Evidence, error) {
	var out ModificationCommand
	result := codec.DecodeNAS(raw)
	evidence, err := requireDecoded(result)
	if err != nil {
		return out, evidence, err
	}
	msg, ok := result.Decoded.(*nasmessage.PDUSessModCmd)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"decoded message is not a PDU Session Modification Command", result.Diagnostics)
	}
	evidence.MessageType = MessageTypePDUSessionModificationCommand
	if err := validateHeader(msg.PDUSessId, msg.PTI); err != nil {
		return ModificationCommand{}, evidence, err
	}
	descs, err := projectQosFlowDescs(msg.AuthoQosFlowDescs)
	if err != nil {
		return ModificationCommand{}, evidence, err
	}
	out.PduSessionID, out.PTI, out.AuthorizedQoSFlowDescriptions = msg.PDUSessId, msg.PTI, descs
	return out, evidence, nil
}

// EncodeModificationComplete encodes the header-only PDU Session Modification
// Complete.
func EncodeModificationComplete(req ModificationComplete) ([]byte, error) {
	if err := validateHeader(req.PduSessionID, req.PTI); err != nil {
		return nil, err
	}
	return encode(&nasmessage.PDUSessModComplete{PDUSessId: req.PduSessionID, PTI: req.PTI})
}

// DecodeModificationComplete validates a PDU Session Modification Complete and
// rejects forms carrying parameters this peer does not model.
func DecodeModificationComplete(raw []byte) (ModificationComplete, Evidence, error) {
	var out ModificationComplete
	result := codec.DecodeNAS(raw)
	evidence, err := requireDecoded(result)
	if err != nil {
		return out, evidence, err
	}
	msg, ok := result.Decoded.(*nasmessage.PDUSessModComplete)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"decoded message is not a PDU Session Modification Complete", result.Diagnostics)
	}
	evidence.MessageType = MessageTypePDUSessionModificationComplete
	if msg.ExtendedProtCfgOpts != nil || msg.PortMgmtInfoCntr != nil {
		return out, evidence, rejection(codec.StatusUnsupportedIE,
			"modification complete carries an IE this peer does not model", result.Diagnostics)
	}
	if err := validateHeader(msg.PDUSessId, msg.PTI); err != nil {
		return ModificationComplete{}, evidence, err
	}
	out.PduSessionID, out.PTI = msg.PDUSessId, msg.PTI
	return out, evidence, nil
}

// qosFlowDescs converts the projection into the pinned Free5GC typed IE.
func qosFlowDescs(descriptions []QoSFlowDescription) (*nasie.QosFlowDescs, error) {
	out := &nasie.QosFlowDescs{Descs: make([]nasie.QosFlowDesc, 0, len(descriptions))}
	seen := make(map[uint8]struct{}, len(descriptions))
	for _, d := range descriptions {
		if err := validateQoSFlowDescription(d); err != nil {
			return nil, err
		}
		if _, dup := seen[d.QFI]; dup {
			return nil, fmt.Errorf("duplicate QoS flow description for QFI %d", d.QFI)
		}
		seen[d.QFI] = struct{}{}
		desc := nasie.QosFlowDesc{
			QFI:    d.QFI,
			OpCode: nasie.QfdOpCode(d.Operation),
		}
		if d.ReplaceAll {
			desc.EBit = nasie.QfdEbit_ReplacePrevParam
		}
		for _, p := range d.Parameters {
			switch p.Identifier {
			case QoSFlowParameterFiveQI:
				desc.FiveQI = p.FiveQI
			case QoSFlowParameterGFBRUplink:
				desc.GFBRUplink = p.Bitrate.String()
			case QoSFlowParameterGFBRDownlink:
				desc.GFBRDownlink = p.Bitrate.String()
			case QoSFlowParameterMFBRUplink:
				desc.MFBRUplink = p.Bitrate.String()
			case QoSFlowParameterMFBRDownlink:
				desc.MFBRDownlink = p.Bitrate.String()
			default:
				return nil, fmt.Errorf("QoS flow parameter identifier %d is not supported", p.Identifier)
			}
		}
		out.Descs = append(out.Descs, desc)
	}
	return out, nil
}

// projectQosFlowDescs converts the pinned Free5GC typed IE into the projection.
func projectQosFlowDescs(descs *nasie.QosFlowDescs) ([]QoSFlowDescription, error) {
	if descs == nil {
		return nil, nil
	}
	out := make([]QoSFlowDescription, 0, len(descs.Descs))
	seen := make(map[uint8]struct{}, len(descs.Descs))
	for _, d := range descs.Descs {
		if d.QFI < 1 || d.QFI > 63 {
			return nil, fmt.Errorf("QFI %d is outside 1..63", d.QFI)
		}
		if _, dup := seen[d.QFI]; dup {
			return nil, fmt.Errorf("duplicate QoS flow description for QFI %d", d.QFI)
		}
		seen[d.QFI] = struct{}{}
		description := QoSFlowDescription{
			QFI:        d.QFI,
			Operation:  QoSFlowOperation(d.OpCode),
			ReplaceAll: d.EBit == nasie.QfdEbit_ReplacePrevParam,
		}
		if !description.Operation.Valid() {
			return nil, fmt.Errorf("QoS flow operation %d for QFI %d", d.OpCode, d.QFI)
		}
		if d.FiveQI != uint8(nasie.Qfd_Reserved1) {
			description.Parameters = append(description.Parameters, QoSFlowParameter{
				Identifier: QoSFlowParameterFiveQI, FiveQI: d.FiveQI,
			})
		}
		for _, param := range []struct {
			identifier QoSFlowParameterIdentifier
			value      string
		}{
			{QoSFlowParameterGFBRUplink, d.GFBRUplink},
			{QoSFlowParameterGFBRDownlink, d.GFBRDownlink},
			{QoSFlowParameterMFBRUplink, d.MFBRUplink},
			{QoSFlowParameterMFBRDownlink, d.MFBRDownlink},
		} {
			if param.value == "" {
				continue
			}
			bps, err := parseBitrateString(param.value)
			if err != nil {
				return nil, fmt.Errorf("QFI %d parameter %d: %w", d.QFI, param.identifier, err)
			}
			bitrate, err := qosFlowBitrateFromBps(bps)
			if err != nil {
				return nil, fmt.Errorf("QFI %d parameter %d: %w", d.QFI, param.identifier, err)
			}
			description.Parameters = append(description.Parameters, QoSFlowParameter{
				Identifier: param.identifier, Bitrate: bitrate,
			})
		}
		if len(description.Parameters) > MaxQoSFlowParameters {
			return nil, fmt.Errorf("QFI %d carries %d QoS flow parameters, above %d",
				d.QFI, len(description.Parameters), MaxQoSFlowParameters)
		}
		if err := validateQoSFlowDescription(description); err != nil {
			return nil, err
		}
		out = append(out, description)
	}
	return out, nil
}

func validateQoSFlowDescription(d QoSFlowDescription) error {
	if d.QFI < 1 || d.QFI > 63 {
		return fmt.Errorf("qfi %d outside 1..63", d.QFI)
	}
	if !d.Operation.Valid() {
		return fmt.Errorf("qos flow operation %d", d.Operation)
	}
	if len(d.Parameters) > MaxQoSFlowParameters {
		return fmt.Errorf("%d qos flow parameters exceed %d", len(d.Parameters), MaxQoSFlowParameters)
	}
	switch d.Operation {
	case QoSFlowOperationDelete:
		if len(d.Parameters) != 0 || d.ReplaceAll {
			return fmt.Errorf("delete qos flow description must not carry parameters")
		}
	case QoSFlowOperationCreate:
		if len(d.Parameters) == 0 || !d.ReplaceAll {
			return fmt.Errorf("create qos flow description requires E=1 and a parameter list")
		}
	case QoSFlowOperationModify:
		if len(d.Parameters) == 0 {
			return fmt.Errorf("modify qos flow description requires a parameter list")
		}
	}
	seen := make(map[QoSFlowParameterIdentifier]bool, len(d.Parameters))
	for _, p := range d.Parameters {
		if seen[p.Identifier] {
			return fmt.Errorf("duplicate qos flow parameter identifier %d", p.Identifier)
		}
		seen[p.Identifier] = true
		switch p.Identifier {
		case QoSFlowParameterFiveQI:
			if p.FiveQI < 1 {
				return fmt.Errorf("5qi %d", p.FiveQI)
			}
		case QoSFlowParameterGFBRUplink, QoSFlowParameterGFBRDownlink,
			QoSFlowParameterMFBRUplink, QoSFlowParameterMFBRDownlink:
			if _, ok := bitrateUnitScale(p.Bitrate.Unit); !ok {
				return fmt.Errorf("bitrate unit %d is outside 1..25", p.Bitrate.Unit)
			}
		default:
			return fmt.Errorf("qos flow parameter identifier %d", p.Identifier)
		}
	}
	return nil
}

// parseBitrateString converts a Free5GC bitrate string ("200 Kbps",
// "1 Gbps") into bits per second.
func parseBitrateString(value string) (uint64, error) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return 0, fmt.Errorf("bitrate %q is not a value and a unit", value)
	}
	number, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("bitrate %q has a non-numeric value", value)
	}
	var scale uint64
	switch strings.ToLower(fields[1]) {
	case "bps":
		scale = 1
	case "kbps":
		scale = 1000
	case "mbps":
		scale = 1000 * 1000
	case "gbps":
		scale = 1000 * 1000 * 1000
	case "tbps":
		scale = 1000 * 1000 * 1000 * 1000
	case "pbps":
		scale = 1000 * 1000 * 1000 * 1000 * 1000
	default:
		return 0, fmt.Errorf("bitrate %q has an unsupported unit", value)
	}
	return number * scale, nil
}

// qosFlowBitrateFromBps finds the exact TS 24.501 (value, unit) representation
// of a bitrate in bits per second.
func qosFlowBitrateFromBps(bps uint64) (QoSFlowBitrate, error) {
	if bps == 0 || bps%1000 != 0 {
		return QoSFlowBitrate{}, fmt.Errorf("bitrate %d bps is not representable", bps)
	}
	kbps := bps / 1000
	for unit := uint64(1); unit <= 25; unit++ {
		if kbps%(1<<(2*(unit-1))) != 0 {
			continue
		}
		if value := kbps / (1 << (2 * (unit - 1))); value <= 0xffff {
			return QoSFlowBitrate{Value: uint16(value), Unit: uint8(unit)}, nil
		}
	}
	return QoSFlowBitrate{}, fmt.Errorf("bitrate %d bps is not representable", bps)
}

