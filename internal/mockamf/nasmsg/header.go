package nasmsg

import (
	nasmessage "github.com/free5gc/nas/message"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// Header is the 5GSM message header projection used for SBI consistency checks:
// the extended protocol discriminator, PDU session identity, PTI and message
// type.
type Header struct {
	PDUSessionID uint8
	PTI          uint8
	MessageType  uint8
}

// DecodeHeader validates that the N1 octets are a 5GSM message the pinned
// Free5GC decoder recognises and projects the header.
//
// A PARTIAL decode is accepted here: the SBI correlation only needs the header,
// and the caller keeps the original bytes authoritative. An input the upstream
// decoder cannot classify at all (non-5GSM EPD, unknown message type, duplicate
// or malformed IE) is rejected.
func DecodeHeader(raw []byte) (Header, Evidence, error) {
	var out Header
	result := codec.DecodeNAS(raw)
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
	case codec.StatusSuccess, codec.StatusPartial, codec.StatusNotQualified:
	case codec.StatusDuplicateIE, codec.StatusUnsupportedIE:
		return out, evidence, rejection(result.Status, "N1 message has an unsupported or duplicate IE", result.Diagnostics)
	default:
		return out, evidence, rejection(result.Status, "N1 message is not a recognised 5GSM message", result.Diagnostics)
	}
	msg, ok := result.Decoded.(nasmessage.GSMMessage)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid, "decoded message is not a 5GSM message", result.Diagnostics)
	}
	out.PDUSessionID = msg.PDUSessionID()
	out.PTI = msg.ProcedureTransactionID()
	out.MessageType = uint8(msg.MsgType())
	evidence.MessageType = out.MessageType
	if out.PDUSessionID < 1 || out.PDUSessionID > 15 {
		return Header{}, evidence, rejection(codec.StatusInvalid,
			"N1 PDU session identity is outside 1..15", result.Diagnostics)
	}
	if out.PTI > 254 {
		return Header{}, evidence, rejection(codec.StatusInvalid, "N1 PTI is above 254", result.Diagnostics)
	}
	return out, evidence, nil
}
