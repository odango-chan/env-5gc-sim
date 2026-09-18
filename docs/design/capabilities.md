# Simulation Capability Semantics

Status: Proposed  
Version: v0.4  
Date: 2026-09-18

## 1. 目的

本文定义 `ca-5gc-sim` 的业务 operation、fact/read operation 与 `ca-runtime` Runtime Capability 的边界，并明确哪些 mutation 会产生 simulated protocol exchange、如何经过 Service Fabric。

保持：

```text
Runtime Capability
  = admission / authorization / assurance / model-visible semantic authority

ProviderBinding
  = Runtime-resolved Capability -> concrete implementation binding

ca-5gc-sim operation
  = deterministic reference backend behavior

ca-5gc-sim fact/read seam
  = simulated 5GC fact authority

ca-service-fabric
  = Network Observation / protocol-boundary fault authority
```

## 2. Agent/Runtime 调用路径

### Read

```text
Agent
  -> ca-mcp read-only Tool
  -> Runtime read-only Capability
  -> ca-5gc-sim fact/read seam
  -> Runtime governed ToolResult
```

普通管理/状态查询不需要伪造 N11/N4/N2/N3 traffic。

### Mutation

```text
Agent
  -> ca-mcp Tool
  -> RuntimeHost
  -> Runtime admitted Capability
  -> ProviderBinding
  -> ca-5gc-sim operation
```

当 operation 需要模拟协议交互时：

```text
ca-5gc-sim source endpoint
  -> simulated protocol message
  -> Service Fabric SIMULATED lane
  -> destination ca-5gc-sim endpoint if delivered
```

因此高层 Provider call 可以进入 simulator，但 simulator 内部的网络 exchange 不绕过 Fabric。

### Assurance

```text
Predicate
  -> Runtime ObservationSource
     ├─ ca-5gc-sim domain facts
     └─ Service Fabric Network Observation when required
  -> Evidence
  -> PASS / FAIL / UNKNOWN
```

## 3. Operation 分类

```text
read / inspect
mutation / business operation
simulated endpoint primitive
trusted fixture/control primitive
evaluator-only Source Fact read
```

### read / inspect

无业务副作用，读取当前 5GC domain fact。

### mutation / business operation

面向 Provider semantic 的业务操作，例如 ensure/create/release session。

### simulated endpoint primitive

AMF/SMF/UPF 等 reference endpoint 对协议消息的确定性处理函数；通常不是 Agent Tool。

### trusted fixture/control primitive

用于 seed/reset/test fixture 的内部受控操作，不自动成为 Runtime Capability。

### evaluator-only Source Fact read

仅 evaluation side 使用，返回受限的 owner-native Source Fact；它不是 GroundTruth，也不是 Oracle，不能进入普通 Runtime ObservationSource。

## 4. Registration operations

首版语义至少包括：

```text
inspect registration/current AMF context
resolve UE identity
registration/auth/security/context transition primitives
ensure/finalize registration where Runtime contract needs it
deregistration where required
```

Simulator 内部 transition 粒度与 model-visible Tool 粒度不同：

```text
simulator endpoint/state-machine primitive
!= Runtime Capability
!= MCP Tool
```

例如 Runtime 可以只暴露 `ue.ensure_registration`，而 simulator 内部仍保留 identity/auth/security/context phases。

## 5. PDU Session operations

至少支持：

```text
inspect session
create / establish session
modify supported session parameters
modify QoS flows
release session
inspect connectivity
active probe when explicitly modeled
```

创建/释放不能一次性 `Session=ACTIVE/ABSENT`，而应按 state-machine + protocol exchange 推进。

## 6. PFCP / N4 endpoint behavior

至少需要：

```text
SMF emits PFCP establishment/modification/deletion requests
UPF validates and mutates PFCP resource state
UPF generates response
SMF consumes delivered response and updates SM-side state
```

请求/响应通过 Service Fabric simulated lane。

因此：

```text
UPF resource commit
!= PFCP response successfully delivered to SMF
```

这一区分是 response-loss / OUTCOME_UNKNOWN 的基础。

### 6.1 首个 slice 的 operation result

首个 N4/PFCP slice 中，Provider-facing simulator operation 不返回 Runtime Outcome，而只返回 reference-backend knowledge：

~~~text
COMPLETED
REJECTED
WAIT_EXPIRED
INVALID_PRESTATE
~~~

语义：

~~~text
COMPLETED
  = simulated SMF 收到并接受终态 response，reference operation 正常闭合

REJECTED
  = endpoint/protocol 产生明确 reject，caller 获得确定失败知识

WAIT_EXPIRED
  = deterministic protocol response deadline expired
  = caller 没有终态 response knowledge
  = does NOT assert committed or not-committed

INVALID_PRESTATE
  = operation 在 dispatch 前因 simulator authoritative pre-state 不合法而拒绝
~~~

保持：

~~~text
WAIT_EXPIRED != Runtime OUTCOME_UNKNOWN
REJECTED != automatically Runtime FAILED
INVALID_PRESTATE != automatically Runtime DENIED
~~~

最终 Runtime Outcome 由 ca-runtime 根据 authoritative dispatch、Provider knowledge、Evidence 和 Procedure policy 决定。

首个 slice 至少需要：

~~~text
create PDU session
release/cleanup PDU/PFCP state
inspect session
inspect PFCP resource
~~~

reference recovery 可以使用 release/cleanup + controlled recreate，但 Benchmark 不把该具体策略固定成唯一正确恢复方式。

## 7. QoS / user-plane

QoS 首版按 flow 建模：

```text
QFI
5QI
```

更多 GBR/MBR/ARP 等字段按 Skill/Benchmark/real parity 需求增加。

Connectivity / reachability 是独立事实：

```text
PDU Session exists
!= user-plane reachable
```

