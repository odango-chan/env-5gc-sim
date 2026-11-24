package nasmsg

import (
	nasmessage "github.com/free5gc/nas/message"
	nasie "github.com/free5gc/nas/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// ReleaseRequest is the UE-side PDU Session Release Request. The peer emits the
// header-only form TS 24.501 permits.
type ReleaseRequest struct {
	PduSessionID uint8
	PTI          uint8
}

// ReleaseComplete is the UE-side PDU Session Release Complete (header only).
type ReleaseComplete struct {
	PduSessionID uint8
	PTI          uint8
}

// ReleaseCommand is the decoded SMF-side PDU Session Release Command header.
type ReleaseCommand struct {
	PduSessionID uint8
	PTI          uint8
}

// EncodeReleaseRequest encodes a 5GSM PDU Session Release Request.
func EncodeReleaseRequest(req ReleaseRequest) ([]byte, error) {
	if err := validateHeader(req.PduSessionID, req.PTI); err != nil {
		return nil, err
	}
	return encode(&nasmessage.PDUSessRelReq{PDUSessId: req.PduSessionID, PTI: req.PTI})
}

// EncodeReleaseComplete encodes a 5GSM PDU Session Release Complete.
func EncodeReleaseComplete(req ReleaseComplete) ([]byte, error) {
	if err := validateHeader(req.PduSessionID, req.PTI); err != nil {
		return nil, err
	}
	return encode(&nasmessage.PDUSessRelComplete{PDUSessId: req.PduSessionID, PTI: req.PTI})
}

// EncodeReleaseCommand encodes a 5GSM PDU Session Release Command carrying the
// mandatory Cause 5GSM. The Mock AMF itself only decodes this message; the
// encoder exists so its test SMF answers a UE-requested release with a real
// 5GSM message instead of a hand-assembled octet string.
func EncodeReleaseCommand(cmd ReleaseCommand, cause uint8) ([]byte, error) {
	if err := validateHeader(cmd.PduSessionID, cmd.PTI); err != nil {
		return nil, err
	}
	msg := &nasmessage.PDUSessRelCmd{
		PDUSessId: cmd.PduSessionID,
		PTI:       cmd.PTI,
		Cause5GSM: &nasie.Cause5GSM{Value: cause},
	}
	return encode(msg)
}

// DecodeReleaseCommand decodes a 5GSM PDU Session Release Command and projects
// its header. Optional IEs are decoded by the facade but not projected: the peer
// only correlates the command with the session and PTI.
func DecodeReleaseCommand(raw []byte) (ReleaseCommand, Evidence, error) {
	var out ReleaseCommand
	result := codec.DecodeNAS(raw)
	evidence, err := requireDecoded(result)
	if err != nil {
		return out, evidence, err
	}
	msg, ok := result.Decoded.(*nasmessage.PDUSessRelCmd)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"decoded message is not a PDU Session Release Command", result.Diagnostics)
	}
	evidence.MessageType = MessageTypePDUSessionReleaseCommand
	if err := validateHeader(msg.PDUSessId, msg.PTI); err != nil {
		return ReleaseCommand{}, evidence, err
	}
	out.PduSessionID, out.PTI = msg.PDUSessId, msg.PTI
	return out, evidence, nil
}
