package nasmsg

import (
	"bytes"
	"testing"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

func TestEncodeReleaseMessages(t *testing.T) {
	cases := []struct {
		name string
		run  func() ([]byte, error)
		want string
	}{
		{"release request", func() ([]byte, error) {
			return EncodeReleaseRequest(ReleaseRequest{PduSessionID: 1, PTI: 1})
		}, "2e0101d1"},
		{"release complete", func() ([]byte, error) {
			return EncodeReleaseComplete(ReleaseComplete{PduSessionID: 1, PTI: 1})
		}, "2e0101d4"},
		{"release command", func() ([]byte, error) {
			return EncodeReleaseCommand(ReleaseCommand{PduSessionID: 1, PTI: 1}, 0x24)
		}, "2e0101d324"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.run()
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if want := mustHex(t, tc.want); !bytes.Equal(got, want) {
				t.Fatalf("encoded = %x, want %x", got, want)
			}
		})
	}
}

// TestDecodeReleaseCommandEvidence decodes the CA evidence vector for 0xD3.
func TestDecodeReleaseCommandEvidence(t *testing.T) {
	cmd, evidence, err := DecodeReleaseCommand(mustHex(t, "2e0101d324"))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cmd.PduSessionID != 1 || cmd.PTI != 1 {
		t.Fatalf("decoded = %+v", cmd)
	}
	if !evidence.Qualified || !evidence.ReencodeVerified {
		t.Fatalf("evidence = %+v", evidence)
	}
}

func TestDecodeReleaseCommandRejectsWrongType(t *testing.T) {
	for _, raw := range []string{"2e0101d4", "2e0101cb", "2e01"} {
		if _, _, err := DecodeReleaseCommand(mustHex(t, raw)); err == nil {
			t.Fatalf("accepted %q as a release command", raw)
		}
	}
}

func TestReleaseCommandsRejectInvalidHeader(t *testing.T) {
	if _, err := EncodeReleaseRequest(ReleaseRequest{PduSessionID: 0, PTI: 1}); err == nil {
		t.Fatal("accepted PSI 0")
	}
	if _, err := EncodeReleaseComplete(ReleaseComplete{PduSessionID: 16, PTI: 1}); err == nil {
		t.Fatal("accepted PSI 16")
	}
	if _, err := EncodeReleaseCommand(ReleaseCommand{PduSessionID: 1, PTI: 1}, 0x24); err != nil {
		t.Fatalf("valid release command: %v", err)
	}
}

func TestDecodeHeader(t *testing.T) {
	header, evidence, err := DecodeHeader(testMessage(3, 0xc9))
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	if header.PDUSessionID != 3 || header.MessageType != 0xc9 {
		t.Fatalf("header = %+v", header)
	}
	if evidence.MessageType != 0xc9 || evidence.Status != codec.StatusSuccess {
		t.Fatalf("evidence = %+v", evidence)
	}

	if header, _, err := DecodeHeader(testMessage(1, 0xd1)); err != nil || header.PDUSessionID != 1 {
		t.Fatalf("release request header: %+v %v", header, err)
	}

	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"empty", nil},
		{"short", []byte{0x2e, 0x01}},
		{"non-5GSM", []byte{0x7e, 0x01, 0x01, 0xc9}},
		{"PSI zero", []byte{0x2e, 0x00, 0x01, 0xc9}},
		{"PSI above 15", []byte{0x2e, 0x10, 0x01, 0xc9}},
		{"unknown message type", []byte{0x2e, 0x01, 0x01, 0xff}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := DecodeHeader(tc.raw); err == nil {
				t.Fatalf("accepted %x", tc.raw)
			}
		})
	}
}

func testMessage(psi, messageType uint8) []byte {
	return []byte{ExtendedProtocolDiscriminator5GSM, psi, 0x01, messageType}
}

func TestQoSFlowBitrate(t *testing.T) {
	for _, kbps := range []uint64{1, 2, 63, 200, 1000, 65535, 65536, 100000, 1000000} {
		bitrate, err := QoSFlowBitrateFromKbps(kbps)
		if err != nil {
			t.Fatalf("%d kbps: %v", kbps, err)
		}
		if got := bitrate.BitsPerSecond(); got != kbps*1000 {
			t.Fatalf("%d kbps -> %d bps", kbps, got)
		}
		if got, want := bitrate.String(), fmtKbps(kbps); got != want {
			t.Fatalf("%d kbps string = %q, want %q", kbps, got, want)
		}
	}
	if _, err := QoSFlowBitrateFromKbps(0); err == nil {
		t.Fatal("accepted zero kbps")
	}
	// The wire unit is capped at 25 by TS 24.501; a description carrying a
	// larger unit must be refused before encoding.
	err := validateQoSFlowDescription(QoSFlowDescription{
		QFI: 1, Operation: QoSFlowOperationModify, ReplaceAll: true,
		Parameters: []QoSFlowParameter{{Identifier: QoSFlowParameterGFBRUplink, Bitrate: QoSFlowBitrate{Value: 1, Unit: 26}}},
	})
	if err == nil {
		t.Fatal("accepted an out-of-range bitrate unit")
	}
}

func fmtKbps(kbps uint64) string {
	return itoa(kbps) + " Kbps"
}

func itoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
