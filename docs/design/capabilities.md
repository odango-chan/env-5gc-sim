# Simulation Capability Semantics

Status: Accepted  
Version: v0.7  
Date: 2026-09-18  
Machine status: C6 CANONICAL SCHEMA PRESENT / OWNER-LOCAL PRODUCER IMPLEMENTED / Runtime consumer remains external

## 1. 目的

本文定义 `env-5gc-sim` 的业务 operation、fact/read operation 与 `ca-runtime` Runtime Capability 的边界，并明确哪些 mutation 会产生 simulated protocol exchange、如何经过 Service Fabric。

保持：

```text
Runtime Capability
  = admission / authorization / assurance / model-visible semantic authority

ProviderBinding
  = Runtime-resolved Capability -> concrete implementation binding

env-5gc-sim operation
  = deterministic reference backend behavior

env-5gc-sim fact/read seam
  = simulated 5GC fact authority

ca-service-fabric
  = Network Observation / protocol-boundary fault authority
```

S2 OperationService/SMF/UPF/PFCP 的 owner-local 实现拓扑与 commit/wait 规则见 `owner-local-core.md`；本文仍是 C6 semantic authority。

## 2. Agent/Runtime 调用路径

### Read

```text
Agent
  -> ca-mcp read-only Tool
  -> Runtime read-only Capability
  -> env-5gc-sim fact/read seam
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
  -> env-5gc-sim operation
```

当 operation 需要模拟协议交互时：

```text
env-5gc-sim source endpoint
  -> simulated protocol message
  -> Service Fabric SIMULATED lane
  -> destination env-5gc-sim endpoint if delivered
```

因此高层 Provider call 可以进入 simulator，但 simulator 内部的网络 exchange 不绕过 Fabric。

### Assurance

```text
Predicate
  -> Runtime ObservationSource
     ├─ env-5gc-sim domain facts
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

### 6.2 C6 设计对象

C6 首版只冻结 simulator-owned Provider backend seam，不建立第二套 Runtime Capability/ProviderContract。

设计类型：

```text
OperationRequest
  = one concrete backend invocation against one bound simulator world

OperationResult
  = env-5gc-sim 对该 invocation 的 backend knowledge

BackendOperationRef
  = env-5gc-sim-local invocation correlation identity
  != Runtime requestId
  != Runtime runId
  != Runtime invocationRef
```

Runtime 的 `requestId` 继续是逻辑 mutation/idempotency authority。一次 Runtime logical request 在 reconcile/recovery 中可以产生多个新的 Provider invocation / `BackendOperationRef` / PFCP transaction。

### 6.3 OperationRequest

首片 mutation request 至少机械表达：

```text
worldRef
worldGeneration
operationSemantic
subjectRef
typed operation parameters
deterministic protocol-response wait budget
optional expectedWorldRevision fence
explicit caller correlation refs when supplied
```

其中：

```text
worldGeneration
  = mandatory stale-world fence

expectedWorldRevision
  = optional coarse compare-before-dispatch fence
  = useful when caller explicitly requires state not to have advanced
  = not mandatory for every operation because worldRevision is world-scoped

caller correlation
  = references such as Runtime invocationRef/runId when supplied
  = correlation only
  != simulator identity authority
```

请求不得携带并让 simulator 服从：

```text
Runtime Outcome
retry decision
Predicate verdict
Benchmark GroundTruth
FaultProfile
Fabric delivery disposition
model-visible Toolset
```

### 6.4 首片 operation semantic

首个 N4/PFCP slice 至少需要：

```text
PDU_SESSION_CREATE
PDU_SESSION_RELEASE
PFCP_RESOURCE_CLEANUP
```

并配合 C2 read：

```text
read PDU/SM session
read PFCP resource
read registered UE seed
```

语义：

**PDU_SESSION_CREATE**

```text
requires eligible UE/AMF seed/context
requires target SM session absent
requires no conflicting target PFCP resource
creates SMF-side creating state
params: dnn + sNssai (required); fiveQi (optional, >= 1)
  fiveQi = the 5QI the created session's QoS policy requires
  omitted -> no QoS requirement is modeled for the session
