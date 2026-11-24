package nasmsg

import (
	"bytes"
	"encoding/hex"
	"testing"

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

// TestEncodeEstablishmentRequestGoldenVectors pins the 5GSM PDU Session
// Establishment Request bytes against the CA evidence vectors (an independent
// TS 24.501 encoder, not the Free5GC one). The unified facade produces exactly
// these octets.
func TestEncodeEstablishmentRequestGoldenVectors(t *testing.T) {
	cases := []struct {
		name string
		in   EstablishmentRequest
		want string
	}{
		{"ipv4 ssc1", EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 1}, "2e0101c1ffff91a1"},
		{"ipv6 ssc2", EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv6, SSCMode: 2}, "2e0101c1ffff92a2"},
		{"ipv4v6 ssc3", EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv4v6, SSCMode: 3}, "2e0101c1ffff93a3"},
		{"unstructured ssc1", EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeUnstructured, SSCMode: 1}, "2e0101c1ffff94a1"},
		{"ethernet ssc1", EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeEthernet, SSCMode: 1}, "2e0101c1ffff95a1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EncodeEstablishmentRequest(tc.in)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if want := mustHex(t, tc.want); !bytes.Equal(got, want) {
				t.Fatalf("encoded = %x, want %x", got, want)
			}
			decoded, evidence, err := DecodeEstablishmentRequest(got)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if decoded != tc.in {
				t.Fatalf("decoded = %+v, want %+v", decoded, tc.in)
			}
			if !evidence.ReencodeVerified || !evidence.Qualified {
				t.Fatalf("evidence = %+v, want facade-qualified", evidence)
			}
		})
	}
}

func TestEncodeEstablishmentRequestRejectsInvalid(t *testing.T) {
	valid := EstablishmentRequest{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 1}
	for _, in := range []EstablishmentRequest{
		{PduSessionID: 0, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 1},
		{PduSessionID: 16, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 1},
		{PduSessionID: 1, PTI: 255, PduSessionType: PduSessionTypeIPv4, SSCMode: 1},
		{PduSessionID: 1, PTI: 1, PduSessionType: 0, SSCMode: 1},
		{PduSessionID: 1, PTI: 1, PduSessionType: 6, SSCMode: 1},
		{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 0},
		{PduSessionID: 1, PTI: 1, PduSessionType: PduSessionTypeIPv4, SSCMode: 4},
	} {
		if _, err := EncodeEstablishmentRequest(in); err == nil {
			t.Fatalf("accepted invalid request %+v", in)
		}
	}
	if _, err := EncodeEstablishmentRequest(valid); err != nil {
		t.Fatalf("valid request: %v", err)
	}
}

