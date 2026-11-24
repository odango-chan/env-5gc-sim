package n2transfer

import (
	"fmt"
	"net"

	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// ModifyRequest is the bounded projection of an incoming
// PDUSessionResourceModifyRequestTransfer that this test peer needs in order to
// answer the SMF. Only the UL/DL NGU-UP TNL modify list and the QoS flow
// add-or-modify request list are projected.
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

// DecodeModifyRequestTransfer decodes a PDUSessionResourceModifyRequestTransfer
// through the unified codec facade and projects the first
// UL-NGU-UP-TNLModifyList item's UL/DL tunnels plus the exact
// QosFlowAddOrModifyRequestList QFI set.
//
// The peer answers one tunnel pair, so a multi-item TNL modify list is refused
// instead of being partially interpreted. QosFlowToReleaseList and the
// aggregate bitrate / network instance IEs are decoded but not projected: they
// do not change the answered transport or the accepted flow set.
func DecodeModifyRequestTransfer(data []byte) (ModifyRequest, Evidence, error) {
	var out ModifyRequest
	result, evidence, err := decode(rootModifyRequest, data)
	if err != nil {
		return out, evidence, err
	}
	transfer, ok := result.Decoded.(*ie.PDUSessionResourceModifyRequestTransfer)
	if !ok || transfer == nil {
		return out, evidence, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
			Reason: "typed projection is not a PDUSessionResourceModifyRequestTransfer"}
	}

	var haveTunnel, haveQoS bool
	for _, item := range modifyRequestIEs(transfer) {
		switch {
		case item.ULNGUUPTNLModifyList != nil:
			ulAddr, ulTeid, dlAddr, dlTeid, err := modifyTunnel(item.ULNGUUPTNLModifyList)
			if err != nil {
				return out, evidence, err
			}
			out.ULAddress, out.ULTeid, out.DLAddress, out.DLTeid = ulAddr, ulTeid, dlAddr, dlTeid
			haveTunnel = true
		case item.QosFlowAddOrModifyRequestList != nil:
			qfis, err := modifyQFIs(item.QosFlowAddOrModifyRequestList)
			if err != nil {
				return out, evidence, err
			}
			out.QosFlowIDs = qfis
			haveQoS = true
		case item.AdditionalULNGUUPTNLInformation != nil:
			return out, evidence, &Rejection{Root: rootModifyRequest, Status: codec.StatusUnsupportedIE,
				Reason: "AdditionalUL-NGU-UP-TNLInformation (126) is not supported: it changes the authoritative uplink transport"}
		}
	}
	if !haveTunnel && !haveQoS {
		return out, evidence, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
			Reason: "modify request has neither UL-NGU-UP-TNLModifyList nor a QoS flow list"}
	}
	return out, evidence, nil
}

func modifyTunnel(list *ie.ULNGUUPTNLModifyList) (net.IP, uint32, net.IP, uint32, error) {
	if len(list.List) != 1 {
		return nil, 0, nil, 0, &Rejection{Root: rootModifyRequest, Status: codec.StatusUnsupportedIE,
			Reason: fmt.Sprintf("UL-NGU-UP-TNLModifyList carries %d items; this peer answers exactly one", len(list.List))}
	}
	item := list.List[0]
	ulAddr, ulTeid, err := decodeGTPTunnel(item.ULNGUUPTNLInformation)
	if err != nil {
		return nil, 0, nil, 0, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
			Reason: "UL-NGU-UP-TNLModifyList UL: " + err.Error()}
	}
	dlAddr, dlTeid, err := decodeGTPTunnel(item.DLNGUUPTNLInformation)
	if err != nil {
		return nil, 0, nil, 0, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
			Reason: "UL-NGU-UP-TNLModifyList DL: " + err.Error()}
	}
	return ulAddr, ulTeid, dlAddr, dlTeid, nil
}

func modifyQFIs(list *ie.QosFlowAddOrModifyRequestList) ([]uint8, error) {
	if len(list.List) == 0 {
		return nil, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
			Reason: "QosFlowAddOrModifyRequestList is empty"}
	}
	qfis := make([]uint8, 0, len(list.List))
	seen := make(map[uint8]struct{}, len(list.List))
	for _, item := range list.List {
		qfi, err := decodeQosFlowIdentifier(item.QosFlowIdentifier)
		if err != nil {
			return nil, &Rejection{Root: rootModifyRequest, Status: codec.StatusInvalid,
				Reason: "QosFlowAddOrModifyRequestList: " + err.Error()}
		}
		if _, dup := seen[qfi]; dup {
			return nil, &Rejection{Root: rootModifyRequest, Status: codec.StatusDuplicateIE,
				Reason: fmt.Sprintf("QosFlowAddOrModifyRequestList repeats QFI %d", qfi)}
		}
		seen[qfi] = struct{}{}
		qfis = append(qfis, qfi)
	}
	return qfis, nil
}

// EncodeModifyRequestTransfer encodes a minimal
// PDUSessionResourceModifyRequestTransfer with one UL-NGU-UP-TNLModifyList item.
// It is the test-vector counterpart of DecodeModifyRequestTransfer; the peer
// itself only decodes an SMF-built modify request.
func EncodeModifyRequestTransfer(in ModifyRequest) ([]byte, error) {
	if in.ULTeid == 0 || in.DLTeid == 0 {
		return nil, fmt.Errorf("modify request tunnels need nonzero TEIDs")
	}
	ul, err := upTransportLayerInformation(in.ULAddress, in.ULTeid)
	if err != nil {
		return nil, err
	}
	dl, err := upTransportLayerInformation(in.DLAddress, in.DLTeid)
	if err != nil {
		return nil, err
	}
	value := &ie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ie.PDUSessionResourceModifyRequestTransferIEs{{
				ULNGUUPTNLModifyList: &ie.ULNGUUPTNLModifyList{List: []ie.ULNGUUPTNLModifyItem{{
					ULNGUUPTNLInformation: ul,
					DLNGUUPTNLInformation: dl,
				}}},
			}},
		},
	}
	return encode(rootModifyRequest, value)
}