emits PFCP establishment request through Fabric
waits for delivered terminal PFCP response or deterministic deadline
on accepted establishment: SM lifecycle ESTABLISHED, UP connection ACTIVATED,
  and the deterministic default QoS flow (QFI 1, fiveQi) is installed when fiveQi is modeled
```

`params.fiveQi` 是 owner-local C6 additive option（`EXACT_PROFILE_CHANGE`）；QoS flow collection 与 derived `qosSatisfied` 由 C2 `PDU_SESSION` fact 发布。

因此 response-loss 后如果 PFCP resource 已存在，盲目再次 `PDU_SESSION_CREATE` 必须被 pre-state/fence 阻止，而不是静默制造第二份 resource。

**PDU_SESSION_RELEASE**

```text
normal business release primitive
uses explicit current session/resource state
does not silently become ensure-absent
```

**PDU_SESSION_MODIFY_QOS** (`env-5gc-sim#19`)

This first slice is an owner-local QoS convergence and is not PFCP Session
Modification. It requires an existing `ESTABLISHED` PDU Session and a positive
`fiveQi`. It changes only `RequiredFiveQI` and QFI 1's 5QI, creating QFI 1 if
absent; all other flows and session/network/PFCP identity remain unchanged.
The mutation returns `COMPLETED+NOT_DISPATCHED`. Repeating the same required
5QI and QFI 1 value does not advance `worldRevision`. Invalid prestate returns
`INVALID_PRESTATE+NOT_DISPATCHED` without mutation. C2 `PDU_SESSION` readback
continues to derive `established`, `required5qi`, `resolved5qi`, and
`qosSatisfied` from that same world state.

**PFCP_RESOURCE_CLEANUP**

```text
recovery-scoped targeted cleanup operation
may be bound to Runtime recovery Procedure without being Agent-visible
desired final state = named target PFCP resource absent
explicitly idempotent for an already-absent named target
must not delete unrelated resource/session state
```

把 recovery cleanup 明确成独立 semantic，避免把普通 release primitive 偷偷改成 `ensure_*`。

### 6.4.1 Runtime dispatch 与 C6 backend dispatch 必须分开

Runtime 在进入 Provider 前拥有自己的 authoritative dispatch barrier/fact；C6 不复制它。

```text
Runtime authoritative Provider dispatch
  = ca-runtime fact
  = Runtime 已经调用 concrete Provider

C6 backendEffectDispatch
  = env-5gc-sim backend knowledge
  = simulator operation 是否已经把 side-effecting protocol exchange 发往 Service Fabric
```

因此可以合法出现：

```text
Runtime Provider dispatch = crossed
C6 backendEffectDispatch = NOT_DISPATCHED
```

例如 request 已到达 env-5gc-sim，但 world generation/pre-state 导致 simulator 没有发出任何 PFCP mutation message。

Runtime adapter 必须同时保留两层事实，不能用 C6 `backendEffectDispatch` 覆盖 Runtime 自己的 authoritative dispatch record。

### 6.5 接受校验 vs domain pre-state

必须区分两层失败。

**Invocation/binding acceptance error**：

```text
world not found
worldGeneration stale/mismatch
malformed request
unsupported operation semantic
invalid typed parameter
```

这些发生在 C6 operation 被正式接受前，不得伪装成 endpoint `REJECTED`。

这里的“接受前”只指 **env-5gc-sim backend operation acceptance**。Runtime 侧 Provider invocation 可能已经越过自己的 authoritative dispatch barrier；这一事实仍由 Runtime 保留，不能因为 C6 返回 acceptance error 就改写成“Runtime 未 dispatch”。

**INVALID_PRESTATE**：

```text
world binding valid
request valid
but current authoritative 5GC domain state does not satisfy this operation's pre-state
and no backend side-effecting protocol dispatch has occurred
```

因此：

```text
INVALID_PRESTATE
  -> backendEffectDispatch = NOT_DISPATCHED
  -> no new PFCP transaction created
```

### 6.6 OperationResult

首片 `OperationResult` 至少表达：

