package n2transfer

import (
	"fmt"
	"net"
)

// NGAP PDU session type values from TS 38.413.
type PDUSessionType uint8

const (
	PDUSessionTypeIPv4         PDUSessionType = 0
	PDUSessionTypeIPv6         PDUSessionType = 1
	PDUSessionTypeIPv4v6       PDUSessionType = 2
	PDUSessionTypeEthernet     PDUSessionType = 3
	PDUSessionTypeUnstructured PDUSessionType = 4
)

func (t PDUSessionType) String() string {
	switch t {
	case PDUSessionTypeIPv4:
		return "IPV4"
	case PDUSessionTypeIPv6:
		return "IPV6"
	case PDUSessionTypeIPv4v6:
		return "IPV4V6"
	case PDUSessionTypeEthernet:
		return "ETHERNET"
	case PDUSessionTypeUnstructured:
		return "UNSTRUCTURED"
	default:
		return fmt.Sprintf("PDUSessionType(%d)", uint8(t))
	}
}

// SetupRequest is the bounded projection of an incoming
// PDUSessionResourceSetupRequestTransfer.
type SetupRequest struct {
	UPFAddress     net.IP
	UPFTeid        uint32
	PDUSessionType PDUSessionType
	QosFlowIDs     []uint8
}

const (
	ieIDPDUSessionType          = 134
	ieIDQosFlowSetupRequestList = 136
	ieIDULNGUUPTransportInfo    = 139

	criticalityReject = 0
	criticalityIgnore = 1
	criticalityNotify = 2
)

// AdditionalUL-NGU-UP-TNLInformation (id 126) is a second uplink TNL for the
// same PDU session. It changes which UPF transport is authoritative for the
// F-TEID this peer reports, so it is rejected rather than silently ignored.
const ieIDAdditionalULNGUUPInfo = 126

// setupRequestTransferKnownIEs lists the remaining members of
// PDUSessionResourceSetupRequestTransferIEs (TS 38.413, pinned
// ngap-r19.2.0/38413-j20.asn) that a real SMF may legitimately include and that
// this narrow decoder does not interpret. Their presence is not an unknown-IE
// condition, so they are skipped; a wire criticality that disagrees with the
// specification is still rejected instead of trusted.
var setupRequestTransferKnownIEs = map[uint16]struct {
	name        string
	criticality uint64
}{
	130: {"PDUSessionAggregateMaximumBitRate", criticalityReject},
	127: {"DataForwardingNotPossible", criticalityReject},
	129: {"NetworkInstance", criticalityReject},
	138: {"SecurityIndication", criticalityReject},
	166: {"CommonNetworkInstance", criticalityIgnore},
	22:  {"DirectForwardingPathAvailability", criticalityIgnore},
	195: {"RedundantUL-NGU-UP-TNLInformation", criticalityIgnore},
	186: {"AdditionalRedundantUL-NGU-UP-TNLInformation", criticalityIgnore},
	190: {"RedundantCommonNetworkInstance", criticalityIgnore},
	197: {"RedundantPDUSessionInformation", criticalityIgnore},
	318: {"MBSSessionSetupRequestList", criticalityIgnore},
	394: {"DownlinkTLContainer", criticalityIgnore},
}

