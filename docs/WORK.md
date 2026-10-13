# ca-5gc-sim 当前工作状态

Updated: 2026-10-13

## 1. Overall

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7，62/62 acceptance PASS，最终 committed post-removal VERIFIED。C8 N4/PFCP typed-evidence first slice也已在真实 owner stack完成 retained/offline qualification。当前 first-slice 无 active implementation blocker。

## 2. Current scope matrix

| Scope | Implementation | Acceptance | Tracking |
| --- | --- | --- | --- |
| Repository / documentation / contract gate | IMPLEMENTED | PASS | — |
| #24 Public docs manifest / CA Docs export boundary | IMPLEMENTED | PASS (owner-local contract gate) | `docs/public-docs.yaml`; explicit publish allowlist; local ref closure checked by `scripts/contract_gate.py` |
| 5GC domain model / Open5GS alignment first slice | IMPLEMENTED | PASS | — |
| World / typed SourceFact read | IMPLEMENTED | PASS | — |
| Operation backend | IMPLEMENTED | PASS | — |
| Service Fabric SIMULATED lane | IMPLEMENTED | PASS | — |
| Sandbox/Lab composition | IMPLEMENTED | PASS | current-head Lab S4 rerun also validates startup binding retry and Service Fabric identity compatibility |
| Runtime UNKNOWN/Reconcile integration | IMPLEMENTED | PASS | — |
| S0～S6 | IMPLEMENTED | PASS | — |
| S7 legacy removal | IMPLEMENTED | VERIFIED | — |
| C8 N4/PFCP typed retention downstream slice | IMPLEMENTED | VERIFIED | — |
| #4 simulated UE identity anchors | ALIGNED (duplicate alias directory removed) | OWNER-LOCAL PASS | #4 · SUPI-anchored C2 subjectRef-first + world-generation fence; alias/mappingRevision authority = ca-provider-common only; evidence `artifacts/acceptance/20260929-identity-anchor-owner-local/` |
| Deterministic multi-UE active-session seed profile | IMPLEMENTED | PASS (owner-local) | #6 · `artifacts/acceptance/20261001-multi-ue-session-seed/run-manifest.json`; Lab consumer forwarding / launch readback remains ca-lab#10 |
| Owner-native simulated-5GC prerequisite read surface | IMPLEMENTED | PASS (owner-local) | #9 · `UE_REGISTRATION_CONTEXT` + `USER_PLANE_CONNECTIVITY` + extended `PDU_SESSION` (established/QoS view) over existing C2 `subjectRef`/world fence; evidence `artifacts/acceptance/20261001-owner-native-read/run-manifest.json`; Runtime/Lab normalization-binding remains ca-runtime/ca-lab |
| Owner-native PDU session activity fact | IMPLEMENTED | PASS (P1-A branch-local owner gates) | #27 / #34; connectionagent#61 P1-A · independent per-session seed state; exact `PDU_SESSION_ACTIVITY` C2 fact (`active`, optional `serviceClass`); exact-session `KNOWN_ABSENT`; strict contract negatives; reset removal/reseed restoration; exact activity log scope. Full gates and canonical `serve` PFCP/UDP + activity loopback evidence: `artifacts/acceptance/20261012-p1a-local-topology-activity/run-manifest.json` |
| Deprecated pre-policy network default | DEPRECATED (frozen) | PASS (owner-local) | `ca-5gc-sim#8` · `internal/app/app.go` names the pre-policy value set (`legacyPrePolicyNetworkPolicy`, `ca-5gc-sim/legacy-pre-policy-default@v0`) and logs a warning when a caller omits `networkPolicy`; a declared policy always wins and the Environment owner fences the owner readback against it. The value set stays pinned by `TestSimulated5GCSeedPreservesConfiguredMultiUESet` so removing it cannot silently change the legacy profile shape. |
| Owner-native indeterminate fact behavior fixture | IMPLEMENTED | PASS (owner-local) | `ca-benchmark-engine#86` · deployment-private `spec.world.behavior.indeterminateFacts` makes the owner report a **present, world-fenced** `INDETERMINATE` fact result (`reasonCode=OWNER_BEHAVIOR_INDETERMINATE`, no source fact) for the declared semantics only — distinct from `UNAVAILABLE` and from a missing observation; validation fails closed on unknown/duplicate semantics (`internal/config/behavior_test.go`); behavior pinned by `internal/fact/reader_indeterminate_test.go` |
| Owner-local 5GC UE registration convergence | IMPLEMENTED | PASS (owner-local) | #16 · `UE_REGISTRATION_ENSURE` idempotently converges the world registration state (`REGISTERED` + materialized context) for the UE subject; an unknown UE fails closed with `INVALID_PRESTATE` / `UE_NOT_SEEDED`; owner-local (`NOT_DISPATCHED`), no Benchmark/Trial identity. Focused tests `internal/operation/registration_owner_test.go`; schema enum + subject rule in `fivegc-sim-operation-{request,result}.schema.yaml` |
| #18 Historical standalone process profile | SUPERSEDED/REMOVED | P1 historical PASS; current CLI/config verified under P2.5 | P2.5 removes the second command, standalone config, and production local Fabric; current process contract is `FiveGCSimProcessConfig.v2` and canonical `serve`. |
| #19 Owner-local `PDU_SESSION_MODIFY_QOS` | IMPLEMENTED | PASS (owner-local) | Changed success updates only `RequiredFiveQI` + QFI 1; absent/non-established/invalid 5QI prestate fails without mutation; repeat is revision-idempotent; C2 readback proves QoS. Cases S0-06, S2-18..19; same owner-local evidence run. |
| #21 Stable one-line console observability | IMPLEMENTED | PASS (owner-local + historical process smoke) | Shared `internal/observability` formatter; semantic API/OP, actual PFCP, and SIM lifecycle rows; INFO health/read silence; truthful owner-state-only labeling. A1-A13 tests and historical live process smoke: `artifacts/acceptance/20261009-console-observability/run-manifest.json`. No NAS/N11/N2/N3 messages are claimed or emitted. |
| #26 Local topology v1 PFCP/UDP endpoints (P2) | IMPLEMENTED | PASS (owner-local + opaque UDP relay) | Independent SMF/UPF PFCP/UDP sockets; peer `10.30.20.7:8805` is the UPF; bounded timeout and sequence/type/SEID correlation including reorder. Evidence: `artifacts/acceptance/20261012-local-topology-v1-p2/run-manifest.json`. |
| #26 Canonical process profile cleanup (P2.5) | IMPLEMENTED | PASS (owner-local, real process smoke, full gates) | Sole startup `serve`; config `FiveGCSimProcessConfig.v2`, caller sections `process/world/n4`; removed `serve-standalone`, standalone config and production local-Fabric fallback. Process-local deterministic `ProcessScheduler`; readiness is `world`, `ownerHTTP`, `smfN4`, `upfN4`, `operationService`. C1 scheduler/C3 callback startup binding SUPERSEDED for this path. Evidence: `artifacts/acceptance/20261012-local-topology-v1-p2-cleanup/run-manifest.json`. Semantic address route/UDP host smoke PASS; integrated migration-head P2 and owner-backed P3 PASS under ca-service-fabric#11 / ca-planning-mock#40. Simulator implementation is unchanged by the topology canonicalization. |
| Owner-local 5GC transfer / virtual-group / QoS resources | IMPLEMENTED | PASS (owner-local) | #12 / #17 · `internal/operation/transfer.go` operations (participant resolve, edge cache ensure/reconcile, VG create/reconcile-create, assign/reconcile-members, release/reconcile-release, QoS boost/reconcile), `internal/world` EdgeCaches/VirtualGroups state + reset clearing, `internal/fact/reader.go` `TRANSFER_PARTICIPANTS`/`VIRTUAL_GROUP`/`TRANSFER_QOS` facts, and the extended transfer schemas. `docs/design/observations.md §3.12.2` now freezes the already-implemented `VIRTUAL_GROUP` owner value shape consumed as `virtual_group.snapshot`; Runtime/Lab normalization remains consumer-owned. `transferId` stays gateway-owned: it is read from the request subject and never re-allocated or aliased; reconcile reads never mutate; `NOT_COMMITTED` is returned only when owner state proves absence/mismatch |
| N11 / N2 / N3 / broader QoS expansion | NOT_STARTED | NOT_RUN | outside #18 / #19 owner-local scope |

