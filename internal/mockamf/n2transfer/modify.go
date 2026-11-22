package n2transfer

import (
	"fmt"
	"net"
)

// ModifyRequest is the bounded projection of an incoming
// PDUSessionResourceModifyRequestTransfer that this test peer needs in order to
// answer the SMF. Only the UL/DL NGU-UP TNL modify list is interpreted; the
// richer QoS-flow parameters are recorded as raw bytes by the caller.
type ModifyRequest struct {
	ULAddress net.IP
	ULTeid    uint32
	DLAddress net.IP
	DLTeid    uint32
	// QosFlowIDs is the exact QFI set carried by the
	// QosFlowAddOrModifyRequestList, when present. It is empty for a
	// tunnel-only modify.
	QosFlowIDs []uint8
}

// ModifyResponse is the semantic input for a
// PDUSessionResourceModifyResponseTransfer.
type ModifyResponse struct {
	// DLAddress / DLTeid is the RAN downlink N3 transport the SMF must install.
	DLAddress net.IP
	DLTeid    uint32
	// QosFlowIDs are the accepted QoS flow identifiers. At least one is required.
	QosFlowIDs []uint8
}

const (
	ieIDULNGUUPTransportInfoModifyList = 140
	ieIDQosFlowAddOrModifyRequestList  = 135
	ieIDQosFlowToReleaseList           = 137
	ieIDPDUSessionAggregateMaxBitRate  = 130
	ieIDNetworkInstance                = 129
	ieIDAdditionalULNGUUPInfoModify    = 126
)

// modifyRequestKnownIgnoreIEs are the remaining members of
// PDUSessionResourceModifyRequestTransferIEs (TS 38.413, pinned
// ngap-r19.2.0/38413-j20.asn) that a real SMF may include and that this narrow
// decoder skips by open-type length. A wire criticality that differs from the
// specification is still rejected.
var modifyRequestKnownIgnoreIEs = map[uint16]struct {
	name        string
	criticality uint64
}{
	166: {"CommonNetworkInstance", criticalityIgnore},
	195: {"RedundantUL-NGU-UP-TNLInformation", criticalityIgnore},
	186: {"AdditionalRedundantUL-NGU-UP-TNLInformation", criticalityIgnore},
	190: {"RedundantCommonNetworkInstance", criticalityIgnore},
	197: {"RedundantPDUSessionInformation", criticalityIgnore},
	318: {"MBSSessionSetupRequestList", criticalityIgnore},
	319: {"MBSSessionSetuporModifyRequestList", criticalityIgnore},
	394: {"DownlinkTLContainer", criticalityIgnore},
}

