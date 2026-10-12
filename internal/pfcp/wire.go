package pfcp

import (
	"encoding/binary"
	"fmt"
	"net"

	protocol "github.com/free5gc/pfcp"
	"github.com/free5gc/pfcp/pfcpType"
)

const MaxSequence = 1<<24 - 1

// DecodeWire accepts only the session messages supported by local-topology-v1.
// The free5gc decoder remains responsible for PFCP grammar and IE decoding.
func DecodeWire(data []byte) (message protocol.Message, err error) {
	if len(data) < 8 || data[0]>>5 != protocol.PfcpVersion || int(binary.BigEndian.Uint16(data[2:4]))+4 != len(data) {
		return protocol.Message{}, fmt.Errorf("malformed PFCP header or length")
	}
	if data[0]&1 == 0 || len(data) < 16 {
		return protocol.Message{}, fmt.Errorf("unsupported PFCP header without SEID")
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			message = protocol.Message{}
			err = fmt.Errorf("malformed PFCP body: %v", recovered)
		}
	}()
	if err = message.Unmarshal(data); err != nil {
		return protocol.Message{}, err
	}
	switch message.Header.MessageType {
	case protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST, protocol.PFCP_SESSION_ESTABLISHMENT_RESPONSE,
		protocol.PFCP_SESSION_DELETION_REQUEST, protocol.PFCP_SESSION_DELETION_RESPONSE:
		return message, nil
	default:
		return protocol.Message{}, fmt.Errorf("unsupported PFCP message type %d", message.Header.MessageType)
	}
}

func WireEstablishmentRequest(sequence uint32, cpSEID uint64, cpIP net.IP) (protocol.Message, error) {
	if sequence == 0 || sequence > MaxSequence || cpSEID == 0 || cpIP.To4() == nil {
		return protocol.Message{}, fmt.Errorf("invalid PFCP establishment identity")
	}
	msg := protocol.Message{Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST, SequenceNumber: sequence}, Body: protocol.PFCPSessionEstablishmentRequest{
		NodeID:    &pfcpType.NodeID{NodeIdType: pfcpType.NodeIdTypeIpv4Address, IP: cpIP.To4()},
		CPFSEID:   &pfcpType.FSEID{V4: true, Seid: cpSEID, Ipv4Address: cpIP.To4()},
		CreatePDR: []*protocol.CreatePDR{{PDRID: &pfcpType.PacketDetectionRuleID{RuleId: 1}, Precedence: &pfcpType.Precedence{PrecedenceValue: 100}, PDI: &protocol.PDI{SourceInterface: &pfcpType.SourceInterface{InterfaceValue: pfcpType.SourceInterfaceAccess}}, FARID: &pfcpType.FARID{FarIdValue: 1}}},
		CreateFAR: []*protocol.CreateFAR{{FARID: &pfcpType.FARID{FarIdValue: 1}, ApplyAction: &pfcpType.ApplyAction{Forw: true}, ForwardingParameters: &protocol.ForwardingParametersIEInFAR{DestinationInterface: &pfcpType.DestinationInterface{InterfaceValue: pfcpType.DestinationInterfaceCore}}}},
		PDNType:   &pfcpType.PDNType{PdnType: pfcpType.PDNTypeIpv4},
	}}
	return msg, nil
}

func WireEstablishmentResponse(sequence uint32, cpSEID, upSEID uint64, upIP net.IP, accepted bool) protocol.Message {
	cause := uint8(pfcpType.CauseRequestAccepted)
	if !accepted {
		cause = pfcpType.CauseRequestRejected
	}
	body := protocol.PFCPSessionEstablishmentResponse{NodeID: &pfcpType.NodeID{NodeIdType: pfcpType.NodeIdTypeIpv4Address, IP: upIP.To4()}, Cause: &pfcpType.Cause{CauseValue: cause}}
	if accepted {
		body.UPFSEID = &pfcpType.FSEID{V4: true, Seid: upSEID, Ipv4Address: upIP.To4()}
	}
	return protocol.Message{Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_ESTABLISHMENT_RESPONSE, SEID: cpSEID, SequenceNumber: sequence}, Body: body}
}

func WireDeletionRequest(sequence uint32, upSEID uint64) protocol.Message {
	return protocol.Message{Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_DELETION_REQUEST, SEID: upSEID, SequenceNumber: sequence}, Body: protocol.PFCPSessionDeletionRequest{}}
}

func WireDeletionResponse(sequence uint32, cpSEID uint64, accepted bool) protocol.Message {
	cause := uint8(pfcpType.CauseRequestAccepted)
	if !accepted {
		cause = pfcpType.CauseRequestRejected
	}
	return protocol.Message{Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_DELETION_RESPONSE, SEID: cpSEID, SequenceNumber: sequence}, Body: protocol.PFCPSessionDeletionResponse{Cause: &pfcpType.Cause{CauseValue: cause}}}
}

func MarshalWire(message protocol.Message) ([]byte, error) {
	if message.Header.SequenceNumber == 0 || message.Header.SequenceNumber > MaxSequence {
		return nil, fmt.Errorf("PFCP sequence out of range")
	}
	return message.Marshal()
}