```text
backendOperationRef
operationSemantic
worldRef / worldGeneration
startWorldRevision
endWorldRevision
resultCode
backendEffectDispatch
protocolTransactionRefs when created
sourceFactRefs when directly produced/known
pfcpResourceRef on dispatched PDU_SESSION_CREATE (exact cleanup handle)
reasonCode when applicable
summary/reasonText when useful
echoed explicit caller correlation refs
```

For dispatched `PDU_SESSION_CREATE`, `pfcpResourceRef` identifies the exact
owner-generated resource handle allocated for that attempt. It remains usable
for exact cleanup when a request was dropped before UPF materialization, and
does not assert that C2 currently contains the resource. Other operation
semantics and undispatched create results omit it.

稳定 `resultCode`：

```text
COMPLETED
REJECTED
WAIT_EXPIRED
INVALID_PRESTATE
```

稳定 `backendEffectDispatch`：

```text
NOT_DISPATCHED
DISPATCHED
```

首片约束：

| resultCode | backendEffectDispatch | backend knowledge |
|---|---|---|
| `COMPLETED` | `DISPATCHED` | normal mutation path 收到/形成终态成功 knowledge |
| `COMPLETED` | `NOT_DISPATCHED` | **仅** operation semantic 明确允许的 idempotent no-op；首片为 targeted cleanup 的 `ALREADY_ABSENT` |
| `REJECTED` | `DISPATCHED` | source simulated NF 收到明确终态 reject |
| `WAIT_EXPIRED` | `DISPATCHED` | side-effecting exchange 已开始，但 deterministic deadline 前没有终态 response knowledge |
| `INVALID_PRESTATE` | `NOT_DISPATCHED` | authoritative pre-state 在 protocol dispatch 前拒绝 |

`REJECTED` 只表达明确 reject knowledge；是否存在任何其他已提交 domain effect，仍应由对应 Source Fact/协议语义证明，不能由 Runtime 猜测。

`COMPLETED + NOT_DISPATCHED` 不是通用“已经成功所以不用做”捷径。它只允许在 operation contract **事先明确声明幂等 no-op** 的场景出现，并必须给出稳定 `reasonCode`。首片只冻结：

```text
PFCP_RESOURCE_CLEANUP
  target resource already absent
  -> COMPLETED
  -> NOT_DISPATCHED
  -> reasonCode = ALREADY_ABSENT
  -> startWorldRevision == endWorldRevision
```

### 6.7 明确禁止的 C6 字段

C6 不提供这种“方便但越权”的 generic conclusion：

```text
runtimeOutcome
shouldRetry
retryable
safeToRetry
committed
notCommitted
predicateVerdict
benchmarkVerdict
faultApplied
```

特别是：

```text
WAIT_EXPIRED
  -> must NOT carry committed=true/false as a generic answer
```

因为 response-loss 的核心就是 caller knowledge 与 destination domain truth 可以分离。Runtime 应通过 C2 domain facts + C4 Network Observation + 自身 Assurance/Reconcile 得出后续动作。

### 6.8 Idempotency / repeated invocation

Simulator 不按 Runtime `requestId` 自动 deduplicate。

```text
same Runtime requestId
  -> may contain original Provider invocation
  -> reconcile
  -> cleanup invocation
  -> controlled recreate invocation
```

每个 invocation 都有新的：

```text
BackendOperationRef
protocol transaction identity when dispatched
```

只有 operation semantic 自己明确声明 idempotent 时，重复调用才可以机械 no-op，例如上面的 targeted `PFCP_RESOURCE_CLEANUP` 对已 absent 的**同一个明确 target**。

### 6.9 Timeout / cancellation

三层继续分离：

```text
simulated protocol-response deadline
  -> C6 backend semantic
  -> deterministic scheduler

Runtime provider/execution deadline
  -> ca-runtime

Host/MCP/client timeout
  -> caller transport lifecycle
```

如果 Runtime/Host 停止等待：

```text
!= simulator rollback
!= destination NOT_COMMITTED
!= Fabric cancellation
```

C6 首片不建立“transport cancel 自动撤销 side effect”的语义。需要业务取消/补偿时必须走明确 Runtime control/recovery operation。

