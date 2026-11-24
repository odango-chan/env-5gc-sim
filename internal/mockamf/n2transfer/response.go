package n2transfer

import (
	"fmt"
	"net"

	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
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

// EncodeSetupResponseTransfer encodes the NGAP N2 SM transfer used in Nsmf
// UpdateSMContext with n2SmInfoType=PDU_RES_SETUP_RSP. The typed value is built
// from the pinned Free5GC ngap/ie types and encoded by the unified facade.
func EncodeSetupResponseTransfer(in SetupResponse) ([]byte, error) {
	tunnel, err := upTransportLayerInformation(in.RANAddress, in.RANTeid)
	if err != nil {
		return nil, err
	}
	if in.RANTeid == 0 {
		return nil, fmt.Errorf("ranTeid must be nonzero")
	}
	flows, err := associatedQosFlowList(in.QosFlowIDs)
	if err != nil {
		return nil, err
	}
	value := &ie.PDUSessionResourceSetupResponseTransfer{
		DLQosFlowPerTNLInformation: &ie.QosFlowPerTNLInformation{
			UPTransportLayerInformation: tunnel,
			AssociatedQosFlowList:       flows,
		},
	}
	return encode(rootSetupResponse, value)
}

// DecodeSetupResponseTransfer decodes the transfer this package encodes so
// tests can assert field values against independent APER vectors instead of
// trusting the encoder to agree with itself.
func DecodeSetupResponseTransfer(data []byte) (SetupResponse, Evidence, error) {
	var out SetupResponse
	result, evidence, err := decode(rootSetupResponse, data)
	if err != nil {
		return out, evidence, err
	}
	transfer, ok := result.Decoded.(*ie.PDUSessionResourceSetupResponseTransfer)
	if !ok || transfer == nil {
		return out, evidence, &Rejection{Root: rootSetupResponse, Status: codec.StatusInvalid,
			Reason: "typed projection is not a PDUSessionResourceSetupResponseTransfer"}
	}
	if transfer.DLQosFlowPerTNLInformation == nil {
		return out, evidence, &Rejection{Root: rootSetupResponse, Status: codec.StatusInvalid,
			Reason: "dLQosFlowPerTNLInformation is absent"}
	}
	if transfer.AdditionalDLQosFlowPerTNLInformation != nil || transfer.SecurityResult != nil ||
		transfer.QosFlowFailedToSetupList != nil {
		return out, evidence, &Rejection{Root: rootSetupResponse, Status: codec.StatusUnsupportedIE,
			Reason: "additional/security/failed QoS flow members are not projected by this peer"}
	}
	addr, teid, err := decodeGTPTunnel(transfer.DLQosFlowPerTNLInformation.UPTransportLayerInformation)
	if err != nil {
		return out, evidence, &Rejection{Root: rootSetupResponse, Status: codec.StatusInvalid,
			Reason: "DL QoS flow per TNL: " + err.Error()}
	}
	qfis, err := decodeAssociatedQosFlowList(transfer.DLQosFlowPerTNLInformation.AssociatedQosFlowList)
	if err != nil {
		return out, evidence, err
	}
	out.RANAddress, out.RANTeid, out.QosFlowIDs = addr, teid, qfis
	return out, evidence, nil
}

func associatedQosFlowList(qfis []uint8) (*ie.AssociatedQosFlowList, error) {
	if len(qfis) < 1 || len(qfis) > 64 {
		return nil, fmt.Errorf("qosFlowIds length %d outside 1..64", len(qfis))
	}
	list := &ie.AssociatedQosFlowList{List: make([]ie.AssociatedQosFlowItem, 0, len(qfis))}
	seen := make(map[uint8]struct{}, len(qfis))
	for _, qfi := range qfis {
		id, err := qosFlowIdentifier(qfi)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[qfi]; dup {
			return nil, fmt.Errorf("duplicate qosFlowId %d", qfi)
		}
		seen[qfi] = struct{}{}
		list.List = append(list.List, ie.AssociatedQosFlowItem{QosFlowIdentifier: id})
	}
	return list, nil
}

func decodeAssociatedQosFlowList(list *ie.AssociatedQosFlowList) ([]uint8, error) {
	if list == nil || len(list.List) == 0 {
		return nil, &Rejection{Root: rootSetupResponse, Status: codec.StatusInvalid,
			Reason: "associatedQosFlowList is absent or empty"}
	}
	qfis := make([]uint8, 0, len(list.List))
	seen := make(map[uint8]struct{}, len(list.List))
	for _, item := range list.List {
		if item.QosFlowMappingIndication != nil {
			return nil, &Rejection{Root: rootSetupResponse, Status: codec.StatusUnsupportedIE,
				Reason: "qosFlowMappingIndication is not projected by this peer"}
		}
		qfi, err := decodeQosFlowIdentifier(item.QosFlowIdentifier)
		if err != nil {
			return nil, &Rejection{Root: rootSetupResponse, Status: codec.StatusInvalid,
				Reason: "associatedQosFlowList: " + err.Error()}
		}
		if _, dup := seen[qfi]; dup {
			return nil, &Rejection{Root: rootSetupResponse, Status: codec.StatusDuplicateIE,
				Reason: fmt.Sprintf("associatedQosFlowList repeats QFI %d", qfi)}
		}
		seen[qfi] = struct{}{}
		qfis = append(qfis, qfi)
	}
	return qfis, nil
}
