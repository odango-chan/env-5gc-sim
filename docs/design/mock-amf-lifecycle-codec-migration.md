# Mock AMF unified lifecycle Codec migration (issue #92)

Status: implemented on an unmerged branch; real OpenAMSM/SCP E2E **NOT_RUN**.
Owner: `env-5gc-sim` (Mock AMF test peer).
Tracking: `env-5gc-sim#92`, `ca-client-tools#55` / PR #57, central `ca-agent-next#197` /
SR-026.

This record states the implementation delta of the Mock AMF migration onto the
single shared lifecycle Codec facade. The architecture rationale lives in
`docs/design/mock-amf-sbi-peer.md`; the reset narrative belongs to the
documentation PR `env-5gc-sim#93`, which is still open. Where this record and
`#93` overlap, `#93` owns the prose when it merges; this file owns the pinned
dependency, the coverage matrix and the observed evidence.

## 1. Fixed dependency

| Item | Value |
| --- | --- |
| Module | `github.com/odango-chan/ca-client-tools` |
| Version in `go.mod` | `v1.3.1-0.20261204031450-5ba1f490b236` |
| Commit | `5ba1f490b2364f0216937b9ab78cc8b0400f506f` (merge of `ca-client-tools#57`) |
| Go direct dependencies pulled by the facade | `github.com/free5gc/nas v1.3.1`, `github.com/free5gc/ngap v1.2.0` |

The version is a pseudo-version because the codec merge has no tag. Go resolves
`v1.3.1-0.20261204031450-5ba1f490b236` to exactly the pinned commit:

```text
$ go list -m -json github.com/odango-chan/ca-client-tools
{
        "Path": "github.com/odango-chan/ca-client-tools",
        "Version": "v1.3.1-0.20261204031450-5ba1f490b236",
        "Time": "2026-12-04T03:14:50Z",
        ...
}
```

The module cache content for that version was also compared file by file with a
worktree at commit `5ba1f490` and is identical. No branch, `replace` directive or
local path is used.

`github.com/free5gc/nas` and `github.com/free5gc/ngap` became direct
dependencies because the Mock AMF constructs the pinned Free5GC message/IE
*values* that the facade's trusted Encode helpers marshal. They are not a second
codec: no wire bit or byte is produced or consumed locally.

## 2. What was removed

| Removed | Evidence |
| --- | --- |
| `internal/mockamf/n2transfer` (hand-written APER bit reader/writer, setup request decode, setup/modify/release response encode, modify request/response) | package deleted; `go build ./...` and `go vet ./...` pass; no import remains |
| `github.com/odango-chan/ca-client-tools/protocol/nas5gsm` imports in `internal/mockamf`, `cmd/mock-amf` | no import remains |
| The local 4-byte NAS header parser | replaced by `codecadapter.DecodeNASHeader`, which validates the whole message through `codec.DecodeNAS5GSM` |

Nothing else was deleted. Golden vectors, OpenAMSM asn1c oracle vectors and the
live capture were kept/re-expressed as adapter test fixtures (section 4) rather
than dropped with the package.

## 3. New adapter: `internal/mockamf/codecadapter`

It is a thin business adapter, not a codec:

* builds the Free5GC Go values (`message.PDUSess*`, `ngap/ie.*Transfer`) that
  `codec.EncodeNAS5GSM` / `codec.EncodeN2Transfer` marshal;
* projects the facade's public typed projection into the peer's correlation
  views (PSI/PTI, QFI lists, QoS parameters, tunnels);
* copies the facade's closed outcome vocabulary (`SUCCESS`, `PARTIAL`,
  `INVALID`, `UNSUPPORTED_*`, `DUPLICATE_IE`, `NOT_QUALIFIED`) verbatim into an
  `Outcome` envelope and never upgrades it.

It contains no bit/byte writer, no network decoder and no fallback path. The only
encoder in the process is the shared facade.

The one local protocol framing it interprets is the **configured ePCO option
list** (16-bit protocol id, 8-bit length, value). That is not a wire encoder and
no ePCO byte bypasses the facade: the facade does not project
`ExtendedProtocolConfigurationOptions`, so the peer must validate the scenario
options and translate them into the pinned Free5GC value, which is then
marshalled only by `codec.EncodeNAS5GSM`. An option the pinned value type cannot
represent fails closed with an explicit `projection-only` error.

## 4. Coverage matrix

NAS 5GSM (`codec.DecodeNAS5GSM` / `codec.EncodeNAS5GSM`):

