# Mock AMF codec facade migration — Phase C1 evidence

Date: 2026-11-24
Owner: `env-5gc-sim`
Branch: `feat/mock-amf-codec-phase-c1-20261124`
Base: `origin/main` = `6ba1dc47049013e19d93222fb308ffead7eb4c0e`
Codec dependency: `github.com/odango-chan/ca-client-tools`
`v1.1.1-0.20261124081133-42738d021ab6` (PR #39 code commit `42738d0`; no
`replace`, no floating branch). `go list -m -f '{{.Replace}}'` = `<nil>`
(`environment.txt`).

## Verdict

`PHASE_C1_PASS` for the scope implemented here: the Mock AMF's NGAP/N2 SM
Transfer codec and its N1 5GSM codec are the unified facade over the pinned
Free5GC types; the handwritten APER codec and the duplicated 5GSM encode/decode
paths are deleted; behavior (IPv4/IPv6, multi-QFI 1..63, max TEID, multi
QoS-flow, N2/RAN tunnel projection, Create/Modify/Release transitions) is
covered by the same golden vectors plus new facade-based boundary tests.

This is an owner-local acceptance. A real OpenAMSM/SCP Create→Modify→Release
E2E was **NOT_RUN** in this environment (no OpenAMSM stack was started); the
mock-based and vector-based gates below do not stand in for it.

## Pinned dependency identity

