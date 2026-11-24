package n2transfer

import (
	"bytes"
	"testing"

	"github.com/odango-chan/ca-client-tools/protocol/codec"
)

func TestEncodeReleaseResponseTransferIsEmptySegment(t *testing.T) {
	got, err := EncodeReleaseResponseTransfer()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if want := []byte{0x00}; !bytes.Equal(got, want) {
		t.Fatalf("release response transfer = %x, want %x", got, want)
	}
	evidence, err := DecodeReleaseResponseTransfer(got)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !evidence.Qualified || !evidence.ReencodeVerified || evidence.Status != codec.StatusSuccess {
		t.Fatalf("evidence = %+v, want the evidenced empty transfer qualified", evidence)
	}
}

func TestDecodeReleaseResponseTransferRejectsExtended(t *testing.T) {
	// The only root field is an optional extension container, so a set extension
	// bit cannot be projected and must be reported as NOT_QUALIFIED.
	_, err := DecodeReleaseResponseTransfer([]byte{0x80})
	if err == nil {
		t.Fatal("expected error")
	}
	if got := rejectionStatus(t, err); got != codec.StatusNotQualified {
		t.Fatalf("status = %s, want %s", got, codec.StatusNotQualified)
	}
}
