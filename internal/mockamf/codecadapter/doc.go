// Package codecadapter is the Mock AMF's thin business adapter over the single
// shared lifecycle Codec facade published by
// github.com/odango-chan/ca-client-tools/protocol/codec.
//
// It owns no wire format and no decoder. Every NAS 5GSM and NGAP N2 SM Transfer byte that the
// Mock AMF emits is produced by codec.EncodeNAS5GSM / codec.EncodeN2Transfer,
// and every byte it consumes is interpreted by codec.DecodeNAS5GSM /
// codec.DecodeN2Transfer. This package only:
//
//   - builds the pinned Free5GC message/IE values the facade's trusted Encode
//     helpers expect (a value constructor, not an encoder);
//   - projects the facade's public typed projection into the small business
//     views the peer correlates on (PSI/PTI, QFI, authorized QoS parameters,
//     UPF/RAN tunnels);
//   - carries the facade's closed outcome vocabulary (SUCCESS / PARTIAL /
//     INVALID / UNSUPPORTED_* / DUPLICATE_IE / NOT_QUALIFIED) into the peer.
//
// Qualification is never re-derived here. The facade's qualification fields are
// copied verbatim: reencodeVerified does not imply qualified, and a projection
// that is structurally usable but NOT_QUALIFIED is still surfaced as
// projection-only so the peer records the exact boundary instead of claiming a
// PASS. There is no fallback encoder, no second decoder and no silent guessing
// of an N2 root: the root is trusted Host context supplied by the SBI caller.
//
// The one local protocol framing this package interprets is the configured ePCO
// option list (16-bit protocol id, 8-bit length, value): the facade does not
// project ExtendedProtocolConfigurationOptions, so the peer validates the
// scenario options and translates them into the pinned Free5GC value itself. It
// emits no ePCO bytes: that value is marshalled only by codec.EncodeNAS5GSM, and
// an option the pinned Free5GC value type cannot represent fails closed.
package codecadapter
