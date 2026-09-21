# ca-5gc-sim 文档入口

Status: Accepted  
Version: v1.5  
Date: 2026-09-21

本目录是 `ca-5gc-sim` 的唯一开发文档入口。第一版 N4/PFCP reference-simulation reliability slice 已完成 S0～S6 验收，当前进入 S7 legacy cutover；C8 typed evidence closure 属于独立离线评测能力。**实时实现/验收状态只以 `WORK.md` 为准，本页不复制第二套进度台账。**

## 1. 固定阅读顺序

1. [`WORK.md`](WORK.md) — 当前真实进度、已冻结事项和 blocker；
2. [`DOCUMENTATION.md`](DOCUMENTATION.md) — 文档治理与唯一正文规则；
3. [`decisions/ADR-0001-extract-5gc-reference-simulator.md`](decisions/ADR-0001-extract-5gc-reference-simulator.md) — 抽离 simulator；
4. [`decisions/ADR-0002-fact-owner-direct-observation.md`](decisions/ADR-0002-fact-owner-direct-observation.md) — 5GC fact-owner direct；
5. [`decisions/ADR-0003-network-observation-via-service-fabric.md`](decisions/ADR-0003-network-observation-via-service-fabric.md) — simulation Network Observation 统一经 Service Fabric；
6. [`decisions/ADR-0004-one-process-one-world.md`](decisions/ADR-0004-one-process-one-world.md) — 首片 one-process-one-world / generation reset；
7. [`decisions/ADR-0005-http-json-owner-api.md`](decisions/ADR-0005-http-json-owner-api.md) — C2/C6 owner API 使用 HTTP/JSON，不恢复 Agent-facing MCP；
8. [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) — 已接受的仓库边界；
9. [`architecture/domain-model.md`](architecture/domain-model.md) — 5GC domain model；
10. [`design/open5gs-alignment.md`](design/open5gs-alignment.md) — Open5GS semantic baseline；
11. [`design/state-machine.md`](design/state-machine.md) — 状态机；
12. [`design/observations.md`](design/observations.md) — C2 world / typed fact-read / Source Fact contract；
13. [`design/capabilities.md`](design/capabilities.md) — C6 operation / backend knowledge contract；
14. [`design/network-observation-and-service-fabric.md`](design/network-observation-and-service-fabric.md) — simulated protocol 与 Fabric 边界；
15. [`design/versioning-and-compatibility.md`](design/versioning-and-compatibility.md) — apiVersion/contractVersion/schemaDigest/HTTP route 兼容规则；
16. [`design/contract-gate.md`](design/contract-gate.md) — S0 schema/fixture/canonicalization/digest/invariant Gate 详细设计；
17. [`design/owner-local-core.md`](design/owner-local-core.md) — S2 World/C2/C6/SMF/UPF/PFCP owner-local core 施工图；
18. [`design/process-and-bindings.md`](design/process-and-bindings.md) — 进程生命周期、配置、C2/C6 HTTP 与跨仓 consumer binding；
19. [`design/cross-repo-integration.md`](design/cross-repo-integration.md) — S3～S5 scheduler/Fabric/Environment/Runtime 集成施工图；
20. [`design/reliability-e2e.md`](design/reliability-e2e.md) — S6 response-loss/UNKNOWN/reconcile/recovery/replay 施工图；
21. [`design/legacy-removal.md`](design/legacy-removal.md) — S7 consumer switch、fallback kill、hidden-consumer 与删除 Gate；
22. [`migration/implementation-plan.md`](migration/implementation-plan.md) — zero-context 实施顺序、包边界与 Definition of Done；
23. [`migration/machine-contract-ledger.md`](migration/machine-contract-ledger.md) — C1～C8 依赖状态与 BLOCKED 边界；
24. [`migration/phase-acceptance.md`](migration/phase-acceptance.md) — S0～S7 唯一行为验收编号；
25. [`migration/acceptance-evidence.md`](migration/acceptance-evidence.md) — PASS/FAIL/BLOCKED 证据落盘规范；
26. [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) — legacy 抽取迁移；
27. [`migration/legacy-characterization.md`](migration/legacy-characterization.md) — S1 legacy 行为分类、unknown/observation/reset 差异与 hidden-consumer removal gate；
28. 根目录 [`AGENTS.md`](../AGENTS.md) — 修改规则。

