package nasmsg

import (
	"fmt"

	nasmessage "github.com/free5gc/nas/message"
	nasie "github.com/free5gc/nas/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// EstablishmentRequest is the UE-side PDU Session Establishment Request the
// Mock AMF builds from a scenario.
//
// ePCO is deliberately not part of this projection: the Phase B facade refuses
// to encode a message whose ePCO is present (the pinned Free5GC ePCO projection
// is structured and lossy), and it cannot decode the opaque ePCO body the Mock
// AMF scenario carries. A scenario that configures ePCO is built and verified by
// the scoped protocol/nas5gsm path in the Mock AMF runner; this package stays
// facade-only. See ca-client-tools#38 / #42.
type EstablishmentRequest struct {
	PduSessionID   uint8
	PTI            uint8
	PduSessionType PduSessionType
	SSCMode        SSCMode
}

// EncodeEstablishmentRequest encodes a PDU Session Establishment Request without
// ePCO through the unified codec facade.
func EncodeEstablishmentRequest(req EstablishmentRequest) ([]byte, error) {
	if err := validateHeader(req.PduSessionID, req.PTI); err != nil {
		return nil, err
	}
	if !req.PduSessionType.Valid() {
		return nil, fmt.Errorf("pduSessionType %d is not a valid PDU session type", req.PduSessionType)
	}
	if !req.SSCMode.Valid() {
		return nil, fmt.Errorf("sscMode %d is outside 1..3", req.SSCMode)
	}
	msg := &nasmessage.PDUSessEstReq{
		PDUSessId: req.PduSessionID,
		PTI:       req.PTI,
		// TS 24.501 makes the integrity protection maximum data rate mandatory.
		// The Mock AMF is a test peer, so both directions advertise the
		// "not supported" value 0xff, matching the vectors this peer has always
		// sent.
		IntegrityProtectionMaxDataRate: &nasie.IntegrityProtectionMaxDataRate{Uplink: 0xff, Downlink: 0xff},
		PDUSessType:                    &nasie.PDUSessType{Value: uint8(req.PduSessionType)},
		SSCMode:                        &nasie.SSCMode{Mode: uint8(req.SSCMode)},
	}
	return encode(msg)
}

// DecodeEstablishmentRequest decodes a PDU Session Establishment Request and
// projects its header, PDU session type and SSC mode.
//
// A message carrying ePCO is rejected as NOT_QUALIFIED rather than projected:
// the typed Free5GC ePCO is structured and does not reproduce the original
// octets, so no ePCO field is claimed here.
func DecodeEstablishmentRequest(raw []byte) (EstablishmentRequest, Evidence, error) {
	var out EstablishmentRequest
	result := codec.DecodeNAS(raw)
	evidence, err := requireDecoded(result)
	if err != nil {
		return out, evidence, err
	}
	msg, ok := result.Decoded.(*nasmessage.PDUSessEstReq)
	if !ok || msg == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"decoded message is not a PDU Session Establishment Request", result.Diagnostics)
	}
	evidence.MessageType = MessageTypePDUSessionEstablishmentRequest
	if msg.PDUSessType == nil || msg.SSCMode == nil {
		return out, evidence, rejection(codec.StatusInvalid,
			"PDU session type or SSC mode IE is absent", result.Diagnostics)
	}
	out.PduSessionID = msg.PDUSessId
	out.PTI = msg.PTI
	out.PduSessionType = PduSessionType(msg.PDUSessType.Value)
	out.SSCMode = SSCMode(msg.SSCMode.Mode)
	if err := validateHeader(out.PduSessionID, out.PTI); err != nil {
		return EstablishmentRequest{}, evidence, err
	}
	if !out.PduSessionType.Valid() {
		return EstablishmentRequest{}, evidence, fmt.Errorf("pduSessionType %d is not a valid PDU session type", out.PduSessionType)
	}
	if !out.SSCMode.Valid() {
		return EstablishmentRequest{}, evidence, fmt.Errorf("sscMode %d is outside 1..3", out.SSCMode)
	}
	return out, evidence, nil
}

func validateHeader(pduSessionID, pti uint8) error {
	if pduSessionID < 1 || pduSessionID > 15 {
		return fmt.Errorf("pduSessionId %d outside 1..15", pduSessionID)
	}
	if pti > 254 {
		return fmt.Errorf("pti %d outside 0..254", pti)
	}
	return nil
}
