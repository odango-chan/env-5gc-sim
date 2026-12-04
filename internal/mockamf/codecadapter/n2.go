package codecadapter

import (
	"fmt"
	"net"

	"github.com/free5gc/ngap/aper"
	ngapie "github.com/free5gc/ngap/ie"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// N2PDUSessionType is the TS 38.413 PDU session type value carried by an N2
// Setup Request. It is a distinct numbering from the NAS 5GSM type.
type N2PDUSessionType uint8

const (
	N2PDUSessionTypeIPv4         N2PDUSessionType = 0
	N2PDUSessionTypeIPv6         N2PDUSessionType = 1
	N2PDUSessionTypeIPv4v6       N2PDUSessionType = 2
	N2PDUSessionTypeEthernet     N2PDUSessionType = 3
	N2PDUSessionTypeUnstructured N2PDUSessionType = 4
)

func (t N2PDUSessionType) String() string {
	switch t {
	case N2PDUSessionTypeIPv4:
		return "IPV4"
	case N2PDUSessionTypeIPv6:
		return "IPV6"
	case N2PDUSessionTypeIPv4v6:
		return "IPV4V6"
	case N2PDUSessionTypeEthernet:
		return "ETHERNET"
	case N2PDUSessionTypeUnstructured:
		return "UNSTRUCTURED"
	default:
		return fmt.Sprintf("PDUSessionType(%d)", uint8(t))
	}
}

// N2SetupRequest is the peer's business view of a decoded
// PDUSessionResourceSetupRequestTransfer.
type N2SetupRequest struct {
	UPFAddress     net.IP
	UPFTeid        uint32
	PDUSessionType N2PDUSessionType
	QosFlowIDs     []uint8
}

// N2ModifyRequest is the peer's business view of a decoded
// PDUSessionResourceModifyRequestTransfer. Tunnels are optional: a QoS-only
// request carries only the add-or-modify list.
type N2ModifyRequest struct {
	ULAddress  net.IP
	ULTeid     uint32
	DLAddress  net.IP
	DLTeid     uint32
	QosFlowIDs []uint8
}

// N2SetupResponse is the Mock AMF input for a
// PDUSessionResourceSetupResponseTransfer.
type N2SetupResponse struct {
	RANAddress net.IP
	RANTeid    uint32
	QosFlowIDs []uint8
}

// N2ModifyResponse is the Mock AMF input for a
// PDUSessionResourceModifyResponseTransfer.
type N2ModifyResponse struct {
	DLAddress  net.IP
	DLTeid     uint32
	QosFlowIDs []uint8
}

// maxN2QosFlows is the TS 38.413 AssociatedQosFlowList / QoS flow list bound.
const maxN2QosFlows = 64

func validateTransport(ip net.IP, label string) error {
	if ip == nil {
		return fmt.Errorf("%w: %s is required", ErrInvalidField, label)
	}
	if ip.To4() != nil {
		return nil
	}
	if ip.To16() != nil {
		return nil
	}
	return fmt.Errorf("%w: %s %q is not a valid IP address", ErrInvalidField, label, ip.String())
}

func validateTEID(teid uint32, label string) error {
	if teid == 0 {
		return fmt.Errorf("%w: %s must be nonzero", ErrInvalidField, label)
	}
	return nil
}

func validateQFIs(qfis []uint8, allowEmpty bool) error {
	if len(qfis) == 0 {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("%w: at least one qos flow identifier is required", ErrInvalidField)
	}
	if len(qfis) > maxN2QosFlows {
		return fmt.Errorf("%w: %d qos flow identifiers exceed %d", ErrInvalidField, len(qfis), maxN2QosFlows)
	}
	seen := make(map[uint8]bool, len(qfis))
	for _, qfi := range qfis {
		if qfi < 1 || qfi > 63 {
			return fmt.Errorf("%w: qosFlowId %d outside 1..63", ErrInvalidField, qfi)
		}
		if seen[qfi] {
			return fmt.Errorf("%w: duplicate qosFlowId %d", ErrInvalidField, qfi)
		}
		seen[qfi] = true
	}
	return nil
}

// transportLayerAddress builds the pinned NGAP value for one IP address.
func transportLayerAddress(ip net.IP) (*ngapie.TransportLayerAddress, error) {
	if err := validateTransport(ip, "transport layer address"); err != nil {
		return nil, err
	}
	if v4 := ip.To4(); v4 != nil {
		return &ngapie.TransportLayerAddress{Value: aper.BitString{Bytes: v4, BitLength: 32}}, nil
	}
	return &ngapie.TransportLayerAddress{Value: aper.BitString{Bytes: ip.To16(), BitLength: 128}}, nil
}

func gtpTEID(teid uint32) *ngapie.GTPTEID {
	return &ngapie.GTPTEID{Value: aper.OctetString{
		byte(teid >> 24), byte(teid >> 16), byte(teid >> 8), byte(teid),
	}}
}

func upTransport(ip net.IP, teid uint32) (*ngapie.UPTransportLayerInformation, error) {
	address, err := transportLayerAddress(ip)
	if err != nil {
		return nil, err
	}
	if err := validateTEID(teid, "GTP-TEID"); err != nil {
		return nil, err
	}
	return &ngapie.UPTransportLayerInformation{Choice: &ngapie.GTPTunnel{
		TransportLayerAddress: address,
		GTPTEID:               gtpTEID(teid),
	}}, nil
}

func associatedQosFlowList(qfis []uint8) *ngapie.AssociatedQosFlowList {
	list := &ngapie.AssociatedQosFlowList{List: make([]ngapie.AssociatedQosFlowItem, 0, len(qfis))}
	for _, qfi := range qfis {
		list.List = append(list.List, ngapie.AssociatedQosFlowItem{
			QosFlowIdentifier: &ngapie.QosFlowIdentifier{Value: int64(qfi)},
		})
	}
	return list
}

func qosFlowAddOrModifyResponseList(qfis []uint8) *ngapie.QosFlowAddOrModifyResponseList {
	list := &ngapie.QosFlowAddOrModifyResponseList{
		List: make([]ngapie.QosFlowAddOrModifyResponseItem, 0, len(qfis)),
	}
	for _, qfi := range qfis {
		list.List = append(list.List, ngapie.QosFlowAddOrModifyResponseItem{
			QosFlowIdentifier: &ngapie.QosFlowIdentifier{Value: int64(qfi)},
		})
	}
	return list
}

// EncodeSetupResponse encodes a PDUSessionResourceSetupResponseTransfer through
// the shared Codec facade.
func EncodeSetupResponse(in N2SetupResponse) ([]byte, error) {
	if err := validateTransport(in.RANAddress, "RAN N3 address"); err != nil {
		return nil, err
	}
	if err := validateTEID(in.RANTeid, "RAN N3 GTP-TEID"); err != nil {
		return nil, err
	}
	if err := validateQFIs(in.QosFlowIDs, false); err != nil {
		return nil, err
	}
	transport, err := upTransport(in.RANAddress, in.RANTeid)
	if err != nil {
		return nil, err
	}
	value := &ngapie.PDUSessionResourceSetupResponseTransfer{
		DLQosFlowPerTNLInformation: &ngapie.QosFlowPerTNLInformation{
			UPTransportLayerInformation: transport,
			AssociatedQosFlowList:       associatedQosFlowList(in.QosFlowIDs),
		},
	}
	encoded, err := codec.EncodeN2Transfer(codec.N2RootSetupResponse, value)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModifyResponse encodes a PDUSessionResourceModifyResponseTransfer
// through the shared Codec facade.
func EncodeModifyResponse(in N2ModifyResponse) ([]byte, error) {
	if err := validateTransport(in.DLAddress, "RAN downlink address"); err != nil {
		return nil, err
	}
	if err := validateTEID(in.DLTeid, "RAN downlink GTP-TEID"); err != nil {
		return nil, err
	}
	if err := validateQFIs(in.QosFlowIDs, false); err != nil {
		return nil, err
	}
	transport, err := upTransport(in.DLAddress, in.DLTeid)
	if err != nil {
		return nil, err
	}
	value := &ngapie.PDUSessionResourceModifyResponseTransfer{
		DLNGUUPTNLInformation:          transport,
		QosFlowAddOrModifyResponseList: qosFlowAddOrModifyResponseList(in.QosFlowIDs),
	}
	encoded, err := codec.EncodeN2Transfer(codec.N2RootModifyResponse, value)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeReleaseResponse encodes the empty
// PDUSessionResourceReleaseResponseTransfer through the shared Codec facade.
func EncodeReleaseResponse() ([]byte, error) {
	encoded, err := codec.EncodeN2Transfer(codec.N2RootReleaseResponse,
		&ngapie.PDUSessionResourceReleaseResponseTransfer{})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModifyRequestQoS encodes a QoS-only PDUSessionResourceModifyRequestTransfer
// through the shared Codec facade. It exists for test integration (the fake SMF
// side of a UE-requested modification).
func EncodeModifyRequestQoS(qfi uint8) ([]byte, error) {
	if err := validateQFIs([]uint8{qfi}, false); err != nil {
		return nil, err
	}
	value := &ngapie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ngapie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ngapie.PDUSessionResourceModifyRequestTransferIEs{{
				QosFlowAddOrModifyRequestList: &ngapie.QosFlowAddOrModifyRequestList{
					List: []ngapie.QosFlowAddOrModifyRequestItem{{
						QosFlowIdentifier: &ngapie.QosFlowIdentifier{Value: int64(qfi)},
					}},
				},
			}},
		},
	}
	encoded, err := codec.EncodeN2Transfer(codec.N2RootModifyRequest, value)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// EncodeModifyRequestTunnels encodes a tunnel-only
// PDUSessionResourceModifyRequestTransfer through the shared Codec facade. It
// exists for test integration of the tunnel projection.
func EncodeModifyRequestTunnels(ulIP net.IP, ulTeid uint32, dlIP net.IP, dlTeid uint32) ([]byte, error) {
	ulTransport, err := upTransport(ulIP, ulTeid)
	if err != nil {
		return nil, err
	}
	dlTransport, err := upTransport(dlIP, dlTeid)
	if err != nil {
		return nil, err
	}
	value := &ngapie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ngapie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ngapie.PDUSessionResourceModifyRequestTransferIEs{{
				ULNGUUPTNLModifyList: &ngapie.ULNGUUPTNLModifyList{
					List: []ngapie.ULNGUUPTNLModifyItem{{
						ULNGUUPTNLInformation: ulTransport,
						DLNGUUPTNLInformation: dlTransport,
					}},
				},
			}},
		},
	}
	encoded, err := codec.EncodeN2Transfer(codec.N2RootModifyRequest, value)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidField, err)
	}
	return encoded, nil
}