跨仓完整端到端 simulation 流程以 `odango-chan/connectionagent/docs/simulation-end-to-end.md` 为 authority。

## 2. 当前文档结构

```text
README.md
AGENTS.md
docs/
├── README.md
├── DOCUMENTATION.md
├── WORK.md
├── architecture/
│   ├── ca-5gc-sim-architecture.md
│   └── domain-model.md
├── design/
│   ├── open5gs-alignment.md
│   ├── state-machine.md
│   ├── capabilities.md
│   ├── observations.md
│   ├── network-observation-and-service-fabric.md
│   ├── versioning-and-compatibility.md
│   ├── contract-gate.md
│   ├── owner-local-core.md
│   ├── process-and-bindings.md
│   ├── cross-repo-integration.md
│   ├── reliability-e2e.md
│   └── legacy-removal.md
├── decisions/
│   ├── ADR-0001-extract-5gc-reference-simulator.md
│   ├── ADR-0002-fact-owner-direct-observation.md
│   ├── ADR-0003-network-observation-via-service-fabric.md
│   ├── ADR-0004-one-process-one-world.md
│   └── ADR-0005-http-json-owner-api.md
└── migration/
    ├── implementation-plan.md
    ├── machine-contract-ledger.md
    ├── phase-acceptance.md
    ├── acceptance-evidence.md
    ├── legacy-characterization.md
    └── sandbox-simulator-extraction.md
```

## 3. Canonical Source Map

| 主题 | 唯一正文 | 状态 |
|---|---|---|
| 文档治理 | [`DOCUMENTATION.md`](DOCUMENTATION.md) | Accepted |
| 当前状态 | [`WORK.md`](WORK.md) | Accepted status source |
| 抽离 simulator | [`decisions/ADR-0001-extract-5gc-reference-simulator.md`](decisions/ADR-0001-extract-5gc-reference-simulator.md) | Accepted |
| 5GC fact-owner direct | [`decisions/ADR-0002-fact-owner-direct-observation.md`](decisions/ADR-0002-fact-owner-direct-observation.md) | Accepted |
| Simulation Network Observation 统一经 Fabric | [`decisions/ADR-0003-network-observation-via-service-fabric.md`](decisions/ADR-0003-network-observation-via-service-fabric.md) | Accepted |
| One process / one world | [`decisions/ADR-0004-one-process-one-world.md`](decisions/ADR-0004-one-process-one-world.md) | Accepted |
| HTTP/JSON owner API / no Agent-facing MCP | [`decisions/ADR-0005-http-json-owner-api.md`](decisions/ADR-0005-http-json-owner-api.md) | Accepted |
| 仓库定位/ownership | [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) | Accepted |
| 5GC domain model | [`architecture/domain-model.md`](architecture/domain-model.md) | Accepted / first-slice baseline; broader scope Proposed |
| Open5GS 对齐 | [`design/open5gs-alignment.md`](design/open5gs-alignment.md) | Accepted / source-reviewed first-slice baseline; broader parity deferred |
| 状态机 | [`design/state-machine.md`](design/state-machine.md) | Accepted / first-slice baseline; broader scope Proposed |
| C6 Operation semantics | [`design/capabilities.md`](design/capabilities.md) | Accepted design / execution status in WORK |
| C2 5GC fact/read semantics | [`design/observations.md`](design/observations.md) | Accepted design / execution status in WORK |
| Simulated protocol / Service Fabric | [`design/network-observation-and-service-fabric.md`](design/network-observation-and-service-fabric.md) | Accepted semantic baseline / execution status in WORK |
| Versioning / Compatibility | [`design/versioning-and-compatibility.md`](design/versioning-and-compatibility.md) | Accepted |
| S0 Contract Gate | [`design/contract-gate.md`](design/contract-gate.md) | Accepted design / execution status in WORK |
| S2 Owner-local Core | [`design/owner-local-core.md`](design/owner-local-core.md) | Accepted design / execution status in WORK |
| Process / Bindings | [`design/process-and-bindings.md`](design/process-and-bindings.md) | Accepted design / execution status in WORK |
| S3～S5 Cross-repo Integration | [`design/cross-repo-integration.md`](design/cross-repo-integration.md) | Accepted design / execution status in WORK + ledger |
| S6 Reliability E2E | [`design/reliability-e2e.md`](design/reliability-e2e.md) | Accepted design / execution status in WORK |
| S7 Legacy Removal | [`design/legacy-removal.md`](design/legacy-removal.md) | Accepted design / execution status in WORK |
| 实施顺序 / package map / DoR-DoD | [`migration/implementation-plan.md`](migration/implementation-plan.md) | Accepted |
| Machine contract 依赖台账 | [`migration/machine-contract-ledger.md`](migration/machine-contract-ledger.md) | Accepted status ledger |
| 行为验收编号 | [`migration/phase-acceptance.md`](migration/phase-acceptance.md) | Accepted |
| 验收证据规范 | [`migration/acceptance-evidence.md`](migration/acceptance-evidence.md) | Accepted |
| Sandbox 抽取迁移 | [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) | Accepted migration baseline / not executed |
| Legacy characterization | [`migration/legacy-characterization.md`](migration/legacy-characterization.md) | S1 VERIFIED / removal inventory feeds S7 |

