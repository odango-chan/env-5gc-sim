# Simulation Capability Semantics

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 作为 5GC reference world 时需要支持的**业务操作语义**，以及这些操作与 `ca-runtime` Runtime Capability 的边界。

这里的“Simulation Capability”表示 simulator 可以执行的领域操作，不建立新的 ConnectionAgent Capability authority。

必须保持：

```text
ca-runtime Runtime Capability
  = admission / authorization / assurance / provider semantic authority

ca-5gc-sim simulation operation
  = reference backend behavior
```

两者可以一一或多对一映射，但不能因为名字相同就合并 ownership。

## 2. 调用路径

正常产品路径：

```text
Agent
  -> ca-mcp Tool
  -> RuntimeHost
  -> ca-runtime admitted Capability
  -> Runtime-side Provider Adapter
  -> ca-5gc-sim simulation operation
```

`ca-5gc-sim`：

```text
does not expose Agent-facing MCP
does not decide Tool visibility
does not decide Runtime Authorization/Assurance
does not produce Runtime Predicate verdict
```

## 3. Operation 分类

首版分为：

```text
read
mutation
trusted simulator control primitive
```

其中：

```text
read
  = 无业务状态副作用的领域查询

mutation
  = 确定性改变 simulated 5GC world

trusted simulator control primitive
  = Sandbox/qualification/fixture 使用的受控内部操作
  = 不自动成为 Runtime/Agent Capability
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

但 Runtime-facing Capability 是否暴露成多个步骤，仍由 Skill/ProviderContract 设计决定。

例如 simulator 可以内部提供细粒度 transition primitive，而 Runtime 只暴露：

```text
ue.inspect_registration
ue.ensure_registration
```

反之 qualification case 也可能需要直接调用认证后的某个细粒度 operation。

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

创建/释放操作必须经过 `design/state-machine.md` 定义的多维状态变化，而不是一次性：

```text
session.State = ACTIVE
```

## 6. PFCP / resource operations

PFCP/N4 operation 主要用于支撑真实可靠性语义。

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

更多 GBR/MBR/ARP 等字段只有在 Skill/Benchmark/real Open5GS parity 有明确需求时加入。

## 8. Read semantics

Read operation 必须区分：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE / UNKNOWN_TO_QUERY
```

不要继续沿用一个 `NOT_FOUND` 同时承载：

```text
session 明确不存在
subject 根本未知
source 无法读取
```

具体 wire/result schema 后续冻结，但业务语义必须先保留。

## 9. Mutation result 与 domain truth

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

## 10. Idempotency

若某个 Runtime Capability contract 要求幂等或 request identity，Runtime/Provider Adapter 负责跨调用的业务幂等 authority。

Simulator 可以提供 deterministic operation identity/fence 支撑测试，但不擅自定义第二套 ConnectionAgent requestId authority。

## 11. Pre-state validation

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

非法组合必须得到明确 deterministic error，不通过“自动补齐状态”掩盖输入错误，除非调用的语义本来就是 `ensure_*`。

## 12. Ensure 与 primitive action 分开

需要区分：

```text
create/register primitive
  = 假定明确 pre-state

ensure_* semantic operation
  = 可以检查当前状态并确定是否需要 mutation
```

Simulator 可以为两者提供实现，但不能让 `create_*` 偷偷变成 ensure，从而掩盖重复调用/UNKNOWN/retry 问题。

这对 Benchmark 的 no-blind-retry case 很重要。

## 13. Fault interaction

Fault orchestration 属于 Sandbox；simulator operation 只接受明确的 deterministic intervention。

必须能够表达：

```text
request rejected before transition
transition commits but response is suppressed
transition does not commit and response is suppressed/failed
partial domain effect only when a case explicitly models it
```

禁止只传一个笼统 `OUTCOME_UNKNOWN` 让 simulator 自己猜究竟有没有 commit。

## 14. Legacy `ca-sandbox/simulator` mapping

当前 legacy implementation 中的 tool refs，例如：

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

都只能作为 migration inventory。

它们不是自动冻结的新仓 public API 名称。

迁移时逐项判断：

```text
KEEP semantic behavior
CHANGE granularity/contract
SPLIT into source operations
DROP legacy-only facade
```

## 15. 与 modified Open5GS 的 parity

`ca-provider-5gc` 后续应把相同 Runtime Capability 语义映射到 modified Open5GS。

目标不是：

```text
simulator operation name == Open5GS API path
```

而是：

```text
same Runtime semantic request
       │
  ┌────┴────┐
  ▼         ▼
ca-5gc-sim  ca-provider-5gc -> modified Open5GS
  │         │
  └─ comparable observable business effect ─┘
```

## 16. 不变量

```text
Simulation operations implement reference backend behavior; Runtime Capability remains the CA authority.
Simulator operation granularity is not model-visible Tool granularity.
Read semantics distinguish known absent, known negative and unknown/unavailable.
Simulator mutation disposition is not Runtime Outcome.
Primitive action is not silently upgraded into ensure semantics.
Fault intervention explicitly states whether the domain transition commits.
Legacy Sandbox tool names are migration inventory, not automatic new public contracts.
