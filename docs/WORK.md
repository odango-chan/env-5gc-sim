# env-5gc-sim 当前工作状态

Updated: 2026-12-04

## 1. Overall

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7，62/62 acceptance PASS，最终 committed post-removal VERIFIED。C8 N4/PFCP typed-evidence first slice也已在真实 owner stack完成 retained/offline qualification。当前 first-slice 无 active implementation blocker。

## 1.0.h Mock AMF unified lifecycle Codec migration (2026-12-04, unmerged branch)

`env-5gc-sim#92` replaced the Mock AMF's two local codec paths with the single
merged lifecycle Codec facade from `ca-client-tools/protocol/codec`, pinned in
`go.mod` to the immutable commit `5ba1f490` (pseudo-version
`v1.3.1-0.20261204031450-5ba1f490b236`; `go list -m` and the module cache were
verified against the commit). `github.com/odango-chan/ca-client-tools/protocol/nas5gsm`
imports and the local `internal/mockamf/n2transfer` APER package are gone;
`internal/mockamf/codecadapter` is a thin business adapter that only builds the
pinned Free5GC values the facade marshals and projects the facade's typed
projection into peer correlation views.

Coverage: NAS C1/C2/C3, C9/CA/CB/CC/CD, D1/D2/D3/D4 and the six N2 SM Transfer
roots are encoded/decoded by that one facade, with the provider's independent
CA/OpenAMSM evidence vectors and the live D5 capture reused as fixtures. The
qualification boundary is kept explicit: `reencodeVerified` never implies
`qualified`; ePCO and Requested-5QI paths stay projection-only/NOT_QUALIFIED,
and codec outcomes are recorded in the peer event ledger. Local
`go test ./...`, `go vet ./...`, `go test -race ./internal/...`, `go mod tidy
-diff`, `gofmt` and `git diff --check` PASS. Real OpenAMSM/SCP
Create → Modify → Release E2E is **NOT_RUN** (no live stack here); Mock tests are
not a substitute. Documentation PR `env-5gc-sim#93` is still open; migration
details live in `docs/design/mock-amf-lifecycle-codec-migration.md`.

## 1.0 D5 Mock AMF modify-response capability (2026-11-21, unmerged branch)

D5 semantic-parity work required a test peer that can answer a real SMF N2
Modify transaction. The current branch adds `PDU_RES_MOD_REQ` parsing,
modify-transaction acceptance on an `UPDATE_ACKNOWLEDGED` session, the
`await-n2-modify` / `update-modify-response` scenario steps, and a narrow
`PDUSessionResourceModifyResponseTransfer` codec with unit coverage. This is a
test-peer capability only; the pinned OpenAMSM SMF used by the D5 run does not
emit `PDU_RES_MOD_REQ`, so no real modify E2E is claimed. PR: see the branch
`feat/d5-mock-amf-modify` (OPEN, not merged).

## 1.0.a D5 UE-requested Modify peer capability (2026-11-22, unmerged branch)

`internal/mockamf` now implements the UE-initiated PDU Session Modification
control-plane exchange needed by `env-5gc-sim#78` / `env-openamsm#16`: the
`ues[].modify` scenario input, `ue-modify-request` / `ue-modify-complete` /
`ue-modify-n2-response`, strict correlation of the real SMF `0xcb` command
(PSI/PTI/QFI and authorized bitrates) and of the N2 `PDU_RES_MOD_REQ`, and a
QoS-only N2 modify-request encoder. The 5GSM codecs come from
`ca-client-tools@a3733f1` (`ca-client-tools#26`, historical; superseded by the unified lifecycle Codec in 1.0.h), including OpenAMSM-decoder
golden vectors. This is a test-peer capability only: no real Modify E2E,
PFCP/QER effect or Scheme C parity is claimed. See
`docs/design/mock-amf-sbi-peer.md` §21.

## 1.0.b Scheme A UE Modify/Release live acceptance (2026-11-22)

The isolated `ac` stack (profile on 127.0.2.0/24, mandatory SCP, real OpenAMSM SMF/UPF/MAS,
NW-Agent plan service, `plan_provider=agent`) completed both UE-initiated procedures:

- **`SCHEME_A_UE_MODIFY_NATIVE_E2E` PASS**: real N1 `0xc9` → SMF `0xcb` with the exact
  authorized bitrates → PFCP 52/53 `Update QER` MBR 500/1000, GBR 200/400 → UE `0xcc` +
  N2 `PDU_RES_MOD_RSP`; `/pdu-info` active with QFI 1; UPF session 1.
- **`SCHEME_A_UE_RELEASE_NATIVE_E2E` PASS**: N1 `0xd1` → SMF `0xd3` + N2 release command →
  `0xd4` + N2 release response → PFCP 54/55 → UPF session 0 and `/pdu-info` empty.

The acceptance build applies four minimal native OpenAMSM fixes (release guard, release
plan trigger, `async_ok`, finish-clear ordering); the Scheme C-only NW-Agent forwarding patch
is deliberately excluded. Evidence: `artifacts/acceptance/20261122-scheme-a-ue-modify-release/`.
Scheme C modify/release, network-requested release and CA Agent E2E remain open.

## 1.0.c Scheme C NW-Agent UE Modify live acceptance (2026-11-22)

`SCHEME_C_NW_AGENT_MODIFY_E2E` **PASS** on the isolated `agent_step` stack: real
N1 `0xC9` through mandatory SCP → NW-Agent → `SSM.SIGNAL_UE_AN(parse_n1)` →
`UPN.MODIFY_UP_SESSION(qos_flows_delta)` → PFCP 52/53 Update QER (MBR
500/1000, GBR 200/400) → N1 `0xCB` + N2 `PDU_RES_MOD_REQ` → UE Complete/N2
Response → `/pdu-info` shows the exact GBR/MBR. Owner patches 0006–0009;
evidence `artifacts/acceptance/20261122-scheme-c-ue-modify/`. UE Release,
network release and CA Agent gates remain open.

## 1.0.d Scheme C relay fail-closed convergence (2026-11-22)

