# ca-5gc-sim 架构与仓库边界

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的目标定位、ownership、跨仓边界和长期依赖方向。

当前目标是把 `ca-sandbox` 内嵌的 5GC reference simulation 从 Sandbox 平台职责中抽离，形成一个可以独立演进、可与真实改造版 Open5GS 做语义对照的 deterministic 5GC reference simulator。

本文只冻结“谁拥有什么”；UE/Registration/PDU Session 等具体状态机由后续 domain/state-machine 文档定义。

## 2. 一句话定位

```text
ca-5gc-sim
  = ConnectionAgent 的 deterministic 5GC reference world implementation
  = 拥有模拟 5GC 的 domain state 与 reference behavior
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
trusted Observation / GroundTruth / Control
5GC reference business state
5GC simulated business behavior
```

其中最后两项实际上是一个独立领域：**5GC reference world model**。

继续内嵌会导致：

```text
Sandbox platform concern
  与
5GC domain evolution
```

相互绑死，并使未来“同一语义在 simulator 与 modified Open5GS 上运行”难以建立明确 parity。

拆分后目标关系：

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
  - user-plane resource/connectivity-related state where modeled

Deterministic state transition engine
  - create / update / release style reference behavior
  - query/read behavior over simulated 5GC domain state
  - deterministic reconciliation primitives when simulator semantics require

Simulation business capability implementation
  - simulation-side implementation behind Runtime ProviderContract

Simulation source-fact query seam
  - stable internal/public-to-platform query contract needed by Sandbox Observation/GroundTruth
  - not Agent-facing Tool authority

Simulation fixtures / seeds
  - deterministic initial domain state
  - reference scenario state material owned by the simulator domain
```

具体对象、字段、状态和值域必须由后续 canonical design 定义，不能从当前 `ca-sandbox/simulator` struct 直接继承为 public contract。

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
Benchmark Verdict
GroundTruth publication authority
Sandbox Control API
Network/protocol-boundary capture/interception authority
real Open5GS lifecycle/integration authority
```

特别保持：

```text
simulated 5GC state
!= Runtime execution state
!= Predicate verdict
!= Benchmark verdict
```

## 6. 与 ca-sandbox 的边界

目标分工：

```text
ca-sandbox
  = Environment lifecycle
  = environment materialization
  = fault orchestration / scheduling / FaultReceipt
  = trusted Environment Observation publication
  = evaluator-only GroundTruth publication
  = host-only Control

ca-5gc-sim
  = simulated 5GC source state
  = deterministic 5GC reference behavior
  = simulation business capability implementation
```

### 6.1 Environment lifecycle

Sandbox 创建、重置、关闭 Environment；当某个 Environment 使用 5GC reference simulation 时，Sandbox 负责 materialize/attach 对应 simulator instance。

```text
Sandbox Environment
  -> owns lifecycle
  -> binds one ca-5gc-sim instance / handle
```

`ca-5gc-sim` 不自行升级为全局 Environment manager。

### 6.2 Observation

5GC 模拟状态的**源事实**属于 `ca-5gc-sim`；Sandbox 继续拥有 Environment Observation 的受信发布、provenance 与访问边界。

目标关系：

```text
ca-5gc-sim source state/query
          ↓
ca-sandbox Observation surface
          ↓
Runtime ObservationSource
```

因此：

```text
source-state authority
  = ca-5gc-sim

Environment Observation publication authority
  = ca-sandbox
```

不需要让 `ca-5gc-sim` 复制一套 GroundTruth/Observation platform authority。

### 6.3 GroundTruth

GroundTruth 仍是 Sandbox/evaluator-only surface。

Sandbox 可以基于 simulator 的 private/reference state 构造独立 evaluator evidence，但：

```text
ca-5gc-sim internal state API
!= Agent-visible Tool
!= Runtime Predicate verdict
```

### 6.4 Fault

Fault policy、时间/事件触发、fault orchestration 与 FaultReceipt 由 Sandbox 拥有。

`ca-5gc-sim` 只需要提供**确定性的 fault application seam**，使 Sandbox 能在受控状态转换点要求：

```text
delay
suppress public result
commit / not-commit / unresolved fixture effect
state mutation override where explicitly supported
```

具体 fault contract 后续单独设计；本仓不拥有跨环境 fault policy。

## 7. 与 ca-runtime 的边界

Runtime 仍然拥有：

```text
Capability admission
RuntimeHost
Authorization / Assurance
Procedure
ProviderContract / ProviderBinding
ObservationSource binding
Predicate / Evidence verdict
Outcome / OUTCOME_UNKNOWN
Reconcile / Recovery policy
ConnectionAgent Tool eligibility
```

Simulation execution path目标：

```text
Agent
  -> ca-mcp
  -> RuntimeHost
  -> ca-runtime
  -> Runtime-side Provider Adapter
  -> ca-5gc-sim business capability API
```