### 6.10 Concurrency / deterministic ordering

C6 mutation 必须通过绑定的 Environment deterministic scheduler/order domain推进。

首片允许实现采用更严格的串行化，例如对同一：

```text
(worldRef, worldGeneration, subjectRef)
```

按 scheduler order 串行处理冲突 mutation。

但不允许：

```text
goroutine arrival time
local wall clock
HTTP connection order
```

成为 authoritative mutation ordering。

并发冲突必须得到 deterministic pre-state/result，而不是偶发 duplicate resource。

### 6.11 C6 首片 acceptance

canonical schema/implementation 后至少验证：

```text
[ ] stale worldGeneration rejected before operation acceptance
[ ] INVALID_PRESTATE produces no backend effect dispatch
[ ] create with existing conflicting PFCP resource cannot blind-retry
[ ] PFCP request/response always traverse Fabric SIMULATED lane
[ ] response drop after UPF commit yields WAIT_EXPIRED, not fake rollback
[ ] WAIT_EXPIRED contains no generic commit truth or retry recommendation
[ ] Runtime requestId is not used as simulator dedupe authority
[ ] controlled recovery may create a new backendOperationRef / PFCP transaction
[ ] targeted PFCP cleanup never deletes unrelated state
[ ] Runtime/Host timeout does not rewrite C6 backend result
[ ] deterministic same-seed ordering is reproducible
```

### 6.12 C6 v1 contract family

首片 schema generation 使用：

```text
FiveGCSimOperation.v1
  -> OperationRequest
  -> OperationResult
  -> OperationAcceptanceError
```

`FiveGCSimOperation.v1` 是 env-5gc-sim backend contract，不替代 `ProviderContract.v1`。Runtime adapter 将 ProviderContract 的 concrete invocation 映射到本 family。

兼容规则：

```text
optional additive field with unchanged meaning
  -> compatible when safely ignorable

new required field
resultCode semantic change
operationSemantic meaning change
idempotency change
backendEffectDispatch reinterpretation
  -> breaking; requires a new major family version
```

未知 `operationSemantic`、未知 `resultCode` 或无法验证的 contract/profile version 必须 fail closed；不得按字符串相似度猜行为。

### 6.13 C6 primitive field typing

| 字段 | 机器语义 | 约束 |
|---|---|---|
| `backendOperationRef` | simulator-local invocation identity | opaque non-empty string；每个 accepted invocation 唯一 |
| `worldRef` | C2 world identity | opaque string；必须与 binding 一致 |
| `worldGeneration` | C2 stale fence | opaque string；mandatory equality check |
| `expectedWorldRevision` | optional compare-before-dispatch fence | 与 C2 相同的 unsigned revision semantic；JSON profile 用十进制字符串 |
| `startWorldRevision` | accepted invocation 的起始 revision | mandatory on `OperationResult` |
| `endWorldRevision` | result 建立时 simulator revision | mandatory on `OperationResult`；不等于 commit verdict |
| `operationSemantic` | operation enum | v1 closed enum |
| `subjectRef` | typed 5GC target | 不允许靠字符串路径解析 |
| `responseWaitBudget` | C1 deterministic logical duration | external typed value；不接受 wall-clock timestamp 代替 |
| `callerCorrelationRefs` | explicit upstream refs | pass-through only；不形成 idempotency/authority |
| `protocolTransactionRefs` | generated protocol refs | 仅在实际 dispatch 后出现 |
| `sourceFactRefs` | provider-visible Source Fact refs | 不得泄漏 source endpoint 本不具备的 destination/private knowledge |

`callerCorrelationRefs` 与 C2 `correlationRefs` 统一使用显式 ref entry，而不是自由字符串拼接：

```text
ExplicitRef:
  authority: non-empty stable owner id
  type: non-empty ref type
  ref: opaque non-empty value
```

canonicalization 时按 `(authority, type, ref)` 排序并去重。这个结构只携带已经存在的显式 ref，**不是** GlobalCorrelation object，也不授权 env-5gc-sim 推断缺失 ref。

### 6.14 First-slice SubjectRef / parameter profile

首片 operation 只冻结以下 typed target：