## 3. Current workstream / blockers

- #4 — duplicate alias→IMSI directory removed (owner: ca-provider-common); sim keeps SUPI-anchored C2 domain anchors + world-generation reset fence with focused anchor tests. Owner-local gate PASS; cross-repo Runtime ProviderBinding (ca-runtime#98) / Lab provisioning (ca-lab#4) / Common Provider acceptance (ca-provider-common#5) remain external tracking, not claimed here.
- #6 — deterministic multi-UE registered/active-PDU-session seed profile passes owner-local config, seed, and HTTP fact-read acceptance. Cross-repo Lab forwarding/readback is tracked in ca-lab#10 and remains unverified.
- #9 — owner-native read surface for `5gc-file-transfer` prerequisite observations: `UE_REGISTRATION_CONTEXT`, `USER_PLANE_CONNECTIVITY`, and extended `PDU_SESSION` (derived `established`/`qosSatisfied`, `required5qi`/`resolved5qi`, installed `qosFlows`) publish over the existing C2 `subjectRef` + `worldRef`/`worldGeneration` fence. Boundary frozen: `ca-5gc-sim` is the sole simulated-5GC domain-state owner; `ca-sandbox` serves no 5GC-domain observation (`ca-sandbox#18`, ADR-0002). Owner-local gate PASS; Runtime/Lab normalization/binding is consumer work and not claimed here.
- Maintain C2/C3 producer/source identity regression; downstream Agent parity / Secondary Reviewability do not reopen this closure.
- Current-head owner-local gate is PASS (`go mod tidy -diff`, `go test ./...`, `go vet ./...`, `git diff --check`); the current Lab S4 owner-stack run is recorded at `ca-lab:artifacts/acceptance/20260928-runtimehost-formal-ownerstack-current9/summary.json`.
- #12 — owner-local 5GC transfer/VG/QoS resource owner surface is IMPLEMENTED and passes the owner-local gate on current main. The consumer half of the ownership migration is tracked in `ca-runtime#124` (canonical Skill semantic bindings -> `internal/provider/fivegcsim`) and `ca-lab#15` (Environment inventory/deployment composition authority), and the Sandbox subtraction in `ca-sandbox#19`; none of those are claimed here.
- #18 — the former second process profile was removed by P2.5. Its P1 evidence remains historical; current startup and config authority are recorded under #26 P2.5.
- #19 — owner-local PDU QoS convergence passes changed, repeat/idempotency, absent and non-established prestate, mutation-isolation, HTTP, and C2 readback checks. It adds no PFCP modification path.
- #21 — stable one-line INFO console output applies to the canonical `serve` process. Historical process smoke evidence remains at `artifacts/acceptance/20261009-console-observability/`; P2.5 adds current binary startup evidence under `artifacts/acceptance/20261012-local-topology-v1-p2-cleanup/`.
- #26 P2 PFCP/UDP and local correlation PASS: `artifacts/acceptance/20261012-local-topology-v1-p2/run-manifest.json`. P2.5 canonical `serve` and config-v2 cleanup PASS: `artifacts/acceptance/20261012-local-topology-v1-p2-cleanup/run-manifest.json`. `serve-standalone` and standalone config are REMOVED; external C1 scheduler and C3 callback startup binding are SUPERSEDED for this path. Semantic `/32` local-route and bidirectional UDP host smoke PASS; routing evidence: `odango-chan/ca-service-fabric:artifacts/acceptance/20261013-local-topology-v1-route-audit-001/run-manifest.json`. Integrated current migration-head P2/P3 qualification PASS; evidence: `odango-chan/ca-service-fabric:artifacts/acceptance/20261013-local-topology-v1-n4-p2-current-commit-002/` and `odango-chan/ca-planning-mock:artifacts/acceptance/20261013-local-topology-v1-p3-hero-owner-backed-current-commit-002/run-summary.json`.
- Broader protocol/domain expansion is future scope and should start with a new owner Issue/acceptance contract, not by growing this WORK.

