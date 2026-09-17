# Simulator Observation Semantics

Status: Proposed  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的 source-state query、Runtime read-only Capability 与 Runtime Assurance Observation 的关系。

核心原则：

```text
ca-5gc-sim owns simulated 5GC source facts.
ca-runtime owns Observation binding/acquisition governance, normalization and Predicate verdict.
ca-sandbox does not relay 5GC domain Observation in the target architecture.
```

本仓需要提供稳定、确定的 5GC fact/read seam，但不建立 Agent-facing Tool authority、Runtime Predicate authority 或 Sandbox-style统一 Observation publication layer。

## 2. 三层必须区分

```text
Layer 1 — 5GC Source Fact
  = ca-5gc-sim 当前模拟世界里的真实业务状态

Layer 2 — Runtime Normalized Observation / Evidence
  = Runtime ObservationSource 从 fact owner 获取并归一化
  = 带 binding/provenance/freshness semantics

Layer 3 — Predicate Verdict
  = Runtime 基于 Evidence 得到 PASS / FAIL / UNKNOWN
```

保持：

```text
Source Fact != NormalizedObservation/Evidence != Predicate verdict
```

Agent read 还有第四种消费结果：

```text
ToolResult = planning input
```

ToolResult 可以和 Assurance 读取同一个 source fact，但它不是 Predicate verdict。

## 3. Fact/read seam 的定位

`ca-5gc-sim` 应提供稳定的 source-query/read-model seam，使 Runtime-side integration 可以查询：

```text
UE identity/context summary
registration state
security-context summary
AMF session context
SMF/PDU Session context
PFCP/resource summary
QoS flows
user-plane reachability
```

Fact/read seam：

```text
must be read-only
must not mutate simulation state
must return deterministic result for a fixed world revision
must distinguish known absence from unavailable/unknown query state
must expose enough source identity/revision material for trusted binding/provenance
must not expose evaluator-only hidden disposition through ordinary reads
```

它可以是 typed Go API、HTTP/gRPC 或其他稳定接口；transport 不改变事实语义。

## 4. Agent read 与 Assurance 共用底层 fact source

目标结构：

```text
                         ca-5gc-sim
                      stable fact/read seam
                         ▲         ▲
                         │         │
        Runtime read-only Capability     Runtime ObservationSource
                         │         │
                         ▼         ▼
                     ToolResult    NormalizedObservation/Evidence
                         │         │
                         ▼         ▼
                       Agent     Predicate
```

允许 Runtime 在机械满足以下条件时复用同一次 source read：

```text
same fact/query semantic
same environment/world/subject/parameters
same binding/source identity
valid provenance
required freshness satisfied
consumer policy permits reuse
```

但必须保持：

```text
ToolResult
  = Agent planning input

NormalizedObservation/Evidence
  = Runtime assurance input

Predicate result
  = assurance verdict authority
```

## 5. Tool 不是 Observation authority

“Agent 通过对应 read-only Tool 获取状态”不意味着 Tool 自己成为事实 owner。

正确关系：

```text
read-only Capability / Tool
  = 业务语义入口

ca-5gc-sim fact/read seam
  = simulated 5GC fact authority

Runtime ObservationSource
  = trusted acquisition/normalization governance
```

因此不要建立：

```text
Tool-owned mutable state
ToolResult -> automatically trusted Predicate PASS
one Observation backend per Tool
```

## 6. Public source view 与 private truth

需要区分两个读取层次：

```text
Public/reference fact view
  = 可支撑 Runtime read-only Capability 和普通 Assurance 的业务事实

Private simulator truth
  = evaluator-only hidden disposition / internal truth
```

例如 response-loss case：

```text
Private truth:
  PFCP establishment committed = true

Ordinary trusted fact:
  PFCP resource currently exists = true

Agent-visible read-only Tool:
  may expose only PDU/session/connectivity business facts

GroundTruth:
  may additionally expose exact injected disposition to evaluator
```

不得因为 simulator 内部知道 truth，就把 evaluator-only 事实升级成普通 Runtime Observation。

## 7. Registration fact view

建议稳定业务视图概念上包含：

```text
subjectKnown
registrationManagementState
registrationProcedurePhase     # only where useful
cmState
securityContextSummary
contextConsistencySummary      # derived, if retained
```

`registered` 若保留，应只是：

```text
registrationManagementState == REGISTERED
```

的派生便利字段，而不是第二个 mutable truth。

### 7.1 Known deregistered vs unknown subject

必须保持：

```text
known UE + RM=DEREGISTERED
!= unknown UE / no such subject
```

## 8. PDU Session fact view

建议：

```text
subjectKnown
sessionExists
supi
pduSessionId
smLifecycle
upConnectionState
dnn
sNssai
pduAddressSummary
pfcpResourceSummary where authorized
qosFlows
```