// TestDecodeModificationRequestFromIndependentEncoder decodes the request bytes
// produced by the scoped TS 24.501 encoder that the Mock AMF used before this
// migration. The values must project identically through the facade, which
// proves the migration did not change the requested QoS flow semantics.
func TestDecodeModificationRequestFromIndependentEncoder(t *testing.T) {
	const raw = "2e0101c979001a01604501010902030100c803030100c804030101f405030101f4"
	req, evidence, err := DecodeModificationRequest(mustHex(t, raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if req.PduSessionID != 1 || req.PTI != 1 {
		t.Fatalf("header = %+v", req)
	}
	if len(req.QoSFlowDescriptions) != 1 {
		t.Fatalf("descriptions = %+v", req.QoSFlowDescriptions)
	}
	d := req.QoSFlowDescriptions[0]
	if d.QFI != 1 || d.Operation != QoSFlowOperationModify || !d.ReplaceAll {
		t.Fatalf("description = %+v", d)
	}
	want := map[QoSFlowParameterIdentifier]uint64{
		QoSFlowParameterGFBRUplink:   200 * 1000,
		QoSFlowParameterGFBRDownlink: 200 * 1000,
		QoSFlowParameterMFBRUplink:   500 * 1000,
		QoSFlowParameterMFBRDownlink: 500 * 1000,
	}
	seenFiveQI := false
	for _, p := range d.Parameters {
		switch p.Identifier {
		case QoSFlowParameterFiveQI:
			seenFiveQI = true
			if p.FiveQI != 9 {
				t.Fatalf("5QI = %d", p.FiveQI)
			}
		default:
			if got := p.Bitrate.BitsPerSecond(); got != want[p.Identifier] {
				t.Fatalf("parameter %d = %d bps, want %d", p.Identifier, got, want[p.Identifier])
			}
		}
	}
	if !seenFiveQI {
		t.Fatal("5QI parameter is missing")
	}
	if evidence.Status != codec.StatusSuccess || !evidence.Complete {
		t.Fatalf("evidence = %+v", evidence)
	}
}

func TestEncodeModificationRequestRoundTrip(t *testing.T) {
	bitrate, err := QoSFlowBitrateFromKbps(200)
	if err != nil {
		t.Fatal(err)
	}
	requested := ModificationRequest{
		PduSessionID: 3,
		PTI:          7,
		QoSFlowDescriptions: []QoSFlowDescription{{
			QFI:        5,
			Operation:  QoSFlowOperationModify,
			ReplaceAll: true,
			Parameters: []QoSFlowParameter{
				{Identifier: QoSFlowParameterFiveQI, FiveQI: 9},
				{Identifier: QoSFlowParameterGFBRUplink, Bitrate: bitrate},
				{Identifier: QoSFlowParameterGFBRDownlink, Bitrate: bitrate},
			},
		}},
	}
	raw, err := EncodeModificationRequest(requested)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, evidence, err := DecodeModificationRequest(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.PduSessionID != requested.PduSessionID || decoded.PTI != requested.PTI {
		t.Fatalf("header = %+v", decoded)
	}
	if len(decoded.QoSFlowDescriptions) != 1 || decoded.QoSFlowDescriptions[0].QFI != 5 {
		t.Fatalf("descriptions = %+v", decoded.QoSFlowDescriptions)
	}
	if !evidence.ReencodeVerified {
		t.Fatalf("evidence = %+v", evidence)
	}
}

func TestEncodeModificationRequestRejectsInvalid(t *testing.T) {
	bitrate, err := QoSFlowBitrateFromKbps(200)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []ModificationRequest{
		{PduSessionID: 0, PTI: 1},
		{PduSessionID: 1, PTI: 1},
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{{QFI: 0, Operation: QoSFlowOperationModify, ReplaceAll: true, Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterFiveQI, FiveQI: 9}}}}},
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{{QFI: 64, Operation: QoSFlowOperationModify, ReplaceAll: true, Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterFiveQI, FiveQI: 9}}}}},
		// A modify without parameters cannot be represented.
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{{QFI: 1, Operation: QoSFlowOperationModify, ReplaceAll: true}}},
		// A delete must not carry parameters or E=1.
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{{QFI: 1, Operation: QoSFlowOperationDelete, Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterFiveQI, FiveQI: 9}}}}},
		// Duplicate QFI.
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{
			{QFI: 1, Operation: QoSFlowOperationModify, ReplaceAll: true, Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterFiveQI, FiveQI: 9}}},
			{QFI: 1, Operation: QoSFlowOperationModify, ReplaceAll: true, Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterFiveQI, FiveQI: 9}}},
		}},
		// Duplicate parameter identifier.
		{PduSessionID: 1, PTI: 1, QoSFlowDescriptions: []QoSFlowDescription{{QFI: 1, Operation: QoSFlowOperationModify, ReplaceAll: true, Parameters: []QoSFlowParameter{
			{Identifier: QoSFlowParameterGFBRUplink, Bitrate: bitrate},
			{Identifier: QoSFlowParameterGFBRUplink, Bitrate: bitrate},
		}}}},
	} {
		if _, err := EncodeModificationRequest(req); err == nil {
			t.Fatalf("accepted invalid request %+v", req)
		}
	}
}

