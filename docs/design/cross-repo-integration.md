# S3-S5 Cross-Repository Integration Design

Status: Accepted  
Version: v0.2  
Date: 2026-09-22  
Scope: first N4/PFCP reference-simulation slice

## 1. 目的

本文把 S3、S4、S5 从“阶段说明”推进到可施工的跨仓集成设计，同时严格保持 owner contract 边界。

它回答：

```text
S3:
  env-5gc-sim 如何消费 C1/C3/C4/C5
  scheduler/Fabric adapter 在哪里接
  endpoint registration/delivery 如何与 world generation 对齐
  哪些事件/receipt 属于 Fabric，不属于 simulator

S4:
  Lab 如何 materialize 进程
  Sandbox 如何组成 Environment
  Environment READY 如何聚合
  reset 如何跨 simulator/Fabric/scheduler/Runtime 做 generation fence

S5:
  Runtime 怎样消费 C2/C6
  ProviderBinding / ProviderKnowledge 怎样与 C6 identity 分层
  ObservationSource 怎样直接保留 C2/C4 owner provenance
  transport ambiguity 怎样不变成 blind retry
```

本文**不定义** C1/C3/C4/C5/C7 的 wire schema；只定义：

```text
env-5gc-sim consumer obligations
adapter seam
integration order
fail-closed behavior
test topology
evidence requirements
diagnosis
```

具体 field/wire identity必须引用 owner machine contract。

## 2. 开工 Gate

### S3 authoritative integration

必须：

```text
S0 PASS
S2 PASS
Process Preparation PASS
C1 READY for required scheduler binding
C3 READY for endpoint registration/delivery
C4 READY for FabricEvent/disposition/receipt references
```

S3-09～11 还需要：

```text
C5 READY
```

### S4 authoritative integration

必须：

```text
S3 required integration available
C1 Environment/scheduler machine binding READY
CA Lab managed process adapter contract usable
Sandbox Environment composition/reset contract usable
```

### S5 authoritative integration

必须：

```text
usable S4 Environment
C7 Provider/read/ObservationSource binding READY enough for first slice
C4 Network Observation consumer path usable
```

Gate 未满足时：

```text
implement local adapter shell / fixture consumer / component test
mark affected acceptance = BLOCKED
do not create replacement owner schema
```

## 3. Adapter 包边界

本仓：

```text
internal/binding/
  scheduler_adapter.go
  scheduler_contract_test.go
  fabric_adapter.go
  fabric_contract_test.go
  endpoint_registration.go
  delivery.go
  status.go
  generation.go
```

规则：

```text
binding/*
  may depend on owner client/generated contract package when published
  may depend on internal scheduler/endpoint/pfcp seams
  must not own world state
  must not advance worldRevision
  must not create Runtime Outcome
  must not create FabricEvent
```

owner contract fixture进入 consumer contract test；不要复制 schema进本仓改名维护。

## 4. C1 Scheduler Adapter

S2 的 `scheduler.Port` 保持为 owner-local abstraction。

S3 implementation：

```text
C1 owner client/material
-> C1SchedulerAdapter
-> scheduler.Port
```

adapter最低职责：

```text
VerifyBinding
ResolveLogicalDuration
Schedule
WaitUntil
Cancel/InvalidateGeneration as owner contract permits
```

但这些方法名不是 C1 wire contract。

### 4.1 Binding fence

adapter必须绑定：

```text
environmentRef
environmentGeneration
schedulerBindingRef
scheduler profile identity/digest where owner exposes it
```

每次 schedule/wait至少验证当前本地 world generation仍与 binding一致。

### 4.2 Same scheduler proof

S3-01 的关键不是“两边字符串看起来相同”，而是：

```text
Sandbox owner record
  -> schedulerBindingRef

env-5gc-sim verified adapter
  -> same binding identity

Service Fabric verified adapter
  -> same binding identity
```

证据中必须保留三方关联。

### 4.3 Failure

scheduler adapter失效：

