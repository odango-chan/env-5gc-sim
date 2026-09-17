# ca-5gc-sim 架构与仓库边界

Status: Proposed  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的目标定位、ownership、跨仓边界和长期依赖方向。

当前目标是把 `ca-sandbox` 内嵌的 5GC reference simulation 从 Sandbox 平台职责中抽离，形成一个可以独立演进、可与真实改造版 Open5GS 做语义对照的 deterministic 5GC reference simulator。

本文只冻结“谁拥有什么”；UE/Registration/PDU Session 等具体状态机由 domain/state-machine 文档定义。

## 2. 一句话定位

```text
ca-5gc-sim
  = ConnectionAgent 的 deterministic 5GC reference world implementation
  = simulated 5GC domain-state authority
  = simulated 5GC fact source
  = deterministic reference behavior
  != Sandbox 平台
  != Runtime / Harness
  != real Open5GS adapter
```

它回答：

> 在一个受控模拟 5GC 世界中，UE、注册、会话、QoS、用户面等业务状态是什么，以及受支持的模拟 5GC 动作如何确定性地改变这些状态？

## 3. 为什么独立拆仓

当前 `ca-sandbox` 同时包含：

```text
Environment lifecycle
fault orchestration
Observation / GroundTruth / Control
5GC reference business state
5GC simulated business behavior
```

其中最后两项实际上属于独立的 **5GC reference world model**。

继续内嵌会导致 Sandbox platform concern 与 5GC domain evolution 相互绑死，也会让未来“同一语义在 simulator 与 modified Open5GS 上运行”缺少清晰 parity boundary。

拆分后的长期关系：

```text
                    ConnectionAgent semantic layer
                              │
                 ┌────────────┴────────────┐
                 ▼                         ▼
             ca-5gc-sim              ca-provider-5gc
        deterministic reference        real 5GC adapter
              world                        │
                                           ▼
                                    modified Open5GS
```

`ca-5gc-sim` 不是 Open5GS mock wrapper，而是可独立验证的 reference implementation。

## 4. ca-5gc-sim owns

目标 ownership：

```text
5GC simulated domain state
  - UE-related state
  - registration/auth/security-related state
  - PDU Session / SM-context-related state
  - slice/DNN/QoS-related state where modeled
  - PFCP/user-plane resource state where modeled
  - reachability/connectivity state where modeled

Deterministic state transition engine
  - create / update / release style reference behavior
  - deterministic reconciliation primitives when simulator semantics require

Simulation business operation implementation
  - reference backend behavior behind Runtime ProviderContract

5GC source-fact read/query seam
  - stable current-state reads over simulator-owned facts
  - usable by Runtime read-only Capability
  - usable by Runtime ObservationSource / Assurance
  - not Agent-facing Tool authority
  - not Predicate verdict authority

Simulation fixtures / seeds
  - deterministic initial 5GC domain state
```

具体对象、字段、状态和值域必须由 canonical domain/design 定义，不能从当前 `ca-sandbox/simulator` struct 直接继承成 public contract。

## 5. ca-5gc-sim does not own

明确不拥有：

```text
Agent-facing MCP
ConnectionAgent Tool eligibility
Runtime Capability admission
Authorization / Assurance
Procedure / Predicate verdict
ProviderContract / ProviderBinding authority
Runtime Outcome / OUTCOME_UNKNOWN / Reconcile policy
Environment lifecycle authority
Sandbox fault policy/orchestration
Sandbox Control API
Environment-owned Observation facts
Benchmark Verdict
GroundTruth access-control/publication authority
Network/protocol-boundary capture/interception authority
real Open5GS lifecycle/integration authority
```

保持：

```text
simulated 5GC source fact
!= Runtime execution state
!= Predicate verdict
!= Benchmark verdict
```

## 6. 与 ca-sandbox 的边界

目标分工：

```text
ca-sandbox
  = Environment lifecycle / composition
  = fault orchestration / scheduling / FaultReceipt
  = Environment-owned / fault-owned facts
  = evaluator-only GroundTruth access/publication
  = host-only Control

ca-5gc-sim
  = simulated 5GC source state
  = deterministic 5GC reference behavior
  = 5GC business operation implementation
  = 5GC source-fact read/query seam
```

### 6.1 Environment lifecycle

Sandbox 创建、重置、关闭 Environment；当某个 Environment 使用 5GC reference simulation 时，Sandbox materialize/attach 对应 simulator instance。

