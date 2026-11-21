package n2transfer

import (
	"bytes"
	"net"
	"testing"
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
	decoded, err := DecodeModifyResponseTransfer(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !decoded.DLAddress.Equal(net.ParseIP("10.10.0.9")) || decoded.DLTeid != 2002 {
		t.Fatalf("decoded tunnel = %v/%d", decoded.DLAddress, decoded.DLTeid)
	}
	if len(decoded.QosFlowIDs) != 1 || decoded.QosFlowIDs[0] != 1 {
		t.Fatalf("decoded QFIs = %v", decoded.QosFlowIDs)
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

func TestEncodeModifyRequestRoundTrip(t *testing.T) {
	encoded, err := EncodeModifyRequestTransfer(ModifyRequest{
		ULAddress: net.ParseIP("10.45.0.2"), ULTeid: 4001,
		DLAddress: net.ParseIP("10.10.0.8"), DLTeid: 1001,
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeModifyRequestTransfer(encoded)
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

func TestDecodeModifyRequestExtractsTunnels(t *testing.T) {
	request := encodeModifyRequestForTest(t, net.ParseIP("10.45.0.2"), 4001,
		net.ParseIP("10.10.0.8"), 1001)
	decoded, err := DecodeModifyRequestTransfer(request)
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

func TestDecodeModifyRequestFailsClosed(t *testing.T) {
	if _, err := DecodeModifyRequestTransfer(nil); err == nil {
		t.Fatal("accepted empty modify request")
	}
	// An unknown reject-criticality IE must fail closed.
	w := &bitWriter{}
	w.putBit(0)
	w.align()
	w.putBits(1, 16)
	w.putBits(9999, 16)
	w.putBits(criticalityReject, 2)
	w.align()
	w.putBits(0, 16)
	if _, err := DecodeModifyRequestTransfer(w.buf); err == nil {
		t.Fatal("accepted unknown reject IE")
	}
}

// encodeModifyRequestForTest builds the narrow root container this decoder
// understands: one UL-NGU-UP-TNLModifyList item with UL and DL GTP tunnels.
func encodeModifyRequestForTest(t *testing.T, ulIP net.IP, ulTeid uint32,
	dlIP net.IP, dlTeid uint32) []byte {
	t.Helper()
	value := &bitWriter{}
	value.putBits(0, 2) // one item
	value.putBit(0)     // item extension
	putTNL := func(ip net.IP, teid uint32) {
		value.putBit(0) // CHOICE gTPTunnel
		value.putBit(0) // GTPTunnel extension
		value.putBit(0) // GTPTunnel iE-Extensions absent
		addr := ip.To4()
		if addr == nil {
			t.Fatal("test address must be IPv4")
		}
		value.putBit(0)
		value.putBits(31, 8)
		value.align()
		value.putOctets(addr)
		value.putOctets([]byte{byte(teid >> 24), byte(teid >> 16), byte(teid >> 8), byte(teid)})
	}
	putTNL(ulIP, ulTeid)
	putTNL(dlIP, dlTeid)
	value.putBit(0) // item iE-Extensions absent
	value.align()

	w := &bitWriter{}
	w.putBit(0)
	w.align()
	w.putBits(1, 16)
	w.putBits(ieIDULNGUUPTransportInfoModifyList, 16)
	w.putBits(criticalityReject, 2)
	w.align()
	if len(value.buf) >= 128 {
		t.Fatalf("test value too large: %d", len(value.buf))
	}
	w.putBits(uint64(len(value.buf)), 8)
	w.buf = append(w.buf, value.buf...)
	w.n = len(w.buf) * 8
	return append([]byte(nil), w.buf...)
}

var _ = bytes.Equal
