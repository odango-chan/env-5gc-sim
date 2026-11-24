package n2transfer

import (
	"bytes"
	"errors"
	"net"
	"testing"

	"github.com/free5gc/ngap/aper"
	"github.com/free5gc/ngap/ie"
	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

// Golden Setup Response vectors. The first six are produced by the pinned
// OpenAMSM asn1c APER codec (NGAP r19.2.0, artifacts/acceptance/
// 20261120-mock-amf-conformance/asn1c-oracle-vectors.txt). The boundary vectors
// (max TEID, QFI 63, 63 flows) are asn1c oracle output from the same driver and
// were re-verified on 2026-11-24 against free5gc/ngap v1.2.0, pycrate 0.8.1 and
// the asn1c encoder (artifacts/acceptance/20261124-ipv6-two-qfi-reverification).
//
// The encoder under test is the CA unified codec facade, so byte equality here
// proves the projection builds exactly the bytes the independent oracle
// produces, not that two copies of our own encoder agree.
func TestEncodeSetupResponseTransferGoldenVectors(t *testing.T) {
	cases := []struct {
		name string
		in   SetupResponse
		want string
	}{
		{
			name: "ipv4 single qfi",
			in:   SetupResponse{RANAddress: net.ParseIP("10.10.0.8"), RANTeid: 1001, QosFlowIDs: []uint8{1}},
			want: "0003e00a0a0008000003e90001",
		},
		{
			name: "ipv4 second teid",
			in:   SetupResponse{RANAddress: net.ParseIP("10.10.0.9"), RANTeid: 1002, QosFlowIDs: []uint8{1}},
			want: "0003e00a0a0009000003ea0001",
		},
		{
			name: "ipv4 two qfi",
			in:   SetupResponse{RANAddress: net.ParseIP("192.168.10.1"), RANTeid: 0x01020304, QosFlowIDs: []uint8{1, 2}},
			want: "0003e0c0a80a010102030404010080",
		},
		{
			name: "ipv6 single qfi",
			in:   SetupResponse{RANAddress: net.ParseIP("2001:db8::1"), RANTeid: 1003, QosFlowIDs: []uint8{1}},
			want: "000fe020010db8000000000000000000000001000003eb0001",
		},
		{
			name: "ipv4 three qfi",
			in:   SetupResponse{RANAddress: net.ParseIP("10.20.30.40"), RANTeid: 0x12345678, QosFlowIDs: []uint8{1, 5, 9}},
			want: "0003e00a141e28123456780801014090",
		},
		{
			name: "ipv6 two qfi high values",
			in:   SetupResponse{RANAddress: net.ParseIP("2001:db8::2"), RANTeid: 0x10203040, QosFlowIDs: []uint8{7, 63}},
			want: "000fe020010db80000000000000000000000021020304004070fc0",
		},
		{
			name: "ipv6 two qfi min and max",
			in:   SetupResponse{RANAddress: net.ParseIP("2001:db8::2"), RANTeid: 0x10203040, QosFlowIDs: []uint8{1, 63}},
			want: "000fe020010db80000000000000000000000021020304004010fc0",
		},
		{
			name: "ipv6 max teid",
			in:   SetupResponse{RANAddress: net.ParseIP("2001:db8::1"), RANTeid: 0xffffffff, QosFlowIDs: []uint8{1, 2}},
			want: "000fe020010db8000000000000000000000001ffffffff04010080",
		},
		{
			name: "ipv4 max address qfi 63",
			in:   SetupResponse{RANAddress: net.ParseIP("255.255.255.255"), RANTeid: 1, QosFlowIDs: []uint8{63}},
			want: "0003e0ffffffff00000001003f",
		},
		{
			name: "ipv4 two qfi including 63",
			in:   SetupResponse{RANAddress: net.ParseIP("10.10.0.8"), RANTeid: 1001, QosFlowIDs: []uint8{1, 63}},
			want: "0003e00a0a0008000003e904010fc0",
		},
		{
			name: "ipv6 all 63 qfis",
			in:   SetupResponse{RANAddress: net.ParseIP("2001:db8::2"), RANTeid: 0x10203040, QosFlowIDs: allQFIs()},
			want: "000fe020010db800000000000000000000000210203040f801008030100501807020090280b0300d0380f04011048130501505817060190681b0701d0781f080210882309025098270a0290a82b0b02d0b82f0c0310c8330d0350d8370e0390e83b0f03d0f83f0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EncodeSetupResponseTransfer(tc.in)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if want := mustHex(t, tc.want); !bytes.Equal(got, want) {
				t.Fatalf("encoded = %x, want %x", got, want)
			}
		})
	}
}

