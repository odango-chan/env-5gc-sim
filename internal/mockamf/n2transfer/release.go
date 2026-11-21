package n2transfer

// EncodeReleaseResponseTransfer encodes the empty
// PDUSessionResourceReleaseResponseTransfer defined by TS 38.413
// (pinned lib/asn1c/support/ngap-r19.2.0/38413-j20.asn):
//
//	PDUSessionResourceReleaseResponseTransfer ::= SEQUENCE {
//	    iE-Extensions ProtocolExtensionContainer { ... } OPTIONAL,
//	    ...
//	}
//
// The transfer has no root IE and no extension addition here, so the APER
// encoding is the single preamble octet with the extension bit clear.
func EncodeReleaseResponseTransfer() []byte {
	return []byte{0x00}
}