// DecodeModifyRequestTransfer validates the root IE container of a
// PDUSessionResourceModifyRequestTransfer and projects the first
// UL-NGU-UP-TNLModifyList item's UL/DL tunnels.
func DecodeModifyRequestTransfer(data []byte) (ModifyRequest, error) {
	var out ModifyRequest
	r := &bitReader{buf: data}

	ext, err := r.readBit()
	if err != nil {
		return out, err
	}
	if ext != 0 {
		return out, fmt.Errorf("%w: modify request root extension bit set", ErrUnsupported)
	}
	r.align()
	count, err := r.readBits(16)
	if err != nil {
		return out, err
	}
	if count == 0 {
		return out, fmt.Errorf("%w: empty modify request protocolIEs", ErrMalformed)
	}
	haveTunnel := false
	haveQoS := false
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
		case ieIDULNGUUPTransportInfoModifyList:
			if criticality != criticalityReject {
				return out, fmt.Errorf("%w: UL-NGU-UP-TNLModifyList criticality %d", ErrUnsupported, criticality)
			}
			ulAddr, ulTeid, dlAddr, dlTeid, err := decodeTNLModifyList(value)
			if err != nil {
				return out, fmt.Errorf("UL-NGU-UP-TNLModifyList: %w", err)
			}
			out.ULAddress, out.ULTeid = ulAddr, ulTeid
			out.DLAddress, out.DLTeid = dlAddr, dlTeid
			haveTunnel = true
		case ieIDQosFlowAddOrModifyRequestList:
			// A network-requested flow add/modify may carry no AN tunnel
			// change at all. Project its exact QFI set so the response can
			// accept the flows the SMF actually asked to modify.
			qfis, err := decodeQosFlowModifyRequestList(value)
			if err != nil {
				return out, fmt.Errorf("QosFlowAddOrModifyRequestList: %w", err)
			}
			out.QosFlowIDs = qfis
			haveQoS = true
		case ieIDQosFlowToReleaseList, ieIDPDUSessionAggregateMaxBitRate,
			ieIDNetworkInstance:
			// Known reject-criticality IEs that do not change the answered TNL.
		default:
			if known, ok := modifyRequestKnownIgnoreIEs[uint16(id)]; ok {
				if criticality != known.criticality {
					return out, fmt.Errorf("%w: IE %d criticality %d, want %d",
						ErrUnsupported, id, criticality, known.criticality)
				}
				continue
			}
			if id == ieIDAdditionalULNGUUPInfoModify {
				return out, fmt.Errorf("%w: additional UL TNL IE %d is not supported", ErrUnsupported, id)
			}
			if criticality == criticalityReject {
				return out, fmt.Errorf("%w: unknown reject IE %d", ErrUnsupported, id)
			}
		}
	}
	if !haveTunnel && !haveQoS {
		return out, fmt.Errorf("%w: modify request has neither UL-NGU-UP-TNLModifyList nor QoS flow list", ErrMalformed)
	}
	return out, nil
}

// EncodeModifyRequestTransfer encodes a minimal
// PDUSessionResourceModifyRequestTransfer with one UL-NGU-UP-TNLModifyList
// item. It is the test-vector counterpart of DecodeModifyRequestTransfer.
func EncodeModifyRequestTransfer(in ModifyRequest) ([]byte, error) {
	if in.ULTeid == 0 || in.DLTeid == 0 {
		return nil, fmt.Errorf("%w: modify request tunnels need nonzero TEIDs", ErrInvalid)
	}
	ulAddr, ulBits, err := ipBits(in.ULAddress)
	if err != nil {
		return nil, err
	}
	dlAddr, dlBits, err := ipBits(in.DLAddress)
	if err != nil {
		return nil, err
	}
	value := &bitWriter{}
	value.putBits(0, 2) // one item
	value.putBit(0)     // item extension
	writeTNL := func(addr []byte, bits int, teid uint32) {
		value.putBit(0) // CHOICE gTPTunnel
		value.putBit(0) // GTPTunnel extension
		value.putBit(0) // GTPTunnel iE-Extensions absent
		value.putBit(0)
		value.putBits(uint64(bits-1), 8)
		value.align()
		value.putOctets(addr)
		value.putOctets([]byte{byte(teid >> 24), byte(teid >> 16), byte(teid >> 8), byte(teid)})
	}
	writeTNL(ulAddr, ulBits, in.ULTeid)
	writeTNL(dlAddr, dlBits, in.DLTeid)
	value.putBit(0) // item iE-Extensions absent
	value.align()

	w := &bitWriter{}
	w.putBit(0) // root extension
	w.align()
	w.putBits(1, 16) // one protocol IE
	w.putBits(ieIDULNGUUPTransportInfoModifyList, 16)
	w.putBits(criticalityReject, 2)
	w.align()
	if len(value.buf) >= 128 {
		return nil, fmt.Errorf("%w: modify request value too large", ErrInvalid)
	}
	w.putBits(uint64(len(value.buf)), 8)
	w.buf = append(w.buf, value.buf...)
	w.n = len(w.buf) * 8
	return append([]byte(nil), w.buf...), nil
}