// DecodeSetupRequest decodes a PDUSessionResourceSetupRequestTransfer through
// the shared Codec facade.
func DecodeSetupRequest(data []byte) (N2SetupRequest, Outcome, error) {
	result := codec.DecodeN2Transfer(codec.N2RootSetupRequest, data)
	outcome, err := acceptN2(result)
	if err != nil {
		return N2SetupRequest{}, outcome, err
	}
	transport, ok := projectionMap(result.Projection, "ulUpTransport")
	if !ok {
		return N2SetupRequest{}, outcome, fmt.Errorf("%w: N2 setup request has no UL-NGU-UP-TNLInformation projection",
			ErrMalformed)
	}
	address, err := projectionIP(transport, "transportLayerAddress")
	if err != nil {
		return N2SetupRequest{}, outcome, err
	}
	teid, err := projectionTEID(transport, "teid")
	if err != nil {
		return N2SetupRequest{}, outcome, err
	}
	if teid == 0 {
		return N2SetupRequest{}, outcome, fmt.Errorf("%w: N2 setup request carries a zero GTP-TEID", ErrMalformed)
	}
	pduSessionType, ok := projectionUint(result.Projection, "pduSessionType")
	if !ok {
		return N2SetupRequest{}, outcome, fmt.Errorf("%w: N2 setup request has no PDUSessionType projection",
			ErrMalformed)
	}
	flows, ok := projectionList(result.Projection, "qosFlows")
	if !ok || len(flows) == 0 {
		return N2SetupRequest{}, outcome, fmt.Errorf("%w: N2 setup request has no QosFlowSetupRequestList projection",
			ErrMalformed)
	}
	qfis, err := qfiList(flows, "qosFlows")
	if err != nil {
		return N2SetupRequest{}, outcome, err
	}
	return N2SetupRequest{
		UPFAddress:     address,
		UPFTeid:        teid,
		PDUSessionType: N2PDUSessionType(pduSessionType),
		QosFlowIDs:     qfis,
	}, outcome, nil
}

