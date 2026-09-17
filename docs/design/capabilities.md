# Simulation Capability Semantics

Status: Proposed  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 作为 5GC reference world 时需要支持的业务操作语义，以及这些操作与 `ca-runtime` Runtime Capability、read-only Tool 和 ObservationSource 的边界。

这里的“Simulation Capability/operation”表示 simulator 可以执行的领域操作，不建立新的 ConnectionAgent Capability authority。

保持：

```text
ca-runtime Runtime Capability
  = admission / authorization / assurance / provider semantic authority

ca-5gc-sim simulation operation
  = reference backend behavior

ca-5gc-sim fact/read seam
  = simulated 5GC source-fact authority
```

它们可以映射，但 ownership 不合并。

## 2. 调用路径

Mutation 正常路径：

```text
Agent
  -> ca-mcp Tool
  -> RuntimeHost
  -> ca-runtime admitted Capability
  -> Runtime-side Provider Adapter
  -> ca-5gc-sim mutation operation
```

Read 正常路径：

```text
Agent
  -> ca-mcp read-only Tool
  -> Runtime read-only Capability
  -> Runtime read adapter / Observation acquisition
  -> ca-5gc-sim stable fact/read seam
  -> Runtime governed ToolResult
```

Assurance：

```text
Predicate
  -> Runtime ObservationSource
  -> ca-5gc-sim stable fact/read seam
  -> NormalizedObservation / Evidence
  -> PASS / FAIL / UNKNOWN
```

因此 `ca-5gc-sim`：

```text
does not expose Agent-facing MCP
does not decide Tool visibility
does not decide Runtime Authorization/Assurance
does not produce Runtime Predicate verdict
```

## 3. Operation 分类

首版分为：

```text
read / inspect
mutation
trusted simulator control primitive
private evaluator/oracle read
```

其中：

```text
read / inspect
  = 无业务状态副作用的 5GC fact query
  = 可同时支撑 Runtime read-only Capability 与 ObservationSource

mutation
  = 确定性改变 simulated 5GC world

trusted simulator control primitive
  = Sandbox/qualification/fixture 使用的受控内部操作
  = 不自动成为 Runtime/Agent Capability

private evaluator/oracle read
  = 仅用于 evaluator/ground-truth 的隐藏 truth
  = 不进入普通 Runtime ObservationSource
```

## 4. Registration operations

首版业务操作族建议：

```text
inspect UE registration/current AMF context summary
resolve UE identity
perform/authenticate registration step
establish security context step
prepare/complete registration context
finalize registration
initiate/complete deregistration where needed
```

Runtime-facing Capability 是否暴露成多个步骤，仍由 Skill/ProviderContract 设计决定。

例如 simulator 可以内部提供细粒度 transition primitive，而 Runtime 只暴露：

```text
ue.inspect_registration
ue.ensure_registration
```

因此：

```text
simulator operation granularity
!= model-visible Tool granularity
```

## 5. PDU Session operations

首版至少支持：

```text
inspect session
create / establish session
modify supported session parameters
modify QoS flow(s)
release session
inspect user-plane connectivity
probe user-plane connectivity when modeled as an operation
```

创建/释放必须经过 `design/state-machine.md` 定义的多维状态变化，而不是一次性：

```text
session.State = ACTIVE
```

## 6. PFCP / resource operations

PFCP/N4 operation 用于支撑真实可靠性语义。

首版至少需要模拟：

```text
establish PFCP/resource state
modify PFCP/resource state
release PFCP/resource state
inspect resulting resource state
```

这些 operation 默认是 simulator 内部或 Runtime Provider Adapter 使用的领域 primitive，不要求直接成为 Agent Tool。

## 7. QoS operations

按 QoS Flow 建模：

```text
create/default flow
modify flow QoS profile
remove flow when required
inspect current flow set
```

最低字段：

```text
QFI
5QI
```

更多 GBR/MBR/ARP 等字段只在 Skill/Benchmark/real Open5GS parity 有明确需求时加入。

## 8. Read semantics

Read operation 必须区分：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE / UNKNOWN_TO_QUERY
INVALID_QUERY
```

不要继续沿用一个 `NOT_FOUND` 同时承载：

```text
session 明确不存在
subject 根本未知
source 无法读取
```

Read result 应携带足够 source/world identity 或 revision material，使 Runtime 能建立可信 binding/provenance；但 Runtime freshness、Evidence 和 Predicate verdict 不下沉给 simulator。

## 9. Read operation 与 Observation 的关系

一个 read operation 可以成为 Runtime 两条路径的共同底层：

```text
ca-5gc-sim InspectX()
       ├─ Runtime read-only Capability -> ToolResult -> Agent
       └─ Runtime ObservationSource -> NormalizedObservation -> Predicate
