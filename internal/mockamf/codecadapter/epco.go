package codecadapter

import (
	"fmt"

	"github.com/free5gc/nas/ie"
)

// Extended protocol configuration options (ePCO) are the one NAS IE where the
// Mock AMF cannot preserve every configured byte: the pinned Free5GC value type
// models the MS->network request options as a fixed set of flags, not as an
// opaque option list. The Mock AMF therefore translates only the option subset
// the shared Codec facade can encode losslessly and fails every other option
// closed with the exact protocol identifier. No hand-written ePCO encoder is
// used to bypass that boundary, and a decoded message carrying ePCO stays
// NOT_QUALIFIED (projection-only) because the facade does not project the IE.
const (
	epcoProtocolPCSCFIPv6AddrReq    = 0x0001
	epcoProtocolIMCNSubsystemFlag   = 0x0002
	epcoProtocolDNSServerIPv6Req    = 0x0003
	epcoProtocolPCSCFIPv4AddrReq    = 0x000c
	epcoProtocolDNSServerIPv4Req    = 0x000d
	epcoProtocolIPv4LinkMTUReq      = 0x0010
	epcoProtocolUEStatusPSDataOff   = 0x0017
	epcoUEStatus3GPPPSDataOffDeact  = 1
	epcoUEStatus3GPPPSDataOffActive = 2
)

// ValidateEPCO checks that raw is a well-formed option list ({protocol id,
// length, value} repeated) and that every option is representable by the shared
// Codec facade.
func ValidateEPCO(raw []byte) error {
	if len(raw) > 0xffff {
		return fmt.Errorf("%w: ePCO length %d exceeds 65535", ErrInvalidField, len(raw))
	}
	_, err := epcoFromRaw(raw)
	return err
}

// epcoFromRaw translates a raw option list into the pinned Free5GC MS->network
// ePCO value. Options are accepted in any order; the facade's value type writes
// them in the canonical TS 24.008 order, so the encoded IE is deterministic but
// the original option order is not preserved.
func epcoFromRaw(raw []byte) (*ie.ExtendedProtCfgOpts, error) {
	opts := &ie.ExtCfgOptFromMs{}
	seen := make(map[uint16]bool)
	for offset := 0; offset < len(raw); {
		if len(raw)-offset < 3 {
			return nil, fmt.Errorf("%w: truncated ePCO option header at offset %d", ErrMalformed, offset)
		}
		protocolID := uint16(raw[offset])<<8 | uint16(raw[offset+1])
		length := int(raw[offset+2])
		start := offset + 3
		if len(raw)-start < length {
			return nil, fmt.Errorf("%w: ePCO option 0x%04x length %d exceeds remaining %d at offset %d",
				ErrMalformed, protocolID, length, len(raw)-start, offset)
		}
		value := raw[start : start+length]
		if seen[protocolID] {
			return nil, fmt.Errorf("%w: duplicate ePCO protocol identifier 0x%04x", ErrMalformed, protocolID)
		}
		seen[protocolID] = true
		switch protocolID {
		case epcoProtocolPCSCFIPv6AddrReq, epcoProtocolIMCNSubsystemFlag,
			epcoProtocolDNSServerIPv6Req, epcoProtocolPCSCFIPv4AddrReq,
			epcoProtocolDNSServerIPv4Req, epcoProtocolIPv4LinkMTUReq:
			if length != 0 {
				return nil, unsupportedEPCO(protocolID, value)
			}
			switch protocolID {
			case epcoProtocolDNSServerIPv6Req:
				opts.DNSV6Req = true
			case epcoProtocolPCSCFIPv4AddrReq:
				opts.P_CSCF_IPv4AddrReq = true
			case epcoProtocolDNSServerIPv4Req:
				opts.DNSV4Req = true
			case epcoProtocolIPv4LinkMTUReq:
				opts.IPv4LinkMTUReq = true
			default:
				// PCSCF IPv6 and the IMCN flag are well-formed MS options that the
				// pinned Free5GC value type cannot represent at all.
				return nil, unsupportedEPCO(protocolID, value)
			}
		case epcoProtocolUEStatusPSDataOff:
			if length != 1 {
				return nil, unsupportedEPCO(protocolID, value)
			}
			switch value[0] {
			case epcoUEStatus3GPPPSDataOffDeact:
				opts.UEStatus3GPPPSDataOff = ie.UEStatus3GPPPSDataOff_Deactivate
			case epcoUEStatus3GPPPSDataOffActive:
				opts.UEStatus3GPPPSDataOff = ie.UEStatus3GPPPSDataOff_Activate
			default:
				return nil, fmt.Errorf("%w: ePCO UE status 3GPP PS data off value 0x%02x",
					ErrUnsupported, value[0])
			}
		default:
			return nil, unsupportedEPCO(protocolID, value)
		}
		offset = start + length
	}
	return &ie.ExtendedProtCfgOpts{FromMs: opts}, nil
}

// unsupportedEPCO is the explicit projection-only boundary for one configured
// option. The Mock AMF cannot encode it through the shared facade, so it refuses
// to fabricate it locally.
func unsupportedEPCO(protocolID uint16, value []byte) error {
	return fmt.Errorf("%w: ePCO protocol identifier 0x%04x with %d value octet(s) is not representable by the shared Codec facade (projection-only; no local encoder)",
		ErrUnsupported, protocolID, len(value))
}
