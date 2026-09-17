# Simulator Observation Semantics

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的 source-state query 与 ConnectionAgent Environment Observation 的边界。

核心原则：

```text
ca-5gc-sim owns simulated 5GC source facts.
ca-sandbox owns Environment Observation publication/trust surface.
ca-runtime owns Observation acquisition governance and Predicate verdict.
```

因此本仓需要稳定、可确定地读取自身 domain state，但不建立第二套 Sandbox Observation API、GroundTruth API 或 Runtime Predicate authority。

## 2. 三层必须区分

```text
Layer 1 — Simulator Source Fact
  = ca-5gc-sim 当前受控世界里的事实

Layer 2 — Environment Observation
  = ca-sandbox 对 source fact 的受信发布
  = 带 environment/provenance/freshness/access semantics

Layer 3 — Runtime Evidence / Predicate Verdict
  = ca-runtime 消费 Observation 后形成 Evidence
  = PASS / FAIL / UNKNOWN
```

保持：

```text
Source Fact != Observation publication != Predicate verdict
```

## 3. Source query 的定位

`ca-5gc-sim` 应提供稳定的 source-query/read-model seam，使 Sandbox/Runtime-side integration 可以查询：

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

Source query：

```text
must be read-only
must not mutate simulation state
must return deterministic result for a fixed world state
must distinguish known absence from unavailable/unknown query state
must not expose evaluator-only hidden fault disposition unless using a private trusted interface
```

## 4. Public source view 与 private truth

需要区分两个读取层次：

```text
Public/reference read model
  = 可以支撑 Runtime read-only Capability / Environment Observation 的业务事实

Private simulator truth
  = 用于 Sandbox GroundTruth/evaluator 的隐藏 disposition / internal state
```

例如 response-loss case：

```text
Private truth:
  PFCP establishment committed = true

Public Runtime-facing read, if allowed:
  PFCP resource currently exists = true

Agent-visible read-only Tool:
  may expose only PDU/session/connectivity business facts

GroundTruth:
  may additionally expose exact injected disposition to evaluator
```

不得因为 simulator 内部知道 truth，就把 evaluator-only事实自动变成普通 Observation。

## 5. Registration source view

建议稳定业务视图概念上包含：

```text
subjectKnown
registrationManagementState
registrationProcedurePhase     # 只有需要暴露时
cmState
securityContextSummary
contextConsistencySummary      # derived, if retained as public semantic
```

其中：

```text
registered
```

若保留，应是：

```text
registrationManagementState == REGISTERED
```

的派生便利字段，而不是第二个 mutable truth。

### 5.1 Known deregistered vs unknown subject

必须保持：

```text
known UE + RM=DEREGISTERED
!= unknown UE / no such subject
```

这修正当前 legacy simulator 依赖 `seedUnregisteredUE` + absent map entry 才能区分的隐式语义，使新模型从 contract 层明确表达这种差异。

## 6. PDU Session source view

建议：

```text
subjectKnown
sessionExists
supi
pduSessionId
smLifecycle
upConnectionState
DNN
S-NSSAI
PDU address summary
PFCP/resource summary where authorized
QoS flows
```

`established` 若保留为便利字段，只能是明确规则的派生结果。

例如：

```text
established = derive(smLifecycle, required resource criteria)
```

不能独立可变。

### 6.1 Known absent session

查询一个已知 UE 的合法 PSI，但该 session 不存在时：

```text
query status = successfully evaluated
sessionExists = false
```

不应和：

```text
source unavailable
invalid subject
malformed query
```

统一成 `NOT_FOUND`。

这也是当前 `pdu.session.snapshot` 的 `NOT_FOUND + exists:false` 混合语义需要在迁移时修正的地方。

## 7. Connectivity source view

Connectivity 是独立事实：

```text
REACHABLE
UNREACHABLE
```

以及 query/acquisition 层面的：

```text
UNKNOWN / NOT_OBSERVABLE
```

必须保持：

```text
PDU session exists
!= user-plane reachable
```