// EncodeQoSModifyRequestTransfer encodes a QoS-only
// PDUSessionResourceModifyRequestTransfer whose only IE is a
// QosFlowAddOrModifyRequestList carrying one QFI. It mirrors the shape the
// pinned OpenAMSM SMF builds for a UE-requested QoS modification and is the
// counterpart of the QoS-only branch of DecodeModifyRequestTransfer.
func EncodeQoSModifyRequestTransfer(qfi uint8) ([]byte, error) {
	if qfi < 1 || qfi > 63 {
		return nil, fmt.Errorf("%w: qosFlowId %d outside 1..63", ErrInvalid, qfi)
	}
	list := &bitWriter{}
	list.putBits(0, 6) // one item
	list.putBit(0)     // qosFlowLevelQosParameters absent
	list.putBit(0)     // e-RAB-ID absent
	list.putBit(0)     // iE-Extensions absent
	list.putBit(0)     // item extension
	list.putBit(0)     // QosFlowIdentifier root extension
	list.putBits(uint64(qfi), 6)
	list.align()

	w := &bitWriter{}
	w.putBit(0) // root extension
	w.align()
	w.putBits(1, 16)
	w.putBits(ieIDQosFlowAddOrModifyRequestList, 16)
	w.putBits(criticalityReject, 2)
	w.align()
	if len(list.buf) >= 128 {
		return nil, fmt.Errorf("%w: QoS modify request value too large", ErrInvalid)
	}
	w.putBits(uint64(len(list.buf)), 8)
	w.buf = append(w.buf, list.buf...)
	w.n = len(w.buf) * 8
	return append([]byte(nil), w.buf...), nil
}