```text
PduSessionSubjectRef:
  supi
  pduSessionId

PfcpResourceSubjectRef:
  supi
  pduSessionId
  pfcpResourceRef
```

`pfcpResourceRef` 必须来自 C2 `PFCP_RESOURCE` fact material 或等价 owner-native known ref；cleanup 不允许只给一个模糊 session selector 然后“删除所有相关资源”。

首片参数：

**PDU_SESSION_CREATE**

```text
subjectRef = PduSessionSubjectRef
params:
  dnn
  sNssai
responseWaitBudget = required
```

`dnn` / `sNssai` 使用 typed schema，不允许 `map[string]any` 作为长期 public contract。更多 PDU type/SSC/QoS 字段等扩展到对应 feature 冻结时再版本化增加。

**PDU_SESSION_RELEASE**

```text
subjectRef = PduSessionSubjectRef
responseWaitBudget = required when modeled release crosses N4
```

目标 session absent 不视为 ensure-success；普通 release 返回 `INVALID_PRESTATE + NOT_DISPATCHED`。

**PFCP_RESOURCE_CLEANUP**

```text
subjectRef = PfcpResourceSubjectRef
responseWaitBudget = required when deletion message is dispatched
```

若 exact `pfcpResourceRef` 已 absent，则允许前述 `COMPLETED + NOT_DISPATCHED + ALREADY_ABSENT`。若 ref 存在，cleanup 必须只针对该 resource 发起受建模的 PFCP deletion path。

### 6.15 OperationAcceptanceError

以下错误发生在 `backendOperationRef` 被正式 accepted/backend effect dispatch 前：

```text
WORLD_NOT_FOUND
WORLD_GENERATION_MISMATCH
EXPECTED_REVISION_MISMATCH
MALFORMED_REQUEST
UNSUPPORTED_CONTRACT_VERSION
UNSUPPORTED_OPERATION
INVALID_PARAMETER
```

规则：

```text
acceptance error
  -> no backend side-effecting protocol dispatch
  -> no protocolTransactionRef
  -> not REJECTED
  -> not INVALID_PRESTATE
```

`INVALID_PRESTATE` 只用于 request/binding 都合法，但当前 authoritative 5GC state 不满足 operation precondition 的情况。

### 6.16 Provider-visible knowledge boundary

C6 `OperationResult` 代表 backend/provider-visible knowledge，而不是 simulator 进程对整个 world 的全知视图。

response-loss 时禁止：

```text
WAIT_EXPIRED result
  + sourceFactRefs = hidden UPF committed-resource fact
  + reasonText = "resource definitely committed"
```

正确做法：

```text
C6 -> WAIT_EXPIRED
C2 -> explicit PFCP_RESOURCE read during reconcile
C4 -> response DROPPED Network Observation when Runtime needs it
Runtime -> derive OUTCOME_UNKNOWN/recovery decision
```

`startWorldRevision/endWorldRevision` 只用于 fence/provenance。revision 发生变化不能被解释成“目标 side effect 已成功”，因为同一 operation 可能包含 SMF procedure-state、UPF resource 等多个 commit point。

### 6.17 C6 canonical fixture matrix

| Fixture | 预期 |
|---|---|
| normal create | `COMPLETED + DISPATCHED`，有 PFCP transaction ref |
| endpoint explicit reject | `REJECTED + DISPATCHED` |
| response dropped after UPF commit | `WAIT_EXPIRED + DISPATCHED`，不携带 generic commit truth |
| create while conflicting PFCP resource exists | `INVALID_PRESTATE + NOT_DISPATCHED` |
| release absent session | `INVALID_PRESTATE + NOT_DISPATCHED` |
| cleanup existing exact resource | `COMPLETED + DISPATCHED` |
| cleanup exact resource already absent | `COMPLETED + NOT_DISPATCHED + ALREADY_ABSENT`，revision unchanged |
| stale world generation | acceptance error `WORLD_GENERATION_MISMATCH` |
| expected revision mismatch | acceptance error `EXPECTED_REVISION_MISMATCH` |
| same Runtime requestId across recovery invocations | allowed；distinct `backendOperationRef`，不得 simulator dedupe |
| Host wait timeout while backend continues | Host lifecycle 不重写 C6 result/state |
| identical seed + scheduler + inputs | semantic ordering/result deterministic |