因此 `ConnectivityView` 不直接从 `SmSessionContext exists` 派生。

如果 simulator 用 deterministic rules 判断 reachability，应记录其源输入，例如：

```text
PFCP/N3 resources
explicit traffic gate/fault state
simulated probe result
```

但不要求全部作为 Agent-visible字段暴露。

## 8. Network Observation 不属于本仓

`ca-5gc-sim` 模拟的是受控 5GC domain state，不拥有 Service Fabric 的 Network Observation authority。

例如：

```text
PFCP request forwarded
PFCP response dropped on wire
N11 HTTP request seen
```

属于：

```text
ca-service-fabric Network Observation
```

而：

```text
PFCP session resource currently exists in simulated world
PDU Session current SM state
user-plane reachability
```

属于 simulator-backed Environment facts。

两类事实可以在 Benchmark/Runtime 中关联，但不能合并成一份 truth。

## 9. Sandbox Environment Observation mapping

目标链路：

```text
ca-5gc-sim source query
        ↓
ca-sandbox Observation adapter/surface
        ↓ add
   environmentRef
   observationRef
   observedAt
   source/provenance
   runtimeRunId / invocation correlation where applicable
        ↓
Runtime ObservationSource
```

Sandbox 可以继续保留 ConnectionAgent 现有 Observation refs，例如：

```text
ue.registration.snapshot
pdu.session.snapshot
user.plane.connectivity.snapshot
```

但其 value schema 可以在迁移时升级以映射新的 domain model；任何 breaking contract 必须由对应 owner 文档/schema治理。

`ca-5gc-sim` 不需要自己复制这些 Sandbox transport/provenance 字段。

## 10. Agent read-only Capability

Agent 仍然通过：

```text
Agent
  -> ca-mcp
  -> Runtime read-only Capability
  -> Runtime governed source/Observation read path
```

模型不会直接看到：

```text
ca-5gc-sim internal query API
Sandbox raw Observation API
private GroundTruth
```

Runtime read-only Capability 可以读取与 Predicate 相同的底层 source facts，但返回的是 planning fact，而不是 Runtime assurance verdict。

## 11. Freshness

Simulator source fact 的世界状态是确定性的；`observedAt` / freshness 属于 Observation acquisition/publication 层。

因此：

```text
ca-5gc-sim source query
  -> reads current simulator revision/state

Sandbox Observation
  -> stamps acquisition time/provenance

Runtime
  -> applies Predicate freshness policy
```

若后续需要 stable simulator revision，可在 source query contract 中加入 world revision/fence，但不把 wall-clock freshness authority移入 simulator。

## 12. GroundTruth

GroundTruth 继续由 Sandbox/evaluator-only access control 管理。

Simulator 可以提供 private deterministic truth primitives，例如：

```text
pending mutation committed disposition
hidden fault state
exact world state needed for oracle comparison
```

但接口必须明确标注 private/trusted，并且：

```text
not Runtime ordinary Observation
not Agent Tool
not Console public truth
```

## 13. Open5GS real-world mapping

真实 modified Open5GS 侧可能使用：

```text
AMF /ue-info
SMF /pdu-info
Service Fabric network facts
additional modified Open5GS inspection APIs
active probes
```

组合出与 simulator 相同的 semantic Observation。

关键目标：

```text
same Observation semantic
!= same source API
```

例如：

```text
ue.registration.snapshot
```

在 simulator 中来自 domain state；在 real_nf 中可能来自 AMF GMM/UE info adapter。

## 14. 不变量

```text
ca-5gc-sim owns source facts, not Environment Observation publication authority.
Sandbox owns Observation provenance/access publication for simulated environments.
Runtime owns Evidence and Predicate verdict.
Known absent, known negative and unknown/unavailable remain distinct.
PDU session existence does not prove connectivity.
Network Observation and Environment Observation remain separate source classes.
GroundTruth-only facts never become Agent-visible reads by convenience.
Freshness policy remains at Observation/Runtime layer, not simulator business state.