```text
process leaves READY
new mutation blocked before dispatch where possible
no wall-clock fallback
```

已有 DISPATCHED operation按 owner contract可知信息继续；不能自行假设 cancellation。

## 5. C3 Fabric Adapter

目标链：

```text
SMF/UPF owner-local endpoint
-> pfcp.Message candidate
-> C3FabricAdapter
-> explicit C3 submit (SimulatedProtocolEnvelope)
-> Service Fabric OBSERVED / disposition
-> C3 delivery callback
-> C3FabricAdapter
-> endpoint.Registry
-> destination handler
-> canonical ACK back to Service Fabric
```

### 5.1 Outbound translation

Service Fabric **不会轮询** `env-5gc-sim` 获取 protocol message。每条需要 mediation 的 SIMULATED 消息都必须由 source endpoint 经 `C3FabricAdapter` 显式 submit；submit 是消息进入 Fabric authority boundary 的唯一 production 路径。producer 只提交 candidate/envelope，不创建 `FabricEvent`，也不能直接调用 destination handler 绕过 Fabric。

只翻译：

```text
source endpoint identity
destination endpoint identity
protocol/interface/message kind
transaction/session correlation
generation/scheduler binding
fault-match semantic fields required by owner contract
```

禁止塞入：

```text
Runtime Outcome
Benchmark case verdict
simulator global event sequence
hidden world truth not required for delivery/match
```

### 5.2 Canonical messageRef

local candidate identity可以存在，但：

```text
canonical messageRef
Fabric owner ordering
FabricEvent ref
```

只由 Fabric owner产生。

simulator不能提前给出“最终 messageRef”。

### 5.3 Delivery

收到 C3 delivery后：

```text
validate environment/generation
validate scheduler binding
validate destination endpoint registration
validate protocol semantic
translate to internal pfcp.Message
invoke handler
```

若 generation stale：

```text
reject/fail closed
no world commit
```

## 6. Endpoint Registration Lifecycle

### startup

```text
process BINDING
-> scheduler verified
-> register SMF endpoint
-> register UPF endpoint
-> retain owner registration refs
-> process READY
```

### reset

```text
ready=false
-> invalidate/unregister old registration
-> reset world generation
-> verify new scheduler binding
-> register new-generation endpoints
-> ready=true
```

### shutdown

```text
ready=false
-> stop new mutation admission
-> unregister endpoint registrations where possible
-> drain
```

old registration callback即使晚到，也必须再被 local generation fence拒绝。

## 7. C4 Network Observation Consumption Boundary

env-5gc-sim不消费 C4 来决定自己的 domain commit。

C4主要被：

```text
Runtime
Benchmark Engine
acceptance/evidence collector
```

消费。

本仓只保留必要 correlation：

```text
backendOperationRef
protocolTransactionRef
Fabric owner messageRef if returned through allowed delivery context
```

不能把 C4 FabricEvent copy进 WorldStore 变成 simulator state。

## 8. S3 Message Disposition Semantics

本仓必须按 Fabric owner语义解释：

```text
FORWARDED
  != endpoint handler succeeded
  != domain commit

DELIVERED
  = destination handler invoked
  != business success

DROPPED
  = no destination delivery

DELAYED
  = owner scheduler future delivery
```

因此：

```text
PFCP request DELIVERED
-> UPF handler may commit

PFCP response DROPPED
-> UPF commit can already exist
-> SMF handler not invoked
```

## 9. S3 Happy-path Sequence

```text
Runtime/provider caller
-> env-5gc-sim C6 create
-> session CREATING commit
-> SMF builds PFCP request candidate
-> C3FabricAdapter explicitly submits request envelope
-> Fabric accepts / OBSERVED / emits owner refs
-> request DELIVERED to UPF
-> UPF commits PFCP resource
-> UPF builds response candidate
-> C3FabricAdapter explicitly submits response envelope
-> Fabric OBSERVED / disposition
-> response DELIVERED to SMF
-> SMF commits session ESTABLISHED
-> C6 COMPLETED
```

