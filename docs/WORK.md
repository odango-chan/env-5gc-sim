# ca-5gc-sim 当前工作状态

Updated: 2026-09-22

## 1. Overall

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7。当前 acceptance matrix 为 **62 cases / 62 PASS / 0 NOT_RUN**。S7 已在最终 committed owner refs 上完成 clean post-removal；C8 仍是独立的 typed-evidence live closure/retention 范围，不回退 S0～S7 状态。

## 2. Current scope matrix

| Scope | Implementation | Acceptance | Remaining |
| --- | --- | --- | --- |
| M0 Documentation Governance | IMPLEMENTED | PASS | — |
| M1 Repository Boundary | IMPLEMENTED | PASS | — |
| M2 5GC Domain Model first slice | IMPLEMENTED | PASS | broader scope按需扩展 |
| M3 Open5GS semantic alignment first slice | IMPLEMENTED | PASS | broader scope按需扩展 |
| C2 World / Typed Fact-Read | IMPLEMENTED | PASS | C8 retention integration |
| C6 Operation | IMPLEMENTED | PASS | — |
| C3 Service Fabric SIMULATED lane | IMPLEMENTED | PASS | — |
| C1 Sandbox scheduler binding | IMPLEMENTED | PASS | — |
| C7 Runtime integration / UNKNOWN-Reconcile | IMPLEMENTED | PASS | — |
| S0 Contract Gate | IMPLEMENTED | PASS | — |
| S1 Legacy Characterization | IMPLEMENTED | PASS | — |
| S2 Owner-local Core | IMPLEMENTED | PASS | — |
| S3 Fabric Lane | IMPLEMENTED | PASS | — |
| S4 Sandbox/Lab Composition | IMPLEMENTED | PASS | — |
| S5 Runtime Integration | IMPLEMENTED | PASS | — |
| S6 Reliability E2E | IMPLEMENTED | PASS | — |
| S7 Legacy Removal | IMPLEMENTED | VERIFIED | S7-01..05 final committed post-removal PASS |
| C8 Offline Typed Fact Retention | IMPLEMENTED | VERIFIED (downstream first slice) | [Benchmark Engine C8 N4/PFCP closure](https://github.com/odango-chan/ca-benchmark-engine/blob/main/artifacts/acceptance/20260922-c8-live-runtime-closure/manifest.json); broader evidence domains remain downstream scope |

## 3. Open work

### P0
- C8 immutable typed source-fact materialization/retention and live closure, subject to Benchmark/Evaluation and remaining owner contracts.
- 根据后续产品范围扩展 registration / N11 / N2 / N3 / QoS；不影响当前首片 S7 closure。

## 4. Blockers

- S7 已无 blocker；最终 clean committed evidence 已通过。
- C8 N4/PFCP first slice 已由 Benchmark Engine 真实 owner stack 组装并离线重载验证；本仓提供的 C2 SourceFact pre/post state、world/generation/revision provenance 与 C3 `runtimeInvocationRef` 已进入 durable closure。Agent parity、Secondary Reviewability 与更宽 C8 域仍不属于本仓 authority。

## 5. Next actions

1. 维持 C2/C3 producer contract 与跨仓 closure regression；不在本仓复制 Benchmark evidence authority。
2. 保持 C2 SourceFactMaterial 的 immutable identity、digest、materialRef 与 world fence，不引入 global trajectory/evidence authority。

## 6. Authority / evidence links

- Implementation traceability: `docs/TRACEABILITY.md`

- Architecture/design: `docs/README.md`
- Implementation plan: `docs/migration/implementation-plan.md`
- Machine contract ledger: `docs/migration/machine-contract-ledger.md`
- Acceptance matrix: `docs/migration/phase-acceptance.md`
- Acceptance evidence rules: `docs/migration/acceptance-evidence.md`
- S7 design: `docs/design/legacy-removal.md`
- Cutover runner: `scripts/s7-cutover.py`
- S7 precutover: `artifacts/acceptance/20260922-s7-precutover/run-manifest.json`
- S7 dirty-patch postremoval: `artifacts/acceptance/20260922-s7-dirty-postremoval-v4/run-manifest.json`
- S7 current latest-origin committed-head postremoval: `artifacts/acceptance/20260922-s7-latest-origin-postremoval/run-manifest.json`
- Raw evidence: `artifacts/acceptance/`