func TestEncodeSetupResponseTransferRejectsInvalid(t *testing.T) {
	valid := SetupResponse{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1, QosFlowIDs: []uint8{1}}
	cases := []SetupResponse{
		{RANAddress: nil, RANTeid: 1, QosFlowIDs: []uint8{1}},
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 0, QosFlowIDs: []uint8{1}},
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1},
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1, QosFlowIDs: []uint8{0}},
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1, QosFlowIDs: []uint8{64}},
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1, QosFlowIDs: []uint8{1, 1}},
		// The list bound is 1..64, but QFI 0 is rejected, so a 64-entry list can
		// only be built by repeating a QFI.
		{RANAddress: net.ParseIP("10.0.0.1"), RANTeid: 1, QosFlowIDs: append(allQFIs(), 1)},
	}
	for i, in := range cases {
		if _, err := EncodeSetupResponseTransfer(in); err == nil {
			t.Fatalf("case %d: expected error for %+v", i, in)
		}
	}
	if _, err := EncodeSetupResponseTransfer(valid); err != nil {
		t.Fatalf("valid case: %v", err)
	}
}

// allQFIs returns every QFI this peer accepts, in ascending order: 63 entries
// (1..63), the largest distinct AssociatedQosFlowList it can produce even though
// the ASN.1 size bound is 1..64.
func allQFIs() []uint8 {
	out := make([]uint8, 0, 63)
	for i := uint8(1); i <= 63; i++ {
		out = append(out, i)
	}
	return out
}

// TestSetupResponseMultiQFIBoundaries pins the multi-flow behavior end to end
// through the facade: the count field, the QFI 1 and 63 edges, the 63-flow
// maximum, and the fact that a multi-flow response is decoded as a list rather
// than truncated to one flow.
func TestSetupResponseMultiQFIBoundaries(t *testing.T) {
	t.Run("63 flows encode the 6-bit count of 62", func(t *testing.T) {
		encoded, err := EncodeSetupResponseTransfer(SetupResponse{
			RANAddress: net.ParseIP("2001:db8::2"),
			RANTeid:    0x10203040,
			QosFlowIDs: allQFIs(),
		})
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		// 3 preamble octets + 16 address octets + 4 TEID octets, then the
		// constrained AssociatedQosFlowList length (count-1) in the top 6 bits.
		// 23 + 6 + 63*10 = 820 bits, padded to 824 bits = 103 octets.
		if len(encoded) != 103 {
			t.Fatalf("encoded length = %d, want 103", len(encoded))
		}
		if got := encoded[23] >> 2; got != 62 {
			t.Fatalf("count field = %d, want 62 (63 flows)", got)
		}
		decoded, _, err := DecodeSetupResponseTransfer(encoded)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(decoded.QosFlowIDs) != 63 {
			t.Fatalf("decoded %d flows, want 63", len(decoded.QosFlowIDs))
		}
		for i, qfi := range decoded.QosFlowIDs {
			if want := uint8(i + 1); qfi != want {
				t.Fatalf("flow %d = %d, want %d", i, qfi, want)
			}
		}
	})

	t.Run("min and max QFI stay distinct", func(t *testing.T) {
		encoded, err := EncodeSetupResponseTransfer(SetupResponse{
			RANAddress: net.ParseIP("2001:db8::2"),
			RANTeid:    0x10203040,
			QosFlowIDs: []uint8{1, 63},
		})
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		decoded, _, err := DecodeSetupResponseTransfer(encoded)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !equalQFIs(decoded.QosFlowIDs, []uint8{1, 63}) {
			t.Fatalf("decoded QFIs = %v, want [1 63]", decoded.QosFlowIDs)
		}
	})

	t.Run("two flows are never collapsed to one", func(t *testing.T) {
		for _, qfis := range [][]uint8{{1, 2}, {7, 63}, {1, 63}} {
			encoded, err := EncodeSetupResponseTransfer(SetupResponse{
				RANAddress: net.ParseIP("10.10.0.8"),
				RANTeid:    1001,
				QosFlowIDs: qfis,
			})
			if err != nil {
				t.Fatalf("%v: encode: %v", qfis, err)
			}
			decoded, _, err := DecodeSetupResponseTransfer(encoded)
			if err != nil {
				t.Fatalf("%v: decode: %v", qfis, err)
			}
			if !equalQFIs(decoded.QosFlowIDs, qfis) {
				t.Fatalf("decoded QFIs = %v, want %v", decoded.QosFlowIDs, qfis)
			}
		}
	})
}