```text
Sandbox Environment
  -> owns lifecycle/composition
  -> binds one ca-5gc-sim world/instance
```

`ca-5gc-sim` 不自行升级为全局 Environment manager。

### 6.2 5GC Observation 不再经 Sandbox 中转

5GC 模拟状态的事实 authority 属于 `ca-5gc-sim`。目标架构中，Sandbox 不再为这些事实维护统一代理 Observation surface。

目标路径：

```text
ca-runtime read-only Capability
          │
          ├──────────────┐
          ▼              │
ca-5gc-sim fact query    │
          ▲              │
          │              ▼
Runtime ObservationSource / Assurance
```

更完整地说：

```text
ca-5gc-sim stable fact/read seam
        ├─ consumed by Runtime Provider/read adapter
        └─ consumed by Runtime ObservationSource
```

Runtime 可以在满足 binding/provenance/freshness 条件时复用同一次 source read，但：

```text
ToolResult
  = Agent planning input

NormalizedObservation / Evidence
  = Runtime Assurance input

Predicate result
  = Runtime assurance verdict
```

三者不能合并成一个 authority。

Sandbox 只继续发布它自己拥有的 Environment/Fault facts，例如 environment lifecycle、fault configuration/application、FaultReceipt 等；它不再是 `ue.registration`、`pdu.session`、`user-plane connectivity` 等 5GC domain facts 的必经中转层。

### 6.3 GroundTruth

GroundTruth 的 evaluator-only access-control/publication 仍由 Sandbox/Benchmark evaluation side 管理。

Sandbox 可以通过 `ca-5gc-sim` 明确的 private/trusted oracle seam 获取 evaluator-only truth，例如 hidden mutation disposition，但：

```text
ca-5gc-sim private truth
!= ordinary Runtime Observation
!= Agent-visible ToolResult
!= Predicate verdict
```

是否长期保留统一 Sandbox GroundTruth HTTP surface，可在后续 Sandbox/evaluation 文档中独立治理；本仓不拥有 evaluator access policy。

### 6.4 Fault

Fault policy、时间/事件触发、fault orchestration 与 FaultReceipt 由 Sandbox 拥有。

`ca-5gc-sim` 只提供确定性的 fault application seam，使 Sandbox 能在受控 transition point 指定：

```text
delay
suppress public result
commit / not-commit / unresolved fixture effect
state mutation override where explicitly supported
```

本仓不拥有跨 Environment fault policy。

## 7. 与 ca-runtime 的边界

Runtime 仍然拥有：

```text
Capability admission
RuntimeHost
Authorization / Assurance
Procedure
ProviderContract / ProviderBinding
ObservationSource binding/acquisition governance
NormalizedObservation / Evidence
Predicate verdict
Outcome / OUTCOME_UNKNOWN
Reconcile / Recovery policy
ConnectionAgent Tool eligibility
```

Simulation mutation path：

```text
Agent
  -> ca-mcp
  -> RuntimeHost
  -> ca-runtime
  -> Runtime-side Provider Adapter
  -> ca-5gc-sim business operation
```

Agent read path：

```text
Agent
  -> ca-mcp read-only Tool
  -> Runtime read-only Capability
  -> Runtime read adapter / Observation acquisition
  -> ca-5gc-sim stable fact query
  -> Runtime governed ToolResult
```

Assurance path：

```text
Runtime Predicate
  -> Runtime ObservationSource
  -> ca-5gc-sim stable fact query
  -> NormalizedObservation / Evidence
  -> PASS / FAIL / UNKNOWN
```

Runtime 不读取 simulator private memory，也不把 simulator internal struct 当 ProviderContract 或 Observation schema。

## 8. 与 ca-mcp 的边界

没有直接依赖。

```text
Agent-facing MCP = ca-mcp
```

`ca-5gc-sim` 不新增 Agent-facing MCP，也不接替退役中的 Sandbox MCP。

Agent 需要查询注册/会话/连通性时，仍然只看到 Runtime admitted read-only Capability 经 `ca-mcp` 的 Tool 表达。

## 9. 与 ca-provider-5gc / modified Open5GS 的关系

```text
ca-5gc-sim
  = reference simulated implementation + simulated 5GC fact source

ca-provider-5gc
  = real 5GC integration adapter + real 5GC fact-source adapter family

modified Open5GS
  = real target 5GC implementation
```

长期目标：相同的 ConnectionAgent semantic Capability / Observation expectation 可以绑定到两类事实源：

