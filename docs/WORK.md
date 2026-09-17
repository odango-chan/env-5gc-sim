# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v0.2  
Date: 2026-09-17

`WORK.md` 是本仓当前真实进度、readiness、blocker 和下一步的唯一人类可读来源。

## 1. 当前阶段

```text
M0 Documentation Governance        COMPLETE
M1 Repository Boundary             PROPOSED / REVIEW REQUIRED
M2 5GC Domain Model                PROPOSED / REVIEW REQUIRED
M3 Open5GS Semantic Alignment      PROPOSED / REVIEW REQUIRED
M4 Capability / Observation Design PROPOSED / REVIEW REQUIRED
M5 Sandbox Simulator Migration     PROPOSED / REVIEW REQUIRED
Implementation                     NOT STARTED
```

第一轮设计正文已形成，但除治理规则与抽仓 ADR 外，领域设计仍为 `Proposed`。当前应该先评审/修订这些语义，再决定哪些文档升为 `Accepted`，**尚未进入代码迁移**。

## 2. M0 — Documentation Governance

状态：`COMPLETE`

已建立：

```text
README.md
AGENTS.md
docs/README.md
docs/DOCUMENTATION.md
docs/WORK.md
```

已冻结治理规则：

```text
one topic -> one canonical source
README = navigation only
architecture != design != migration != current status
Accepted design != implementation complete
WORK = current implementation-status authority
Git history replaces v2/final/latest copies
cross-repo authority is referenced, not duplicated
Open5GS internal structs are not automatically ca-5gc-sim contracts
```

## 3. Accepted architectural decision

已接受：

```text
docs/decisions/ADR-0001-extract-5gc-reference-simulator.md
```

冻结：

```text
ca-5gc-sim
  = independent deterministic 5GC reference simulator
  = simulated 5GC source-state/reference-behavior owner

ca-sandbox
  = Environment lifecycle / fault orchestration /
    Environment Observation publication / GroundTruth / Control owner

ca-runtime
  = execution / ProviderBinding / Assurance / Outcome /
    Reconcile / Tool eligibility authority

ca-mcp
  = single Agent-facing ConnectionAgent MCP surface
```

Sandbox MCP 继续是退役目标；新仓不会重建 Agent-facing MCP。

## 4. M1 — Repository Boundary

Canonical：

```text
docs/architecture/ca-5gc-sim-architecture.md
```

状态：`Proposed`

第一版已经明确：

```text
5GC source state/reference behavior -> ca-5gc-sim
Environment lifecycle/fault/publication -> ca-sandbox
Runtime execution/assurance -> ca-runtime
real 5GC integration -> ca-provider-5gc
network/protocol observation -> ca-service-fabric
```

评审重点：

```text
1. simulator source-query seam 是否应该直接被 Runtime Adapter 消费，还是始终经 Sandbox business façade
2. fault application seam 的 owner/transport 具体怎么落
3. private simulator truth 与 Sandbox GroundTruth 的最小 contract
```

这些问题不影响抽仓 decision，但影响后续 public API 设计。

## 5. M2 — 5GC Domain Model

Canonical：

```text
docs/architecture/domain-model.md
docs/design/state-machine.md
```

状态：`Proposed`

第一版已经从旧模型：

```text
Registered bool
Session ACTIVE
FiveQi pointer
Connectivity string
```

升级为多维 source facts：

```text
AMF UE Context
  - registration RM state
  - procedure phase
  - CM state
  - security context
  - AMF session refs/context

SMF
  - UE context
  - SM Session context
  - DNN / S-NSSAI / PDU address
  - UP connection state
  - QoS flows

User-plane/PFCP
  - PFCP resource state
  - N3/resource summary where modeled
  - traffic/reachability
```

核心不变量：

```text
AMF session != SMF session != PFCP resource != connectivity
known absent != known negative != unknown
one mutable fact -> one authoritative source location
derived view != second mutable truth
```

## 6. M3 — Open5GS Semantic Alignment

Canonical：

```text
docs/design/open5gs-alignment.md
```

状态：`Proposed`

本轮已实际核对 Open5GS upstream：