// TestDecodeSetupResponseTransferGoldenVectors verifies that the facade reads
// the pinned asn1c golden bytes field by field, and that the peer projects the
// same address, TEID and QFI list.
func TestDecodeSetupResponseTransferGoldenVectors(t *testing.T) {
	cases := []struct {
		name      string
		hex       string
		address   string
		teid      uint32
		qfis      []uint8
		qualified bool
	}{
		{"ipv4 single qfi", "0003e00a0a0008000003e90001", "10.10.0.8", 1001, []uint8{1}, true},
		{"ipv4 second teid", "0003e00a0a0009000003ea0001", "10.10.0.9", 1002, []uint8{1}, false},
		{"ipv4 two qfi", "0003e0c0a80a010102030404010080", "192.168.10.1", 0x01020304, []uint8{1, 2}, true},
		{"ipv6 single qfi", "000fe020010db8000000000000000000000001000003eb0001", "2001:db8::1", 1003, []uint8{1}, true},
		{"ipv4 three qfi", "0003e00a141e28123456780801014090", "10.20.30.40", 0x12345678, []uint8{1, 5, 9}, true},
		{"ipv6 two qfi high values", "000fe020010db80000000000000000000000021020304004070fc0", "2001:db8::2", 0x10203040, []uint8{7, 63}, true},
		// Boundary vectors produced by the same asn1c oracle but outside the CA
		// evidence registry: the typed projection decodes and re-encodes
		// byte-identically, while qualified stays false.
		{"ipv6 max teid", "000fe020010db8000000000000000000000001ffffffff04010080", "2001:db8::1", 0xffffffff, []uint8{1, 2}, false},
		{"ipv4 max address qfi 63", "0003e0ffffffff00000001003f", "255.255.255.255", 1, []uint8{63}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, evidence, err := DecodeSetupResponseTransfer(mustHex(t, tc.hex))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !got.RANAddress.Equal(net.ParseIP(tc.address)) {
				t.Fatalf("address = %v, want %s", got.RANAddress, tc.address)
			}
			if got.RANTeid != tc.teid {
				t.Fatalf("teid = %d, want %d", got.RANTeid, tc.teid)
			}
			if !equalQFIs(got.QosFlowIDs, tc.qfis) {
				t.Fatalf("qfis = %v, want %v", got.QosFlowIDs, tc.qfis)
			}
			if !evidence.ReencodeVerified || evidence.Status != codec.StatusSuccess {
				t.Fatalf("evidence = %+v, want a byte-verified SUCCESS", evidence)
			}
			if evidence.Qualified != tc.qualified {
				t.Fatalf("qualified = %v, want %v (evidence scope must not be widened)", evidence.Qualified, tc.qualified)
			}
		})
	}
}

func TestDecodeSetupResponseRejectsMalformed(t *testing.T) {
	valid := mustHex(t, "0003e00a0a0008000003e90001")
	mutate := func(change func([]byte)) []byte {
		c := append([]byte(nil), valid...)
		change(c)
		return c
	}
	cases := []struct {
		name   string
		data   []byte
		status codec.Status
	}{
		{"empty", nil, codec.StatusInvalid},
		{"truncated", valid[:len(valid)-2], codec.StatusInvalid},
		{"root extension bit", mutate(func(c []byte) { c[0] |= 0x80 }), codec.StatusNotQualified},
		{"optional field present", mutate(func(c []byte) { c[0] |= 0x08 }), codec.StatusInvalid},
		{"zero teid", mutate(func(c []byte) { c[7], c[8], c[9], c[10] = 0, 0, 0, 0 }), codec.StatusInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := DecodeSetupResponseTransfer(tc.data)
			if err == nil {
				t.Fatal("expected error")
			}
			if got := rejectionStatus(t, err); got != tc.status {
				t.Fatalf("status = %s, want %s (%v)", got, tc.status, err)
			}
		})
	}
}

// Golden Setup Request vector generated by the pinned OpenAMSM asn1c APER codec
// (UPF 10.10.0.1/2001, IPv4, QFI 1, fiveQI 9, priority 8).
const goldenSetupRequest = "000003008b000a01f00a0a0001000007d100860001000088000700010000091c00"