Assurance Observation path：

```text
ca-runtime Predicate
  -> Runtime ObservationSource
  -> ca-sandbox trusted Observation surface
  -> ca-5gc-sim source state/query
```

Runtime 不读取 simulator private memory，也不把 simulator struct 当 ProviderContract。

## 8. 与 ca-mcp 的边界

没有直接依赖。

```text
Agent-facing MCP
  = ca-mcp
```

`ca-5gc-sim` 不新增 Agent-facing MCP，也不接替退役中的 Sandbox MCP。

Agent 需要查询注册/会话/连通性时，仍是：

```text
Agent
  -> ca-mcp read-only Tool
  -> Runtime admitted read-only Capability
  -> Runtime Provider/Observation read path
  -> simulator-backed fact
```

## 9. 与 ca-provider-5gc / modified Open5GS 的关系

两者不是继承关系，也不是同一个实现。

```text
ca-5gc-sim
  = reference simulated implementation

ca-provider-5gc
  = real 5GC integration adapter family

modified Open5GS
  = real target 5GC implementation
```

长期目标是让 simulator 与 real adapter 尽可能满足相同的 ConnectionAgent semantic contract：

```text
semantic Capability / Observation expectation
              │
        ┌─────┴─────┐
        ▼           ▼
 ca-5gc-sim     ca-provider-5gc
                    │
                    ▼
             modified Open5GS
```

这使同一个 Skill/Procedure/Benchmark Case 可以按 execution target 在 simulation 与 real_nf 间切换，而不需要重写业务语义。

## 10. Open5GS alignment 原则

`ca-5gc-sim` 的 domain model 将参考 Open5GS 的 5GC 状态与生命周期语义，但遵守：

```text
reference semantics, not source-code mirroring
```

也就是：

- 参考 Open5GS 中真实存在的 UE/session/context 生命周期和重要状态区分；
- 保留对 ConnectionAgent 稳定、有验证价值的 domain concepts；
- 不把 Open5GS 某个版本的内部 C struct 布局直接当跨仓 schema；
- intentional simplification 必须显式记录；
- simulator 与 modified Open5GS 的差异必须可解释、可测试。

具体 baseline 和映射由 `design/open5gs-alignment.md` 定义。

## 11. Public / private boundary

本仓后续至少区分：

```text
stable simulator domain/API contract
  = 可被 Sandbox / Runtime Adapter 等消费

internal simulation implementation
  = map/cache/internal struct/state-machine bookkeeping
```

禁止根据当前 Go struct 自动形成 wire schema。

典型规则：

```text
internal registered map
internal session map
internal pending mutation bookkeeping
```

都不是天然 public contract。

## 12. 现有 ca-sandbox/simulator 资产的迁移分类

目标上应迁入本仓的类别：

```text
5GC simulated domain state
registration state transitions
PDU Session state transitions
5GC-related deterministic capability behavior
5GC source-state query logic
5GC-specific fixtures/seeds
```

原则上留在 Sandbox 的类别：

```text
EnvironmentManager / environment lifecycle
Fault orchestration and FaultReceipt platform semantics
Observation HTTP trust surface / provenance publication
GroundTruth API / evaluator access control
Control API
Benchmark/environment composition concerns
non-5GC workload simulation that is not part of 5GC domain
```

实际文件级 inventory 由 migration 文档确认，不能仅按当前目录整体搬迁。

## 13. Dependency direction

目标依赖方向：

```text
ca-sandbox
   -> ca-5gc-sim public simulation contract

Runtime-side adapter
   -> ca-5gc-sim public business capability contract

ca-5gc-sim
   -X-> ca-runtime internals
   -X-> ca-mcp
   -X-> Agent Host
```

如果为了共享 schema 需要独立 neutral contract package，应通过后续设计/ADR 决定，不直接反向依赖 Runtime private types。

## 14. 当前开放问题

本文不提前回答：

```text
exact UE/Registration state enum
exact PDU Session / SM state enum
PFCP state是否进入 core domain model
QoS 与 connectivity 的层次关系
simulator public API 是 Go typed / HTTP / 其他形式
fault application seam 的具体 schema
Observation query 是否直接复用 simulator read model
Open5GS baseline revision
```

这些进入后续 design review。

## 15. 不变量

```text
ca-5gc-sim owns simulated 5GC domain state and deterministic reference behavior.
ca-sandbox owns Environment lifecycle, fault orchestration, Observation/GroundTruth publication and Control.
ca-runtime owns execution/assurance/provider/tool-eligibility authority.
ca-mcp remains the single Agent-facing MCP surface.
ca-5gc-sim does not expose a second Agent-facing MCP.
Simulator source state is not Runtime Outcome or Predicate verdict.
Open5GS is a semantic reference, not a struct-copy template.
Migration is inventory-driven; ca-sandbox/simulator is not moved wholesale by directory name.