active probe 如果真正模拟 N3/traffic 行为，应产生对应 Service Fabric Network Observation；纯状态 inspect 不需要。

## 8. Read semantics

Read 必须区分：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE / UNKNOWN_TO_QUERY
INVALID_QUERY
```

不得用一个 `NOT_FOUND` 同时表示：

```text
明确不存在
subject 未知
source 不可用
query 非法
```

Read 结果需要支持 source/world identity + revision/fence，使 Runtime 能验证 binding/provenance/reuse。

## 9. Read 与 Observation 共用 source

```text
ca-5gc-sim InspectX()
       ├─ Runtime read-only Capability -> ToolResult -> Agent
       └─ Runtime ObservationSource -> NormalizedObservation -> Predicate
```

允许一次 source read 被两条路径复用，但：

```text
ToolResult != Predicate verdict
```

Tool 不拥有事实 authority。

## 10. Mutation result 与 Runtime Outcome

Simulator mutation/result 只描述 backend/reference behavior，不复制 Runtime Outcome 状态机。

本仓需要表达的核心是：

```text
endpoint accepted/rejected
endpoint domain transition committed/not committed
message candidate generated/not generated
operation cannot progress due deterministic backend condition
```

Runtime 再结合：

```text
Provider/call knowledge
Service Fabric Network Evidence
5GC domain Evidence
Procedure/Assurance
```

形成：

```text
SUCCEEDED / FAILED / DENIED / OUTCOME_UNKNOWN / ...
```

因此：

```text
simulator disposition
!= Runtime Outcome
```

## 11. Primitive vs ensure

```text
create/register primitive
  = requires explicit pre-state

ensure_*
  = may inspect current state and decide whether mutation is needed
```

Primitive 不得偷偷升级成 ensure，否则会掩盖 duplicate/UNKNOWN/retry 问题。

## 12. Protocol fault interaction

协议边界 fault 不属于 simulator operation result shortcut。

以下由 Service Fabric 执行：

```text
drop
delay
reorder
message-level mutate/corrupt when supported
```

旧 simulator 中这类字段：

```text
UnknownDisposition
StateMutation
responseSuppressed
requestDropped
```

只作为 migration inventory，不作为新 public operation contract。

正确 response-loss 流程：

```text
UPF-sim commits resource
  -> emits success response
  -> Service Fabric drops response
```

而不是：

```text
simulator operation receives 'commit + suppress response' shortcut
```

## 13. Endpoint failure fixture

Simulator 可以有 deterministic endpoint behavior，例如：

```text
request validation fails
subscription not eligible
policy rejects
resource unavailable
unsupported operation
```

它们属于 simulated NF behavior。

必须区分：

```text
endpoint rejects request
!= network drops response
```

## 14. Idempotency

Runtime/Provider contract owns ConnectionAgent request identity/idempotency authority。

Simulator 可以接受 operation identity/fence 用于 deterministic behavior，但不建立第二套 `requestId` authority。

## 15. Pre-state validation

每个 mutation 明确 pre-state，例如：

```text
registration finalize
  -> required procedure phases satisfied

session create
  -> eligible UE/AMF context

QoS modify
  -> target session/flow exists or contract explicitly allows creation

session release
  -> idempotent only when public semantic says so
```

非法组合 deterministic fail；除非 semantic 是 `ensure_*`，否则不自动修复 pre-state。

## 16. Legacy mapping

Legacy refs：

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

只作为 inventory。迁移时逐项：

```text
KEEP semantic behavior
CHANGE granularity
SPLIT business operation / endpoint primitive / fact read
MOVE network-fault behavior to Service Fabric
DROP legacy-only facade
```

## 17. Simulation / real_nf parity

目标：

```text
same Runtime semantic Capability
same Predicate/business fact expectation
same Network Observation vocabulary where fidelity permits
```

Simulation：

```text
Runtime Capability
  -> ProviderBinding
  -> ca-5gc-sim

ca-5gc-sim protocol event
  -> Service Fabric SIMULATED
```

Real NF：

```text
Runtime -> ca-provider-5gc -> Open5GS
Open5GS traffic -> Service Fabric REAL_INLINE
```

不要求 simulator operation 名称等于 Open5GS API/path。

## 18. Caller mode / Context / Toolset independence

Simulator 不感知 Agent 的调用模式，也不参与 Runtime Tool eligibility。

```text
RUNTIME_ONLY
  deterministic Procedure
    -> Runtime Capability
    -> ProviderBinding
    -> ca-5gc-sim

AGENT_RUNTIME
  Agent
    -> ca-mcp
    -> same Runtime Capability
    -> same ProviderBinding
    -> ca-5gc-sim
```

因此以下对象都不进入 simulator public contract：

```text
Runtime Context / Template
AgentProfile / AgentInstance
Runtime Resolved CA Toolset
Host model-visible Tool registry
Skill selection state
```

它们可以影响 Runtime 最终解析哪个 Environment/Capability/ProviderBinding，但解析完成后 simulator 只接受自己的 world binding、operation input、fact/read query、correlation 与 scheduler/protocol integration material。

## 19. 不变量

```text
Simulation operations implement reference backend behavior; Runtime Capability remains CA authority.
Capability != ProviderBinding != ca-5gc-sim operation.
Simulator does not own Context/AgentProfile/Toolset/Tool eligibility.
Read-only Capability and Assurance may share the same ca-5gc-sim fact read.
Simulator endpoint behavior and Service Fabric network behavior are separate.
Protocol-boundary fault is not encoded as a simulator outcome shortcut.
Endpoint commit is independent from response delivery.
Primitive action is not silently upgraded into ensure.
Known absent / negative / unavailable / invalid remain distinct.
Runtime Outcome remains outside ca-5gc-sim.
```
