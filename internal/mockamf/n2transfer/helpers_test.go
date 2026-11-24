package n2transfer

import (
	"encoding/hex"
	"net"
	"testing"

	"github.com/free5gc/ngap/aper"
	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(value)
	if err != nil {
		t.Fatalf("hex %q: %v", value, err)
	}
	return raw
}

// qosFlowSetupRequestItem builds one QosFlowSetupRequestItem with the mandatory
// QosFlowLevelQosParameters the ASN.1 definition requires.
func qosFlowSetupRequestItem(qfi uint8, fiveQI int64) ie.QosFlowSetupRequestItem {
	return ie.QosFlowSetupRequestItem{
		QosFlowIdentifier: &ie.QosFlowIdentifier{Value: int64(qfi)},
		QosFlowLevelQosParameters: &ie.QosFlowLevelQosParameters{
			QosCharacteristics: &ie.QosCharacteristics{Choice: &ie.NonDynamic5QIDescriptor{
				FiveQI: &ie.FiveQI{Value: fiveQI},
			}},
			AllocationAndRetentionPriority: &ie.AllocationAndRetentionPriority{
				PriorityLevelARP:        &ie.PriorityLevelARP{Value: 8},
				PreEmptionCapability:    &ie.PreEmptionCapability{Value: aper.Enumerated(0)},
				PreEmptionVulnerability: &ie.PreEmptionVulnerability{Value: aper.Enumerated(0)},
			},
		},
	}
}

// gtptunnel builds the UPTransportLayerInformation gTPTunnel choice.
func gtptunnel(ip net.IP, teid uint32) *ie.UPTransportLayerInformation {
	tla, _ := transportLayerAddress(ip)
	var raw [4]byte
	raw[0], raw[1], raw[2], raw[3] = byte(teid>>24), byte(teid>>16), byte(teid>>8), byte(teid)
	return &ie.UPTransportLayerInformation{Choice: &ie.GTPTunnel{
		TransportLayerAddress: tla,
		GTPTEID:               &ie.GTPTEID{Value: append(aper.OctetString(nil), raw[:]...)},
	}}
}

// setupRequestTransfer builds a standalone setup request container from the
// given IE list. Tests use it to exercise combinations that have no independent
// APER vector; the primary vectors stay the asn1c ones.
func setupRequestTransfer(items ...ie.PDUSessionResourceSetupRequestTransferIEs) *ie.PDUSessionResourceSetupRequestTransfer {
	return &ie.PDUSessionResourceSetupRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceSetupRequestTransferIEs{List: items},
	}
}

func encodeSetupRequest(t *testing.T, transfer *ie.PDUSessionResourceSetupRequestTransfer) []byte {
	t.Helper()
	raw, err := encode(rootSetupRequest, transfer)
	if err != nil {
		t.Fatalf("encode setup request: %v", err)
	}
	return raw
}

func encodeModifyRequest(t *testing.T, transfer *ie.PDUSessionResourceModifyRequestTransfer) []byte {
	t.Helper()
	raw, err := encode(rootModifyRequest, transfer)
	if err != nil {
		t.Fatalf("encode modify request: %v", err)
	}
	return raw
}

func rejectionStatus(t *testing.T, err error) codec.Status {
	t.Helper()
	rejection, ok := err.(*Rejection)
	if !ok {
		t.Fatalf("error %v is not a *Rejection", err)
	}
	return rejection.Status
}
