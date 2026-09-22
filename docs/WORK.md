# ca-5gc-sim 当前工作状态

Updated: 2026-09-21

## 1. Overall

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S6。当前 acceptance matrix 为 **62 cases / 57 PASS / 5 NOT_RUN**；主线剩余工作已收缩为 S7 fresh legacy cutover，以及独立的 C8 immutable typed-evidence retention。

## 2. Current scope matrix

| Scope | Implementation | Acceptance | Remaining |
| --- | --- | --- | --- |
| M0 Documentation Governance | IMPLEMENTED | PASS | — |
| M1 Repository Boundary | IMPLEMENTED | PASS | — |
| M2 5GC Domain Model first slice | IMPLEMENTED | PASS | broader scope按需扩展 |
| M3 Open5GS semantic alignment first slice | IMPLEMENTED | PASS | broader scope按需扩展 |
| C2 World / Typed Fact-Read | IMPLEMENTED | PASS | C8 retention integration |
| C6 Operation | IMPLEMENTED | PASS | — |
| C3 Service Fabric SIMULATED lane | IMPLEMENTED | PASS | post-cutover regression |
| C1 Sandbox scheduler binding | IMPLEMENTED | PASS | post-cutover regression |
| C7 Runtime integration / UNKNOWN-Reconcile | IMPLEMENTED | PASS | post-cutover regression |
| S0 Contract Gate | IMPLEMENTED | PASS | — |
| S1 Legacy Characterization | IMPLEMENTED | PASS | — |
| S2 Owner-local Core | IMPLEMENTED | PASS | — |
| S3 Fabric Lane | IMPLEMENTED | PASS | — |
| S4 Sandbox/Lab Composition | IMPLEMENTED | PASS | — |
| S5 Runtime Integration | IMPLEMENTED | PASS | — |
| S6 Reliability E2E | IMPLEMENTED | PASS | — |
| S7 Legacy Removal | IMPLEMENTED | NOT_RUN | S7-01..05 fresh cutover gate |
| C8 Offline Typed Fact Retention | PARTIAL | NOT_RUN | immutable materialization/retention + live closure |

## 3. Open work

### P0
- S7-01：fresh precutover evidence 证明 formal/reference-simulation consumer 走新 owner stack。
- S7-02：证明 Runtime/Engine 正式 consumer 不依赖 legacy Sandbox 5GC relay/simulator。
- S7-03：legacy removal 后 hidden-consumer required count = 0。
- S7-04：legacy removal 后重跑 S4～S6。
- S7-05：完成 post-cutover cleanup / close / reset ownership evidence。

### P1
- C8 immutable typed source-fact materialization/retention。
- 根据后续产品范围扩展 registration / N11 / N2 / N3 / QoS；不影响当前首片 S7 closure。

## 4. Blockers

- S7 没有设计 blocker；必须由 fresh `scripts/s7-cutover.py` evidence 晋级，不能复用历史 search 结果。
- C8 依赖 Benchmark Engine typed closure/retention 与各 owner record family 的最终 live assembly。

## 5. Next actions

1. 在 clean sibling current-main checkouts 运行 S7 precutover。
2. 审核 fresh manifest。
3. 执行 legacy consumer removal。
4. 重跑 S4～S6 + hidden-consumer + cleanup。
5. S7 VERIFIED 后单独推进 C8 retention。

## 6. Authority / evidence links

- Implementation traceability: `docs/TRACEABILITY.md`

- Architecture/design: `docs/README.md`
- Implementation plan: `docs/migration/implementation-plan.md`
- Machine contract ledger: `docs/migration/machine-contract-ledger.md`
- Acceptance matrix: `docs/migration/phase-acceptance.md`
- Acceptance evidence rules: `docs/migration/acceptance-evidence.md`
- S7 design: `docs/design/legacy-removal.md`
- Cutover runner: `scripts/s7-cutover.py`
- Raw evidence: `artifacts/acceptance/`
