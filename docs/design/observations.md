# Simulator Observation Semantics

Status: Proposed  
Version: v0.5  
Date: 2026-09-18

## 1. 目的

本文定义 `ca-5gc-sim` 的 5GC source facts、Runtime read-only Capability、Runtime Assurance、Service Fabric Network Observation 与离线评测保真的边界。

核心：

```text
ca-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation.
ca-runtime owns observation binding/acquisition governance and Predicate verdict.
ca-sandbox does not relay ordinary 5GC facts in the target architecture.
```

跨仓完整流程见 `odango-chan/connectionagent/docs/simulation-end-to-end.md`；轨迹/离线评测原则见 `odango-chan/connectionagent/docs/trajectory-and-offline-evaluation.md`。

## 2. 四层必须区分

```text
Layer 1 — 5GC Source Fact
  = simulator world 当前真实业务状态

Layer 2 — Network Observation
  = Service Fabric 对协议/网络边界的事实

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
evaluator-only Source Fact not leaked through ordinary reads
```

Transport 可以是 typed API / HTTP / gRPC 等，语义不随 transport 改变。

### 3.1 C2 world / fact-read 最小合同

首个 N4/PFCP slice 冻结以下 human semantics：

~~~text
worldRef
worldGeneration
worldRevision
factRef / materialRef
recordFamily / recordType
schema/profile identity
subject/query identity
resolution
value
correlationRefs
~~~

定义：

~~~text
worldRef
  = one materialized simulated 5GC world incarnation

worldGeneration
  = reset/recreate fence
  = Runtime/evaluator must reject stale material from another generation

worldRevision
  = monotonic ca-5gc-sim domain-state revision inside one generation
  = advances after committed mutable domain-state change
  != Fabric sequence
  != scheduler sequence
  != global trajectory order

factRef
  = reference to one concrete fact/read material
  = must be resolvable back to its world/generation/revision/type
~~~

Read resolution 至少：

~~~text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE
INVALID_QUERY
~~~

KNOWN_ABSENT 是“权威查询成功且目标不存在”，不是 404-style unknown。

对于同一次 read/material，Agent read-only Capability 与 Runtime Assurance 可以复用同一 source material，但必须保留相同 world/generation/revision/provenance；不能复制成 planning-only 中间记录；模型侧只引用/消费同一 owner-native source material。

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

## 6. Public facts vs evaluator-only Source Fact

```text
ordinary fact/read seam
  = Runtime read-only Capability / ordinary Assurance 可读取

evaluator-only Source Fact seam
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

evaluator-only Source Fact:
  exact commit disposition / hidden case truth when needed
```

普通 Runtime 不读取 evaluator-only Source Facts 来完成 reconcile。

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

例如 `PFCP request forwarded`、`PFCP response dropped`、`N11 request observed` 属于 Service Fabric。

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

## 12. Sandbox 与 intervention/fault owner 还提供什么事实

Sandbox 只拥有自己的 Environment/control Source Facts：

```text
Environment lifecycle/status
deterministic scheduler binding
environment composition facts
Sandbox-owned control facts
non-5GC workload facts that remain Sandbox-owned
```

Intervention / boundary fault 分属其他 owner：

```text
ca-benchmarks
  -> FaultProfile authoring

ca-benchmark-engine
  -> InterventionInstance / orchestration facts

ca-service-fabric
  -> ExecutableBoundaryLease / BoundaryFaultReceipt / Network Observation
```

Sandbox 不是普通 5GC Observation relay，也不是 protocol intervention relay。

当前 `:8789` 5GC refs/handlers 是 migration compatibility；Runtime 切换后删除。

## 13. Provenance / revision / freshness

Simulator fact/read seam 至少支持：

```text
source/world identity
world revision/fence
subject/query identity
fact family/type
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

## 15. 离线评测 / typed retention

离线评测需要 5GC domain 事实时，必须保存或冻结 `ca-5gc-sim` 的 **owner-native typed source material**，而不是只保留 Benchmark 的归一化值。

每个必要 source fact/read material 至少应可机械确定：

```text
sourceAuthority = ca-5gc-sim
recordFamily / recordType
schema/profile identity + version/digest
stable factRef / materialRef
worldRef + world revision/fence
subject/query identity
content digest when immutable material is retained
explicit causal/correlation refs
availability / retention state
```

例如 response-loss case，不应只保存：

```text
pfcpResourceExists = true
```

还应能够知道这是哪个 world/revision、哪个 subject/session/resource、哪类 source fact、由哪个 schema/profile 表达，以及如何与 Runtime invocation / protocol transaction 关联。

Benchmark 可以派生 `SemanticEvidenceRecord`：

```text
5GC typed fact
  -> evaluator semantic value