Required cross-owner correlation：

```text
Runtime invocation
C6 backendOperationRef
PFCP transactionRef
Fabric messageRef(s)
C2 SourceFact refs/revisions
```

没有要求存在 global sequence。

## 10. C5 Intervention Consumer Boundary

protocol-local fault流程：

```text
Benchmark Engine
-> InterventionInstance
-> executor binding
-> Service Fabric executable lease
-> Fabric local match/enforcement
-> BoundaryFaultReceipt
```

env-5gc-sim：

```text
does not install protocol fault
does not mirror lease
does not mirror receipt
does not suppress response
```

### 10.1 One-shot response drop

首片匹配目标应由 owner contract表达为明确 typed constraints；本仓只提供真实可关联 transaction/session语义。

当 response被 drop：

```text
UPF resource commit remains
SMF response handler not invoked
C6 waits until logical budget
C6 returns WAIT_EXPIRED
```

## 11. S3 Required Tests

owner contract READY后至少：

```text
TestS3_01_SharedSchedulerBinding
TestS3_02_EndpointRegistrationFencedByGeneration
TestS3_03_RequestTraversesFabricBeforeUPFHandler
TestS3_04_ResponseTraversesFabricAfterUPFCommit
TestS3_05_DroppedRequestDoesNotReachUPF
TestS3_06_DelayReorderUsesSharedLogicalScheduler
TestS3_07_CorrelationUsesExplicitRefs
TestS3_08_Level1DoesNotFabricateCapture
TestS3_09_OneShotLeaseInstalledBeforeMutation
TestS3_10_DropReceiptMatchesExactResponse
TestS3_11_OneShotLeaseDoesNotDoubleHit
```

这些名字与 S3 acceptance一一对应。

## 12. S3 Evidence

至少：

```text
C1 binding identity
simulator registration refs
Fabric acquisition/message refs
FabricEvent/disposition refs
PFCP transactionRef
C2 fact/revision before/after endpoint handler
C5 lease/receipt refs when applicable
negative endpoint-dispatch count for dropped request
negative proof of second hit for one-shot lease
```

本地 adapter log不是 C4 evidence。

## 13. S3 Common Failures

### request在 Fabric 前已经让 UPF commit

说明绕过 C3，FAIL。

### response drop由 endpoint fixture完成

说明故障边界错误，FAIL。

### simulator产生 FabricEvent

第二 authority，FAIL。

### TestScheduler仍在 production composition

说明 C1没真正接上，不能 CROSS_REPO PASS。

## 14. S4 Composition Topology

目标：

```text
CA Lab managed resources
  ├─ env-5gc-sim process
  ├─ ca-service-fabric process/lane
  └─ required Sandbox scheduler/control resources

Sandbox Environment
  ├─ environmentRef
  ├─ environmentGeneration
  ├─ scheduler binding
  ├─ simulator world binding
  ├─ Fabric lane binding
  └─ evaluator binding where required
```

Lab管理“资源是否存在/进程是否活着”。

Sandbox管理“这些资源是否组成一个可用 Environment”。

两者状态不能合并。

## 15. S4 Materialization Order

推荐固定顺序：

```text
1 resolve Environment spec
2 allocate environmentRef/generation
3 materialize scheduler context
4 materialize Service Fabric resource/lane
5 materialize env-5gc-sim process config
6 start env-5gc-sim
7 verify simulator /identity
8 establish simulator scheduler binding
9 establish Fabric scheduler binding
10 register simulator endpoints
11 verify all generation/binding identities
12 publish Environment READY
```

Environment READY前不得对 Runtime公布可执行 binding。

## 16. S4 Readiness Aggregation

Environment READY最少依赖：

```text
Lab: required managed resources PRESENT/READY
Sandbox: Environment generation current
scheduler: current binding valid
simulator: health ready + current world generation
Fabric: simulated lane ready + endpoint registrations current
```