- #24 — `docs/public-docs.yaml` now explicitly declares which Owner API/OpenAPI/JSON Schema/implementation-summary inputs CA Docs may consume. Public field summaries are closed by declared local `$ref` coverage; private source text is not itself a public artifact. Owner-local validation is part of `scripts/contract_gate.py`; CA Docs consumer migration is tracked in `odango-chan/ca-docs#1`.

## 4. Authority / evidence links

- Implementation traceability: `docs/TRACEABILITY.md`
- Architecture/design: `docs/README.md`
- Implementation plan: `docs/migration/implementation-plan.md`
- Acceptance matrix: `docs/migration/phase-acceptance.md`
- S7 current-head evidence: `artifacts/acceptance/20260922-s7-current-head-final-postremoval-v7/run-manifest.json`
- #4 identity-anchor owner-local evidence: `artifacts/acceptance/20260929-identity-anchor-owner-local/run-manifest.json`
- C8 downstream qualification: `odango-chan/ca-benchmark-engine/artifacts/acceptance/20260922-c8-current-head-runtime-closure/manifest.json`
- #18/#19 owner-local gates and raw standalone HTTP requests/responses: `artifacts/acceptance/20261009-issues-18-19-owner-local/run-manifest.json`
- #21 console observability gates and process smoke: `artifacts/acceptance/20261009-console-observability/run-manifest.json`
- #26 local-topology-v1 P2 gates, process smoke, and host-address result: `artifacts/acceptance/20261012-local-topology-v1-p2/run-manifest.json`
- P2.5 scope: `ca-5gc-sim#26`; P3 remains `ca-service-fabric#11`