```text
                    Runtime semantic contract
                            │
                 ┌──────────┴──────────┐
                 ▼                     ▼
             ca-5gc-sim          ca-provider-5gc
                                      │
                                      ▼
                               modified Open5GS
```

Simulation 与 real_nf 切换时，应尽量只改变 Provider/ObservationSource binding，不改变 Skill、Predicate 或 Agent-facing Tool 的业务语义。

## 10. 与 ca-service-fabric 的边界

Service Fabric 继续拥有 protocol/network-boundary facts，例如：

```text
PFCP request forwarded
PFCP response dropped
N11 request observed
N3 packet/probe event where applicable
```

`ca-5gc-sim` 拥有 simulated domain facts，例如：

```text
PFCP resource exists
SM Session lifecycle
UE registration state
user-plane reachability state
```

Network Observation 和 5GC domain Observation 可被 Runtime 同时使用，但不能互相替代。

## 11. Open5GS alignment 原则

`ca-5gc-sim` 的 domain model 参考 Open5GS 的真实状态和生命周期语义，但遵守：

```text
reference semantics, not source-code mirroring
```

也就是：

- 参考 Open5GS 中真实存在的 UE/session/context 生命周期和状态区分；
- 保留对 ConnectionAgent 稳定、有验证价值的 domain concepts；
- 不把某版本 Open5GS 的内部 C struct 布局直接当跨仓 schema；
- intentional simplification 必须显式记录；
- simulator 与 modified Open5GS 的差异必须可解释、可测试。

具体 baseline 和映射由 `design/open5gs-alignment.md` 定义。

## 12. Public / private boundary

至少区分：

```text
stable simulator operation contract
stable 5GC fact/read contract
private simulator implementation
private evaluator-only truth seam
```

典型 internal map/cache/pending-mutation bookkeeping 都不是天然 public contract。

稳定 fact/read contract 应暴露业务事实和必要 source identity/revision material，而不是 Go 内部 struct 布局。

## 13. 现有 ca-sandbox/simulator 资产迁移分类

应迁入/重写到本仓：

```text
5GC simulated domain state
registration transitions
PDU Session transitions
5GC-related deterministic operation behavior
5GC source-state read/query logic
5GC-specific fixtures/seeds
```

原则上留在 Sandbox：

```text
EnvironmentManager / environment lifecycle
Fault orchestration and FaultReceipt platform semantics
Environment/fault-owned observation facts
GroundTruth evaluator access-control/publication
Control API
Benchmark/environment composition concerns
non-5GC workload simulation
```

旧的 Sandbox Observation HTTP surface 中属于 5GC domain 的读取逻辑属于 migration residue：消费者切换到直接 fact-source binding 后应删除对应中转实现，而不是长期保留双路径。

## 14. Dependency direction

目标依赖方向概念上是：

```text
ca-sandbox
   -> ca-5gc-sim lifecycle/fault/oracle seams as needed

Runtime-side Provider/read adapter
   -> ca-5gc-sim stable operation/fact contract

Runtime ObservationSource
   -> ca-5gc-sim stable fact contract

ca-5gc-sim
   -X-> ca-runtime internals
   -X-> ca-mcp
   -X-> Agent Host
```

若需要共享 neutral schema，应通过后续设计/ADR 决定，不直接反向依赖 Runtime private types。

## 15. 当前开放问题

本文不提前冻结：

```text
exact UE/Registration state enum
exact PDU Session / SM state enum
PFCP state进入 core model 的精确深度
QoS 与 connectivity 的层次关系
stable fact/read seam 的 machine schema / transport
business operation API 的 transport
fault application seam 的具体 schema
private oracle seam 的最小字段
```

这些进入后续 design review。

## 16. 不变量

```text
ca-5gc-sim owns simulated 5GC domain state, facts and deterministic reference behavior.
5GC domain facts do not require Sandbox Observation relay in the target architecture.
ca-sandbox owns Environment lifecycle, fault orchestration, environment/fault facts, GroundTruth access policy and Control.
ca-runtime owns execution, Observation acquisition governance, Evidence, Predicate verdict and Tool eligibility.
ca-mcp remains the single Agent-facing MCP surface.
ToolResult is planning input; Predicate verdict remains Runtime authority.
Simulator source fact is not Runtime Outcome or Benchmark verdict.
Open5GS is a semantic reference, not a struct-copy template.
Migration is ownership-driven; legacy Sandbox Observation relay for 5GC facts is removed after consumer cutover.