不依赖：

```text
UE currently has PDU session
specific operation succeeded
Benchmark intervention installed
```

registered UE seed属于业务初始状态，不是 Environment readiness本身。

## 17. S4 Reset Transaction

高层状态：

```text
READY
-> RESETTING / not executable
-> new generation materializing
-> bindings current
-> READY
```

执行顺序：

```text
1 block new workload/Runtime dispatch
2 wait/resolve active operation policy
3 cancel/close Engine interventions for old generation
4 drain/invalidate Fabric scheduled delivery/old registrations
5 establish new Environment generation + scheduler context
6 call simulator host reset with new generation/binding
7 register new simulator endpoints
8 invalidate old Runtime Provider/read bindings
9 rebuild evaluator access/session if required
10 verify lineage
11 publish Environment READY
```

如果任一步失败：

```text
Environment remains not READY
old generation never becomes current again by rollback shortcut
no partial new generation advertised as READY
```

## 18. S4 Old-generation Defense in Depth

必须有多层：

```text
Sandbox Environment generation
Scheduler generation fence
Fabric registration/message generation fence
env-5gc-sim WorldStore generation fence
Runtime binding generation fence
```

任一旧 callback/read/mutation：

```text
must fail closed at first applicable owner
```

但不能依赖“其他 owner肯定挡住”而省略自己的 fence。

## 19. S4 Tests

```text
TestS4_01_EnvironmentReadyRequiresAllBindings
TestS4_02_CompositionLineagePreservesOwners
TestS4_03_ResetInvalidatesOldGenerationEverywhere
TestS4_04_SandboxDoesNotRelayFiveGCFacts
TestS4_05_ProtocolFaultReceiptRemainsFabricOwned
```

真正 PASS必须是 CROSS_REPO；本仓 component test只能用于准备。

## 20. S4 Evidence

```text
Lab instance/resource refs
processInstanceRef
environmentRef/generation
schedulerBindingRef
simulator worldRef/generation
Fabric lane/endpoint registration refs
READY/not-ready transitions
reset lineage
old-generation rejection records
cleanup ownership
```

## 21. S5 Runtime Adapter Topology

目标：

```text
Runtime ProviderBinding
  -> env-5gc-sim Provider adapter
  -> C6 HTTP

Runtime read-only Capability
  -> C2 read adapter
  -> C2 HTTP

Runtime ObservationSource
  -> C2 fact source
  + C4 Network Observation source where predicate/reconcile requires it
```

Runtime不通过 Sandbox relay读取 5GC domain fact。

## 22. C7 Binding Freeze

Runtime在 authoritative dispatch前必须冻结：

```text
Environment identity/generation
simulator endpoint identity
process/world identity as required
C2/C6 contract/profile identity
ProviderBinding ref/digest
credential/connection refs when applicable
```

endpoint discovery/reachability不等于 admission。

## 23. C6 -> ProviderKnowledge Mapping

adapter输入：

```text
C6 OperationResult
transport outcome
authoritative Runtime dispatch record
```

映射原则：

```text
COMPLETED
  -> successful provider knowledge candidate

REJECTED
  -> explicit provider/business rejection knowledge

INVALID_PRESTATE
  -> explicit no-backend-dispatch semantic result

WAIT_EXPIRED
  -> provider lacks terminal response knowledge
  -> candidate for Runtime uncertainty handling
  -> not automatically OUTCOME_UNKNOWN
```

Runtime还必须结合：

```text
side-effect classification
authoritative dispatch fact
available C2/C4 evidence
Runtime policy
```

才能形成最终 Outcome。

## 24. Runtime vs C6 Identity

必须同时保留：

```text
Runtime request/invocation ref
Runtime authoritative dispatch record
ProviderBinding ref
C6 backendOperationRef
PFCP transactionRef
```

不能用一个 id覆盖全部层级。

recovery时：

```text
old UNKNOWN Runtime invocation remains historical
cleanup/retry gets new Runtime/provider/backend/protocol identity
explicit lineage links them
```