| Message | Production use | Independent evidence |
| --- | --- | --- |
| C1 PDU Session Establishment Request | encode (Create), decode self-check | `NAS-C1-CA-ENC-001` (`2e0101c1ffff91a1`) |
| C2 PDU Session Establishment Accept | N1 part of a Namf transfer: full facade parse + header/PSI check, outcome recorded as `n1Codec` | `NAS-C2-OPENAMSM-ENC-001` |
| C3 PDU Session Establishment Reject | facade decode coverage (adapter test) | `NAS-C3-OPENAMSM-ENC-001` |
| C9 PDU Session Modification Request | encode (UE modify), decode self-check | `NAS-C9-OPENAMSM-QOS-ORACLE-001` |
| CA Modification Reject | facade decode coverage (adapter test) | none — projection-only |
| CB Modification Command | decode (UE modify correlation) | `NAS-CB-OPENAMSM-QOS-ORACLE-001` |
| CC Modification Complete | encode (UE modify complete), facade decode coverage | none — projection-only |
| CD Modification Command Reject | facade decode coverage (adapter test) | none — projection-only |
| D1 PDU Session Release Request | encode (UE release) | `NAS-D1-CA-ENC-001` |
| D2 PDU Session Release Reject | facade decode coverage (adapter test) | none — projection-only |
| D3 PDU Session Release Command | decode (UE release answer), test-integration encode | `NAS-D3-OPENAMSM-ENC-001` |
| D4 PDU Session Release Complete | encode (UE release complete), facade decode coverage | `NAS-D4-CA-ENC-001` |

N2 SM Transfer (`codec.DecodeN2Transfer` / `codec.EncodeN2Transfer`):

| Root | Production use | Evidence |
| --- | --- | --- |
| `PDUSessionResourceSetupRequestTransfer` | decode (Namf transfer, Create body) | both registered OpenAMSM asn1c oracle vectors (plain and AMBR-bearing), plus valid `AMBR`/`SecurityIndication`/`NetworkInstance` variants as NOT_QUALIFIED projections; multi-QFI order preserved |
| `PDUSessionResourceSetupResponseTransfer` | encode (RAN setup answer) | 5 OpenAMSM asn1c oracle vectors (IPv4, IPv6, two/three QFI, high QFI) |
| `PDUSessionResourceModifyRequestTransfer` | decode (Namf transfer, UE modify answer) | live D5 `PDU_RES_MOD_REQ` capture; multi-flow list accepted and ordered |
| `PDUSessionResourceModifyResponseTransfer` | encode (RAN modify answer) | encode/decode round-trip through the facade |
| `PDUSessionResourceReleaseCommandTransfer` | decode (UE release answer) | OpenAMSM asn1c vector `10` |
| `PDUSessionResourceReleaseResponseTransfer` | encode (RAN release answer) | OpenAMSM asn1c vector `00` |

Golden vectors are pinned in `internal/mockamf/codecadapter/nas_test.go` and
`internal/mockamf/codecadapter/n2_test.go` with their provider evidence IDs, and
the setup-response vectors are guarded by a per-vector qualification flag
(section 5).

## 5. Qualification and exception contract

* A message decode is accepted only when the facade returns `SUCCESS`, or
  `NOT_QUALIFIED` with `StructuralParse` and `ReencodeVerified` both true. The
  second case is surfaced as `ProjectionOnly=true`.
* `SUCCESS` from a byte-identical re-encode never implies `qualified`; the
  adapter copies the facade's `Qualified` bit and the tests pin the difference.
  Example: the OpenAMSM "ipv4 second teid" setup response re-encodes exactly but
  was never registered as evidence, so it stays `NOT_QUALIFIED`.
* `INVALID`/`PARTIAL` fail closed as `ErrMalformed`;
  `UNSUPPORTED_MESSAGE`/`UNSUPPORTED_IE`/`DUPLICATE_IE` fail closed as
  `ErrUnsupported`. The exact status and diagnostics are included in the error
  and in the event ledger.
* The N1 part of a Namf transfer is validated through `codec.DecodeNAS5GSM`, not
  by a 4-byte header check: a lifecycle message whose body the facade rejects
  fails closed as `INVALID_N1_MESSAGE`. The single tolerated case is a 5GSM type
  outside the twelve-message lifecycle family, for which the facade reports
  `UNSUPPORTED_MESSAGE` without parsing the body, so only the header is proven.
  The header gate also accepts a facade `NOT_QUALIFIED` outcome without requiring
  a byte-identical re-encode (a real SMF may legally reorder optional IEs, and
  only the header/PSI is consumed on this path); that outcome is always marked
  projection-only and never qualified.