// DecodeModifyRequest decodes a PDUSessionResourceModifyRequestTransfer through
// the shared Codec facade.
func DecodeModifyRequest(data []byte) (N2ModifyRequest, Outcome, error) {
	result := codec.DecodeN2Transfer(codec.N2RootModifyRequest, data)
	outcome, err := acceptN2(result)
	if err != nil {
		return N2ModifyRequest{}, outcome, err
	}
	var request N2ModifyRequest
	if tunnels, ok := projectionList(result.Projection, "ulUpTransportList"); ok && len(tunnels) > 0 {
		entry := tunnels[0]
		if ul, ok := projectionMap(entry, "ulTransport"); ok {
			if request.ULAddress, err = projectionIP(ul, "transportLayerAddress"); err != nil {
				return N2ModifyRequest{}, outcome, err
			}
			if request.ULTeid, err = projectionTEID(ul, "teid"); err != nil {
				return N2ModifyRequest{}, outcome, err
			}
		}
		if dl, ok := projectionMap(entry, "dlTransport"); ok {
			if request.DLAddress, err = projectionIP(dl, "transportLayerAddress"); err != nil {
				return N2ModifyRequest{}, outcome, err
			}
			if request.DLTeid, err = projectionTEID(dl, "teid"); err != nil {
				return N2ModifyRequest{}, outcome, err
			}
		}
	}
	if flows, ok := projectionList(result.Projection, "qosFlows"); ok {
		if request.QosFlowIDs, err = qfiList(flows, "qosFlows"); err != nil {
			return N2ModifyRequest{}, outcome, err
		}
	}
	if request.ULTeid == 0 && request.DLTeid == 0 && len(request.QosFlowIDs) == 0 {
		return N2ModifyRequest{}, outcome, fmt.Errorf(
			"%w: N2 modify request has neither a UL-NGU-UP-TNLModifyList nor a QoS flow list projection",
			ErrMalformed)
	}
	return request, outcome, nil
}

