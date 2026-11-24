package n2transfer

import "github.com/free5gc/ngap/ie"

// EncodeReleaseResponseTransfer encodes the empty
// PDUSessionResourceReleaseResponseTransfer defined by TS 38.413 through the
// unified codec facade.
//
//	PDUSessionResourceReleaseResponseTransfer ::= SEQUENCE {
//	    iE-Extensions ProtocolExtensionContainer { ... } OPTIONAL,
//	    ... }
//
// The transfer has no root IE and no extension addition here, so the APER
// encoding is the single preamble octet with the extension bit clear.
func EncodeReleaseResponseTransfer() ([]byte, error) {
	return encode(rootReleaseResponse, &ie.PDUSessionResourceReleaseResponseTransfer{})
}

// DecodeReleaseResponseTransfer decodes the empty release response transfer. It
// exists so tests assert the wire shape against independent vectors rather than
// against the encoder alone.
func DecodeReleaseResponseTransfer(data []byte) (Evidence, error) {
	_, evidence, err := decode(rootReleaseResponse, data)
	return evidence, err
}
