# ca-5gc-sim 文档入口

Status: Accepted  
Version: v0.3  
Date: 2026-09-17

本目录是 `ca-5gc-sim` 的唯一开发文档入口。

当前已经完成文档治理，并形成第一轮仓库边界、5GC domain model、Open5GS semantic alignment、状态机、Capability/Observation 和 Sandbox 抽取迁移设计。除治理规则与 ADR 外，这些领域设计当前仍为 `Proposed`，用于评审，不表示已经冻结实现。

## 1. 固定阅读顺序

开发、评审或让 Agent 修改本仓前，按以下顺序阅读：

1. [`WORK.md`](WORK.md) — 当前真实进度、已冻结事项、blocker 和下一步；
2. [`DOCUMENTATION.md`](DOCUMENTATION.md) — 文档治理、目录职责、唯一正文和清理规则；
3. [`decisions/ADR-0001-extract-5gc-reference-simulator.md`](decisions/ADR-0001-extract-5gc-reference-simulator.md) — 为什么从 Sandbox 抽离 5GC reference simulator；
4. [`decisions/ADR-0002-fact-owner-direct-observation.md`](decisions/ADR-0002-fact-owner-direct-observation.md) — 为什么 5GC Observation 改为 fact-owner direct；
5. [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) — 仓库定位、ownership、跨仓边界；
6. [`architecture/domain-model.md`](architecture/domain-model.md) — 5GC reference domain objects 与事实分层；
7. [`design/open5gs-alignment.md`](design/open5gs-alignment.md) — Open5GS baseline 与 semantic mapping；
8. [`design/state-machine.md`](design/state-machine.md) — 注册、会话、PFCP、QoS、Connectivity 状态机原则；
9. [`design/capabilities.md`](design/capabilities.md) — simulation operation、read-only Capability 与 fact-read 边界；
10. [`design/observations.md`](design/observations.md) — simulator fact source、Runtime ObservationSource、ToolResult/Evidence 边界；
11. [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) — 从 `ca-sandbox/simulator` 的抽取迁移方案；
12. 仓库根目录 [`AGENTS.md`](../AGENTS.md) — 实施与维护规则。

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
│   └── observations.md
├── decisions/
│   ├── ADR-0001-extract-5gc-reference-simulator.md
│   └── ADR-0002-fact-owner-direct-observation.md
└── migration/
    └── sandbox-simulator-extraction.md
```

`notes/`、`user-guide.md` 等只有真正需要时再创建，不做空占位。

## 3. Canonical Source Map

| 主题 | 唯一正文 | 状态 |
|---|---|---|
| 文档治理 | [`DOCUMENTATION.md`](DOCUMENTATION.md) | Accepted |
| 当前真实状态 / 下一步 | [`WORK.md`](WORK.md) | Accepted status source |
| 抽离 5GC simulator 的决策 | [`decisions/ADR-0001-extract-5gc-reference-simulator.md`](decisions/ADR-0001-extract-5gc-reference-simulator.md) | Accepted |
| 5GC fact-owner direct Observation | [`decisions/ADR-0002-fact-owner-direct-observation.md`](decisions/ADR-0002-fact-owner-direct-observation.md) | Accepted |
| 仓库定位、ownership、跨仓边界 | [`architecture/ca-5gc-sim-architecture.md`](architecture/ca-5gc-sim-architecture.md) | Proposed |
| 5GC domain objects / state relationships | [`architecture/domain-model.md`](architecture/domain-model.md) | Proposed |
| Open5GS 语义对齐与 baseline | [`design/open5gs-alignment.md`](design/open5gs-alignment.md) | Proposed |
| 模拟状态机与 transition semantics | [`design/state-machine.md`](design/state-machine.md) | Proposed |
| Simulation Capability semantics | [`design/capabilities.md`](design/capabilities.md) | Proposed |
| 5GC fact/read / Observation semantics | [`design/observations.md`](design/observations.md) | Proposed |
| 从 `ca-sandbox/simulator` 抽取迁移 | [`migration/sandbox-simulator-extraction.md`](migration/sandbox-simulator-extraction.md) | Proposed |

一个主题只维护上表对应的一份正文；其他文档只能引用。

## 4. 当前最短心智模型

```text
ca-5gc-sim
  = deterministic 5GC reference simulator
  = simulated 5GC source-state / fact owner
  = deterministic 5GC reference-behavior owner

ca-sandbox
  = Environment lifecycle / composition
  = fault orchestration / FaultReceipt
  = Sandbox-owned Environment/Fault facts
  = evaluator GroundTruth access/publication
  = Control

ca-runtime
  = Runtime Capability / ProviderBinding /
    ObservationSource governance / Evidence /
    Assurance / Outcome / Reconcile / Tool eligibility authority

ca-mcp
  = single Agent-facing ConnectionAgent MCP surface

ca-provider-5gc
  = real 5GC operation + fact-source adapter family
```

5GC fact consumption target：

```text
                         5GC fact owner
                    ca-5gc-sim / real Open5GS adapter
                         ▲          ▲
                         │          │
Runtime read-only Capability        Runtime ObservationSource
           │                        │
           ▼                        ▼
       ToolResult            NormalizedObservation / Evidence
           │                        │
           ▼                        ▼
         Agent                  Predicate
```

Sandbox 不再是 5GC domain Observation 的长期中转层。

## 5. Open5GS baseline

当前 Proposed alignment 使用：

```text
open5gs/open5gs
main @ 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
2026-09-17
```

重点核对 AMF GMM/UE context、SMF Session/PFCP context，以及 `/ue-info`、`/pdu-info` 的派生读取语义。具体见 [`design/open5gs-alignment.md`](design/open5gs-alignment.md)。

## 6. 当前设计核心

第一轮 Proposed 设计明确避免继续使用：

```text
Registered bool = registration whole truth
Session ACTIVE = PDU Session whole truth
```

而分开：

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

并保持：

```text
known absent != known negative != unknown/unavailable
ToolResult != Predicate verdict
ordinary Observation != GroundTruth
Environment Observation != Sandbox ownership label
Agent/runtime caller knowledge != simulator private truth
```

## 7. 文档状态与实现状态

```text
Accepted ADR/governance
!= Proposed domain design accepted
!= simulator implemented
!= Open5GS parity verified
!= Sandbox migration completed
```

实际进度只看 [`WORK.md`](WORK.md)。

## 8. 修改规则摘要

- 一个主题只保留一份 canonical 正文；
- 同主题原地修改，用 Git 查历史；
- 不建立 `v2/final/latest/new` 平行正文；
- architecture 写稳定边界，design 写具体契约，ADR 写原因，migration 写迁移；
- 跨仓 authority 只引用 owner contract，不复制成第二 authority；
- Open5GS 内部 struct 不是天然 public contract；
- 临时过程件进入 issue/PR 或 `docs/notes/`，结束后提炼并清理。

完整规则见 [`DOCUMENTATION.md`](DOCUMENTATION.md)。
