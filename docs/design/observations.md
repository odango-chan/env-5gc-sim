# Simulator Observation Semantics

Status: Proposed  
Version: v0.3  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的 5GC source facts、Runtime read-only Capability、Runtime Assurance 与 Service Fabric Network Observation 的边界。

核心：

```text
ca-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation.
ca-runtime owns observation binding/acquisition governance and Predicate verdict.
ca-sandbox does not relay ordinary 5GC facts in the target architecture.
```

跨仓完整流程见 `odango-chan/connectionagent/docs/simulation-end-to-end.md`。

## 2. 四层必须区分

```text
Layer 1 — 5GC Source Fact
  = simulator world 当前真实业务状态

Layer 2 — Network Observation
  = Service Fabric 对协议/网络边界的事实投影

Layer 3 — Runtime NormalizedObservation / Evidence
  = Runtime 从 admitted fact source 获取并归一化

Layer 4 — Predicate Verdict
  = Runtime 得出 PASS / FAIL / UNKNOWN
```

Agent 还有：

```text
ToolResult = planning input
```

保持：

```text
Source Fact != Network Observation
Source Fact != Runtime Evidence
ToolResult != Predicate verdict
Network Observation != business-state verdict
```

## 3. 5GC fact/read seam

`ca-5gc-sim` 应稳定读取：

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

要求：

```text
read-only
no hidden mutation
deterministic for fixed world revision
known absence != unavailable
source/world identity + revision/fence available
private evaluator truth not leaked through ordinary reads
```

Transport 可以是 typed API / HTTP / gRPC 等，语义不随 transport 改变。

## 4. Agent read 与 Assurance 共用 domain fact source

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

允许 Runtime 在机械满足以下条件时复用同一次 read：

```text
same semantic
same environment/world/subject/parameters
same binding/source identity
compatible world revision
valid provenance
freshness requirement satisfied
policy permits reuse
```

## 5. Tool 不拥有事实

```text
Runtime read-only Capability / Tool
  = Agent-facing governed semantic entry

ca-5gc-sim
  = simulated 5GC business fact authority

Runtime ObservationSource
  = trusted acquisition/normalization governance
```

不要建立 Tool-local shadow state 或“ToolResult 自动 PASS”。

## 6. Public facts vs private evaluator truth

```text
ordinary fact/read seam
  = Runtime read-only Capability / ordinary Assurance 可读取

private oracle seam
  = evaluator-only hidden truth
```

例如 response-loss：

```text
ordinary domain fact:
  PFCP resource exists

Network Observation:
  response dropped

Runtime:
  OUTCOME_UNKNOWN until reconciled

private evaluator truth:
  exact commit disposition / hidden case truth when needed
```

普通 Runtime 不读取 private oracle 来完成 reconcile。

## 7. Registration fact view

建议：

```text
subjectKnown
registrationManagementState
registrationProcedurePhase when useful
cmState
securityContextSummary
contextConsistencySummary if retained as derived view
```

`registered` 只能是：

```text
registrationManagementState == REGISTERED
```

的派生字段，不是第二个 mutable truth。

保持：

```text
known UE + DEREGISTERED
!= unknown UE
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
pfcpResourceSummary where admitted
qosFlows
```

`established` 若存在只允许派生。

已知 UE 的合法 PSI 不存在：

```text
query = successfully evaluated
sessionExists = false
```

不能返回和 source unavailable 相同的 `NOT_FOUND` 语义。

## 9. Connectivity fact view

Connectivity 是独立事实：

```text
REACHABLE
UNREACHABLE
```

acquisition/query 层还能是：

```text
UNKNOWN / NOT_OBSERVABLE
```

必须保持：

```text
PDU Session exists
!= user-plane reachable
```

active probe 若产生真实 simulated traffic，其网络部分进入 Service Fabric；纯 inspect 只读 domain state。

## 10. Network Observation

Network Observation 不属于本仓。

Simulation 中：

```text
ca-5gc-sim endpoint
  -> simulated protocol message/envelope
  -> ca-service-fabric SIMULATED acquisition
  -> FabricEvent / Network Observation
```

例如：

```text
PFCP request forwarded
PFCP response dropped
N11 request observed
```

这些属于 Service Fabric。

而：

```text
PFCP resource exists
SM Session current state
UE registration state
user-plane reachability
```

属于 `ca-5gc-sim` domain facts。

详细见 `network-observation-and-service-fabric.md` 与 ADR-0003。

## 11. Domain fact 与 Network Observation 可以组合

Runtime Predicate/Recovery 可以同时使用：

```text
Network:
  PFCP request forwarded
  PFCP response dropped

Domain:
  PFCP resource exists
```

但 source authority 不改变。

Service Fabric 不能从 `response forwarded` 推导 Session ACTIVE；`ca-5gc-sim` 也不能从自己的 domain state 伪造“response observed on network”。

## 12. Sandbox 还提供什么 Observation

Sandbox 只拥有自己的 domain facts：

```text
Environment lifecycle/status
fault policy/application status
FaultReceipt / lease state where Sandbox owns it
environment composition facts
non-5GC workload facts that remain Sandbox-owned
```

Sandbox 不是普通 5GC Observation relay。

当前 `:8789` 5GC refs/handlers 是 migration compatibility；Runtime 切换后删除。

## 13. Provenance / revision / freshness

Simulator fact/read seam 至少支持：

```text
source/world identity
world revision/fence
subject/query identity
fact value
```

Runtime ObservationSource 管理：

```text
binding identity
source identity validation
normalization
acquiredAt/observedAt
freshness
cache/reuse
Evidence refs
```

Network Observation 则保留 Service Fabric 自己的 owner sequence、message refs、acquisition mode 和 correlation provenance。

## 14. Missing / absent / invalid

必须区分：

```text
KNOWN_ABSENT
KNOWN_NEGATIVE
UNKNOWN / UNAVAILABLE
INVALID_QUERY
```

普通 Assurance 中 source unavailable/stale/invalid 通常进入 Runtime `UNKNOWN`，而不是 adapter 自己形成 PASS/FAIL。

## 15. Real Open5GS mapping

Real NF 侧：

```text
5GC domain facts
  -> ca-provider-5gc -> modified Open5GS inspection/probe

Network Observation
  -> Service Fabric REAL_INLINE
```

Simulation：

```text
5GC domain facts
  -> ca-5gc-sim

Network Observation
  -> Service Fabric SIMULATED
```

目标是同 semantic expectation，不要求同 source API。

## 16. GroundTruth

Private evaluator truth 可以包括：

```text
exact internal commit disposition
hidden fixture state
oracle-only world state
```

它不进入普通 Agent/Runtime path。

Sandbox/Benchmark evaluator 如何发布/访问 GroundTruth 由 evaluation owner 决定。

## 17. Migration consequence

Legacy `ca-sandbox/simulator/observation.go` 中：

```text
5GC fact read logic
  -> move/rewrite into ca-5gc-sim

Sandbox observation transport/provenance
  -> keep only for Sandbox-owned facts

Network-message/fault evidence
  -> target ca-service-fabric
```

不得把 legacy mixed Observation API 原样搬进新仓。

## 18. 不变量

```text
ca-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation in simulation and real_nf.
Runtime may consume both fact classes but remains verdict authority.
Agent read and Assurance may share one ca-5gc-sim source read.
ToolResult is planning input, not Predicate verdict.
Sandbox is not a universal 5GC Observation relay.
Known absence is not source unavailability.
PDU session existence does not prove connectivity.
GroundTruth remains evaluator-only.
