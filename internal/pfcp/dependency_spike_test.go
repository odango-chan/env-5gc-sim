package pfcp

import (
	"bytes"
	"net"
	"testing"

	protocol "github.com/free5gc/pfcp"
	"github.com/free5gc/pfcp/pfcpType"
)

func roundTripProtocolMessage(t *testing.T, msg protocol.Message) protocol.Message {
	t.Helper()
	wire, err := msg.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded protocol.Message
	if err := decoded.Unmarshal(wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Header.SequenceNumber != msg.Header.SequenceNumber {
		t.Fatalf("sequence: got %d want %d", decoded.Header.SequenceNumber, msg.Header.SequenceNumber)
	}
	if decoded.Header.SEID != msg.Header.SEID {
		t.Fatalf("SEID: got %d want %d", decoded.Header.SEID, msg.Header.SEID)
	}
	if decoded.Header.MessageType != msg.Header.MessageType {
		t.Fatalf("message type: got %d want %d", decoded.Header.MessageType, msg.Header.MessageType)
	}
	return decoded
}

func TestLocalTopologyWireMessagesUseStandardPFCPAndRejectMalformedInput(t *testing.T) {
	establish, err := WireEstablishmentRequest(1, 10, net.ParseIP("192.0.2.4"))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := MarshalWire(establish)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeWire(wire)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := decoded.Body.(protocol.PFCPSessionEstablishmentRequest)
	if !ok || len(body.CreatePDR) != 1 || len(body.CreateFAR) != 1 || body.CPFSEID.Seid != 10 {
		t.Fatalf("wire establishment request missing required standard IEs: %#v", decoded.Body)
	}
	for _, malformed := range [][]byte{{1, 2, 3}, append(bytes.Clone(wire), 0)} {
		if _, err := DecodeWire(malformed); err == nil {
			t.Fatalf("accepted malformed PFCP bytes %x", malformed)
		}
	}
	unsupported := bytes.Clone(wire)
	unsupported[1] = 1
	if _, err := DecodeWire(unsupported); err == nil {
		t.Fatal("accepted unsupported PFCP message")
	}
}

func TestPFCPCodecDependencyRoundTripsRequiredMessages(t *testing.T) {
	const sequence = 0x123456
	const cpSEID = 0x0102030405060708
	const upSEID = 0x1112131415161718
	nodeID := &pfcpType.NodeID{NodeIdType: pfcpType.NodeIdTypeIpv4Address, IP: net.ParseIP("192.0.2.10").To4()}

	t.Run("Session Establishment Request", func(t *testing.T) {
		got := roundTripProtocolMessage(t, protocol.Message{
			Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_ESTABLISHMENT_REQUEST, SequenceNumber: sequence},
			Body: protocol.PFCPSessionEstablishmentRequest{
				NodeID:  nodeID,
				CPFSEID: &pfcpType.FSEID{V4: true, Seid: cpSEID, Ipv4Address: net.ParseIP("192.0.2.4").To4()},
				PDNType: &pfcpType.PDNType{PdnType: pfcpType.PDNTypeIpv4},
			},
		})
		body, ok := got.Body.(protocol.PFCPSessionEstablishmentRequest)
		if !ok {
			t.Fatalf("body type %T", got.Body)
		}
		if body.NodeID == nil || !body.NodeID.IP.Equal(nodeID.IP) {
			t.Fatalf("Node ID lost: %#v", body.NodeID)
		}
		if body.CPFSEID == nil || body.CPFSEID.Seid != cpSEID || body.CPFSEID.Ipv4Address.String() != "192.0.2.4" {
			t.Fatalf("CP F-SEID lost: %#v", body.CPFSEID)
		}
		if body.PDNType == nil || body.PDNType.PdnType != pfcpType.PDNTypeIpv4 {
			t.Fatalf("PDN Type lost: %#v", body.PDNType)
		}
	})

	t.Run("Session Establishment Response", func(t *testing.T) {
		got := roundTripProtocolMessage(t, protocol.Message{
			Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_ESTABLISHMENT_RESPONSE, SEID: cpSEID, SequenceNumber: sequence},
			Body: protocol.PFCPSessionEstablishmentResponse{
				NodeID:  nodeID,
				Cause:   &pfcpType.Cause{CauseValue: pfcpType.CauseRequestAccepted},
				UPFSEID: &pfcpType.FSEID{V4: true, Seid: upSEID, Ipv4Address: net.ParseIP("192.0.2.7").To4()},
			},
		})
		body, ok := got.Body.(protocol.PFCPSessionEstablishmentResponse)
		if !ok {
			t.Fatalf("body type %T", got.Body)
		}
		if body.Cause == nil || body.Cause.CauseValue != pfcpType.CauseRequestAccepted {
			t.Fatalf("Cause lost: %#v", body.Cause)
		}
		if body.UPFSEID == nil || body.UPFSEID.Seid != upSEID {
			t.Fatalf("UPF F-SEID lost: %#v", body.UPFSEID)
		}
	})

	t.Run("Session Deletion Request", func(t *testing.T) {
		got := roundTripProtocolMessage(t, protocol.Message{
			Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_DELETION_REQUEST, SEID: upSEID, SequenceNumber: sequence},
			Body:   protocol.PFCPSessionDeletionRequest{},
		})
		if _, ok := got.Body.(protocol.PFCPSessionDeletionRequest); !ok {
			t.Fatalf("body type %T", got.Body)
		}
	})

	t.Run("Session Deletion Response", func(t *testing.T) {
		got := roundTripProtocolMessage(t, protocol.Message{
			Header: protocol.Header{Version: protocol.PfcpVersion, S: protocol.SEID_PRESENT, MessageType: protocol.PFCP_SESSION_DELETION_RESPONSE, SEID: cpSEID, SequenceNumber: sequence},
			Body: protocol.PFCPSessionDeletionResponse{
				Cause: &pfcpType.Cause{CauseValue: pfcpType.CauseRequestAccepted},
			},
		})
		body, ok := got.Body.(protocol.PFCPSessionDeletionResponse)
		if !ok {
			t.Fatalf("body type %T", got.Body)
		}
		if body.Cause == nil || body.Cause.CauseValue != pfcpType.CauseRequestAccepted {
			t.Fatalf("Cause lost: %#v", body.Cause)
		}
	})
}