```

但必须保持：

```text
SemanticEvidence
  -> traceable to original ca-5gc-sim typed fact/material
```

如果 live simulator world 在 Environment reset 后会消失，evaluation/retention layer 可以冻结 immutable bytes/content-addressed snapshot；但必须保留原 sourceAuthority、type/schema/ref/world revision/digest。复制 material 不转移 5GC fact authority。

Evaluator-only Source Fact material 若进入 typed evidence closure，仍保持受限访问，不能因此进入 Agent/Runtime ordinary read path；GroundTruth 则来自 frozen Benchmark Case。

## 16. Real Open5GS mapping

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

目标是同 semantic expectation，不要求同 source API；离线材料必须保留实际 source implementation/provenance，不能假装 simulation fact 和 real Open5GS fact 是同一个物理类型。

## 17. GroundTruth / evaluator-only Source Fact

跨仓术语已冻结：

```text
GroundTruth
  = ca-benchmarks 定义的标准答案 / gold expected result

ca-5gc-sim
  = simulated 5GC Authoritative Source Fact owner
```

因此 simulator 的 hidden commit disposition、hidden fixture state、full world state 等不再称为 GroundTruth；如果只允许 Evaluator 读取，它们是：

```text
evaluator-only Source Fact
```

Benchmark Engine 可以把这些 Source Facts 接纳为 Evidence，再由 Oracle 与 Benchmark GroundTruth 比较。访问限制不会转移事实 ownership。

## 18. Migration consequence

Legacy `ca-sandbox/simulator/observation.go` 中：

```text
5GC fact read logic
  -> move/rewrite into ca-5gc-sim

Sandbox observation transport/provenance
  -> keep only for Sandbox-owned facts

Network-message/fault evidence
  -> target ca-service-fabric
```

不得把 legacy mixed Observation API 原样搬进新仓，也不得为了离线评测再建立一个 generic simulator trajectory/evidence API。

## 19. 当前 machine gaps

实现前仍需冻结：

```text
5GC fact/read typed schema/profile
stable fact/material refs
world/source revision/fence semantics
subject/query identity
immutable retention/materialization shape where needed
evaluator-only Source Fact material identity/access boundary
correlation to Runtime invocation and Fabric transaction refs
```

这些 machine contract 未完成前，不能宣称 simulator domain facts 已可无损用于任意离线评测。

## 20. 不变量

```text
ca-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation in simulation and real_nf.
Runtime may consume both fact classes but remains verdict authority.
Agent read and Assurance may share one ca-5gc-sim source read.
ToolResult is planning input, not Predicate verdict.
Sandbox is not a universal 5GC Observation relay.
Known absence is not source unavailability.
PDU session existence does not prove connectivity.
GroundTruth remains Benchmark-authored gold truth; evaluator-only Source Facts remain restricted.
Owner-native 5GC fact type/schema/world revision survives offline retention.
Derived SemanticEvidence never replaces the original typed 5GC source material.
No generic simulator trajectory/event intermediate layer is introduced for offline evaluation.
```


## 21. Secondary reviewability

5GC domain fact/read material 若用于人工/Judge LLM 二次判断，至少需要可机械恢复：

~~~text
factRef / materialRef
sourceAuthority
recordFamily / recordType
schema/profile identity + immutable version/digest
worldRef / worldGeneration / worldRevision
subject/query identity
resolution
typed value
transaction/invocation correlation
content digest when retained
summary/reasonText when useful
~~~

resolution 使用稳定机器语义：

~~~text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE
INVALID_QUERY
~~~

schema/profile 必须把这些值的正式含义写清。例如：

~~~text
KNOWN_ABSENT
  = authoritative query succeeded and proved the target does not exist

UNAVAILABLE
  = the source could not establish the requested fact
~~~

不能只靠自由 description 区分二者。

业务 value 保持 typed，例如 resourceCount 为 integer、session state 为 enum/code；不要为了 Judge LLM 阅读方便把所有业务值字符串化。

summary/reasonText 负责可读性，但事实是否成立仍由 typed value + source provenance 决定。