// EncodeQoSModifyRequestTransfer encodes a QoS-only
// PDUSessionResourceModifyRequestTransfer whose only IE is a
// QosFlowAddOrModifyRequestList carrying one QFI. It mirrors the shape the
// pinned OpenAMSM SMF builds for a UE-requested QoS modification and is the
// counterpart of the QoS-only branch of DecodeModifyRequestTransfer.
func EncodeQoSModifyRequestTransfer(qfi uint8) ([]byte, error) {
	id, err := qosFlowIdentifier(qfi)
	if err != nil {
		return nil, err
	}
	value := &ie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ie.PDUSessionResourceModifyRequestTransferIEs{{
				QosFlowAddOrModifyRequestList: &ie.QosFlowAddOrModifyRequestList{
					List: []ie.QosFlowAddOrModifyRequestItem{{QosFlowIdentifier: id}},
				},
			}},
		},
	}
	return encode(rootModifyRequest, value)
}

// EncodeModifyResponseTransfer encodes the NGAP N2 SM transfer used in Nsmf
// UpdateSMContext with n2SmInfoType=PDU_RES_MOD_RSP: the RAN downlink N3
// transport plus the accepted QoS flow identifiers.
func EncodeModifyResponseTransfer(in ModifyResponse) ([]byte, error) {
	if in.DLTeid == 0 {
		return nil, fmt.Errorf("dlTeid must be nonzero")
	}
	tunnel, err := upTransportLayerInformation(in.DLAddress, in.DLTeid)
	if err != nil {
		return nil, err
	}
	if len(in.QosFlowIDs) < 1 || len(in.QosFlowIDs) > 64 {
		return nil, fmt.Errorf("qosFlowIds length %d outside 1..64", len(in.QosFlowIDs))
	}
	list := &ie.QosFlowAddOrModifyResponseList{List: make([]ie.QosFlowAddOrModifyResponseItem, 0, len(in.QosFlowIDs))}
	seen := make(map[uint8]struct{}, len(in.QosFlowIDs))
	for _, qfi := range in.QosFlowIDs {
		id, err := qosFlowIdentifier(qfi)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[qfi]; dup {
			return nil, fmt.Errorf("duplicate qosFlowId %d", qfi)
		}
		seen[qfi] = struct{}{}
		list.List = append(list.List, ie.QosFlowAddOrModifyResponseItem{QosFlowIdentifier: id})
	}
	value := &ie.PDUSessionResourceModifyResponseTransfer{
		DLNGUUPTNLInformation:          tunnel,
		QosFlowAddOrModifyResponseList: list,
	}
	return encode(rootModifyResponse, value)
}

// DecodeModifyResponseTransfer decodes the transfer this package encodes so
// tests can assert field values instead of only byte equality.
func DecodeModifyResponseTransfer(data []byte) (ModifyResponse, Evidence, error) {
	var out ModifyResponse
	result, evidence, err := decode(rootModifyResponse, data)
	if err != nil {
		return out, evidence, err
	}
	transfer, ok := result.Decoded.(*ie.PDUSessionResourceModifyResponseTransfer)
	if !ok || transfer == nil {
		return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusInvalid,
			Reason: "typed projection is not a PDUSessionResourceModifyResponseTransfer"}
	}
	if transfer.ULNGUUPTNLInformation != nil || transfer.AdditionalDLQosFlowPerTNLInformation != nil ||
		transfer.QosFlowFailedToAddOrModifyList != nil {
		return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusUnsupportedIE,
			Reason: "response carries members this peer does not encode"}
	}
	addr, teid, err := decodeGTPTunnel(transfer.DLNGUUPTNLInformation)
	if err != nil {
		return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusInvalid,
			Reason: "dL-NGU-UP-TNLInformation: " + err.Error()}
	}
	if transfer.QosFlowAddOrModifyResponseList == nil || len(transfer.QosFlowAddOrModifyResponseList.List) == 0 {
		return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusInvalid,
			Reason: "qosFlowAddOrModifyResponseList is absent or empty"}
	}
	qfis := make([]uint8, 0, len(transfer.QosFlowAddOrModifyResponseList.List))
	seen := make(map[uint8]struct{}, len(transfer.QosFlowAddOrModifyResponseList.List))
	for _, item := range transfer.QosFlowAddOrModifyResponseList.List {
		qfi, err := decodeQosFlowIdentifier(item.QosFlowIdentifier)
		if err != nil {
			return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusInvalid,
				Reason: "qosFlowAddOrModifyResponseList: " + err.Error()}
		}
		if _, dup := seen[qfi]; dup {
			return out, evidence, &Rejection{Root: rootModifyResponse, Status: codec.StatusDuplicateIE,
				Reason: fmt.Sprintf("qosFlowAddOrModifyResponseList repeats QFI %d", qfi)}
		}
		seen[qfi] = struct{}{}
		qfis = append(qfis, qfi)
	}
	out.DLAddress, out.DLTeid, out.QosFlowIDs = addr, teid, qfis
	return out, evidence, nil
}
