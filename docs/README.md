# ca-5gc-sim 文档入口

Status: Accepted  
Version: v0.7  
Date: 2026-09-18

本目录是 `ca-5gc-sim` 的唯一开发文档入口。当前仍处于文档设计阶段，尚未开始代码迁移。

## 1. 固定阅读顺序

1. [`WORK.md`](WORK.md) — 当前真实进度、已冻结事项和 blocker；
2. [`DOCUMENTATION.md`](DOCUMENTATION.md) — 文档治理与唯一正文规则；
3. [`decisions/ADR-0001-extract-5gc-reference-simulator.md`](decisions/ADR-0001-extract-5gc-reference-simulator.md) — 抽离 simulator；
4. [`decisions/ADR-0002-fact-owner-direct-observation.md`](decisions/ADR-0002-fact-owner-direct-observation.md) — 5GC fact-owner direct；
5. [`decisions/ADR-0003-network-observation-via-service-fabric.md`](decisions/ADR-0003-network-observation-via-service-fabric.md) — simulation Network Observation 统一经 Service Fabric；
6. [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) — 已接受的仓库边界；
7. [`architecture/domain-model.md`](architecture/domain-model.md) — 5GC domain model；
8. [`design/open5gs-alignment.md`](design/open5gs-alignment.md) — Open5GS semantic baseline；
9. [`design/state-machine.md`](design/state-machine.md) — 状态机；
10. [`design/observations.md`](design/observations.md) — C2 world / typed fact-read / Source Fact contract；
11. [`design/capabilities.md`](design/capabilities.md) — C6 operation / backend knowledge contract；
12. [`design/network-observation-and-service-fabric.md`](design/network-observation-and-service-fabric.md) — simulated protocol 与 Fabric 边界；
13. [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) — 抽取迁移；
14. 根目录 [`AGENTS.md`](../AGENTS.md) — 修改规则。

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
│   └── network-observation-and-service-fabric.md
├── decisions/
│   ├── ADR-0001-extract-5gc-reference-simulator.md
│   ├── ADR-0002-fact-owner-direct-observation.md
│   └── ADR-0003-network-observation-via-service-fabric.md
└── migration/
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
| 仓库定位/ownership | [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) | Accepted |
| 5GC domain model | [`architecture/domain-model.md`](architecture/domain-model.md) | Proposed |
| Open5GS 对齐 | [`design/open5gs-alignment.md`](design/open5gs-alignment.md) | Proposed / source-reviewed |
| 状态机 | [`design/state-machine.md`](design/state-machine.md) | Proposed; first N4/PFCP slice frozen |
| C6 Operation semantics | [`design/capabilities.md`](design/capabilities.md) | Accepted / canonical schema present; implementation open |
| C2 5GC fact/read semantics | [`design/observations.md`](design/observations.md) | Accepted / canonical schema present; implementation open |
| Simulated protocol / Service Fabric | [`design/network-observation-and-service-fabric.md`](design/network-observation-and-service-fabric.md) | Accepted / semantic baseline |
| Sandbox 抽取迁移 | [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) | Proposed |

一个主题只维护一份正文。

Machine schema 导航见根目录 `schemas/README.md`。字段/wire shape 以 schema 为 machine authority；语义解释仍回到对应 Accepted design。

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

当前 Proposed alignment：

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


## First implementation slice

首个冻结的跨仓实现基线位于：

~~~text
odango-chan/connectionagent/docs/simulation-n4-pfcp-vertical-slice.md
~~~

本仓按该基线实现 world/domain state、SMF/UPF endpoint behavior 与 fact/read seam；Network Observation、SimulatedProtocolEnvelope acquisition、boundary fault enforcement 不在本仓重新定义。