// DecodeSetupRequestTransfer decodes the root IEs of a
// PDUSessionResourceSetupRequestTransfer that this test peer can act on.
//
// Interpreted subset: UL-NGU-UP-TNLInformation (gTPTunnel), PDUSessionType, and
// QosFlowSetupRequestList with exactly 1 item whose optional e-RAB-ID and
// iE-Extensions are absent. The other members of the IE set that a real SMF may
// legally include (PDUSessionAggregateMaximumBitRate, SecurityIndication,
// NetworkInstance, DataForwardingNotPossible, the ignore-criticality redundancy
// IEs) are known and are skipped by their open-type length; their wire
// criticality must still match TS 38.413. AdditionalUL-NGU-UP-TNLInformation is
// refused because it would change which uplink transport is authoritative, and
// a genuinely unknown IE with criticality reject fails closed as ErrUnsupported.
// Multi-flow setup requests fail closed instead of being partially interpreted.
func DecodeSetupRequestTransfer(data []byte) (SetupRequest, error) {
	var out SetupRequest
	r := &bitReader{buf: data}

	// PDUSessionResourceSetupRequestTransfer: extension bit.
	ext, err := r.readBit()
	if err != nil {
		return out, err
	}
	if ext != 0 {
		return out, fmt.Errorf("%w: root extension bit set", ErrUnsupported)
	}

	// protocolIEs: ProtocolIE-Container is SEQUENCE (SIZE(0..65535)) OF.
	r.align()
	count, err := r.readBits(16)
	if err != nil {
		return out, err
	}
	if count == 0 {
		return out, fmt.Errorf("%w: empty protocolIEs", ErrMalformed)
	}

	var (
		haveUL, haveType, haveFlows bool
	)
	for i := uint64(0); i < count; i++ {
		id, err := r.readBits(16)
		if err != nil {
			return out, err
		}
		criticality, err := r.readBits(2)
		if err != nil {
			return out, err
		}
		value, err := readOpenType(r)
		if err != nil {
			return out, err
		}
		switch id {
		case ieIDULNGUUPTransportInfo:
			addr, teid, err := decodeUPTransportLayerInformation(value)
			if err != nil {
				return out, fmt.Errorf("UL-NGU-UP-TNLInformation: %w", err)
			}
			out.UPFAddress, out.UPFTeid = addr, teid
			haveUL = true
		case ieIDPDUSessionType:
			pst, err := decodePDUSessionType(value)
			if err != nil {
				return out, fmt.Errorf("PDUSessionType: %w", err)
			}
			out.PDUSessionType = pst
			haveType = true
		case ieIDQosFlowSetupRequestList:
			qfis, err := decodeQosFlowSetupRequestList(value)
			if err != nil {
				return out, fmt.Errorf("QosFlowSetupRequestList: %w", err)
			}
			out.QosFlowIDs = qfis
			haveFlows = true
		default:
			if id == ieIDAdditionalULNGUUPInfo {
				return out, fmt.Errorf("%w: AdditionalUL-NGU-UP-TNLInformation (id %d) is not supported",
					ErrUnsupported, id)
			}
			spec, known := setupRequestTransferKnownIEs[uint16(id)]
			if !known {
				if criticality == criticalityReject {
					return out, fmt.Errorf("%w: unknown IE id %d with criticality reject", ErrUnsupported, id)
				}
				_ = criticalityNotify // notify/ignore IEs are safely skipped.
				continue
			}
			if criticality != spec.criticality {
				return out, fmt.Errorf("%w: IE %s (id %d) criticality %d, specification %d",
					ErrMalformed, spec.name, id, criticality, spec.criticality)
			}
			// Known, specification-legal and not interpreted by this peer.
		}
	}
	if !haveUL || !haveType || !haveFlows {
		return out, fmt.Errorf("%w: missing mandatory IE (ul=%t type=%t flows=%t)", ErrMalformed, haveUL, haveType, haveFlows)
	}
	if r.remaining() >= 8 {
		return out, fmt.Errorf("%w: %d trailing bits after protocolIEs", ErrMalformed, r.remaining())
	}
	return out, nil
}

// readOpenType reads an APER open type: octet-aligned length determinant then
// that many octets. Fragmentation (length >= 16K) is rejected.
func readOpenType(r *bitReader) ([]byte, error) {
	r.align()
	first, err := r.readBits(8)
	if err != nil {
		return nil, err
	}
	var length int
	if first&0x80 == 0 {
		length = int(first)
	} else {
		if first&0x40 != 0 {
			return nil, fmt.Errorf("%w: fragmented open type length", ErrUnsupported)
		}
		second, err := r.readBits(8)
		if err != nil {
			return nil, err
		}
		length = int(first&0x3f)<<8 | int(second)
	}
	return r.readOctets(length)
}

func decodeUPTransportLayerInformation(value []byte) (net.IP, uint32, error) {
	r := &bitReader{buf: value}
	choice, err := r.readBit()
	if err != nil {
		return nil, 0, err
	}
	if choice != 0 {
		return nil, 0, fmt.Errorf("%w: UPTransportLayerInformation choice %d is not gTPTunnel", ErrUnsupported, choice)
	}
	ext, err := r.readBit()
	if err != nil {
		return nil, 0, err
	}
	if ext != 0 {
		return nil, 0, fmt.Errorf("%w: GTPTunnel extension bit set", ErrUnsupported)
	}
	if _, err := r.readBit(); err != nil { // iE-Extensions optional
		return nil, 0, err
	}
	addr, err := decodeTransportLayerAddress(r)
	if err != nil {
		return nil, 0, err
	}
	teidBytes, err := r.readOctets(4)
	if err != nil {
		return nil, 0, err
	}
	teid := uint32(teidBytes[0])<<24 | uint32(teidBytes[1])<<16 | uint32(teidBytes[2])<<8 | uint32(teidBytes[3])
	if teid == 0 {
		return nil, 0, fmt.Errorf("%w: zero GTP-TEID", ErrMalformed)
	}
	return addr, teid, nil
}

