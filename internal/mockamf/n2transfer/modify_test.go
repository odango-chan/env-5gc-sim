package n2transfer

import (
	"net"
	"testing"

	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

func TestModifyResponseRoundTrip(t *testing.T) {
	encoded, err := EncodeModifyResponseTransfer(ModifyResponse{
		DLAddress:  net.ParseIP("10.10.0.9"),
		DLTeid:     2002,
		QosFlowIDs: []uint8{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, evidence, err := DecodeModifyResponseTransfer(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.DLAddress.Equal(net.ParseIP("10.10.0.9")) || decoded.DLTeid != 2002 {
		t.Fatalf("decoded tunnel = %v/%d", decoded.DLAddress, decoded.DLTeid)
	}
	if !equalQFIs(decoded.QosFlowIDs, []uint8{1}) {
		t.Fatalf("decoded QFIs = %v", decoded.QosFlowIDs)
	}
	if !evidence.ReencodeVerified {
		t.Fatalf("evidence = %+v", evidence)
	}
}

func TestModifyResponseRejectsInvalidInput(t *testing.T) {
	for _, in := range []ModifyResponse{
		{DLAddress: net.ParseIP("10.10.0.9"), DLTeid: 0, QosFlowIDs: []uint8{1}},
		{DLAddress: nil, DLTeid: 2, QosFlowIDs: []uint8{1}},
		{DLAddress: net.ParseIP("10.10.0.9"), DLTeid: 2},
		{DLAddress: net.ParseIP("10.10.0.9"), DLTeid: 2, QosFlowIDs: []uint8{0}},
		{DLAddress: net.ParseIP("10.10.0.9"), DLTeid: 2, QosFlowIDs: []uint8{1, 1}},
	} {
		if _, err := EncodeModifyResponseTransfer(in); err == nil {
			t.Fatalf("accepted invalid response %+v", in)
		}
	}
}

func TestModifyResponseMultiQFIPreserved(t *testing.T) {
	encoded, err := EncodeModifyResponseTransfer(ModifyResponse{
		DLAddress:  net.ParseIP("2001:db8::2"),
		DLTeid:     0x10203040,
		QosFlowIDs: []uint8{1, 5, 9, 63},
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := DecodeModifyResponseTransfer(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !equalQFIs(decoded.QosFlowIDs, []uint8{1, 5, 9, 63}) {
		t.Fatalf("decoded QFIs = %v", decoded.QosFlowIDs)
	}
}

func TestEncodeModifyRequestRoundTrip(t *testing.T) {
	encoded, err := EncodeModifyRequestTransfer(ModifyRequest{
		ULAddress: net.ParseIP("10.45.0.2"), ULTeid: 4001,
		DLAddress: net.ParseIP("10.10.0.8"), DLTeid: 1001,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := DecodeModifyRequestTransfer(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.ULAddress.Equal(net.ParseIP("10.45.0.2")) || decoded.ULTeid != 4001 {
		t.Fatalf("UL = %v/%d", decoded.ULAddress, decoded.ULTeid)
	}
	if !decoded.DLAddress.Equal(net.ParseIP("10.10.0.8")) || decoded.DLTeid != 1001 {
		t.Fatalf("DL = %v/%d", decoded.DLAddress, decoded.DLTeid)
	}
}

func TestEncodeDecodeModifyRequestIPv6(t *testing.T) {
	encoded, err := EncodeModifyRequestTransfer(ModifyRequest{
		ULAddress: net.ParseIP("2001:db8::1"), ULTeid: 0xffffffff,
		DLAddress: net.ParseIP("2001:db8::2"), DLTeid: 0x01020304,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := DecodeModifyRequestTransfer(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.ULAddress.Equal(net.ParseIP("2001:db8::1")) || decoded.ULTeid != 0xffffffff {
		t.Fatalf("UL = %v/%d", decoded.ULAddress, decoded.ULTeid)
	}
	if !decoded.DLAddress.Equal(net.ParseIP("2001:db8::2")) || decoded.DLTeid != 0x01020304 {
		t.Fatalf("DL = %v/%d", decoded.DLAddress, decoded.DLTeid)
	}
}

func TestDecodeModifyRequestFailsClosed(t *testing.T) {
	if _, _, err := DecodeModifyRequestTransfer(nil); err == nil {
		t.Fatal("accepted empty modify request")
	}
	// A protocol IE id the upstream container does not implement.
	unknown := mustHex(t, "000001270f0000")
	_, _, err := DecodeModifyRequestTransfer(unknown)
	if err == nil {
		t.Fatal("accepted unknown IE")
	}
	if got := rejectionStatus(t, err); got != codec.StatusUnsupportedIE {
		t.Fatalf("status = %s, want %s", got, codec.StatusUnsupportedIE)
	}
}

// TestDecodeModifyRequestLiveD5Shape uses the exact live PDU_RES_MOD_REQ transfer
// captured from the isolated D5 SMF: one QosFlowAddOrModifyRequestList item with
// an e-RAB-ID present. It is also the CA evidence vector for this root.
func TestDecodeModifyRequestLiveD5Shape(t *testing.T) {
	const live = "000001008700170100a000011c0040030d4020030d40200186a0200186a0"
	decoded, evidence, err := DecodeModifyRequestTransfer(mustHex(t, live))
	if err != nil {
		t.Fatal(err)
	}
	if !equalQFIs(decoded.QosFlowIDs, []uint8{1}) {
		t.Fatalf("decoded QFIs = %v, want [1]", decoded.QosFlowIDs)
	}
	if decoded.ULTeid != 0 || decoded.DLTeid != 0 {
		t.Fatalf("QoS-only modify unexpectedly projected tunnels: %+v", decoded)
	}
	if !evidence.Qualified {
		t.Fatalf("evidence = %+v, want the evidenced vector to be qualified", evidence)
	}
}

func TestDecodeModifyRequestMultiQoSFlow(t *testing.T) {
	// Vector produced by encoding the typed container with the pinned Free5GC
	// encoder: a QosFlowAddOrModifyRequestList carrying QFI 1 and 9.
	raw := encodeModifyRequest(t, &ie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ie.PDUSessionResourceModifyRequestTransferIEs{{
				QosFlowAddOrModifyRequestList: &ie.QosFlowAddOrModifyRequestList{
					List: []ie.QosFlowAddOrModifyRequestItem{
						{QosFlowIdentifier: &ie.QosFlowIdentifier{Value: 1}},
						{QosFlowIdentifier: &ie.QosFlowIdentifier{Value: 9}},
					},
				},
			}},
		},
	})
	decoded, _, err := DecodeModifyRequestTransfer(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !equalQFIs(decoded.QosFlowIDs, []uint8{1, 9}) {
		t.Fatalf("decoded QFIs = %v, want [1 9]", decoded.QosFlowIDs)
	}
}

func TestDecodeModifyRequestAdditionalULTNLRejected(t *testing.T) {
	raw := encodeModifyRequest(t, &ie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ie.PDUSessionResourceModifyRequestTransferIEs{
				{AdditionalULNGUUPTNLInformation: &ie.UPTransportLayerInformationList{
					List: []ie.UPTransportLayerInformationItem{{NGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.2"), 3001)}},
				}},
				{QosFlowAddOrModifyRequestList: &ie.QosFlowAddOrModifyRequestList{
					List: []ie.QosFlowAddOrModifyRequestItem{{QosFlowIdentifier: &ie.QosFlowIdentifier{Value: 1}}},
				}},
			},
		},
	})
	_, _, err := DecodeModifyRequestTransfer(raw)
	if err == nil {
		t.Fatal("accepted additional UL TNL")
	}
	if got := rejectionStatus(t, err); got != codec.StatusUnsupportedIE {
		t.Fatalf("status = %s, want %s", got, codec.StatusUnsupportedIE)
	}
}

func TestDecodeModifyRequestMultiItemTNLListRefused(t *testing.T) {
	raw := encodeModifyRequest(t, &ie.PDUSessionResourceModifyRequestTransfer{
		ProtocolIEs: &ie.ProtocolIEContainerPDUSessionResourceModifyRequestTransferIEs{
			List: []ie.PDUSessionResourceModifyRequestTransferIEs{{
				ULNGUUPTNLModifyList: &ie.ULNGUUPTNLModifyList{List: []ie.ULNGUUPTNLModifyItem{
					{
						ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.45.0.2"), 4001),
						DLNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.8"), 1001),
					},
					{
						ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.45.0.3"), 4002),
						DLNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.9"), 1002),
					},
				}},
			}},
		},
	})
	_, _, err := DecodeModifyRequestTransfer(raw)
	if err == nil {
		t.Fatal("accepted a multi-item TNL modify list")
	}
	if got := rejectionStatus(t, err); got != codec.StatusUnsupportedIE {
		t.Fatalf("status = %s, want %s", got, codec.StatusUnsupportedIE)
	}
}

func TestEncodeQoSModifyRequestTransferRoundTrip(t *testing.T) {
	raw, err := EncodeQoSModifyRequestTransfer(1)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := DecodeModifyRequestTransfer(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !equalQFIs(decoded.QosFlowIDs, []uint8{1}) {
		t.Fatalf("decoded QFIs = %v, want [1]", decoded.QosFlowIDs)
	}
	if decoded.ULTeid != 0 || decoded.DLTeid != 0 {
		t.Fatalf("QoS-only request unexpectedly projected tunnels: %+v", decoded)
	}
	for _, qfi := range []uint8{0, 64} {
		if _, err := EncodeQoSModifyRequestTransfer(qfi); err == nil {
			t.Fatalf("QFI %d was accepted", qfi)
		}
	}
}