* Codec outcomes are recorded in the peer event ledger as `n1Codec`, `n2Codec`,
  `createN1Codec`, `requestCodec`, `commandCodec`, `n2CommandCodec`,
  `releaseCommandCodec` and `releaseN2CommandCodec`; a projection-only outcome is
  therefore visible in acceptance evidence instead of being reported as a PASS.
* ePCO stays projection-only: the facade does not project
  `ExtendedProtocolConfigurationOptions`, so a decoded C1 carrying ePCO is
  `NOT_QUALIFIED` even though the bytes re-encode identically. On the encode
  side only the MS option subset the pinned Free5GC value type can represent
  (`0x0003`, `0x000c`, `0x000d`, `0x0010`, `0x0017` with their exact value
  shapes) is accepted; every other configured option fails closed with an
  explicit `projection-only` error. No local ePCO encoder exists.
* A Requested QoS carrying a 5QI is reported `NOT_QUALIFIED` by the facade (a
  request never authorizes a 5QI); the Mock AMF keeps that boundary instead of
  claiming the request was qualified.

## 6. Behavior deltas versus the pre-migration peer

These are deliberate consequences of using the single codec; each is covered by
a test.

1. **ePCO option forwarding narrowed.** Arbitrary raw option bytes used to be
   appended to the C1; now only the facade-representable MS request subset is
   emitted and anything else fails scenario validation. No acceptance scenario
   in this repository used non-empty `nas.epco`
   (`configs/examples/mock-amf-establish.yaml` uses `epco: []`).
2. **Multi-QFI N2 Setup Requests now decode** instead of failing closed, and the
   QFI order is preserved. A **multi-flow QoS Modify Request** list is likewise
   accepted now (the old local reader rejected more than one item); both
   widenings are pinned by ordering tests.
3. **Unknown N2 IE classification.** The facade reports a genuinely unknown
   Protocol IE as `INVALID` (`NGAP_CONTAINER_INVALID`), so the SBI rejection
   cause becomes `INVALID_N2_TRANSFER` instead of the previous
   `UNSUPPORTED_N2_TRANSFER`. Both are `400`. A specification-legal IE that the
   facade reads but does not project (for example the real SMF's
   `PDUSessionAggregateMaximumBitRate` ordering, `SecurityIndication`,
   `NetworkInstance`) produces `NOT_QUALIFIED` projection-only instead of a hard
   rejection.
4. **Stricter N1 validation in a Namf transfer.** The N1 part must now be a
   well-formed 5GSM message, not merely a 4-byte header
   (`TestDecodeNASHeader` rejects header-valid/body-invalid variants; the
   process fake SMF sends the real C2 evidence vector).
5. **Stricter N2 Release Command decode.** The peer now decodes the
   `PDU_RES_REL_CMD` reference through the facade before accepting the release
   answer. The test fake SMF sends the real OpenAMSM vector `10` instead of a
   filler octet. Consequence: a real SMF release-command transfer that the
   pinned decoder cannot structurally read or reproduce byte-for-byte would fail
   the Update answer where the old peer only checked that the part was non-empty
   (see residual risk 4).

The Create → Modify → Release state machine, SUPI/PSI/SM-Context/generation
correlation, N1N2 message transfer, failure notification, async callback and
session isolation behavior are unchanged and still covered by the existing
package tests.

## 7. Test evidence (local, Windows, Go 1.26.6)

| Command | Result |
| --- | --- |
| `GOWORK=off go test ./...` | PASS (all packages) |
| `GOWORK=off go vet ./...` | PASS |
| `GOWORK=off go test -race ./internal/...` | PASS |
| `go mod tidy -diff` | no diff |
| `go mod verify` | all modules verified |
| `gofmt` (LF-normalized checkout) | clean |
| `git diff --check` | clean |
| `python scripts/contract_gate.py` / `package_boundary.py` / `embedded_contract_assets.py` | PASS |
| `GOWORK=off go test ./cmd/mock-amf -v -count=1` | PASS (7/7: CLI help, h2c health, establish lifecycle, release lifecycle with control barrier, failure notification, machine-readable health line, serve/health/reset/graceful shutdown) |
| `GOMAXPROCS=1 GOWORK=off go test ./internal/mockamf -run '^TestUEReleaseRequiresEstablished$' -count=100` | PASS (deterministic after the fake SMF suppression flag) |
| `GOWORK=off go test ./internal/mockamf -run 'TestAsyncRejectionSendsStandardFailureNotification\|TestProcessRunFailureNotificationScenario' -count=20` | PASS (see residual risk 2) |

