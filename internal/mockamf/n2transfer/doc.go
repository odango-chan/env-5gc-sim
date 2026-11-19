// Package n2transfer implements the narrow NGAP N2 SM Transfer subset required
// by the Mock AMF SBI test peer.
//
// Scope (design docs/design/mock-amf-sbi-peer.md §13.3):
//   - decode a bounded PDUSessionResourceSetupRequestTransfer, extracting the
//     UPF N3 address/TEID, PDU session type and QoS flow identifiers;
//   - encode a PDUSessionResourceSetupResponseTransfer carrying the current
//     scenario's RAN N3 address/TEID and QoS flow identifiers.
//
// It is not an NGAP stack: there is no outer NGAP PDU, SCTP, RAN or UE state.
// The APER layout is differential-tested against the pinned OpenAMSM
// asn1c-generated codec (NGAP r19.2.0). Only the root (non-extended) form is
// accepted; extension additions fail closed.
package n2transfer