// EncodeModifyResponseTransfer encodes the NGAP N2 SM Transfer used in
// Nsmf UpdateSMContext with n2SmInfoType=PDU_RES_MOD_RSP.
//
// Wire shape (TS 38.413, pinned ngap-r19.2.0/38413-j20.asn):
//
//	PDUSessionResourceModifyResponseTransfer ::= SEQUENCE {
//	  dL-NGU-UP-TNLInformation        UPTransportLayerInformation OPTIONAL,
//	  uL-NGU-UP-TNLInformation        UPTransportLayerInformation OPTIONAL,
//	  qosFlowAddOrModifyResponseList  QosFlowAddOrModifyResponseList OPTIONAL,
//	  ... 3 optional root fields absent, extension absent }
func EncodeModifyResponseTransfer(in ModifyResponse) ([]byte, error) {
	addr, bits, err := ipBits(in.DLAddress)
	if err != nil {
		return nil, err
	}
	if in.DLTeid == 0 {
		return nil, fmt.Errorf("%w: dlTeid must be nonzero", ErrInvalid)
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
	// Root extension bit, then presence bits in SEQUENCE order:
	// dL=1, uL=0, qosFlowAddOrModifyResponseList=1, additionalDL=0,
	// qosFlowFailed=0, iE-Extensions=0.
	w.putBit(0)
	w.putBits(1, 1)
	w.putBits(0, 1)
	w.putBits(1, 1)
	w.putBits(0, 3)

	// dL-NGU-UP-TNLInformation: gTPTunnel CHOICE + GTPTunnel.
	w.putBit(0) // CHOICE gTPTunnel
	w.putBit(0) // GTPTunnel extension
	w.putBit(0) // GTPTunnel iE-Extensions absent
	// TransportLayerAddress: extensible BIT STRING (SIZE(1..160)).
	w.putBit(0)
	w.putBits(uint64(bits-1), 8)
	w.align()
	w.putOctets(addr)
	var teid [4]byte
	teid[0] = byte(in.DLTeid >> 24)
	teid[1] = byte(in.DLTeid >> 16)
	teid[2] = byte(in.DLTeid >> 8)
	teid[3] = byte(in.DLTeid)
	w.putOctets(teid[:])

	// qosFlowAddOrModifyResponseList: SEQUENCE (SIZE(1..64)) OF.
	w.putBits(uint64(len(in.QosFlowIDs)-1), 6)
	for _, qfi := range in.QosFlowIDs {
		w.putBit(0) // item extension
		w.putBit(0) // item iE-Extensions absent
		w.putBit(0) // QosFlowIdentifier root extension
		w.putBits(uint64(qfi), 6)
	}
	w.align()
	return w.buf, nil
}

// DecodeModifyResponseTransfer decodes the transfer this package encodes so
// tests can assert field values instead of only byte equality.
func DecodeModifyResponseTransfer(data []byte) (ModifyResponse, error) {
	var out ModifyResponse
	r := &bitReader{buf: data}
	ext, err := r.readBit()
	if err != nil {
		return out, err
	}
	if ext != 0 {
		return out, fmt.Errorf("%w: modify response root extension bit set", ErrUnsupported)
	}
	present, err := r.readBits(6)
	if err != nil {
		return out, err
	}
	// dL must be present; uL/additionalDL/qosFlowFailed/iE must be absent.
	if present != 0b101000 {
		return out, fmt.Errorf("%w: unsupported modify response optional mask %06b", ErrUnsupported, present)
	}
	// dL TNL.
	choice, err := r.readBit()
	if err != nil {
		return out, err
	}
	if choice != 0 {
		return out, fmt.Errorf("%w: dL CHOICE %d", ErrUnsupported, choice)
	}
	gtpExt, err := r.readBit()
	if err != nil {
		return out, err
	}
	gtpIE, err := r.readBit()
	if err != nil {
		return out, err
	}
	if gtpExt != 0 || gtpIE != 0 {
		return out, fmt.Errorf("%w: dL GTPTunnel optional fields", ErrUnsupported)
	}
	addr, err := decodeTransportLayerAddress(r)
	if err != nil {
		return out, err
	}
	teidBytes, err := r.readOctets(4)
	if err != nil {
		return out, err
	}
	out.DLAddress = addr
	out.DLTeid = uint32(teidBytes[0])<<24 | uint32(teidBytes[1])<<16 |
		uint32(teidBytes[2])<<8 | uint32(teidBytes[3])
	offset, err := r.readBits(6)
	if err != nil {
		return out, err
	}
	count := int(offset) + 1
	seen := map[uint8]struct{}{}
	for i := 0; i < count; i++ {
		itemExt, err := r.readBit()
		if err != nil {
			return out, err
		}
		itemIE, err := r.readBit()
		if err != nil {
			return out, err
		}
		qfiExt, err := r.readBit()
		if err != nil {
			return out, err
		}
		if itemExt != 0 || itemIE != 0 || qfiExt != 0 {
			return out, fmt.Errorf("%w: modify response QoS item optional fields", ErrUnsupported)
		}
		qfi, err := r.readBits(6)
		if err != nil {
			return out, err
		}
		q := uint8(qfi)
		if _, dup := seen[q]; dup {
			return out, fmt.Errorf("%w: duplicate QFI %d", ErrMalformed, q)
		}
		seen[q] = struct{}{}
		out.QosFlowIDs = append(out.QosFlowIDs, q)
	}
	if r.remaining() >= 8 {
		return out, fmt.Errorf("%w: trailing bits after modify response", ErrMalformed)
	}
	return out, nil
}

// decodeQosFlowModifyRequestList decodes the exact QFI set of a
// QosFlowAddOrModifyRequestList. The narrow decoder supports exactly one item:
// a second item would require interpreting the mandatory
// QosFlowLevelQosParameters tree, so multi-flow lists fail closed rather than
// being guessed.
func decodeQosFlowModifyRequestList(value []byte) ([]uint8, error) {
	r := &bitReader{buf: value}
	offset, err := r.readBits(6)
	if err != nil {
		return nil, err
	}
	if int(offset)+1 != 1 {
		return nil, fmt.Errorf("%w: %d QoS flows in the modify request; this decoder supports exactly 1",
			ErrUnsupported, int(offset)+1)
	}
	// QosFlowAddOrModifyRequestItem ::= SEQUENCE {
	//   qosFlowIdentifier QosFlowIdentifier,
	//   qosFlowLevelQosParameters QosFlowLevelQosParameters OPTIONAL,
	//   e-RAB-ID E-RAB-ID OPTIONAL,
	//   iE-Extensions ProtocolExtensionContainer OPTIONAL, ... }
	qosParamsPresent, err := r.readBit()
	if err != nil {
		return nil, err
	}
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
		return nil, fmt.Errorf("%w: QosFlowAddOrModifyRequestItem extension additions are not supported", ErrUnsupported)
	}
	// The QFI is the first root field. Any present optional fields
	// (QosFlowLevelQosParameters, e-RAB-ID, iE-Extensions) follow it; the
	// enclosing open type already bounds them, so they are skipped rather than
	// interpreted.
	_ = qosParamsPresent
	_ = erabPresent
	_ = extensionsPresent
	qfi, err := decodeQosFlowIdentifier(r)
	if err != nil {
		return nil, err
	}
	return []uint8{qfi}, nil
}