| Item | Value |
| --- | --- |
| Module | `github.com/odango-chan/ca-client-tools` |
| Version | `v1.1.1-0.20261124081133-42738d021ab6` |
| Code commit | `42738d0` (PR #39 `feat/free5gc-codec-phase-b-20261124`, OPEN at `eb1169f`) |
| Pinned upstream | `github.com/free5gc/nas v1.3.1`, `github.com/free5gc/ngap v1.2.0` |
| Local `replace` | none (`environment.txt`) |

## Replaced codec entry points

| Path | Before | After |
| --- | --- | --- |
| Setup Request decode | `n2transfer` handwritten APER reader | `codec.DecodeN2Transfer("PDUSessionResourceSetupRequestTransfer")` + typed projection |
| Setup Response encode | handwritten APER writer | `codec.EncodeN2Transfer` over `ngap/ie` types |
| Modify Request decode | handwritten APER reader | `codec.DecodeN2Transfer("PDUSessionResourceModifyRequestTransfer")` |
| Modify Request (test vector) / QoS-only encode | handwritten APER writer | `codec.EncodeN2Transfer` over `ngap/ie` types |
| Modify Response encode/decode | handwritten APER writer/reader | `codec.EncodeN2Transfer` / `codec.DecodeN2Transfer` |
| Release Response encode | `[]byte{0x00}` constant | `codec.EncodeN2Transfer` over `ie.PDUSessionResourceReleaseResponseTransfer` |
| N1 0xC9 / 0xCB / 0xCC / 0xD1 / 0xD3 / 0xD4 | `protocol/nas5gsm` scoped codec | `codec.DecodeNAS` / `codec.EncodeNAS` over `free5gc/nas` types |
| N1 0xC1 (no ePCO) | `protocol/nas5gsm` | facade (same bytes as before: `2e0101c1ffff91a1`, …) |
| N1 0xC1 (ePCO) | `protocol/nas5gsm` | **residual** `protocol/nas5gsm` (§P1 below) |
| N1 header/PSI check | 4-octet read | `nasmsg.DecodeHeader` over `codec.DecodeNAS` |

## Deleted implementations

- `internal/mockamf/n2transfer/aper.go` (handwritten MSB-first bit reader/writer)
  and every handwritten APER decode/encode body in that package.
- The test bit-writer vector builders; replaced with the golden vectors below,
  hardcoded malformed fixtures and typed `ngap/ie` construction through the
  facade.
- Duplicated 5GSM encode/decode calls in `runner.go`, `ue_modify.go`,
  `ue_release.go`, `config.go`, `namf.go`, `namf_wire.go` and the fake SMF test
  helper. The fake SMF now encodes a real 0xCB command and a real 0xD3 release
  command through the facade instead of patching a message-type octet.
- `parseNAS5GSMHeader` (the old 4-octet N1 header reader).

## Retained business projections

`SetupRequest`, `ModifyRequest`, `SetupResponse`, `ModifyResponse` (N2) and
`EstablishmentRequest`, `ModificationRequest`, `ModificationCommand`,
`ModificationComplete`, `ReleaseRequest/Command/Complete`, QoS flow
description/bitrate (NAS). They hold only the peer's business view; every field
is populated from a pinned Free5GC typed value.

## Codec result handling (proved by tests)

- N2 action gate = `SUCCESS` + `StructuralParse` + `ProjectionValid` +
  `ReencodeVerified`. `TestDecodeSetupResponseRejectsMalformed`,
  `TestDecodeSetupRequestTransferKnownUninterpretedIEs`,
  `TestDecodeModifyRequestFailsClosed`, `TestDecodeReleaseResponseTransferRejectsExtended`.
- `ext=1` root is `NOT_QUALIFIED` and never acted on;
  `TestDecodeSetupRequestTransferKnownUninterpretedIEs/root_extension_bit_is_not_qualified`,
  `TestQualifiedRootScope`.
- Duplicate protocol IE → `DUPLICATE_IE` → rejected
  (`.../duplicate_protocol_IE_is_rejected`); unknown IE → `UNSUPPORTED_IE`
  (`.../unknown_IE_is_rejected`); truncation → `INVALID`.
- `reencodeVerified` is recorded separately from `qualified` in the peer event
  ledger (`n2Codec`/`n1Codec` detail). A legal D3/D5 setup request with IE 130,
  138, 129 decodes byte-identically, is acted on, and is reported
  `qualified=false`.
- The seven N2 roots that carry independent CA evidence are pinned by
  `TestQualifiedRootScope`; the same test proves `ext=1` and an unevidenced
  vector are not qualified. `codec-capabilities.json` records the manifest
  snapshot (7/38 N2 roots `caQualified`).

## Independent vectors used

| Vector | Source | Use |
| --- | --- | --- |
| N2 Setup Response (6 + boundary) | OpenAMSM asn1c APER oracle, `artifacts/acceptance/20261120-mock-amf-conformance/asn1c-oracle-vectors.txt`; boundary vectors re-verified 2026-11-24 against asn1c + free5gc/ngap v1.2.0 + pycrate 0.8.1 (`artifacts/acceptance/20261124-ipv6-two-qfi-reverification/`) | `TestEncodeSetupResponseTransferGoldenVectors`, `TestDecodeSetupResponseTransferGoldenVectors`, `TestSetupResponseMultiQFIBoundaries` |
| N2 Setup Request golden (`000003008b…`) | OpenAMSM asn1c APER oracle | `TestDecodeSetupRequestTransferGoldenVector` |
| N2 Modify Request live D5 capture (`0000010087…`) | live isolated D5 SMF capture, also the CA evidence vector `N2-MODIFY-REQ-OPENAMSM-001` | `TestDecodeModifyRequestLiveD5Shape` |
| N1 0xC1 (`2e0101c1ffff91a1`, `…92a2`, `…93a3`, `…94a1`, `…95a1`) | CA TS 24.501 encoder vector `NAS-C1-CA-ENC-001` and the facade's own OpenAMSM-backed vectors | `TestEncodeEstablishmentRequestGoldenVectors` |
| N1 0xC9 (request with 5QI/GBR/MBR) | scoped TS 24.501 encoder output (`ca-client-tools@a3733f1`), the bytes the real Scheme A/C runs accepted | `TestDecodeModificationRequestFromIndependentEncoder` |
| N1 0xCB (`2e0101cb7a…7900…`) | `NAS-CB-OPENAMSM-ENC-001` OpenAMSM encoder vector | `TestDecodeModificationCommandOpenAMSMEvidence` |
| N1 0xD3 (`2e0101d324`) | `NAS-D3-OPENAMSM-ENC-001` OpenAMSM encoder vector | `TestDecodeReleaseCommandEvidence` |
| N2 Release Command/Response, Setup Unsuccessful, Modify Response (`10`, `00`, `0800`, `100004`) | `N2-RELEASE-CMD/RSP`, `N2-SETUP-UNSUCCESSFUL`, `N2-MODIFY-RSP` CA evidence vectors | `TestQualifiedRootScope` |

## Gates (all executed on this machine, Windows/amd64, Go 1.26.6)

Logs are in `gate-logs/`; exit codes in `gate-exit-codes.txt`.

| Gate | Command | Result |
| --- | --- | --- |
| Full tests | `go test ./... -count=1` | PASS (log `gate-logs/go-test.log`) |
| Vet | `go vet ./...` | PASS (`gate-logs/go-vet.log`) |
| CGO-disabled build | `CGO_ENABLED=0 go build ./...` | PASS (`gate-logs/go-build-cgo0.log`) |
| Race, internal | `go test -race ./internal/... -count=1` | PASS (`gate-logs/go-test-race-internal.log`) |
| Mock AMF suite (verbose) | `go test ./internal/mockamf/... -count=1 -v` | PASS (`gate-logs/mockamf-verbose-tests.log`) |
| Mock AMF process suite (verbose) | `go test ./cmd/mock-amf/ -count=1 -v` | PASS (`gate-logs/mockamf-process-verbose-tests.log`) |
| gofmt (LF-normalized) | `gofmt -l` over `cmd/**`, `internal/**` | PASS, 0 files (`gate-logs/gofmt.log`) |
| Module tidiness | `go mod tidy -diff` | PASS, no diff (`gate-logs/go-mod-tidy-diff.log`) |
| Diff check | `git diff --check` | PASS (`git-diff-check.txt`) |
| Binary identity | `CGO_ENABLED=0 go build ./cmd/mock-amf` | `mock-amf.sha256` |

Observed but unrelated to this change: `TestAsyncRejectionSendsStandardFailureNotification`
failed once in a full-suite run with `disposition CONSUMED, not PENDING_ASYNC`.
It is a pre-existing early-callback/bind ordering race (the early buffer always
answers a synchronous 200 and `BindCreate` attaches it as `CONSUMED`, ignoring
`N1N2RejectAsync`); it reproduced neither in the recorded run nor in focused
repeats. Tracked as `env-5gc-sim#84`, not introduced by this migration.

## Scope coverage

| Requirement | Result | Evidence |
| --- | --- | --- |
| Setup Request / Response | PASS | `TestDecodeSetupRequestTransfer*`, `TestEncodeSetupResponseTransferGoldenVectors` |
| Modify Request / Response | PASS | `TestDecodeModifyRequest*`, `TestModifyResponse*` |
| Release Command / Response | PASS | `TestDecodeReleaseCommandEvidence`, `TestEncodeReleaseResponseTransferIsEmptySegment` |
| Setup Unsuccessful | NOT_APPLICABLE (no business call; facade support pinned by `TestQualifiedRootScope`) | design §23.3 |
| IPv4 / IPv6 | PASS | golden Setup Response IPv4/IPv6 vectors; `TestEncodeDecodeModifyRequestIPv6` |
| Multi-QFI / QFI 1..63 | PASS | `TestSetupResponseMultiQFIBoundaries`, `TestDecodeSetupRequestTransferProjectsEveryQoSFlow`, `TestModifyResponseMultiQFIPreserved` |
| Max TEID | PASS | `ipv6 max teid` (`ffffffff`), `ipv4 max address qfi 63` |
| Invalid / duplicate / truncated IE | PASS | malformed-subtest tables in both packages |
| ext=0 normal vectors | PASS | all golden vectors |
| ext=1 not qualified | PASS | `…/root_extension_bit_is_not_qualified`, `TestQualifiedRootScope` |
| OpenAMSM / asn1c / pycrate vectors | PASS (vector-based) | vector table above |
| New vs old business behavior | PASS | N2 golden bytes unchanged; N1 0xC1/0xCC/0xD1/0xD4/0xD3 bytes unchanged; 0xC9 semantics preserved (bitrate unit selection differs, same bps) |
| Real OpenAMSM/SCP Create/Modify/Release E2E | **NOT_RUN** | no OpenAMSM stack in this environment |

## P0 / P1

- P0: none.
- P1: N1 0xC1 ePCO body remains on `protocol/nas5gsm` (facade refuses ePCO
  encode and reports the opaque body `INVALID`). `ca-client-tools#42` (facade
  ePCO path) and `ca-client-tools#38` (ePCO octet layout) are open; the Mock AMF
  branch is explicit and documented, not a silent fallback.
- P1 (pre-existing, not codec): `env-5gc-sim#84` early N1N2 callback ignores the
  async rejection disposition (test flake described above).
- P2: real OpenAMSM E2E not run in this environment; do not read this evidence
  as a real-NF PASS.