func decodeTransportLayerAddress(r *bitReader) (net.IP, error) {
	ext, err := r.readBit()
	if err != nil {
		return nil, err
	}
	if ext != 0 {
		return nil, fmt.Errorf("%w: TransportLayerAddress extension bit set", ErrUnsupported)
	}
	offset, err := r.readBits(8)
	if err != nil {
		return nil, err
	}
	bitLen := int(offset) + 1
	if bitLen != 32 && bitLen != 128 {
		return nil, fmt.Errorf("%w: TransportLayerAddress bit length %d", ErrUnsupported, bitLen)
	}
	raw, err := r.readOctets(bitLen / 8)
	if err != nil {
		return nil, err
	}
	return net.IP(raw), nil
}

func decodePDUSessionType(value []byte) (PDUSessionType, error) {
	r := &bitReader{buf: value}
	ext, err := r.readBit()
	if err != nil {
		return 0, err
	}
	if ext != 0 {
		return 0, fmt.Errorf("%w: PDUSessionType extension bit set", ErrUnsupported)
	}
	v, err := r.readBits(3)
	if err != nil {
		return 0, err
	}
	if v > uint64(PDUSessionTypeUnstructured) {
		return 0, fmt.Errorf("%w: PDUSessionType value %d", ErrUnsupported, v)
	}
	return PDUSessionType(v), nil
}

func decodeQosFlowSetupRequestList(value []byte) ([]uint8, error) {
	r := &bitReader{buf: value}
	// SEQUENCE (SIZE(1..64)) OF: count-1 in 6 bits.
	offset, err := r.readBits(6)
	if err != nil {
		return nil, err
	}
	count := int(offset) + 1
	if count != 1 {
		// A second item's QFI follows the first item's mandatory
		// QosFlowLevelQosParameters tree, which this narrow decoder does not
		// interpret. Multi-flow requests fail closed instead of being guessed.
		return nil, fmt.Errorf("%w: %d QoS flows in the setup request; this decoder supports exactly 1",
			ErrUnsupported, count)
	}
	// QosFlowSetupRequestItem ::= SEQUENCE {
	//   qosFlowIdentifier QosFlowIdentifier,
	//   qosFlowLevelQosParameters QosFlowLevelQosParameters,
	//   e-RAB-ID E-RAB-ID OPTIONAL,
	//   iE-Extensions ProtocolExtensionContainer OPTIONAL,
	//   ... }
	// APER preamble order is: optional presence bits in declaration order,
	// then the extension bit.
	erabPresent, err := r.readBit()
	if err != nil {
		return nil, err
	}
	extensionsPresent, err := r.readBit()
	if err != nil {
		return nil, err
	}
	itemExt, err := r.readBit()
	if err != nil {
		return nil, err
	}
	if itemExt != 0 {
		return nil, fmt.Errorf("%w: QosFlowSetupRequestItem extension additions are not supported", ErrUnsupported)
	}
	if erabPresent != 0 || extensionsPresent != 0 {
		return nil, fmt.Errorf("%w: QosFlowSetupRequestItem optional e-RAB-ID/iE-Extensions are not supported", ErrUnsupported)
	}
	qfi, err := decodeQosFlowIdentifier(r)
	if err != nil {
		return nil, err
	}
	// The mandatory QosFlowLevelQosParameters tree follows. This decoder does
	// not interpret it (documented narrow scope), but it must be present: an
	// item with no QoS parameters left would be truncated.
	if r.remaining() < 8 {
		return nil, fmt.Errorf("%w: truncated QosFlowLevelQosParameters (%d bits left)", ErrMalformed, r.remaining())
	}
	return []uint8{qfi}, nil
}

// decodeQosFlowIdentifier reads QosFlowIdentifier ::= INTEGER (0..63, ...).
func decodeQosFlowIdentifier(r *bitReader) (uint8, error) {
	ext, err := r.readBit()
	if err != nil {
		return 0, err
	}
	if ext != 0 {
		return 0, fmt.Errorf("%w: QosFlowIdentifier extension bit set", ErrUnsupported)
	}
	qfi, err := r.readBits(6)
	if err != nil {
		return 0, err
	}
	if qfi == 0 || qfi > 63 {
		return 0, fmt.Errorf("%w: QFI %d outside 1..63", ErrMalformed, qfi)
	}
	return uint8(qfi), nil
}