一个主题只维护一份正文。

Machine schema 导航见根目录 `schemas/README.md`。C2/C6/process JSON Schema 与 owner HTTP OpenAPI 已落盘；字段/wire shape 以 schema 为 machine authority，route/status/body binding 以 OpenAPI 为 authority；语义解释仍回到对应 Accepted design。

## 4. 当前最短心智模型

```text
ca-5gc-sim
  = simulated 5GC domain state / NF behavior / 5GC fact source

ca-service-fabric
  = protocol-boundary mediation
  = Network Observation
  = network-fault enforcement
  = REAL_INLINE + SIMULATED acquisition

ca-sandbox
  = Environment generation / deterministic scheduler
  = Sandbox-owned Environment / control Source Facts

ca-lab
  = process / resource materialization

ca-benchmarks
  = Case / GroundTruth / FaultProfile authoring

ca-benchmark-engine
  = Intervention orchestration / Oracle / Validity / Verdict

ca-runtime
  = ProviderBinding / read binding / ObservationSource
  = Assurance / Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing MCP
```

### 5GC fact

```text
Runtime read-only Capability ─┐
                              ├─> ca-5gc-sim fact/read seam
Runtime ObservationSource ────┘
```

### Network Observation

```text
ca-5gc-sim simulated endpoint
  -> simulated protocol envelope
  -> Service Fabric SIMULATED
  -> FabricEvent / Network Observation
```

所以：

```text
ca-5gc-sim does not own Network Observation.
```

## 5. 最重要的 response-loss 语义

```text
SMF-sim -> PFCP Request -> Fabric -> UPF-sim
UPF-sim commits PFCP resource
UPF-sim -> PFCP Response -> Fabric --DROP-->
Runtime cannot know final result from response path alone
```

此时可以同时成立：

```text
Service Fabric:
  response dropped

ca-5gc-sim:
  PFCP resource exists

Runtime:
  OUTCOME_UNKNOWN until reconcile
```

旧 `UnknownDisposition / StateMutation / responseSuppressed` shortcut 不进入新长期 contract。

## 6. Open5GS baseline

当前 Accepted first-slice alignment baseline：

```text
open5gs/open5gs
main @ 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
2026-09-17
```