Focused migration tests:

* `TestEncodeNASGoldenEvidenceVectors`, `TestDecodeNASLifecycleFamily`,
  `TestDecodeNASHeader`, `TestDecodeNASRejections`,
  `TestEstablishmentEPCOProjectionOnly`, `TestDecodeRequestedFiveQIProjectionOnly`,
  `TestBitrateRepresentability`.
* `TestEncodeSetupResponseGoldenVectors`, `TestDecodeSetupResponseGoldenVectors`,
  `TestDecodeSetupRequestGoldenVector`, `TestDecodeSetupRequestMultiQFIOrder`,
  `TestDecodeSetupRequestAMBREvidenceVector`, `TestDecodeSetupRequestRealSMFIEOrder`,
  `TestDecodeSetupRequestBoundaries`, `TestDecodeModifyRequestLiveCapture`,
  `TestDecodeModifyRequestMultiFlow`, `TestDecodeModifyRequestRejections`,
  `TestDecodeModifyRequestQoSOnlyProjectionOnly`, `TestReleaseTransfers`.
* `TestN1OptionalEPCOIsEncodedIntoCreate`, `TestN1UnrepresentableEPCOFailsClosed`,
  `TestScenarioEstablishSuccess`, `TestUEReleaseLifecycle`, `TestUEModifyScene`
  (existing lifecycle regressions, now going through the adapter).
* End-to-end fail-closed negatives: the Namf `malformed lifecycle N1 body` case
  (`400 INVALID_N1_MESSAGE`) and `TestUEReleaseRejectsInvalidN2Command`
  (`ErrCorrelation`, no Release Complete sent).
* `cmd/mock-amf` process tests: real binary start, health/readiness, Create →
  Namf → Update → Release and control-barrier runs.

## 8. Residual risks and open items

1. **Real OpenAMSM/SCP E2E is NOT_RUN.** No live SMF/SCP/MAS stack is available
   in this environment. Mock AMF tests and the in-process fake SMF are local
   evidence only; they are not a substitute for `Create → Modify → Release` on
   the real stack. This stays an independent acceptance item.
2. **`env-5gc-sim#84` / `#80` are pre-existing and not part of this
   migration.** The early N1N2 callback ordering race is in the peer's async
   disposition logic, not in a codec path. The one test that asserted a state
   racing that goroutine (`TestUEReleaseRequiresEstablished`) now suppresses the
   asynchronous transfer instead of relaxing its assertion. The issues remain
   open and were not broadened.
3. **Qualification coverage is evidence-bounded by design.** CA/CD/CC/D2 and
   most AMF-authored N2 responses have no independent evidence vector, so they
   stay `NOT_QUALIFIED` projection-only. Widening that requires provider
   evidence, not a Mock AMF change.
4. **Release-command decode is stricter.** A `PDU_RES_REL_CMD` transfer the
   pinned decoder cannot structurally read (or reproduce byte-for-byte) now
   fails the Update answer with `ErrCorrelation`; the peer does not accept the N1
   command while ignoring an unreadable N2 part and does not fall back to
   trusting the digest.
5. **Unknown-N2-IE criticality is no longer distinguishable.** The facade's
   projection does not publish APER criticality, so the peer cannot choose
   between "ignore" and "reject" per IE. It fails closed on decoder-invalid
   containers and records projection-only otherwise.
6. **Pseudo-version pin.** The pin is immutable, but it is not a semver tag. A
   future tagged release should replace the pseudo-version with the tag in a
   separate dependency-only change.
7. **`env-5gc-sim#93`** is the documentation PR for the same reset and is still
   open; overlapping prose in `docs/WORK.md` and
   `docs/design/mock-amf-sbi-peer.md` should be reconciled there when it merges.

## 9. Acceptance status

| Gate | Status |
| --- | --- |
| No parallel NAS/N2 executable codec in Mock AMF | DONE (package and imports removed) |
| Single pinned facade for NAS and N2 encode/decode | DONE |
| Full lifecycle regression (C1/C2/C3, C9/CA/CB/CC/CD, D1/D2/D3/D4, six N2 roots) | DONE locally, evidence in section 7 |
| `go test` / `go vet` / `go test -race` / `go mod tidy -diff` / `git diff --check` | PASS locally and in exact-head CI |
| Real OpenAMSM/SCP Create → Modify → Release E2E | NOT_RUN |
| Upstream `env-openamsm` modified | NO |