## 25. C2 Runtime Read

adapter必须保留 owner-native：

```text
sourceAuthority
factRef
worldRef
worldGeneration
evaluatedWorldRevision
schemaRef/schemaDigest
contentDigest/materialRef when present
subject/resolution
```

Runtime可以归一化成内部 observation，但不能丢 source provenance。

## 26. ObservationSource

同一 C2 owner material可以服务：

```text
Agent read-only result
Runtime Predicate/Assurance
Runtime Reconcile
```

但：

```text
Agent read result != Predicate verdict
C2 fact != Runtime Outcome
C2 fact != Benchmark Verdict
```

C4 Network Observation保持独立 source。

## 27. Stale Binding

Runtime调用旧 generation：

```text
simulator returns generation mismatch
Runtime binding marked stale/invalid as owner policy dictates
no automatic rebind + replay of mutation
```

重新 binding是新的显式 owner action。

## 28. Transport Ambiguity

三类必须分开：

```text
C6 deterministic response wait expiry
Runtime provider/execution deadline
HTTP transport/socket failure
```

特别：

```text
HTTP timeout after authoritative dispatch
!= safe retry
```

Runtime应进入其 own recovery semantics；simulator不提供“其实没提交”的oracle shortcut。

## 29. Evaluator-only Access

普通：

```text
Runtime Provider
Runtime ObservationSource
Agent read-only
```

默认都不得访问 evaluator-only SourceFact。

Benchmark evaluator的隐藏访问必须走受信 binding，并保留 access provenance。

不能因为“同一个 HTTP server”就共享权限。

## 30. S5 Tests

```text
TestS5_01_RuntimeReadPreservesC2Provenance
TestS5_02_ObservationSourceReusesOwnerMaterialWithoutOwningVerdict
TestS5_03_RuntimeDispatchAndBackendDispatchRemainDistinct
TestS5_04_StaleBindingFailsWithoutReplay
TestS5_05_C2AndC4RemainDistinctEvidenceSources
TestS5_06_OrdinaryRuntimeCannotReadEvaluatorOnlyFacts
```

权威测试主要在 ca-runtime；env-5gc-sim保留 owner API contract tests。

## 31. S5 Evidence

```text
ProviderBinding ref/digest
Runtime invocation/dispatch ref
simulator endpoint/world identity
C6 backendOperationRef/result
C2 fact refs
C4 Fabric refs
Runtime ProviderKnowledge
Runtime Outcome when applicable
access-denied evidence
stale binding negative evidence
```

## 32. Cross-repo Integration Stop Rules

如果 owner contract缺失：

```text
C1 missing
-> stop before real SchedulerAdapter wire mapping

C3 missing
-> stop before real endpoint registration/delivery

C4 missing
-> stop before authoritative Fabric evidence consumption

C5 missing
-> stop before executable intervention lease

C7 missing
-> stop before authoritative Runtime ProviderBinding/read adapter
```

允许继续：

```text
local seam
consumer test scaffold
owner fixture importer
readiness/error handling
process/component tests
```

不允许：

```text
guessed JSON
temporary duplicated schema
stringly-typed map bridge
mock -> CROSS_REPO PASS
README prose -> decoder implementation
```

## 33. Definition of Done

### S3

```text
S3-01..11 CROSS_REPO PASS
real C1/C3/C4/C5 owner records used
no TestScheduler/LocalFabric production fallback
no simulator-owned network fault/evidence
```

### S4

```text
S4-01..05 CROSS_REPO PASS
Environment READY/reset lineage complete
old generation fails closed across owners
cleanup ownership proven
```

### S5

```text
S5-01..06 CROSS_REPO PASS
Runtime C2/C4/C6/C7 identities preserved
transport ambiguity does not cause blind retry
evaluator access boundary proven
```

如果 owner contract仍 BLOCKED，本文保持 DESIGN READY，而相应阶段保持 BLOCKED/PARTIAL。
