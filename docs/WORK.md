# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v0.4  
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

第一轮设计正文已形成；本轮进一步修正了 5GC Observation ownership：**5GC domain facts 在目标架构中由真正 fact owner 直接提供给 Runtime，Sandbox 不再作为统一 5GC Observation relay。**

除治理规则与 Accepted ADR 外，领域设计仍为 `Proposed`，尚未进入代码迁移。

## 2. M0 — Documentation Governance

状态：`COMPLETE`

已冻结：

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

## 3. Accepted architectural decisions

已接受：

```text
docs/decisions/ADR-0001-extract-5gc-reference-simulator.md
docs/decisions/ADR-0002-fact-owner-direct-observation.md
```

冻结方向：

```text
ca-5gc-sim
  = independent deterministic 5GC reference simulator
  = simulated 5GC source-state/reference-behavior/fact owner

ca-sandbox
  = Environment lifecycle / fault orchestration /
    Sandbox-owned environment/fault facts / GroundTruth access / Control owner

ca-runtime
  = execution / ProviderBinding / Observation acquisition governance /
    Evidence / Assurance / Outcome / Reconcile / Tool eligibility authority

ca-mcp
  = single Agent-facing ConnectionAgent MCP surface
```

同时冻结：

```text
Environment Observation != Sandbox ownership label
Runtime read-only Capability and Assurance may share the same 5GC fact source
ToolResult != Predicate verdict
Sandbox 5GC Observation relay = migration-only target for removal
```

Sandbox MCP 继续是退役目标；新仓不会重建 Agent-facing MCP。

## 4. M1 — Repository Boundary

Canonical：

```text
docs/architecture/ca-5gc-sim-architecture.md
```

状态：`Proposed`

当前边界：

```text
5GC source state/reference behavior/facts -> ca-5gc-sim
Environment lifecycle/fault/control/evaluator access -> ca-sandbox
Runtime execution/assurance/observation governance -> ca-runtime
real 5GC integration/fact adapter -> ca-provider-5gc
network/protocol observation -> ca-service-fabric
```

关键变化：

```text
OLD target:
ca-5gc-sim -> Sandbox Observation -> Runtime

NEW target:
Runtime read-only Capability -> ca-5gc-sim fact/read seam
Runtime ObservationSource    -> ca-5gc-sim fact/read seam
```

评审重点：

```text
1. fact/read seam 的最小 stable machine contract
2. fault application seam 的 owner/transport
3. private simulator truth 与 evaluator GroundTruth 的最小 contract
4. world/source identity 与 revision/fence 怎么表达
```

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

已核对 Open5GS upstream：

```text
repository: open5gs/open5gs
branch: main
commit: 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
date: 2026-09-17
```

重点：

```text
AMF UE context + GMM FSM
registered/deregistered steady state vs transient auth/security/setup
CM connected/idle as separate dimension
SMF session FSM + PFCP/resource context
UP connection / DNN / S-NSSAI / PDU address / QoS as separate facts
/pdu-info pdu_state as derived view
```

目标仍是：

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
!= Runtime NormalizedObservation/Evidence
!= Runtime Predicate verdict

ToolResult
= Agent planning input
```

目标 read/assurance 结构：

```text
                         ca-5gc-sim fact/read seam
                            ▲          ▲
                            │          │
Runtime read-only Capability           Runtime ObservationSource
            │                          │
            ▼                          ▼
        ToolResult              NormalizedObservation/Evidence
            │                          │
            ▼                          ▼
          Agent                    Predicate
```

允许两条路径共用一次可信 source read，但不能合并 authority。

Read 语义需要明确区分：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNKNOWN / UNAVAILABLE
INVALID_QUERY
```

具体 wire schema / transport 尚未冻结。

## 8. Sandbox Observation 新边界

目标架构中 Sandbox 不再拥有“所有 Environment/业务 Observation”。

Sandbox 继续拥有自己 domain 的事实：

```text
Environment lifecycle/status
fault configuration/application
FaultReceipt
environment composition/control-related public facts
```

5GC domain facts：

```text
UE registration
PDU Session
SM/PFCP/QoS state
user-plane connectivity
```

在 simulation target 下由 `ca-5gc-sim` 提供；在 real_nf target 下由 `ca-provider-5gc -> modified Open5GS` 等真实 fact owner 提供。

因此：

```text
Environment Observation
!= Sandbox-owned Observation
```

它是事实类别，不是 repository ownership 标签。

## 9. M5 — Sandbox Simulator Migration

Canonical：

```text
docs/migration/sandbox-simulator-extraction.md
```

状态：`Proposed`

第一轮 ownership inventory：

```text
registration.go   -> 5GC semantics migrate/rewrite
simulation.go     -> mixed, split by ownership
observation.go    -> 5GC source reads migrate; 5GC Sandbox relay removed after cutover
groundtruth.go    -> evaluator access stays Sandbox, adapt to private simulator truth seam
environment.go    -> stays Sandbox
types.go          -> split by authority
mcp/              -> DO NOT MIGRATE; retired target
```

目标迁移顺序：

```text
Runtime Provider/read/ObservationSource switch
-> remove Sandbox 5GC Observation relay
```

不整体搬走当前 `simulator/` package，也不把 weather/file/group/Wi-Fi 等非 5GC workload 塞进新仓。

## 10. 当前需要评审的关键选择

进入代码前建议按顺序确认：

```text
A. Registration/Session/PFCP/Connectivity 多维 domain model
B. Open5GS alignment level
C. stable fact/read contract 的最小字段与 identity/revision
D. simulator mutation operation contract 的最小粒度
E. Sandbox fault -> simulator transition intervention seam
F. private oracle / GroundTruth seam
G. first implementation scope
```

不建议先冻结 Go struct；先接受语义，再设计 machine schema/type。

## 11. 当前禁止事项

在 Proposed 文档评审完成前，不做：

```text
直接复制 ca-sandbox/simulator 代码进新仓
把 Open5GS C struct 当 public schema
实现第二个 Agent-facing MCP
新增 Sandbox MCP 消费者
让 ca-5gc-sim 拥有 Runtime Outcome / Predicate verdict / Tool eligibility
继续把 Sandbox 定义成所有 5GC Observation 的长期中转 owner
把 legacy ToolRef 当成新 public API 名称直接冻结
为了兼容保留双份 mutable business truth
```

## 12. 当前验收判断

```text
Documentation governance         PASS
Extraction decision              ACCEPTED
Fact-owner Observation decision  ACCEPTED
Repository boundary design       PROPOSED / NOT FROZEN
5GC domain/state design          PROPOSED / NOT FROZEN
Open5GS alignment                PROPOSED / SOURCE-REVIEWED
Capability/Observation design    PROPOSED / NOT FROZEN
Migration design                 PROPOSED / NOT EXECUTED
Code / tests                     NOT STARTED
Sandbox migration                NOT STARTED
Open5GS real parity              NOT RUN
```

## 13. 下一步

下一步仍是文档评审：

```text
review M1-M5 Proposed docs
-> resolve semantic questions
-> selectively promote Accepted docs
-> design stable fact/read + operation machine contracts
-> only then start extraction implementation
```

任何后续实现都必须以 Accepted canonical design 和更新后的 WORK 为准。