func TestDecodeSetupRequestTransferGoldenVector(t *testing.T) {
	req, evidence, err := DecodeSetupRequestTransfer(mustHex(t, goldenSetupRequest))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !req.UPFAddress.Equal(net.ParseIP("10.10.0.1")) {
		t.Fatalf("UPF address = %v", req.UPFAddress)
	}
	if req.UPFTeid != 2001 {
		t.Fatalf("UPF TEID = %d", req.UPFTeid)
	}
	if req.PDUSessionType != PDUSessionTypeIPv4 {
		t.Fatalf("PDU session type = %v", req.PDUSessionType)
	}
	if !equalQFIs(req.QosFlowIDs, []uint8{1}) {
		t.Fatalf("QFI list = %v", req.QosFlowIDs)
	}
	if !evidence.Qualified || !evidence.ReencodeVerified {
		t.Fatalf("evidence = %+v, want in-scope qualified + byte verified", evidence)
	}
}

// TestDecodeSetupRequestTransferKnownUninterpretedIEs is the D3 interop
// regression: the real OpenAMSM SMF includes PDUSessionAggregateMaximumBitRate
// (id 130) and may add SecurityIndication (id 138) and NetworkInstance (id 129).
// Those are specification members of this IE set, so the transfer must be
// decoded and acted on, while the message-level qualification stays false
// because that IE combination is outside the CA evidence set.
//
// The vector is produced by encoding the typed container with the same pinned
// Free5GC encoder the facade uses, in ASN.1 declaration order.
func TestDecodeSetupRequestTransferKnownUninterpretedIEs(t *testing.T) {
	raw := encodeSetupRequest(t, setupRequestTransfer(
		ie.PDUSessionResourceSetupRequestTransferIEs{
			PDUSessionAggregateMaximumBitRate: &ie.PDUSessionAggregateMaximumBitRate{
				PDUSessionAggregateMaximumBitRateDL: &ie.BitRate{Value: 100000},
				PDUSessionAggregateMaximumBitRateUL: &ie.BitRate{Value: 100000},
			},
		},
		ie.PDUSessionResourceSetupRequestTransferIEs{ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.1"), 2001)},
		ie.PDUSessionResourceSetupRequestTransferIEs{PDUSessionType: &ie.PDUSessionType{Value: aper.Enumerated(0)}},
		ie.PDUSessionResourceSetupRequestTransferIEs{SecurityIndication: &ie.SecurityIndication{
			IntegrityProtectionIndication:       &ie.IntegrityProtectionIndication{Value: aper.Enumerated(0)},
			ConfidentialityProtectionIndication: &ie.ConfidentialityProtectionIndication{Value: aper.Enumerated(0)},
		}},
		ie.PDUSessionResourceSetupRequestTransferIEs{NetworkInstance: &ie.NetworkInstance{Value: 1}},
		ie.PDUSessionResourceSetupRequestTransferIEs{QosFlowSetupRequestList: &ie.QosFlowSetupRequestList{
			List: []ie.QosFlowSetupRequestItem{qosFlowSetupRequestItem(1, 9)},
		}},
	))

	req, evidence, err := DecodeSetupRequestTransfer(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !req.UPFAddress.Equal(net.ParseIP("10.10.0.1")) || req.UPFTeid != 2001 {
		t.Fatalf("decoded UPF %v/%d", req.UPFAddress, req.UPFTeid)
	}
	if !equalQFIs(req.QosFlowIDs, []uint8{1}) {
		t.Fatalf("QFI list = %v", req.QosFlowIDs)
	}
	if evidence.Status != codec.StatusSuccess || !evidence.ReencodeVerified {
		t.Fatalf("evidence = %+v, want SUCCESS with reencodeVerified", evidence)
	}
	if evidence.Qualified {
		t.Fatalf("evidence = %+v: an IE combination outside the evidence set must not be qualified", evidence)
	}

	base := mustHex(t, goldenSetupRequest)
	t.Run("unknown IE is rejected", func(t *testing.T) {
		// First IE id 139 -> 999 with the same criticality and length.
		mutated := append([]byte(nil), base...)
		mutated[3], mutated[4] = 0x03, 0xe7
		_, _, err := DecodeSetupRequestTransfer(mutated)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusUnsupportedIE {
			t.Fatalf("status = %s, want %s", got, codec.StatusUnsupportedIE)
		}
	})

	t.Run("additional UL TNL is refused", func(t *testing.T) {
		raw := encodeSetupRequest(t, setupRequestTransfer(
			ie.PDUSessionResourceSetupRequestTransferIEs{ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.1"), 2001)},
			ie.PDUSessionResourceSetupRequestTransferIEs{AdditionalULNGUUPTNLInformation: &ie.UPTransportLayerInformationList{
				List: []ie.UPTransportLayerInformationItem{{NGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.2"), 3001)}},
			}},
			ie.PDUSessionResourceSetupRequestTransferIEs{PDUSessionType: &ie.PDUSessionType{Value: aper.Enumerated(0)}},
			ie.PDUSessionResourceSetupRequestTransferIEs{QosFlowSetupRequestList: &ie.QosFlowSetupRequestList{
				List: []ie.QosFlowSetupRequestItem{qosFlowSetupRequestItem(1, 9)},
			}},
		))
		_, _, err := DecodeSetupRequestTransfer(raw)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusUnsupportedIE {
			t.Fatalf("status = %s, want %s", got, codec.StatusUnsupportedIE)
		}
	})

	t.Run("duplicate protocol IE is rejected", func(t *testing.T) {
		// Duplicate the first IE (id 139) and bump the container count to 4.
		duplicated := append([]byte{0x00, 0x00, 0x04}, base[3:17]...)
		duplicated = append(duplicated, base[3:]...)
		_, _, err := DecodeSetupRequestTransfer(duplicated)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusDuplicateIE {
			t.Fatalf("status = %s, want %s", got, codec.StatusDuplicateIE)
		}
	})

	t.Run("root extension bit is not qualified", func(t *testing.T) {
		mutated := append([]byte(nil), base...)
		mutated[0] |= 0x80
		_, evidence, err := DecodeSetupRequestTransfer(mutated)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusNotQualified {
			t.Fatalf("status = %s, want %s", got, codec.StatusNotQualified)
		}
		if evidence.Qualified {
			t.Fatalf("ext=1 evidence must not be qualified: %+v", evidence)
		}
	})

	t.Run("truncated input is invalid", func(t *testing.T) {
		_, _, err := DecodeSetupRequestTransfer(base[:len(base)-3])
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusInvalid {
			t.Fatalf("status = %s, want %s", got, codec.StatusInvalid)
		}
	})

	t.Run("empty input is invalid", func(t *testing.T) {
		_, _, err := DecodeSetupRequestTransfer(nil)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := rejectionStatus(t, err); got != codec.StatusInvalid {
			t.Fatalf("status = %s, want %s", got, codec.StatusInvalid)
		}
	})
}

// TestDecodeSetupRequestTransferProjectsEveryQoSFlow proves that a multi-flow
// setup request is projected as a list. The previous narrow APER decoder refused
// more than one item; the unified codec parses the full list, so the peer must
// not reintroduce a single-QFI assumption.
func TestDecodeSetupRequestTransferProjectsEveryQoSFlow(t *testing.T) {
	// Vector produced by encoding the typed container with the pinned Free5GC
	// encoder: UPF 10.10.0.1/2001, IPv4, QFI 1 and 2.
	const twoQFI = "000003008b000a01f00a0a0001000007d100860001000088000d04010000091c00200000091c00"
	req, evidence, err := DecodeSetupRequestTransfer(mustHex(t, twoQFI))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !equalQFIs(req.QosFlowIDs, []uint8{1, 2}) {
		t.Fatalf("QFI list = %v, want [1 2]", req.QosFlowIDs)
	}
	if !evidence.Qualified {
		t.Fatalf("a setup request using only evidenced IEs must stay qualified: %+v", evidence)
	}
}

func TestDecodeSetupRequestTransferRejectsDuplicateQFI(t *testing.T) {
	raw := encodeSetupRequest(t, setupRequestTransfer(
		ie.PDUSessionResourceSetupRequestTransferIEs{ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.1"), 2001)},
		ie.PDUSessionResourceSetupRequestTransferIEs{PDUSessionType: &ie.PDUSessionType{Value: aper.Enumerated(0)}},
		ie.PDUSessionResourceSetupRequestTransferIEs{QosFlowSetupRequestList: &ie.QosFlowSetupRequestList{
			List: []ie.QosFlowSetupRequestItem{
				qosFlowSetupRequestItem(1, 9),
				qosFlowSetupRequestItem(1, 9),
			},
		}},
	))
	_, _, err := DecodeSetupRequestTransfer(raw)
	if err == nil {
		t.Fatal("expected duplicate QFI rejection")
	}
	if got := rejectionStatus(t, err); got != codec.StatusDuplicateIE {
		t.Fatalf("status = %s, want %s", got, codec.StatusDuplicateIE)
	}
}

func TestDecodeSetupRequestTransferRejectsMissingMandatoryIE(t *testing.T) {
	raw := encodeSetupRequest(t, setupRequestTransfer(
		ie.PDUSessionResourceSetupRequestTransferIEs{ULNGUUPTNLInformation: gtptunnel(net.ParseIP("10.10.0.1"), 2001)},
		ie.PDUSessionResourceSetupRequestTransferIEs{PDUSessionType: &ie.PDUSessionType{Value: aper.Enumerated(0)}},
	))
	_, _, err := DecodeSetupRequestTransfer(raw)
	if err == nil {
		t.Fatal("expected missing-IE rejection")
	}
	if got := rejectionStatus(t, err); got != codec.StatusInvalid {
		t.Fatalf("status = %s, want %s", got, codec.StatusInvalid)
	}
}

// TestN2CauseMapping pins the translation from facade statuses to the Namf
// rejection cause. A new status must not silently become INVALID.
func TestN2CauseMapping(t *testing.T) {
	cases := []struct {
		status codec.Status
		cause  string
	}{
		{codec.StatusInvalid, "INVALID_N2_TRANSFER"},
		{codec.StatusNotQualified, "NOT_QUALIFIED_N2_TRANSFER"},
		{codec.StatusUnsupportedMessage, "UNSUPPORTED_N2_TRANSFER"},
		{codec.StatusUnsupportedIE, "UNSUPPORTED_N2_TRANSFER"},
		{codec.StatusDuplicateIE, "UNSUPPORTED_N2_TRANSFER"},
	}
	for _, tc := range cases {
		err := &Rejection{Root: rootSetupRequest, Status: tc.status}
		if got := Cause(err); got != tc.cause {
			t.Fatalf("cause(%s) = %s, want %s", tc.status, got, tc.cause)
		}
	}
	if got := Cause(errors.New("not a rejection")); got != "INVALID_N2_TRANSFER" {
		t.Fatalf("non-rejection cause = %s", got)
	}
}

// TestQualifiedRootScope pins the seven N2 transfer roots that carry independent
// CA evidence and checks that the facade only qualifies their evidenced input.
// A root outside the registry decodes but is never reported qualified.
func TestQualifiedRootScope(t *testing.T) {
	vectors := []struct {
		root string
		hex  string
	}{
		{"PDUSessionResourceSetupRequestTransfer", goldenSetupRequest},
		{"PDUSessionResourceModifyRequestTransfer", "000001008700170100a000011c0040030d4020030d40200186a0200186a0"},
		{"PDUSessionResourceSetupResponseTransfer", "0003e00a0a0008000003e90001"},
		{"PDUSessionResourceSetupUnsuccessfulTransfer", "0800"},
		{"PDUSessionResourceModifyResponseTransfer", "100004"},
		{"PDUSessionResourceReleaseCommandTransfer", "10"},
		{"PDUSessionResourceReleaseResponseTransfer", "00"},
	}
	if len(vectors) != 7 {
		t.Fatalf("the CA evidence records exactly seven qualified roots, got %d", len(vectors))
	}
	for _, vector := range vectors {
		result := codec.DecodeN2Transfer(vector.root, mustHex(t, vector.hex))
		if result.Status != codec.StatusSuccess || !result.ReencodeVerified || !result.Qualified {
			t.Fatalf("%s: status=%s reencode=%v qualified=%v diags=%+v",
				vector.root, result.Status, result.ReencodeVerified, result.Qualified, result.Diagnostics)
		}
	}

	// Root Extension bit set: a qualified root is not qualified for this input.
	extended := mustHex(t, goldenSetupRequest)
	extended[0] |= 0x80
	result := codec.DecodeN2Transfer("PDUSessionResourceSetupRequestTransfer", extended)
	if result.Qualified {
		t.Fatalf("ext=1 setup request was qualified: %+v", result)
	}

	// The same root is not qualified for an input outside its evidenced vector.
	unqualified := mustHex(t, "80")
	result = codec.DecodeN2Transfer("PDUSessionResourceReleaseResponseTransfer", unqualified)
	if result.Qualified || result.Status != codec.StatusNotQualified {
		t.Fatalf("unevidenced input was qualified: %+v", result)
	}
}

func equalQFIs(a, b []uint8) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