// DecodeReleaseCommandTransfer decodes a PDUSessionResourceReleaseCommandTransfer
// through the shared Codec facade. The Mock AMF consumes this root only to
// record the container outcome: the SMF/RAN own its meaning.
func DecodeReleaseCommandTransfer(data []byte) (Outcome, error) {
	result := codec.DecodeN2Transfer(codec.N2RootReleaseCommand, data)
	return acceptN2(result)
}

// DecodeSetupResponse decodes a PDUSessionResourceSetupResponseTransfer. The
// production peer only emits this root; the decoder exists so generated
// responses are checked field by field through the same shared facade.
func DecodeSetupResponse(data []byte) (N2SetupResponse, Outcome, error) {
	result := codec.DecodeN2Transfer(codec.N2RootSetupResponse, data)
	outcome, err := acceptN2(result)
	if err != nil {
		return N2SetupResponse{}, outcome, err
	}
	perTNL, ok := projectionMap(result.Projection, "dlQosFlowPerTnl")
	if !ok {
		return N2SetupResponse{}, outcome, fmt.Errorf(
			"%w: N2 setup response has no DLQosFlowPerTNLInformation projection", ErrMalformed)
	}
	transport, ok := projectionMap(perTNL, "upTransport")
	if !ok {
		return N2SetupResponse{}, outcome, fmt.Errorf(
			"%w: N2 setup response has no UP transport projection", ErrMalformed)
	}
	address, err := projectionIP(transport, "transportLayerAddress")
	if err != nil {
		return N2SetupResponse{}, outcome, err
	}
	teid, err := projectionTEID(transport, "teid")
	if err != nil {
		return N2SetupResponse{}, outcome, err
	}
	flows, ok := projectionList(perTNL, "associatedQosFlows")
	if !ok || len(flows) == 0 {
		return N2SetupResponse{}, outcome, fmt.Errorf(
			"%w: N2 setup response has no AssociatedQosFlowList projection", ErrMalformed)
	}
	qfis, err := qfiList(flows, "associatedQosFlows")
	if err != nil {
		return N2SetupResponse{}, outcome, err
	}
	return N2SetupResponse{RANAddress: address, RANTeid: teid, QosFlowIDs: qfis}, outcome, nil
}

// DecodeModifyResponse decodes a PDUSessionResourceModifyResponseTransfer for
// test-integration verification.
func DecodeModifyResponse(data []byte) (N2ModifyResponse, Outcome, error) {
	result := codec.DecodeN2Transfer(codec.N2RootModifyResponse, data)
	outcome, err := acceptN2(result)
	if err != nil {
		return N2ModifyResponse{}, outcome, err
	}
	transport, ok := projectionMap(result.Projection, "dlUpTransport")
	if !ok {
		return N2ModifyResponse{}, outcome, fmt.Errorf(
			"%w: N2 modify response has no DL-NGU-UP-TNLInformation projection", ErrMalformed)
	}
	address, err := projectionIP(transport, "transportLayerAddress")
	if err != nil {
		return N2ModifyResponse{}, outcome, err
	}
	teid, err := projectionTEID(transport, "teid")
	if err != nil {
		return N2ModifyResponse{}, outcome, err
	}
	flows, ok := projectionList(result.Projection, "qosFlows")
	if !ok || len(flows) == 0 {
		return N2ModifyResponse{}, outcome, fmt.Errorf(
			"%w: N2 modify response has no QosFlowAddOrModifyResponseList projection", ErrMalformed)
	}
	qfis, err := qfiList(flows, "qosFlows")
	if err != nil {
		return N2ModifyResponse{}, outcome, err
	}
	return N2ModifyResponse{DLAddress: address, DLTeid: teid, QosFlowIDs: qfis}, outcome, nil
}