```

这不是两套查询实现，也不是“Tool 提供 Observation authority”。

正确边界是：

```text
simulator read operation = fact acquisition primitive
Runtime Capability       = Agent-facing governed semantic entry
Runtime ObservationSource= Assurance-facing trusted acquisition/normalization
```

允许 Runtime 复用一次 source read，但 ToolResult 不自动变成 Predicate PASS。

## 10. Mutation result 与 domain truth

Simulator operation result 表示 simulator backend 对这次调用的直接结果。

它不应直接使用 Runtime 的完整 Outcome 枚举作为自己的 source-of-truth 状态机。

至少分清：

```text
transition committed
transition not committed
operation rejected/invalid
public response suppressed by fault layer
```

Runtime 再基于 Provider result、transport knowledge、Evidence 和 Procedure 形成：

```text
SUCCEEDED / FAILED / DENIED / OUTCOME_UNKNOWN / ...
```

因此：

```text
simulator mutation disposition
!= Runtime Outcome
```

## 11. Idempotency

若某个 Runtime Capability contract 要求幂等或 request identity，Runtime/Provider Adapter 负责跨调用的业务幂等 authority。

Simulator 可以提供 deterministic operation identity/fence 支撑测试，但不定义第二套 ConnectionAgent requestId authority。

## 12. Pre-state validation

每个 mutation 应明确允许的前置状态。

例：

```text
finalize registration
  requires required registration procedure prerequisites

create session
  requires configured/eligible UE context according to scenario contract

modify QoS
  requires target session + flow or a rule for creating it

release session
  may be idempotent only when its public semantic contract explicitly says so
```

非法组合得到明确 deterministic error；除非调用语义本来就是 `ensure_*`，否则不得自动补齐状态。

## 13. Ensure 与 primitive action 分开

区分：

```text
create/register primitive
  = 假定明确 pre-state

ensure_* semantic operation
  = 可以检查当前状态并确定是否需要 mutation
```

Simulator 可以为两者提供实现，但不能让 `create_*` 偷偷变成 ensure，从而掩盖重复调用/UNKNOWN/retry 问题。

## 14. Fault interaction

Fault orchestration 属于 Sandbox；simulator operation 只接受明确 deterministic intervention。

必须能够表达：

```text
request rejected before transition
transition commits but response is suppressed
transition does not commit and response is suppressed/failed
partial domain effect only when explicitly modeled
```

禁止只传一个笼统 `OUTCOME_UNKNOWN` 让 simulator 自己猜究竟有没有 commit。

## 15. Legacy `ca-sandbox/simulator` mapping

当前 legacy tool refs，例如：

```text
amf/resolve_ue_identity
amf/authenticate_ue
amf/establish_ue_security
amf/prepare_registration_context
amf/finalize_registration
amf/query_registration
smf/create_pdu_session
smf/ensure_pdu_session
smf/query_pdu_session
smf/modify_pdu_session_qos
probe/user_plane
```

只能作为 migration inventory，不自动冻结成新仓 public API 名称。

迁移时逐项判断：

```text
KEEP semantic behavior
CHANGE granularity/contract
SPLIT into operation + fact read
DROP legacy-only facade
```

## 16. 与 modified Open5GS 的 parity

`ca-provider-5gc` 后续应把相同 Runtime Capability 和 Observation expectation 映射到 modified Open5GS。

目标不是：

```text
simulator operation name == Open5GS API path
```

而是：

```text
same Runtime semantic request / fact expectation
       │
  ┌────┴────┐
  ▼         ▼
ca-5gc-sim  ca-provider-5gc -> modified Open5GS
  │         │
  └─ comparable business fact/effect ─┘
```

## 17. 不变量

```text
Simulation operations implement reference backend behavior; Runtime Capability remains the CA authority.
Simulator fact/read seam is the simulated 5GC fact source, not Tool or Predicate authority.
Read operation may serve Agent read and Assurance acquisition without merging their authority.
Simulator operation granularity is not model-visible Tool granularity.
Read semantics distinguish known absent, known negative and unknown/unavailable.
Simulator mutation disposition is not Runtime Outcome.
Primitive action is not silently upgraded into ensure semantics.
Fault intervention explicitly states whether the domain transition commits.
Legacy Sandbox tool names are migration inventory, not automatic new public contracts.
