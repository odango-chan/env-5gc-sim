> **RETIRED: completed historical audit.** Current state and traceability live only in `../WORK.md` and `../TRACEABILITY.md`.

# WORK v2 内容归位审计

**Status: Accepted**  
**Date: 2026-09-21**
本文件审计 `docs/migration/work-v2-precompact-recovery.md` 的内容去向。目标不是复制旧 WORK，而是证明每类内容已经进入正确 authority，或明确作为历史/evidence 保留。

分类：

- `CURRENT`：当前事实只由 `docs/WORK.md` 维护；旧快照仅历史可查。
- `CANONICAL`：稳定语义已由 architecture/design/ADR/migration 正文承载。
- `ACCEPTANCE-EVIDENCE`：case 定义归 acceptance 文档，执行结果归 immutable evidence/recovery。
- `HISTORICAL`：一次性状态、执行流水、旧排序等不再作为 current authority。

| Recovery section | Classification | Canonical destination | Review result |
| --- | --- | --- | --- |
| §1 当前阶段 | CURRENT | docs/WORK.md | live status |
| §2 Accepted governance / decisions | CANONICAL | docs/DOCUMENTATION.md; docs/decisions/* | governance and ADRs |
| §3 Cross-repo E2E authority | CANONICAL | docs/DOCUMENTATION.md; docs/architecture/ca-5gc-sim-architecture.md | ownership |
| §4 M1 Repository Boundary | CANONICAL | docs/architecture/ca-5gc-sim-architecture.md | stable boundary |
| §5 M2 Domain Model | CANONICAL | docs/architecture/domain-model.md | domain semantics |
| §6 M3 Open5GS Alignment | CANONICAL | docs/design/open5gs-alignment.md | upstream mapping |
| §7 M4 C2/C6 | CANONICAL | docs/design/observations.md; docs/design/capabilities.md | fact/read and operations |
| §8 M4.5 Simulated Network / Fabric | CANONICAL | docs/design/network-observation-and-service-fabric.md | network boundary |
| §9 M4.6 Offline Typed Fact Retention | CANONICAL | docs/design/network-observation-and-service-fabric.md; connectionagent trajectory/offline baseline | typed source retention rules |
| §10 PFCP response-loss reference flow | CANONICAL | docs/design/reliability-e2e.md; connectionagent/docs/architecture/simulation-n4-pfcp-vertical-slice.md | reliability semantics |
| §11 M5 Sandbox extraction | CANONICAL | docs/migration/sandbox-simulator-extraction.md | migration |
| §12 machine-contract ownership/gaps | CURRENT | docs/WORK.md; docs/migration/machine-contract-ledger.md | live readiness |
| §12.1 Go profile | CANONICAL | AGENTS.md; central Go layout profile | layout rule |
| §12.2 schema status | CURRENT/CANONICAL | docs/WORK.md; schemas/; docs/design/versioning-and-compatibility.md | machine truth + current producer status |
| §13 implementation slice | CANONICAL/HISTORICAL | docs/migration/implementation-plan.md | durable stage plan; dated wording historical |
| §14 禁止事项 | CANONICAL | AGENTS.md; docs/DOCUMENTATION.md; relevant design docs | hard constraints |
| §15 验收判断 | CURRENT | docs/WORK.md | live result |
| §16 下一步 | CURRENT | docs/WORK.md | live next actions |
| §17 zero-context readiness | CANONICAL | AGENTS.md; docs/migration/implementation-plan.md | handoff rules |
| §18 acceptance baseline | CANONICAL | docs/migration/phase-acceptance.md; docs/migration/acceptance-evidence.md | case/evidence definition |
| §19 S0 baseline | CANONICAL | docs/design/contract-gate.md | stage design |
| §20 S2 baseline | CANONICAL | docs/design/owner-local-core.md | stage design |
| §21 Process / Bindings baseline | CANONICAL | docs/design/process-and-bindings.md | stage design |
| §22 implementation runbook baseline | CANONICAL | docs/migration/implementation-plan.md | runbook/stages |
| §23 S3-S7 design baseline | CANONICAL | docs/design/cross-repo-integration.md; docs/design/reliability-e2e.md; docs/design/legacy-removal.md | stage designs |
| §24 design-document closure baseline | HISTORICAL | work-v2-precompact-recovery.md | one-time doc readiness record |
| §25-41 execution/cutover records | ACCEPTANCE-EVIDENCE/HISTORICAL | docs/migration/phase-acceptance.md + immutable evidence + work-v2-precompact-recovery.md | dated executions, fresh reruns, S7 cutover evidence; not stable contract |

## 结论

- pre-compact 原文继续完整保存在 `work-v2-precompact-recovery.md`，不承担 live status authority。
- 本审计未发现必须把旧 WORK 整段重新复制回 current WORK 的内容。
- 稳定语义只保留一个 canonical source；dated run/evidence 不提升为 design authority。
- 若未来发现表中 canonical destination 缺少一项实际语义，应修目标 canonical 文档，并在本表补记；不得重新膨胀 WORK。
