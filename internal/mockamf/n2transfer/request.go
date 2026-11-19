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

// DecodeSetupRequestTransfer decodes the mandatory root IEs of a
// PDUSessionResourceSetupRequestTransfer.
//
// First-slice restriction: the QoS Flow Setup Request List must contain exactly
// one item. Multi-QFI setup requests are rejected as unsupported rather than
// partially decoded.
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
			if criticality == criticalityReject {
				return out, fmt.Errorf("%w: unknown IE id %d with criticality reject", ErrUnsupported, id)
			}
			_ = criticalityNotify // notify/ignore IEs are safely skipped.
		}
	}
	if !haveUL || !haveType || !haveFlows {
		return out, fmt.Errorf("%w: missing mandatory IE (ul=%t type=%t flows=%t)", ErrMalformed, haveUL, haveType, haveFlows)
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
		return nil, fmt.Errorf("%w: %d QoS flows in setup request; first slice supports exactly 1", ErrUnsupported, count)
	}
	// QosFlowSetupRequestItem: extension bit, e-RAB_ID optional, iE-Extensions
	// optional.
	preamble, err := r.readBits(3)
	if err != nil {
		return nil, err
	}
	if preamble&0x4 != 0 {
		return nil, fmt.Errorf("%w: QosFlowSetupRequestItem extension bit set", ErrUnsupported)
	}
	// QosFlowIdentifier INTEGER (0..63, ...).
	qfiExt, err := r.readBit()
	if err != nil {
		return nil, err
	}
	if qfiExt != 0 {
		return nil, fmt.Errorf("%w: QosFlowIdentifier extension bit set", ErrUnsupported)
	}
	qfi, err := r.readBits(6)
	if err != nil {
		return nil, err
	}
	if qfi == 0 {
		return nil, fmt.Errorf("%w: QFI 0", ErrMalformed)
	}
	if qfi > 63 {
		return nil, fmt.Errorf("%w: QFI %d", ErrMalformed, qfi)
	}
	return []uint8{uint8(qfi)}, nil
}