`established` 若保留，只能是明确规则的派生结果。

### 8.1 Known absent session

查询一个已知 UE 的合法 PSI，但 session 不存在时：

```text
query evaluated successfully
sessionExists = false
```

不应与：

```text
source unavailable
invalid subject
malformed query
```

统一成 `NOT_FOUND`。

## 9. Connectivity fact view

Connectivity 是独立事实，例如：

```text
REACHABLE
UNREACHABLE
```

以及 acquisition/query 层面的：

```text
UNKNOWN / NOT_OBSERVABLE
```

保持：

```text
PDU session exists
!= user-plane reachable
```

Connectivity 不从单一 `SmSessionContext exists` 自动推导。

## 10. Sandbox 仍然提供什么 Observation

Sandbox 只继续拥有它自己 domain 的事实，例如：

```text
Environment lifecycle/status
fault configuration/application state
FaultReceipt
environment composition facts
host-only control state where public observation is appropriate
```

Sandbox 不再作为以下 5GC domain facts 的目标中转层：

```text
ue.registration.*
pdu.session.*
user-plane connectivity
SM/PFCP/QoS source state
```

这些事实在 simulation target 下来自 `ca-5gc-sim`，在 real target 下来自 `ca-provider-5gc -> modified Open5GS` 等真正事实 owner。

因此：

```text
Environment Observation class
!= Sandbox owns every environment/business fact
```

Observation class 描述事实语义；fact owner 由具体 source binding 决定。

## 11. Network Observation 不属于本仓

`ca-service-fabric` 继续拥有 Network Observation，例如：

```text
PFCP request forwarded
PFCP response dropped on wire
N11 HTTP request observed
```

而：

```text
PFCP resource currently exists in simulated world
PDU Session current SM state
user-plane reachability
```

属于 simulator 5GC domain facts。

两类事实可由 Runtime 同时关联，但不能互相替代。

## 12. Provenance 与 freshness

`ca-5gc-sim` 的稳定 fact/read seam 应至少能提供或支持机械关联：

```text
source/world identity
world revision/fence where needed
subject/query identity
fact value
```

Runtime ObservationSource 负责补充并治理：

```text
binding identity
acquiredAt / observedAt semantics
normalization
provenance validation
freshness policy
cache/reuse policy
```

因此 simulator 不拥有 Runtime freshness 判定。

## 13. GroundTruth

GroundTruth 的 evaluator-only access policy 不属于普通 fact/read seam。

Simulator 可以提供 private deterministic oracle primitives，例如：

```text
pending mutation committed disposition
hidden fault state
exact internal world truth needed for evaluator comparison
```

但这些接口必须明确 trusted/private，并且：

```text
not ordinary Runtime Observation
not Agent Tool
not Console public truth
```

Sandbox/Benchmark evaluator 可以消费 private oracle seam，但是否通过统一 Sandbox GroundTruth API 对外发布由 evaluation owner 决定。

## 14. Real Open5GS mapping

真实 modified Open5GS 侧通过 `ca-provider-5gc` 等 adapter 使用：

```text
AMF /ue-info
SMF /pdu-info
modified Open5GS inspection APIs
active probes
Service Fabric network facts where applicable
```

组合出与 simulator 对齐的 semantic facts。

关键目标：

```text
same semantic fact / Observation expectation
!= same source API
```

例如 `ue.registration` 在 simulation target 来自 `ca-5gc-sim`；在 real_nf target 来自 Open5GS AMF adapter。Runtime Predicate 与 Agent-facing read-only Capability 不应因此改语义。

## 15. Migration consequence

当前 `ca-sandbox/simulator/observation.go` 中混合了：

```text
5GC source-state read logic
Sandbox Observation transport/provenance
non-5GC source reads
```

迁移时应拆成：

```text
5GC source reads
  -> ca-5gc-sim stable fact/read seam

Sandbox environment/fault facts
  -> ca-sandbox observation surface as needed

Runtime 5GC ObservationSource
  -> direct binding to ca-5gc-sim fact seam
```

旧的 `ca-5gc-sim -> Sandbox Observation relay -> Runtime` 路径只作为迁移兼容，不作为目标架构。

## 16. 不变量

```text
ca-5gc-sim owns simulated 5GC source facts.
Runtime may consume the same fact source from read-only Capability and Assurance paths.
ToolResult is planning input; Predicate verdict remains Runtime authority.
Sandbox does not relay 5GC domain Observation in the target architecture.
Sandbox still owns environment/fault facts and evaluator/control concerns.
Known absent, known negative and unknown/unavailable remain distinct.
PDU session existence does not prove connectivity.
Network Observation and 5GC domain Observation remain separate fact classes.
GroundTruth-only facts never become Agent-visible reads by convenience.
Freshness/provenance validation remains governed by Runtime ObservationSource.