```text
repository: open5gs/open5gs
branch: main
commit: 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
date: 2026-09-17
```

重点源文件：

```text
src/amf/context.h
src/amf/gmm-sm.c
src/amf/ue-info.c
src/smf/context.h
src/smf/gsm-sm.c
src/smf/pdu-info.c
```

当前确认的关键语义：

```text
Open5GS AMF has UE context + GMM FSM
registered/deregistered steady state is separate from transient auth/security/setup states
CM connected/idle is a separate dimension
SMF session has its own FSM and embedded PFCP/resource context
UP connection state / DNN / S-NSSAI / PDU address / QoS flow are separate facts
/pdu-info pdu_state is a derived view, not a single source field
```

因此本仓目标是：

```text
semantic alignment + observable-view alignment
NOT internal-struct mirroring
```

## 7. M4 — Capability / Observation Design

Canonical：

```text
docs/design/capabilities.md
docs/design/observations.md
```

状态：`Proposed`

已明确：

```text
simulation operation
!= Runtime Capability authority

simulator source fact
!= Sandbox Environment Observation publication
!= Runtime Predicate verdict
```

正常 Agent 路径仍是：

```text
Agent -> ca-mcp -> RuntimeHost -> ca-runtime
      -> Runtime-side Provider/Observation integration
      -> ca-5gc-sim / ca-sandbox source surface
```

Read 语义需要明确区分：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNKNOWN / UNAVAILABLE
```

当前不冻结具体 wire schema 或 API transport。

## 8. M5 — Sandbox Simulator Migration

Canonical：

```text
docs/migration/sandbox-simulator-extraction.md
```

状态：`Proposed`

已完成第一轮 ownership inventory：

```text
registration.go   -> 5GC semantics migrate/rewrite
simulation.go     -> mixed, split by ownership
observation.go    -> 5GC source query migrates; Observation publication stays Sandbox
groundtruth.go    -> stays Sandbox, adapt to private simulator truth seam
environment.go    -> stays Sandbox
types.go          -> split by authority
mcp/              -> DO NOT MIGRATE; retired target
```

明确不整体搬走当前 `simulator/` package，也不把 weather/file/group/Wi-Fi 等非 5GC workload 因为共用 `Run` 就塞进新仓。

## 9. 当前需要评审的关键选择

进入代码前建议按顺序确认：

```text
A. 仓库边界与 source-state / Observation publication 分工
B. Registration/Session/PFCP/Connectivity 多维 domain model
C. Open5GS alignment level
D. simulator public read/operation contract 的最小粒度
E. Sandbox fault -> simulator transition intervention seam
F. first implementation scope
```

尤其不建议现在先冻结 Go struct；先接受语义，再设计 machine schema/type。

## 10. 当前禁止事项

在 Proposed 文档评审完成前，不做：

```text
直接复制 ca-sandbox/simulator 代码进新仓
把 Open5GS C struct 当 public schema
实现第二个 Agent-facing MCP
新增 Sandbox MCP 消费者
让 ca-5gc-sim 拥有 Runtime Outcome / Predicate verdict / Tool eligibility
把 Sandbox Observation/GroundTruth authority搬进 simulator
把 legacy ToolRef 当成新 public API 名称直接冻结
为了兼容保留双份 mutable business truth
```

## 11. 当前验收判断

```text
Documentation governance         PASS
Extraction decision              ACCEPTED
Repository boundary design       PROPOSED / NOT FROZEN
5GC domain/state design          PROPOSED / NOT FROZEN
Open5GS alignment                PROPOSED / SOURCE-REVIEWED
Capability/Observation design    PROPOSED / NOT FROZEN
Migration design                 PROPOSED / NOT EXECUTED
Code / tests                     NOT STARTED
Sandbox migration                NOT STARTED
Open5GS real parity              NOT RUN
```

## 12. 下一步

下一步仍是**文档评审，不是编码**：

```text
review M1-M5 Proposed docs
-> resolve semantic questions
-> promote accepted docs selectively
-> then design machine/public contracts
-> only then start extraction implementation
```

任何后续实现都必须以 Accepted canonical design 和更新后的 WORK 为准。
