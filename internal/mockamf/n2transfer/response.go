package n2transfer

import (
	"fmt"
	"net"
)

// SetupResponse is the semantic input for a PDUSessionResourceSetupResponseTransfer.
type SetupResponse struct {
	// RANAddress is the RAN N3 transport-layer address (IPv4 or IPv6).
	RANAddress net.IP
	// RANTeid is the RAN N3 GTP-TEID. Zero is rejected.
	RANTeid uint32
	// QosFlowIDs are the accepted QoS flow identifiers. At least one is required.
	QosFlowIDs []uint8
}

// EncodeSetupResponseTransfer encodes the narrow NGAP N2 SM Transfer used in
// Nsmf UpdateSMContext with n2SmInfoType=PDU_RES_SETUP_RSP.
//
// Wire shape (NGAP r19.2.0, asn1c APER):
//
//	PDUSessionResourceSetupResponseTransfer ::= SEQUENCE {
//	  dLQosFlowPerTNLInformation QosFlowPerTNLInformation,
//	  ... 4 optional root fields absent ... }
//	QosFlowPerTNLInformation ::= SEQUENCE {
//	  uPTransportLayerInformation CHOICE { gTPTunnel GTPTunnel },
//	  associatedQosFlowList AssociatedQosFlowList }
//	GTPTunnel ::= SEQUENCE { transportLayerAddress BIT STRING, gTP-TEID OCTET STRING (SIZE(4)) }
func EncodeSetupResponseTransfer(in SetupResponse) ([]byte, error) {
	addr, bits, err := ipBits(in.RANAddress)
	if err != nil {
		return nil, err
	}
	if in.RANTeid == 0 {
		return nil, fmt.Errorf("%w: ranTeid must be nonzero", ErrInvalid)
	}
	if len(in.QosFlowIDs) < 1 || len(in.QosFlowIDs) > 64 {
		return nil, fmt.Errorf("%w: qosFlowIds length %d outside 1..64", ErrInvalid, len(in.QosFlowIDs))
	}
	seen := make(map[uint8]struct{}, len(in.QosFlowIDs))
	for _, qfi := range in.QosFlowIDs {
		if qfi < 1 || qfi > 63 {
			return nil, fmt.Errorf("%w: qosFlowId %d outside 1..63", ErrInvalid, qfi)
		}
		if _, dup := seen[qfi]; dup {
			return nil, fmt.Errorf("%w: duplicate qosFlowId %d", ErrInvalid, qfi)
		}
		seen[qfi] = struct{}{}
	}

	w := &bitWriter{}
	// PDUSessionResourceSetupResponseTransfer: extension bit + four root
	// optional bits (additionalDL, securityResult, qosFlowFailed, iE-Extensions).
	w.putBit(0)
	w.putBits(0, 4)

	// QosFlowPerTNLInformation: extension bit + iE-Extensions optional bit.
	w.putBit(0)
	w.putBit(0)

	// UPTransportLayerInformation CHOICE: gTPTunnel (index 0).
	w.putBit(0)

	// GTPTunnel: extension bit + iE-Extensions optional bit.
	w.putBit(0)
	w.putBit(0)

	// TransportLayerAddress: extensible BIT STRING (SIZE(1..160)).
	// Root encoding: extension 0, then length offset (bits-1) in 8 bits.
	w.putBit(0)
	w.putBits(uint64(bits-1), 8)
	w.align()
	w.putOctets(addr)

	// GTP-TEID: fixed OCTET STRING (SIZE(4)); octet aligned.
	var teid [4]byte
	teid[0] = byte(in.RANTeid >> 24)
	teid[1] = byte(in.RANTeid >> 16)
	teid[2] = byte(in.RANTeid >> 8)
	teid[3] = byte(in.RANTeid)
	w.putOctets(teid[:])

	// AssociatedQosFlowList: SEQUENCE (SIZE(1..64)) OF. The constrained length
	// is the item count minus one in 6 bits.
	w.putBits(uint64(len(in.QosFlowIDs)-1), 6)
	for _, qfi := range in.QosFlowIDs {
		// AssociatedQosFlowItem: extension 0, qosFlowMappingIndication absent,
		// iE-Extensions absent.
		w.putBits(0, 3)
		// QosFlowIdentifier INTEGER (0..63, ...): root value 0..63.
		w.putBit(0)
		w.putBits(uint64(qfi), 6)
	}
	w.align()
	return w.buf, nil
}

func ipBits(ip net.IP) ([]byte, int, error) {
	if ip == nil {
		return nil, 0, fmt.Errorf("%w: RAN address is required", ErrInvalid)
	}
	if v4 := ip.To4(); v4 != nil {
		return append([]byte(nil), v4...), 32, nil
	}
	if v16 := ip.To16(); v16 != nil {
		return append([]byte(nil), v16...), 128, nil
	}
	return nil, 0, fmt.Errorf("%w: RAN address %q is not a valid IP", ErrInvalid, ip.String())
}