`SCHEME_C_RELAY_FAIL_CLOSED` **PASS**. The residual recorded in §1.0.c (UPN
claimed `n1n2_dispatched=1` without the relay's Namf Transfer answer) is fixed by
`env-openamsm#22` / patch `0010-relay-fail-closed.patch` (PR #21 @ `008a75f`):
the delta stays parked until `200/201` + `N1_N2_TRANSFER_INITIATED`; reject,
`202`, non-2xx, timeout, correlation mismatch and duplicate/late answers fail
closed with `PFCP_APPLIED_N1N2_FAILED`; `agent_relay` no longer falls back to NRF
discovery, and a `namf-comm` SBI client-wait timeout fails the waiting delta.

On the isolated `ac` stack: the positive Scheme C Modify E2E still PASSes
(`await_namf` → `applied` after the real ack; `/pdu-info` GBR 200/400, MBR
500/1000; PFCP 52/53). Two negative runs (`200 N1_MSG_NOT_TRANSFERRED`, and a
10 s timeout with a 15 s late `200`) both produce `n1n2_failed`, no `applied`,
and a `502 E_SOUTHBOUND` on the UE Modification Request; the PFCP-applied QoS is
retained by design. Focused C unit cases PASS. Evidence:
`artifacts/acceptance/20261122-scheme-c-relay-fail-closed/`. P0 is closed; P1
(Scheme C pure-MAS UE Release), P2 (network-requested release) and P3 (CA Agent)
are not started.

## 1.0.e Concurrent mock-AMF scenario groups (2026-11-22, unmerged branch)

`internal/mockamf` now has a `parallel` scenario action for true concurrent
sub-steps (`Step.Steps`, per-sub-step timeouts, fail-fast group cancellation,
`StepResult.SubSteps` ordered by declaration). This is a test-peer capability
for concurrent UE/session isolation tests; it changes no SBI wire shape. Design
and YAML syntax: `docs/design/mock-amf-sbi-peer.md` §22. Focused tests
`parallel_test.go` cover two-UE parallel Create, an arrival barrier that only a
truly concurrent runner can pass, validation (empty/nested/out-of-range), YAML
decoding, and a failing sibling being cancelled and joined. Local
`go test ./...`, `go test -race ./internal/...` (including
`./internal/mockamf/...`) and `go vet ./...` PASS. The capability is now
exercised by the live Scheme C concurrency acceptance in §1.0.f.

## 1.0.f Scheme C release reliability convergence (2026-11-22, unmerged branch)

Final pre-merge reliability pass on `env-openamsm#21` + `env-5gc-sim#79`, same
final build (owner patch identity
`d17699bf3fe8198076bafb8c1c491b85b8e7e8dd00176e0912465fd93207502e`, patches
`0001,0006-0019`). Owner fixes: double-field success-only release finalize
(`0015`), explicit PFCP deletion outcome and clear/finalize/restoration guards
(`0017`), exact relay transaction correlation via Frame generation + SBI
transaction id + param_state and fail-closed relay URL (`0016`), SSM/PA/SC
release-state observation (`0018`), and Agent restart fail-closed semantics
(`0019`). Live gates on the final build: normal UE Release, release
ordering/duplicates, PFCP deletion timeout, real UDM UECM finalize-failure
injection, relay accept/reject/hang, four Agent kill/restart points, and two
truly concurrent Release ∥ Modify runs (different SUPI same PSI; same SUPI
different PSI) all PASS. `CONCURRENT_RELEASE_VS_PFCP_TIMEOUT` is NOT_RUN
(single-UPF fault removes every session), and explicit reconcile for
`PFCP_UNKNOWN`/restarted Agent plus `after_build` recovery are BLOCKED and
tracked in `env-openamsm#23`/`#24`. Evidence:
`artifacts/acceptance/20261122-scheme-c-release-reliability/`.

## 1.0.g Scheme C PFCP reconcile / restart / targeted concurrency (2026-11-23, unmerged branch)

P3 convergence on `env-openamsm#21` + `env-5gc-sim#79`, same final build
(owner patch identity
`1f0b52ba9c9acc8497a06bada5d79cb3e4b228416d95de8a788963df40e50948`, patches
`0001,0006-0021`). The P2 gaps are closed or explicitly bounded:

- `PFCP_UNKNOWN_EXPLICIT_RECONCILE` **PASS** on the real `ac` stack: real PFCP
  Session Deletion, target-only response loss, real timeout, explicit Owner
  reconcile from a read-only UPF `/session-info` observation; exactly one PFCP
  deletion transaction; no retry/finalize without proof.
- `PFCP_UNKNOWN_RECONCILE_CONFIRMED_PRESENT` **PASS**: the UPF still holds the
  session (targeted wrong-SEID rejection + lost answer); reconcile keeps every
  block, Operator recovery is refused (`409 PFCP_UNRESOLVED`).
- `CONCURRENT_RELEASE_VS_PFCP_TIMEOUT` **PASS**: Mock AMF `parallel` groups; one
  normal release and one targeted PFCP timeout in the same run; two distinct
  transactions; A clears, B stays UNKNOWN, no cross-effect; B is then reconciled
  and explicitly recovered.
- Agent restart: four kill points remain fail-closed; terminal/idle lifecycle is
  bounded (tombstones, TTL, capacity/PSI-reuse guards, UNKNOWN never swept);
  explicit `release-recovery` resumes only `r-sc` from Owner observation.
  `after_build`/`before_cleanup` remain BLOCKED and are disclosed, not PASSed.
- Release/modify regression and the two Release ∥ Modify concurrency gates were
  re-run on the same build: PASS.

Known limits: Owner does not fetch the UPF observation itself (operator channel,
digest-bound); `CONFIRMED_PRESENT`/`UNRESOLVED` keep the session; a new deletion
needs a separate authorization; Network-requested ReleaseSMContext and CA Agent
E2E remain out of scope. Evidence:
`artifacts/acceptance/20261123-scheme-c-reconcile/`.

## 1.0.h Scheme C release — TS 23.502 §4.3.4.2 conformance determination (2026-11-23)

On the same final build `93fcace…` (owner PR #21 head `0ce6cf8`, no owner source
change), the UE-requested release was checked against the actual Rel-19 clause
text (TS 23.502 V19.9.0 §4.3.4.1/§4.3.4.2). Determined relations: N4 Session
Release (step 2), N1 Release Command + conditional N2 Resource Release (step 3),
unordered N1/N2 acknowledgements (step 10 note), wait-then-notify (step 11), PCF
termination (step 12), UDM SDM/UECM cleanup (steps 14/15) and overall resource
release (§4.3.4.1). The Scheme C order (`SSM` parse/build → both confirmations →
`PA → UPN → SE → SC`) differs from the figure's reference sequence (N4 before
N1/N2; PCF after step 11) but the clause states no relative-order "shall" for
steps 2/3/12. **No mandatory relation is missing in the exercised configuration**
(UP active, dynamic PCC, one session); **no code change was made** for the
formal step order. Disclosed residuals: inactive-UP N2 omission branch not
implemented; step 11 `SMContextStatusNotify` skipped without an AMF client; SDM
unsubscribe gated on subscription state rather than the per-(DNN,S-NSSAI)
last-session predicate; no DN entity; PCF termination precedes N4 (a PCF failure
can block N4 while failing closed); no "N1 not transferred" completion path.
Same-build real `ac` E2E re-run: `SCHEME_C_UE_RELEASE_POSITIVE` and
`SCHEME_C_UE_RELEASE_ORDERING_AND_DUPLICATES` PASS (one real PFCP 54/55,
`/pdu-info` empty, UPF session 0). Evidence:
`artifacts/acceptance/20261123-scheme-c-release-conformance/`; traceability and
final mapping `ca-skills#83` §5.6.


## 1.0.i Mock AMF joint continuation and private request identity fixtures (2026-11-29, unmerged branch)

Issue `ca-agent-next#105` adds sender-side fixtures for SR-019 AC-019-02. The
scenario actions `ue-release-confirmations` (one `UpdateSmContext` carrying N1
`0xD4` + N2 `PDU_RES_REL_RSP` with both Content-IDs/slots/discriminators),
`resend-update` (`retry` / `new` / `conflict` / `stale` over the private
`X-CA-Request-Id`), and `peer-reset` support the retry matrix and the
cross-generation fence. `scenarioLabel` replaces the misleading Host-Run
spelling while the historical YAML `runId` remains an accepted alias;
`peerLocalGeneration` is explicitly not an Owner `releaseGeneration`.
`ownerEvidenceRef` is recorded only as an external pointer. A `conflict` resend
is evidence only and never replaces the canonical stored request, so a later
`retry` replays the original body.

**Output JSON migration:** `runId` → `scenarioLabel` and `generation` →
`peerLocalGeneration` are JSON output-key renames, not just YAML aliases. New
peer output emits only the new keys. Historical artifacts under
`artifacts/acceptance/` keep the old keys as historical evidence and are not
rewritten; consumers must read the new keys for new output and treat an old
artifact's `runId`/`generation` as the same peer-local label/reset generation,
never as a Host Run or Owner generation.

Focused tests: `internal/mockamf/issue105_test.go` with fixtures pinned by
`internal/mockamf/testdata/issue-105/manifest.json`. The manifest records the
fixed input base `env-5gc-sim@6ba1dc47049013e19d93222fb308ffead7eb4c0e` (tree
`18bd61763ae20080d7f7f4c7334f5ea5d752639b`), the checkoutable implementation
revision `58854c3c70774371f087edfbceab788ad9da908e` (tree
`e005d9a85eb9b40f2da9bc59c5b5faf8c66bec53`) that contains every `sourcePaths`
entry, per-fixture SHA-256 digests for generated testdata, and Next
`93f1389e7c5968cd30e8a74137207094864ecca0`. The test verifies the paths,
digests and both revisions (including `git cat-file` checkoutability). Local
`go test ./internal/mockamf -count=1 -v`, `go test ./cmd/mock-amf -count=1 -v`
and `go test -race ./internal/mockamf` PASS. These are component fixtures only:
AC-019-03 remains `NOT_RUN`; no real NF/Next E2E or Production PASS is claimed.

## 1.1 Product positioning

`env-5gc-sim` is the stable deterministic reference backend and is in maintenance mode. The primary real 5GC validation path is `env-open5gs` + `env-5gc-real`. New simulator work is limited to deterministic Runtime regression, fault reproduction, or an explicitly accepted simulator-owned contract. Existing simulator behavior and historical acceptance evidence remain supported.

Issue #60 is closed by PR #63, merged on main at `1cca2a89854485d1c2395d54e2c0b124e20193df`. Shared process-local binding contexts are implemented; owner-local evidence records ProcessConfig v3 establish/reset/C6/fact/readiness and the full owner gates PASS. Post-merge Go test, focused race, vet, contract, and diff-check gates also PASS. This is owner-local simulator evidence, not real Open5GS or cross-repository acceptance; see the run manifest and closed Issue #60.

Active integration documentation uses `env-5gc-real` for the accepted adapter identity and `unmodified Open5GS` for the real target. Sandbox#2 still gates the physical repository rename; links use the current `ca-provider-5gc` GitHub URL until the rename. This docs alignment does not claim Provider implementation or wider Open5GS parity.

## 2. Current scope matrix

| Scope | Implementation | Acceptance | Tracking |
| --- | --- | --- | --- |
| Repository / documentation / contract gate | IMPLEMENTED | PASS | — |
| #25 canonical SMF/Fabric/UPF topology parent | IMPLEMENTED through #26 process/UDP work, `env-fabric#11`, and Planning #40 acceptance | Final-main F03 PASS; current P8 aggregate/F01/F02 refresh remains Planning integration work | Open integration parent; not an independent v0.1 release blocker while #33 final gates remain explicit |
| #34 Phase B component rename | IMPLEMENTED (owner repository/module/binary/process identity) | Consumer cutover PASS on current default branches; exact legacy module/import/binary/CLI scan across 15 current repo snapshots has 0 active matches. Runtime PR #141 is superseded by merged #144. | CLOSED · `env-5gc-sim#34`; original owner manifest `artifacts/acceptance/20261013-issue-34-rename/run-manifest.json`; current default-branch SHAs and zero-match scan `artifacts/acceptance/20261014-issue34-consumer-cutover-audit/run-manifest.json` |
| #26 canonical single process + real PFCP/UDP | IMPLEMENTED | Merged at `92e062bb500e5333f37053ff705d0c084ec6ae91`; post-merge owner-local gates and fresh P2-08 create/release, P2-05 late response, and invalid-wait no-dispatch all PASS CROSS_REPO; fresh Fabric source `env-fabric@dd9f4940dc75005972caff5748517a24d63ee7a5`; task-owned processes exit 0 | `artifacts/acceptance/20261014-issue26-postmerge-requalification/run-manifest.json`; P2 evidence and gate logs in the same directory; earlier joined exact cleanup/reset evidence `env-fabric:artifacts/acceptance/20261014-issue36-fabric-recovery-attempt07/summary.json` |
| #60 explicit process-local reset/rebind context | IMPLEMENTED | CLOSED · OWNER_LOCAL PASS; focused establish/reset/rebind, C6 PFCP create, fact read, readiness, full owner gates and post-merge checks PASS; no real-NF/cross-repo claim | PR #63 merged at `1cca2a89854485d1c2395d54e2c0b124e20193df`; `internal/binding/binding.go::ProcessLocalContexts`; `internal/app/app.go::bindingContexts`; `PROCESS-V3-RESET-REBIND`; evidence `artifacts/acceptance/20261021-issue60-process-local-reset/run-manifest.json` |
| #24 Public docs manifest / CA Docs export boundary | IMPLEMENTED | PASS (owner-local contract gate) | `docs/public-docs.yaml`; explicit publish allowlist; local ref closure checked by `scripts/contract_gate.py` |
| 5GC domain model / Open5GS alignment first slice | IMPLEMENTED | PASS | — |
| World / typed SourceFact read | IMPLEMENTED | PASS | — |
| Operation backend | IMPLEMENTED | PASS | — |
| Service Fabric SIMULATED lane | IMPLEMENTED | PASS | — |
| Sandbox/Lab composition | IMPLEMENTED | PASS | current-head Lab S4 rerun also validates startup binding retry and Service Fabric identity compatibility |
| Managed Node Base v1 + Drain v1 control projection | IMPLEMENTED (identity/liveness/readiness + fenced/idempotent drain; drain quiescence waits active admissions and returned-but-authoritatively-pending backend work) | CROSS_REPO PASS on main-based YAML candidate `3c8a89da8b3761737dbc243bfd3e6512955d7c50` with Fabric `dd9f4940dc75005972caff5748517a24d63ee7a5`; fresh attempt06 proves WAIT_EXPIRED, Drain RUNNING through the 6s response delay, exact typed DELAYED/FORWARDED timing, Drain SUCCEEDED at worldRevision 3, and clean process exits. The current-main Lab S4-01..05 join is also PASS as recorded under #33. | `artifacts/acceptance/20261014-issue30-postmerge-attempt06/run-manifest.json`; attempt05 records scheduler-binding mismatch rejected before C6 dispatch; PR #32 merged; current-main S4 manifest `ca-lab:artifacts/acceptance/20261014-issue33-s4-final-main-954-cc3-attempt03/run-manifest.json` |
| #32 YAML operator configuration | IMPLEMENTED (strict v3 block-style YAML; JSON-compatible scalar/mapping model; unknown/duplicate fields, multiple documents, aliases and JSON-shaped input rejected before process resources open) | OWNER_LOCAL PASS on current-main-based candidate; exact checked-in YAML real process, HTTP C2 and PFCP create/release; Lab-generated YAML v3 joined consumer lane PASS | `internal/config/process.go`; `PROCESS-CONFIG-YAML-STRICT`; `configs/examples/local-topology-v1.yaml`; `artifacts/acceptance/20261014-issue32-yaml-owner/run-manifest.json`; post-rebase owner gates `artifacts/acceptance/20261014-issue32-post-rebase-owner/run-manifest.json`; joined live evidence `ca-lab:artifacts/acceptance/20261014-issue32-s4-yaml-attempt04/run-manifest.json`; fresh #30 cross-repo Drain with Fabric typed timing `artifacts/acceptance/20261014-issue30-postmerge-attempt06/run-manifest.json`; PR #32 merged; checked-in YAML owner process read/create/release/reset smoke also PASS in #33 candidate | #32 |
| #33 release hardening | IMPLEMENTED (package boundary, internal embedded contract assets/equality gate, exact-main release workflow, native Linux/Windows archives, downloaded-asset smoke, canonical release instructions) | Owner Verify run `38497189794`, tag-push release run `38497333718`, and manual `workflow_dispatch(tag=v0.1.0)` run `38497728340` all PASS on verified source `15838c3c34d62444cd338f83408af7973303ac02`. Both release paths passed native builds/smokes, published both required bundle names and `SHA256SUMS`, verified both downloads, and completed both downloaded process smokes. The order-independent REL-05 PFCP exchange matcher correlates by protocol, direction, sequence/reference and reversed endpoints; the downloaded Linux binary passed 20/20 local REL-05 reruns. F01/F02 retained verifiers and F03 CROSS_REPO evidence PASS. Planning #40 P8 aggregate remains `BLOCKED_EVIDENCE_GAP` because complete F02/Hero owner process logs are unavailable. Final tag/main identity is recorded in #33. | `.github/workflows/release.yml`; `scripts/process_smoke.py::assert_pfcp_exchange`; `docs/release.md`; `docs/release-bundle-README.txt`; REL-05 evidence `artifacts/acceptance/20261014-issue33-release-main-8555685/`; F03 `ca-planning-mock:artifacts/acceptance/20261013-local-topology-v1-f03-current-head-141cfb50/run-manifest.json`; current-main S4 `ca-lab:artifacts/acceptance/20261014-issue33-s4-final-main-954-cc3-attempt03/run-manifest.json`; F01/F02 retained evidence `ca-planning-mock:artifacts/acceptance/20261014-local-topology-v1-p8-final-main-788-cc3/` at `ca-planning-mock@dacdff5230d38e1b6e8ef69aac184670203760a6`; [v0.1.0 assets](https://github.com/odango-chan/env-5gc-sim/releases/tag/v0.1.0); final SHA/run identity in #33 |
| #31 Provider / Control / PFCP surface split | IMPLEMENTED (distinct Provider/Control listeners, listener-specific OpenAPI/docs, no root aliases or Fabric callback REST) | OWNER_LOCAL PASS; Lab/Runtime consumer integration is PASS in current-main S4-01..05; that S4 claim does not cover Fabric OBS-05 or Planning P8. | `artifacts/acceptance/20261014-issue32-s4-yaml-attempt04/run-manifest.json`; current-main joined evidence `ca-lab:artifacts/acceptance/20261014-issue33-s4-final-main-954-cc3-attempt03/run-manifest.json`; detailed integration status in #33 and Planning #40 |
| #35 exact cleanup after establishment response loss | IMPLEMENTED (owner-local UP F-SEID retained by exact `pfcpResourceRef` before response transmission; journal records exact recovery while preserving the original WAIT_EXPIRED result) | owner local gates PASS; attempt08 S6-06 exact cleanup/retry and S6-07 PASS; engine response-loss resource separately exact-cleaned; full joined reset PASS | `internal/binding/pfcp_udp.go`; `TestPFCPUdpExactCleanupRetainsUPFSEIDWhenEstablishmentResponseIsLost`; `internal/operation/journal_drain_test.go::TestExactCleanupResolvesPendingCreateWithoutChangingItsReturnedResult`; joined manifest `env-fabric:artifacts/acceptance/20261014-issue36-exact-handle-attempt08/run-manifest.json` |
| #36 exact cleanup handle for request loss | IMPLEMENTED (C6 conditional field; exact generated handle accompanies every dispatched PDU_SESSION_CREATE, including WAIT_EXPIRED) | Owner local gates PASS; Runtime focused test PASS; joined live S3-05 exact cleanup and reset recovery PASS | `schemas/v1alpha1/fivegc-sim-operation-result.schema.yaml`; S2-20 evidence `artifacts/acceptance/20261014-issue36-exact-handle/S2-20/evidence.json`; joined manifest `env-fabric:artifacts/acceptance/20261014-issue36-exact-handle-attempt08/run-manifest.json`; consumer work `ca-runtime#142`; runner work `env-fabric#17` |
| Runtime UNKNOWN/Reconcile integration | IMPLEMENTED | PASS | — |
| S0～S6 | IMPLEMENTED | PASS | — |
| S7 legacy removal | IMPLEMENTED | VERIFIED | — |
| C8 N4/PFCP typed retention downstream slice | IMPLEMENTED | VERIFIED | — |
| #4 simulated UE identity anchors | ALIGNED (duplicate alias directory removed) | OWNER-LOCAL PASS | #4 · SUPI-anchored C2 subjectRef-first + world-generation fence; alias/mappingRevision authority = tool-common only; evidence `artifacts/acceptance/20260929-identity-anchor-owner-local/` |
| Deterministic multi-UE active-session seed profile | IMPLEMENTED | PASS (owner-local) | #6 · `artifacts/acceptance/20261001-multi-ue-session-seed/run-manifest.json`; Lab consumer forwarding / launch readback remains ca-lab#10 |
| Owner-native simulated-5GC prerequisite read surface | IMPLEMENTED | PASS (owner-local) | #9 · `UE_REGISTRATION_CONTEXT` + `USER_PLANE_CONNECTIVITY` + extended `PDU_SESSION` (established/QoS view) over existing C2 `subjectRef`/world fence; evidence `artifacts/acceptance/20261001-owner-native-read/run-manifest.json`; Runtime/Lab normalization-binding remains ca-runtime/ca-lab |
| Owner-native PDU session activity fact | IMPLEMENTED | PASS (owner-local) | #27 / #34 · independent per-session seed state; exact `PDU_SESSION_ACTIVITY` C2 fact (`active`, optional `serviceClass`); missing activity on an existing exact session is `KNOWN_ABSENT`; schema, fixtures, reset and terminal read logs expose `pduSessionId`, resolution, revision and duration; active, inactive and KNOWN_ABSENT fixtures plus wrong-family/type rejection are gated. Full owner-local gates and real standalone HTTP reads (active/video, inactive, exact KNOWN_ABSENT) PASS; evidence `artifacts/acceptance/20261012-issue-27-pdu-session-activity/run-manifest.json` |
| Deprecated pre-policy network default | DEPRECATED (frozen) | PASS (owner-local) | `env-5gc-sim#8` · `internal/app/app.go` names the pre-policy value set (`legacyPrePolicyNetworkPolicy`, `ca-5gc-sim/legacy-pre-policy-default@v0`) and logs a warning when a caller omits `networkPolicy`; a declared policy always wins and the Environment owner fences the owner readback against it. The value set stays pinned by `TestSimulated5GCSeedPreservesConfiguredMultiUESet` so removing it cannot silently change the legacy profile shape. |
| Owner-native indeterminate fact behavior fixture | IMPLEMENTED | PASS (owner-local) | `ca-benchmark-engine#86` · deployment-private `spec.world.behavior.indeterminateFacts` makes the owner report a **present, world-fenced** `INDETERMINATE` fact result (`reasonCode=OWNER_BEHAVIOR_INDETERMINATE`, no source fact) for the declared semantics only — distinct from `UNAVAILABLE` and from a missing observation; validation fails closed on unknown/duplicate semantics (`internal/config/behavior_test.go`); behavior pinned by `internal/fact/reader_indeterminate_test.go` |
| Owner-local 5GC UE registration convergence | IMPLEMENTED | PASS (owner-local) | #16 · `UE_REGISTRATION_ENSURE` idempotently converges the world registration state (`REGISTERED` + materialized context) for the UE subject; an unknown UE fails closed with `INVALID_PRESTATE` / `UE_NOT_SEEDED`; owner-local (`NOT_DISPATCHED`), no Benchmark/Trial identity. Focused tests `internal/operation/registration_owner_test.go`; schema enum + subject rule in `fivegc-sim-operation-{request,result}.schema.yaml` |
| #18 Historical standalone process profile | RETIRED / superseded by canonical `serve` process | Historical P1 evidence PASS; no standalone subcommand remains in current CLI. Current process smoke is REL-05 against checked-in YAML. | Historical evidence `artifacts/acceptance/20261009-issues-18-19-owner-local/run-manifest.json`; current smoke `artifacts/acceptance/20261014-issue33-hardening-candidate/process-smoke/run-manifest.json` |
| #19 Owner-local `PDU_SESSION_MODIFY_QOS` | IMPLEMENTED | PASS (owner-local) | Changed success updates only `RequiredFiveQI` + QFI 1; absent/non-established/invalid 5QI prestate fails without mutation; repeat is revision-idempotent; C2 readback proves QoS. Cases S0-06, S2-18..19; same owner-local evidence run. |
| #21 Stable one-line console observability | IMPLEMENTED | Owner-local formatter tests PASS; historical process evidence is retained | Shared `internal/observability` formatter emits actual API/PFCP/SIM rows and no fabricated N11/N2/N3 events. Current YAML process stdout is retained under #33 REL-05. |
| Owner-local 5GC transfer / virtual-group / QoS resources | IMPLEMENTED | PASS (owner-local) | #12 / #17 · `internal/operation/transfer.go` operations (participant resolve, edge cache ensure/reconcile, VG create/reconcile-create, assign/reconcile-members, release/reconcile-release, QoS boost/reconcile), `internal/world` EdgeCaches/VirtualGroups state + reset clearing, `internal/fact/reader.go` `TRANSFER_PARTICIPANTS`/`VIRTUAL_GROUP`/`TRANSFER_QOS` facts, and the extended transfer schemas. `docs/design/observations.md §3.12.2` now freezes the already-implemented `VIRTUAL_GROUP` owner value shape consumed as `virtual_group.snapshot`; Runtime/Lab normalization remains consumer-owned. `transferId` stays gateway-owned: it is read from the request subject and never re-allocated or aliased; reconcile reads never mutate; `NOT_COMMITTED` is returned only when owner state proves absence/mismatch |
| N11 / N2 / N3 / broader QoS expansion | NOT_STARTED | NOT_RUN | outside #18 / #19 owner-local scope |
| #66 reusable Mock AMF HTTP/2 SBI test peer | IMPLEMENTED for D0/D1/D2/D3 plus release hardening: independent `mock-amf` process, h2c SBI, pinned TS 29.518/29.502 request validation and response DTOs, standard failure notification, SM Context Status correlation, per-transaction state machine (fail-closed on ambiguity, terminal duplicate Release), single shared lifecycle Codec facade for NAS 5GSM and N2 SM Transfer (issue #92, see 1.0.h), redacted ingress diagnostics, TS 29.500 indirect communication (SCP first hop), real-SMF multipart/IE interop, release request/response byte ledger, the explicit `await-control` scenario barrier, and the UE-requested release procedure (`ue-release-request` / `ue-release-complete` / `ue-release-n2-response`, N1 0xd1/d4 + N2 `PDU_RES_REL_RSP`). D4 BLOCKED (`ca-agent-demo#220/#215/#216`, original-N1 Owner binding) | OWNER-LOCAL PASS for D0–D2 plus **D3_REAL_OPENAMSM_ESTABLISHMENT_PASS** (run `d3-20261120-07`, Create `201`, Namf `200`, Update `204`, real SMF decoded N2, committed `10.10.0.8`/`1001`, PFCP modification, `/pdu-info` `active`, no PFCP DELETE). Release lifecycle run `rel-20261120-01`: `MOCK_AMF_CREATE_PASS`, `MOCK_AMF_UPDATE_PASS`, `MOCK_AMF_RELEASE_SBI_PASS` (SCP-routed release, conformant body, `200`), `REAL_PFCP_DELETION_PASS` (54/55 with the establishment SEIDs `0x6f0`/`0x37b`), `REAL_UPF_CLEANUP_PASS` (UPF session 0) all PASS; independent read proved `pdu_state=active` before the Release. **`REAL_OPENAMSM_RELEASE_PASS` FAIL** and **`CREATE_UPDATE_RELEASE_LIFECYCLE_PASS` FAIL**: the real SMF executed the RELEASE plan but kept the SM Context (`/pdu-info` `active` for 60 s, `pfcp_sessions_active 1`, no SMF session removal) — owner `env-openamsm#10`. `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` is therefore **NOT_CLAIMED**. Separately, the **UE-requested** procedure (run `ue-rel-20261120-01`, same UE/PSI) is **`UE_REQUESTED_RELEASE_LIFECYCLE_PASS` on the six-patch build only** (the unpatched baseline is BLOCKED by `env-openamsm#12`): `UpdateSMContext` with the 5GSM Release Request (0xd1) → SMF N1 Release Command (0xd3) + N2 `PDU_RES_REL_CMD` → N2 `PDU_RES_REL_RSP` 204 and N1 Release Complete (0xd4) 204 → local release plan `wf-certified-pdu-rel-v4` (trigger 2) → PFCP 54/55, UPF session 0, UDM/PCF cleanup and **SM context removed** (`/pdu-info` empty, `[Removed] Number of SMF-Sessions is now 0`, `pfcp_sessions_active 0`). That path required six OpenAMSM patches delivered as files (guard, plan trigger, Agent forwarding, status-notify crash, OES async_ok, OES finish clear); the OpenAMSM source tree was not committed. AMF-01/03/05/06/07/08/09/13/14/15 COMPONENT+PROCESS PASS; AMF-02 now COMPONENT+PROCESS+LIVE SBI PASS with the real-SMF cleanup state FAIL; AMF-04/11/12 NOT_RUN; AMF-10 BLOCKED. The 2026-11-21 macOS/arm64 native re-run with the same peer reproduced D3 PASS (twice), network-release SBI PASS with PFCP 54/55 and UPF cleanup but the `env-openamsm#10` SM Context retention, and the UE-requested lifecycle PASS only on the six-patch `env-openamsm#12` build (unpatched baseline BLOCKED): `MOCK_AMF_MACOS_NATIVE_PASS` is claimed for the peer, not for the OpenAMSM release state. CI `Owner Verify`/`windows-process-smoke` cannot start (#73), so only `LOCAL_ACCEPTANCE_PASS` is recorded | [Mock AMF design v0.7](design/mock-amf-sbi-peer.md) §15/§16/§17/§18/§19; `cmd/mock-amf`; `internal/mockamf/{namf,namf_wire,session,status,failure,peer,runner,sbi,config,codecadapter}`; `ca-client-tools@5ba1f490` (unified lifecycle Codec); D3 evidence `artifacts/acceptance/20261120-d3-real-openamsm-establishment/run-manifest.json`; network-release evidence `artifacts/acceptance/20261120-mock-amf-release-lifecycle/run-manifest.json`; UE-release evidence `artifacts/acceptance/20261120-mock-amf-ue-release/run-manifest.json` and its `openamsm-patches/`; conformance evidence `artifacts/acceptance/20261120-mock-amf-conformance/run-manifest.json`; historical D3 attempt `artifacts/acceptance/20261119-mock-amf-d1-d3/run-manifest.json`; release blocker `env-openamsm#10`. macOS/arm64 native evidence `artifacts/acceptance/20261121-macos-native-e2e/run-manifest.json` (design §20); existing `serve`/WorldStore/C2/C6 unchanged. Docs UTF-8 repair tracked by #72 |
| #28 authoritative `EDGE_CACHE` C2 readiness fact | NOT_IMPLEMENTED | NOT_RUN | FUTURE_CAPABILITY; intentionally outside v0.1 baseline; keep open |

## 3. Current workstream / blockers

- #66 — Mock AMF D0/D1/D2, D3 and both release procedures are implemented. The 2026-11-21 macOS/arm64 native re-run (`artifacts/acceptance/20261121-macos-native-e2e/`) reproduced D3 PASS twice, network-release SBI PASS with PFCP 54/55 and UPF cleanup followed by the known `env-openamsm#10` SM Context retention, and passed the UE-requested lifecycle on the six-patch `env-openamsm#12` build only (unpatched baseline BLOCKED). D3 remains PASS (`d3-20261120-07`, design §17). The 2026-11-20 release round added release hardening (terminal duplicate Release, Release request/response byte ledger, rejected/failed release events) and the explicit `await-control` barrier, and ran one real Create→Update→Release lifecycle (`rel-20261120-01`, SUPI `imsi-999700000000001`, PSI 6) through the SCP → NW-Agent Scheme C → real `env-openamsm@594dec78`. Result: `MOCK_AMF_CREATE_PASS`, `MOCK_AMF_UPDATE_PASS`, `MOCK_AMF_RELEASE_SBI_PASS`, `REAL_PFCP_DELETION_PASS` (PFCP 54/55 with the establishment SEIDs) and `REAL_UPF_CLEANUP_PASS` (UPF session count 0). The independent read taken at the barrier proved `pdu_state=active` before the Release. However **`REAL_OPENAMSM_RELEASE_PASS` FAILED and `CREATE_UPDATE_RELEASE_LIFECYCLE_PASS` FAILED**: the real SMF accepted and executed the whole RELEASE plan (PFCP deletion, UPF removal, PCF policy terminated, UDM UECM deregistered) but never cleared its SM Context — `/pdu-info` reported `pdu_state=active` in all 60 post-release samples, `pfcp_sessions_active` stayed 1, and no `[Removed] Number of SMF-Sessions` was logged. Source analysis places the gap in the OpenAMSM `agent_step` release path (`gsm-sm.c:1545-1565` completes the MAS invoke without the `session_will_release` transition; `session_context.c:562-641` only sets `RELEASING` and answers the stream). It is tracked as `env-openamsm#10`; a control run that keeps the peer alive 25 s after Release records no SMF callback and no clear, so the peer's request/lifetime is not the cause (`attempts/attempt-8-hold-after-release/`). No OpenAMSM source/config/state was patched and no resource was removed by hand. The follow-up **UE-requested release** round (run `ue-rel-20261120-01`) is `UE_REQUESTED_RELEASE_LIFECYCLE_PASS` on the six-patch build only (unpatched baseline BLOCKED by `env-openamsm#12`): UpdateSMContext with the 5GSM Release Request → SMF Release Command + N2 command → Release Complete + N2 Release Response → local `wf-certified-pdu-rel-v4` (trigger 2) → PFCP 54/55, UPF 0, UDM/PCF cleanup and SM context removed. It added the Mock AMF UE-release actions (and `ca-client-tools@d4a88b0` 5GSM release codec) and required six Scheme-C support patches for OpenAMSM, delivered as files under `artifacts/acceptance/20261120-mock-amf-ue-release/openamsm-patches/` (the OpenAMSM source tree was not committed): guard for the UE-release Updates, plan `start_inputs.trigger`, NW-Agent forwarding, status-notify crash guard, OES `async_ok`, and OES finish-clear ordering. Outbound SM Context status notification is NOT_RUN in this mode (no AMF client); the inbound receiver stays component-tested. The network-requested `ReleaseSMContext` limitation (`env-openamsm#10`) is unchanged, so `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` remains deferred. Consequently `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` is **NOT_CLAIMED** and the V1 freeze is deferred until that owner fix lands and a fresh run proves the SMF-side release state. AMF-02 is now COMPONENT+PROCESS+LIVE SBI PASS with the real-SMF cleanup state FAIL; AMF-01/03/05/06/07/08/09/13/14/15 COMPONENT+PROCESS PASS; AMF-04/11/12 NOT_RUN; AMF-10 BLOCKED. D4 remains BLOCKED by `ca-agent-demo#220/#215/#216` and the missing original-N1 Owner binding. No `serve`/WorldStore/C2/C6 contract changed. Owner Verify and windows-process-smoke cannot start because of GitHub Actions billing (`#73`); all recorded results are local (`LOCAL_ACCEPTANCE_PASS`) and no CI PASS is inferred. The environment's startup PFCP-association race is documented in design §18.4 and handled by the runner, not patched. The two previously corrupted design/TRACEABILITY documents were restored to valid UTF-8 from their last clean revisions (`#72`). The Mock AMF codec paths described in this historical summary are superseded by the unified lifecycle Codec migration (#92, 1.0.h): NAS and N2 now use one shared facade and the local `n2transfer` package is gone.

- 2026-12-08 post-#94 real lifecycle re-verification (`m1-post94-20261208-01`, `artifacts/acceptance/20261208-post94-real-openamsm-lifecycle/`): the Mock AMF built from `fb8aa523` (unified lifecycle Codec, `ca-client-tools@5ba1f490`) completed Create -> QoS Modify -> Release against the real OpenAMSM SMF/UPF through the mandatory SCP and the Scheme C NW-Agent facade on the accepted 2026-11-23 build identity `93fcace5...` (patch identity over upstream tree `7dfe5a3d...`, patches 0001, 0006-0021). Create 201 + real PFCP establishment (PFCP 50/51, UP F-TEID 22696); UE 5GSM Modify 0xC9 -> SMF 0xCB + N2 PDU_RES_MOD_REQ with PFCP 52/53 `Update QER 1` MBR 500/1000 and GBR 200/400 kbit and independent `/pdu-info` `gbr_ul 200000, gbr_dl 400000, mbr_ul 500000, mbr_dl 1000000`; UE-requested Release 0xD1 -> 0xD3 + N2 REL_CMD -> 204/204, PFCP 54/55, UPF sessions 1 -> 0, SMF `[Removed] Number of SMF-Sessions is now 0` and empty `/pdu-info`. Same SUPI/PSI/generation throughout. **`M1_POST94_CREATE_QOS_MODIFY_RELEASE_PASS`** (`LOCAL_ACCEPTANCE_PASS`; CI remains billing-blocked, `#73`). Honest boundaries: network-requested `ReleaseSMContext` stays NOT_RUN (`env-openamsm#10`); the current `env-openamsm` main patch chain (0022/0023) is BLOCKED because patch 0022 requires an explicit `pti` input on `SSM.SIGNAL_UE_AN` build that the Scheme C NW-Agent release builder (0012) does not send (blocked-run evidence under `regression-0022/`); the UE-originated 0xC9 encode is `NOT_QUALIFIED` in the shared Codec evidence set (`RAW_BYTES_PRESERVED`) and is a Codec follow-up, not a lifecycle failure.
- #4 — duplicate alias→IMSI directory removed (owner: tool-common); sim keeps SUPI-anchored C2 domain anchors + world-generation reset fence with focused anchor tests. Owner-local gate PASS; cross-repo Runtime ProviderBinding (ca-runtime#98) / Lab provisioning (ca-lab#4) / Common Provider acceptance (tool-common#5) remain external tracking, not claimed here.
- #6 — deterministic multi-UE registered/active-PDU-session seed profile passes owner-local config, seed, and HTTP fact-read acceptance. Cross-repo Lab forwarding/readback is tracked in ca-lab#10 and remains unverified.
- #9 — owner-native read surface for `5gc-file-transfer` prerequisite observations: `UE_REGISTRATION_CONTEXT`, `USER_PLANE_CONNECTIVITY`, and extended `PDU_SESSION` (derived `established`/`qosSatisfied`, `required5qi`/`resolved5qi`, installed `qosFlows`) publish over the existing C2 `subjectRef` + `worldRef`/`worldGeneration` fence. Boundary frozen: `env-5gc-sim` is the sole simulated-5GC domain-state owner; `ca-sandbox` serves no 5GC-domain observation (`ca-sandbox#18`, ADR-0002). Owner-local gate PASS; Runtime/Lab normalization/binding is consumer work and not claimed here.
- Maintain C2/C3 producer/source identity regression; downstream Agent parity / Secondary Reviewability do not reopen this closure.
- Current-head owner-local gate is PASS (`go mod tidy -diff`, `go test ./...`, `go vet ./...`, `git diff --check`); the current Lab S4 owner-stack run is recorded at `ca-lab:artifacts/acceptance/20260928-runtimehost-formal-ownerstack-current9/summary.json`.
- #12 — owner-local 5GC transfer/VG/QoS resource owner surface is IMPLEMENTED and passes the owner-local gate on current main. The consumer half of the ownership migration is tracked in `ca-runtime#124` (canonical Skill semantic bindings -> `internal/provider/fivegcsim`) and `ca-lab#15` (Environment inventory/deployment composition authority), and the Sandbox subtraction in `ca-sandbox#19`; none of those are claimed here.
- #18 — historical standalone profile and evidence are retired; the current supported process is canonical YAML `serve`, qualified by #33 REL-05.
- #19 — owner-local PDU QoS convergence passes changed, repeat/idempotency, absent and non-established prestate, mutation-isolation, HTTP, and C2 readback checks. It adds no PFCP modification path.
- #21 — formatter ordering/single-line sanitization, multi-UE/SYSTEM subjects, actual PFCP create/delete correlation, owner-state-only labels, quiet health polling, and binding retry suppression remain covered by owner tests. Earlier standalone process logs are historical; #33 REL-05 records current integrated `serve` behavior.
- Broader protocol/domain expansion is future scope and should start with a new owner Issue/acceptance contract, not by growing this WORK.

- #24 — `docs/public-docs.yaml` now explicitly declares which Owner API/OpenAPI/JSON Schema/implementation-summary inputs CA Docs may consume. Public field summaries are closed by declared local `$ref` coverage; private source text is not itself a public artifact. Owner-local validation is part of `scripts/contract_gate.py`; CA Docs consumer migration is tracked in `odango-chan/ca-docs#1`.

## 4. Authority / evidence links

- Implementation traceability: `docs/TRACEABILITY.md`
- Architecture/design: `docs/README.md`
- Implementation plan: `docs/migration/implementation-plan.md`
- Acceptance matrix: `docs/migration/phase-acceptance.md`
- Mock AMF conformance + AMF matrix: `docs/design/mock-amf-sbi-peer.md` §16, evidence `artifacts/acceptance/20261120-mock-amf-conformance/run-manifest.json`
- D3 real-establishment acceptance record: `docs/design/mock-amf-sbi-peer.md` §17, evidence `artifacts/acceptance/20261120-d3-real-openamsm-establishment/run-manifest.json`
- S7 current-head evidence: `artifacts/acceptance/20260922-s7-current-head-final-postremoval-v7/run-manifest.json`
- #4 identity-anchor owner-local evidence: `artifacts/acceptance/20260929-identity-anchor-owner-local/run-manifest.json`
- C8 downstream qualification: `odango-chan/ca-benchmark-engine/artifacts/acceptance/20260922-c8-current-head-runtime-closure/manifest.json`
- #18/#19 owner-local gates and raw standalone HTTP requests/responses: `artifacts/acceptance/20261009-issues-18-19-owner-local/run-manifest.json`
- #21 console observability gates and standalone process smoke: `artifacts/acceptance/20261009-console-observability/run-manifest.json`
- Actionable work queue: GitHub Issues
