package n2transfer

import (
	"fmt"
	"net"

	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// PDUSessionType is the NGAP PDU session type value carried by
// PDUSessionType (IE 134).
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
// PDUSessionResourceSetupRequestTransfer: the UPF N3 transport the peer must
// answer, the PDU session type and the QoS flow identifiers the SMF asks for.
type SetupRequest struct {
	UPFAddress     net.IP
	UPFTeid        uint32
	PDUSessionType PDUSessionType
	QosFlowIDs     []uint8
}

// DecodeSetupRequestTransfer decodes a PDUSessionResourceSetupRequestTransfer
// through the unified codec facade and projects the fields the Mock AMF acts
// on.
//
// Interpreted IEs: UL-NGU-UP-TNLInformation (139), PDUSessionType (134) and
// QosFlowSetupRequestList (136). Every other IE the upstream container types is
// decoded but not projected. AdditionalUL-NGU-UP-TNLInformation (126) is
// refused because it changes which uplink transport is authoritative for this
// F-TEID, and a genuinely unknown protocol IE is already rejected by the facade
// as UNSUPPORTED_IE.
func DecodeSetupRequestTransfer(data []byte) (SetupRequest, Evidence, error) {
	var out SetupRequest
	result, evidence, err := decode(rootSetupRequest, data)
	if err != nil {
		return out, evidence, err
	}
	transfer, ok := result.Decoded.(*ie.PDUSessionResourceSetupRequestTransfer)
	if !ok || transfer == nil {
		return out, evidence, &Rejection{Root: rootSetupRequest, Status: codec.StatusInvalid,
			Reason: "typed projection is not a PDUSessionResourceSetupRequestTransfer"}
	}

	var (
		haveUL, haveType, haveFlows bool
	)
	for _, item := range setupRequestIEs(transfer) {
		switch {
		case item.ULNGUUPTNLInformation != nil:
			addr, teid, err := decodeGTPTunnel(item.ULNGUUPTNLInformation)
			if err != nil {
				return out, evidence, &Rejection{Root: rootSetupRequest, Status: codec.StatusInvalid,
					Reason: "UL-NGU-UP-TNLInformation: " + err.Error()}
			}
			out.UPFAddress, out.UPFTeid = addr, teid
			haveUL = true
		case item.PDUSessionType != nil:
			if int64(item.PDUSessionType.Value) > int64(PDUSessionTypeUnstructured) {
				return out, evidence, &Rejection{Root: rootSetupRequest, Status: codec.StatusUnsupportedIE,
					Reason: fmt.Sprintf("PDUSessionType value %d is outside 0..4", item.PDUSessionType.Value)}
			}
			out.PDUSessionType = PDUSessionType(item.PDUSessionType.Value)
			haveType = true
		case item.QosFlowSetupRequestList != nil:
			qfis, err := setupQFIs(item.QosFlowSetupRequestList)
			if err != nil {
				return out, evidence, err
			}
			out.QosFlowIDs = qfis
			haveFlows = true
		case item.AdditionalULNGUUPTNLInformation != nil:
			return out, evidence, &Rejection{Root: rootSetupRequest, Status: codec.StatusUnsupportedIE,
				Reason: "AdditionalUL-NGU-UP-TNLInformation (126) is not supported: it changes the authoritative uplink transport"}
		}
	}
	if !haveUL || !haveType || !haveFlows {
		return out, evidence, &Rejection{Root: rootSetupRequest, Status: codec.StatusInvalid,
			Reason: fmt.Sprintf("mandatory IE missing (ul=%t type=%t flows=%t)", haveUL, haveType, haveFlows)}
	}
	return out, evidence, nil
}

func setupQFIs(list *ie.QosFlowSetupRequestList) ([]uint8, error) {
	if len(list.List) == 0 {
		return nil, &Rejection{Root: rootSetupRequest, Status: codec.StatusInvalid,
			Reason: "QosFlowSetupRequestList is empty"}
	}
	qfis := make([]uint8, 0, len(list.List))
	seen := make(map[uint8]struct{}, len(list.List))
	for _, item := range list.List {
		qfi, err := decodeQosFlowIdentifier(item.QosFlowIdentifier)
		if err != nil {
			return nil, &Rejection{Root: rootSetupRequest, Status: codec.StatusInvalid,
				Reason: "QosFlowSetupRequestList: " + err.Error()}
		}
		if _, dup := seen[qfi]; dup {
			return nil, &Rejection{Root: rootSetupRequest, Status: codec.StatusDuplicateIE,
				Reason: fmt.Sprintf("QosFlowSetupRequestList repeats QFI %d", qfi)}
		}
		seen[qfi] = struct{}{}
		qfis = append(qfis, qfi)
	}
	return qfis, nil
}