目标是 semantic/observable-view alignment，不复制 internal C struct。

## 7. 当前设计核心

```text
Registration RM state
Registration procedure phase
CM state
Security context
AMF session context
SMF session context
PFCP/N4 resource state
UP connection state
QoS flows
traffic/reachability
```

保持：

```text
AMF session != SMF session != PFCP resource != connectivity
known absent != known negative != unavailable
5GC domain fact != Network Observation
ToolResult != Predicate verdict
Runtime OUTCOME_UNKNOWN != simulator private truth unknown
```

## 8. 文档状态与实现状态

```text
Accepted ADR/governance
!= Proposed design accepted
!= machine contract ready
!= implementation complete
!= Sandbox migration complete
```

实际状态只看 [`WORK.md`](WORK.md)。

## 9. 修改规则

- 一个主题一份 canonical 正文；
- 同主题原地修改，通过 Git 查历史；
- 不建 `v2/final/latest/new` 平行文档；
- architecture 写 ownership，design 写具体语义，ADR 写原因，migration 写迁移；
- Service Fabric machine schema 不能在本仓复制成第二 authority；
- Open5GS internal struct 不是 public contract；
- 一次性讨论进入 Issue/PR/review/local scratch；跨多个 PR/Agent 的长期实施工作才进入 `docs/migration/` 或登记后的 `docs/work/<workstream>/`，结束后提炼并清理。


## GroundTruth terminology

```text
GroundTruth = Benchmark gold answer
simulator actual state = ca-5gc-sim Authoritative Source Fact
restricted evaluator view = evaluator-only Source Fact
```

跨仓定义以 `odango-chan/connectionagent/docs/benchmark-groundtruth-and-oracle.md` 为准。


## Zero-context developer handoff

当前已经补齐从设计到实施/验收的中间层：

```text
contract-gate.md
  -> 告诉开发者 S0 的 validator/fixture/digest/invariant Gate 具体怎么实现

owner-local-core.md
  -> 告诉开发者 S2 的 World/C2/C6/endpoint 第一行代码怎么写、怎么测

process-and-bindings.md
  -> 告诉开发者 core 写完后进程怎么启动、何时 READY、C2/C6 怎么跨进程接、在哪些 owner boundary 必须停

implementation-plan.md
  -> 告诉开发者按什么顺序写、代码放哪里、每一步交付什么

machine-contract-ledger.md
  -> 告诉开发者依赖谁、哪些可以继续、哪些必须 BLOCKED

phase-acceptance.md
  -> 告诉开发者每个阶段必须证明什么

acceptance-evidence.md
  -> 告诉开发者 PASS/FAIL/BLOCKED 要留下什么原始证据
```

因此当前建议不是“读完全部架构后自由实现”，而是严格按 S0→S7 推进。S0/S1 可以立即执行；S2 在 S0 PASS 后可实施；S3 及以后必须服从跨仓 machine-contract Gate。

对首个 N4/PFCP slice，当前**本仓 human-design/documentation blocker 已清零**。后续若停住，应只因为：实现尚未完成、验收尚未执行，或 C1/C3/C4/C5/C7/C8 等 owner machine contract 尚未 READY；不得再把 broader 5GC scope 的 Proposed 状态误判为首片开工 blocker。

## First implementation slice

首个冻结的跨仓实现基线位于：

~~~text
odango-chan/connectionagent/docs/simulation-n4-pfcp-vertical-slice.md
~~~

本仓按该基线实现 world/domain state、SMF/UPF endpoint behavior 与 fact/read seam；Network Observation、SimulatedProtocolEnvelope acquisition、boundary fault enforcement 不在本仓重新定义。


本仓实施入口：[`migration/implementation-plan.md`](migration/implementation-plan.md)。行为完成度只按 [`migration/phase-acceptance.md`](migration/phase-acceptance.md) 的 case 与 [`WORK.md`](WORK.md) 中实际 evidence 判断。