// decodeTNLModifyList decodes UL-NGU-UP-TNLModifyList (SIZE(1..4)) and returns
// the first item's UL and DL tunnels.
func decodeTNLModifyList(data []byte) (net.IP, uint32, net.IP, uint32, error) {
	r := &bitReader{buf: data}
	offset, err := r.readBits(2)
	if err != nil {
		return nil, 0, nil, 0, err
	}
	if offset != 0 {
		return nil, 0, nil, 0, fmt.Errorf("%w: expected one TNL modify item, got %d", ErrUnsupported, offset+1)
	}
	// Item extension bit.
	ext, err := r.readBit()
	if err != nil {
		return nil, 0, nil, 0, err
	}
	if ext != 0 {
		return nil, 0, nil, 0, fmt.Errorf("%w: TNL modify item extension bit set", ErrUnsupported)
	}
	ulAddr, ulTeid, err := decodeModifyTNLInfo(r)
	if err != nil {
		return nil, 0, nil, 0, fmt.Errorf("UL: %w", err)
	}
	dlAddr, dlTeid, err := decodeModifyTNLInfo(r)
	if err != nil {
		return nil, 0, nil, 0, fmt.Errorf("DL: %w", err)
	}
	itemIE, err := r.readBit()
	if err != nil {
		return nil, 0, nil, 0, err
	}
	if itemIE != 0 {
		return nil, 0, nil, 0, fmt.Errorf("%w: TNL modify item iE-Extensions", ErrUnsupported)
	}
	return ulAddr, ulTeid, dlAddr, dlTeid, nil
}

// decodeUPTransportLayerInformation decodes the gTPTunnel choice from an
// already started bit stream.
func decodeModifyTNLInfo(r *bitReader) (net.IP, uint32, error) {
	choice, err := r.readBit()
	if err != nil {
		return nil, 0, err
	}
	if choice != 0 {
		return nil, 0, fmt.Errorf("%w: UPTransportLayerInformation choice %d", ErrUnsupported, choice)
	}
	gtpExt, err := r.readBit()
	if err != nil {
		return nil, 0, err
	}
	gtpIE, err := r.readBit()
	if err != nil {
		return nil, 0, err
	}
	if gtpExt != 0 || gtpIE != 0 {
		return nil, 0, fmt.Errorf("%w: GTPTunnel optional fields", ErrUnsupported)
	}
	addr, err := decodeTransportLayerAddress(r)
	if err != nil {
		return nil, 0, err
	}
	teidBytes, err := r.readOctets(4)
	if err != nil {
		return nil, 0, err
	}
	teid := uint32(teidBytes[0])<<24 | uint32(teidBytes[1])<<16 |
		uint32(teidBytes[2])<<8 | uint32(teidBytes[3])
	return addr, teid, nil
}