func TestDecodeModificationCommandCorrelatesAuthorizedFlows(t *testing.T) {
	cmd := ModificationCommand{
		PduSessionID: 1,
		PTI:          1,
		AuthorizedQoSFlowDescriptions: []QoSFlowDescription{{
			QFI:        1,
			Operation:  QoSFlowOperationModify,
			ReplaceAll: true,
			Parameters: []QoSFlowParameter{
				{Identifier: QoSFlowParameterFiveQI, FiveQI: 9},
			},
		}},
	}
	raw, err := EncodeModificationCommand(cmd)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, evidence, err := DecodeModificationCommand(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.PduSessionID != 1 || decoded.PTI != 1 {
		t.Fatalf("header = %+v", decoded)
	}
	if len(decoded.AuthorizedQoSFlowDescriptions) != 1 || decoded.AuthorizedQoSFlowDescriptions[0].QFI != 1 {
		t.Fatalf("authorized = %+v", decoded.AuthorizedQoSFlowDescriptions)
	}
	if evidence.MessageType != MessageTypePDUSessionModificationCommand {
		t.Fatalf("message type = %d", evidence.MessageType)
	}
}

// TestDecodeModificationCommandOpenAMSMEvidence decodes the CA evidence vector,
// which carries both authorized QoS rules (0x7a) and QoS flow descriptions
// (0x79). The old narrow decoder rejected any IE other than 0x79; the facade
// decodes both and the projection keeps the flow descriptions.
func TestDecodeModificationCommandOpenAMSMEvidence(t *testing.T) {
	const raw = "2e0101cb7a000901000631310101ff01790006012041010109"
	cmd, evidence, err := DecodeModificationCommand(mustHex(t, raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cmd.PduSessionID != 1 || cmd.PTI != 1 {
		t.Fatalf("header = %+v", cmd)
	}
	if len(cmd.AuthorizedQoSFlowDescriptions) != 1 || cmd.AuthorizedQoSFlowDescriptions[0].QFI != 1 {
		t.Fatalf("authorized = %+v", cmd.AuthorizedQoSFlowDescriptions)
	}
	if !evidence.Qualified {
		t.Fatalf("evidence = %+v, want the OpenAMSM vector qualified", evidence)
	}
}

func TestEncodeModificationComplete(t *testing.T) {
	raw, err := EncodeModificationComplete(ModificationComplete{PduSessionID: 1, PTI: 1})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if want := mustHex(t, "2e0101cc"); !bytes.Equal(raw, want) {
		t.Fatalf("encoded = %x, want %x", raw, want)
	}
	decoded, evidence, err := DecodeModificationComplete(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.PduSessionID != 1 || decoded.PTI != 1 {
		t.Fatalf("decoded = %+v", decoded)
	}
	if evidence.MessageType != MessageTypePDUSessionModificationComplete {
		t.Fatalf("message type = %d", evidence.MessageType)
	}
}

func TestDecodeRejectsUnsupportedAndDuplicate(t *testing.T) {
	t.Run("unknown message type", func(t *testing.T) {
		_, _, err := DecodeModificationCommand(mustHex(t, "2e0101ff"))
		if err == nil {
			t.Fatal("accepted an unknown message type")
		}
	})
	t.Run("non-5GSM discriminator", func(t *testing.T) {
		_, _, err := DecodeModificationCommand(mustHex(t, "7e0101cb"))
		if err == nil {
			t.Fatal("accepted a non-5GSM message")
		}
	})
	t.Run("duplicate authorized QoS flow descriptions", func(t *testing.T) {
		// Header, then IE 0x79 twice with one minimal description each.
		raw := append(mustHex(t, "2e0101cb790006016045010109"), mustHex(t, "790006016045010109")...)
		_, _, err := DecodeModificationCommand(raw)
		if err == nil {
			t.Fatal("accepted duplicate QoS flow descriptions")
		}
		rejection, ok := err.(*Rejection)
		if !ok || rejection.Status != codec.StatusDuplicateIE {
			t.Fatalf("error = %v, want DUPLICATE_IE", err)
		}
	})
	t.Run("truncated", func(t *testing.T) {
		_, _, err := DecodeModificationCommand(mustHex(t, "2e0101cb7900"))
		if err == nil {
			t.Fatal("accepted a truncated message")
		}
	})
}
