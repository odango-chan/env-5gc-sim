package n2transfer

import (
	"bytes"
	"testing"
)

func TestEncodeReleaseResponseTransferIsEmptySegment(t *testing.T) {
	got := EncodeReleaseResponseTransfer()
	want := []byte{0x00}
	if !bytes.Equal(got, want) {
		t.Fatalf("release response transfer = %x, want %x", got, want)
	}
}