contract fixture 还必须断言 `summary/reasonText` 不参与 operation identity 或 result semantic equality。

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
env-5gc-sim InspectX()
       ├─ Runtime read-only Capability -> ToolResult -> Agent
       └─ Runtime ObservationSource -> NormalizedObservation -> Predicate
```

允许一次 source read 被两条路径复用，但：

```text
ToolResult != Predicate verdict
```

Tool 不拥有事实 authority。


## 9A. UE identity lookup is owned by ca-provider-common, not this simulator

用户可见 name/alias 到执行身份的解析是跨域能力，由
`ca-provider-common` 拥有（canonical `subject.identity.lookup@v1` +
compatibility `ue.identity.lookup@v1`）；它与 registration 内部的
`ue.identity.resolve@v1` 不是同一个 semantic operation。

```text
Agent -> ca-mcp -> RuntimeHost admitted capability
  -> ProviderBinding -> ca-provider-common provider
  -> subjectRef + 5gc.supi + mappingRevision/provenance
  -> env-5gc-sim C2/C6 (SUPI-anchored domain read/operation)
```

`env-5gc-sim` 不提供任何 alias lookup surface，不承担
`mappingRevision` authority。sim 侧稳定的 domain anchor 见
`docs/design/simulated-ue-identity-anchors.md`：SUPI (+ pduSessionId /
pfcpResourceRef) + `(worldRef, worldGeneration)` fence。联合 Trial 的
seed SUPI 必须与 Common Provider `5gc.supi`（15 位数字）逐字相等；
对齐方式由 trusted setup 同时 provision 两边保证，不在运行时互相推导。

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
  -> env-5gc-sim

env-5gc-sim protocol event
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
    -> env-5gc-sim

AGENT_RUNTIME
  Agent
    -> ca-mcp
    -> same Runtime Capability
    -> same ProviderBinding
    -> env-5gc-sim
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

## 19. C6 machine status

本文件已经冻结 C6 的字段级 semantic profile，可以直接生成 canonical schema/fixtures：

```text
[DESIGN_FROZEN] FiveGCSimOperation.v1 family
[DESIGN_FROZEN] OperationRequest / OperationResult / OperationAcceptanceError
[DESIGN_FROZEN] BackendOperationRef vs Runtime request/run/invocation identity
[DESIGN_FROZEN] resultCode + backendEffectDispatch matrix, including explicit idempotent no-op
[DESIGN_FROZEN] first-slice typed SubjectRef / parameter profile
[DESIGN_FROZEN] create/release/targeted cleanup semantics
[DESIGN_FROZEN] provider-visible knowledge boundary
[DESIGN_FROZEN] deterministic deadline / idempotency / concurrency rules
[SCHEMA_PRESENT] canonical schema/profile files under schemas/v1alpha1
[FIXTURE_PRESENT] request/result/error fixtures include owner-local QoS modification
[OWNER_LOCAL_IMPLEMENTED] C6 operation producer and deterministic local operations
[OPEN] Runtime Provider adapter consumer
```

Owner-local implementation does not qualify external Runtime consumer,
Service Fabric delivery, Network Observation, or reliability integration.

```text
Runtime consumer integration remains OPEN
cross-repo acceptance remains NOT_RUN
```

## 20. 不变量

```text
Simulation operations implement reference backend behavior; Runtime Capability remains CA authority.
Capability != ProviderBinding != env-5gc-sim operation.
Simulator does not own Context/AgentProfile/Toolset/Tool eligibility.
Read-only Capability and Assurance may share the same env-5gc-sim fact read.
Simulator endpoint behavior and Service Fabric network behavior are separate.
Protocol-boundary fault is not encoded as a simulator outcome shortcut.
Endpoint commit is independent from response delivery.
Primitive action is not silently upgraded into ensure.
Known absent / negative / unavailable / invalid remain distinct.
Runtime Outcome remains outside env-5gc-sim.
```
