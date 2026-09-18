# ca-5gc-sim 实施与验收计划

Status: Accepted  
Version: v0.1  
Date: 2026-09-18

## 1. 文档职责

本文把已经冻结的 `ca-5gc-sim` human/machine design 翻译成**可以直接实施的顺序、包边界、依赖 Gate 和交付物**。

它不重新定义 C2/C6 语义，也不复制 C1/C3/C4/C5/C7/C8 owner contract。

配套文档：

- [phase-acceptance.md](phase-acceptance.md)：唯一行为验收编号与通过条件；
- [acceptance-evidence.md](acceptance-evidence.md)：验收证据落盘规则；
- [machine-contract-ledger.md](machine-contract-ledger.md)：跨仓 machine contract 依赖与当前阻塞；
- [sandbox-simulator-extraction.md](sandbox-simulator-extraction.md)：legacy `ca-sandbox/simulator` 抽取迁移；
- [../WORK.md](../WORK.md)：唯一实时进度与 PASS/FAIL/BLOCKED 状态来源。

Accepted implementation plan 不等于实现完成。实际状态只看 `WORK.md`。

## 2. 开工原则

新开发者不需要先理解完整 ConnectionAgent，但必须遵守下面四条：

1. **schema 驱动**：C2/C6 Go 类型与行为由 `schemas/v1alpha1/**` 和 canonical design 驱动，不从 legacy struct 反推新 contract；
2. **owner 驱动**：C1/C3/C4/C5/C7/C8 缺 machine contract 时，停在 adapter seam，不自行发明 wire DTO、HTTP API、状态或错误码；
3. **commit 与 delivery 分离**：5GC domain commit 由 simulator endpoint 决定，protocol message 是否到达由 Service Fabric 决定；
4. **可验收再扩 scope**：先闭合 N4/PFCP vertical slice，再扩 registration dynamic flow、N11、N2/N3、QoS。

## 3. Definition of Ready

### 3.1 可以立即实施的范围

以下 owner-local 范围已经足够开工：

```text
C2 WorldHandle / worldGeneration / worldRevision
C2 FactReadRequest / FactReadResult / SourceFactMaterial
C6 OperationRequest / OperationResult / acceptance error
minimal UE registered seed
minimal SMF session state
minimal PFCP resource state
PDU_SESSION_CREATE
PDU_SESSION_RELEASE
PFCP_RESOURCE_CLEANUP
FOUND / KNOWN_ABSENT / KNOWN_NEGATIVE / UNAVAILABLE / INVALID_QUERY
COMPLETED / REJECTED / WAIT_EXPIRED / INVALID_PRESTATE
deterministic local commit semantics
```

### 3.2 不允许自行补齐的范围

以下 machine contract 未 READY 时只能预留接口、fake-free contract test seam 或 adapter skeleton，不能自行定义权威 wire shape：

```text
C1 Sandbox scheduler binding machine API
C3 SimulatedProtocolEnvelope / endpoint registration-delivery
C4 FabricEvent / delivery disposition / BoundaryFaultReceipt
C5 InterventionInstance / executable boundary lease install contract
C7 Runtime Provider/read/ObservationSource concrete bindings
C8 immutable typed-evidence closure/materialization
```

这些状态以 [machine-contract-ledger.md](machine-contract-ledger.md) 为准。

## 4. Go module 与目录

S0 Contract Gate 是首次可执行代码阶段，因此在 S0 初始化 Go module，并在同一变更中按中央规范登记仓库。S0 只引入 contract tooling，不创建假 simulator service；S2 才开始 World/C2/C6 production implementation。

目标目录：

```text
cmd/ca-5gc-sim/
  main.go

internal/world/
  world.go
  handle.go
  revision.go
  store.go

internal/amf/
  state.go

internal/smf/
  state.go
  transition.go

internal/upf/
  state.go
  transition.go

internal/pfcp/
  semantic.go
  correlation.go

internal/fact/
  reader.go
  material.go
  canonicalize.go

internal/operation/
  service.go
  validate.go
  result.go

internal/endpoint/
  smf.go
  upf.go
  fabric_port.go
  scheduler_port.go

internal/fixture/
  seed.go
  endpoint_behavior.go

internal/contractcodec/
  canonical.go
  schema.go
  digest.go
internal/contracttest/
  fixtures.go
```

文件名允许在实现中微调，但**包职责和依赖方向不可随意改变**。不得新增 `pkg/`。

## 5. 包职责与依赖方向

### 5.1 `internal/world`

唯一职责：

```text
world identity
worldGeneration fence
worldRevision authority
atomic domain commit boundary
current authoritative state container
reset/invalidation mechanics
```

规则：

- `worldRevision` 只能在明确 domain commit point 推进；
- 一个原子 commit 同时改变多个字段时共享一个新 revision；
- 需要暴露 partial effect 时必须拆成多个显式 commit point；
- read 不推进 revision；
- reset 必须生成新 generation，并使旧 generation 的 request/material fail closed。

### 5.2 `internal/amf` / `smf` / `upf`

只保存对应 NF/domain 状态与纯 transition 规则。

禁止：

- 持有 Runtime Outcome；
- 持有 Fabric delivery truth；
- 用 wall clock 决定 authoritative transition；
- 直接生成 Benchmark Verdict/GroundTruth。

### 5.3 `internal/pfcp`

只保存 simulator 内部需要的 PFCP semantic vocabulary/correlation helper。

它**不是 C3 SimulatedProtocolEnvelope authority**。跨进程/跨仓 envelope 必须消费 Service Fabric owner contract。

### 5.4 `internal/fact`

实现 C2：

```text
FactReadRequest
  -> generation/revision/query validation
  -> current world snapshot
  -> typed FactReadResult
  -> optional SourceFactMaterial
```

必须：

- read-only；
- one read binds one evaluated worldRevision；
- stable ordering/canonicalization；
- evaluator-only access 通过显式授权入口，而不是 payload 自升权；
- `UNAVAILABLE/INVALID_QUERY` 不伪造成 authoritative SourceFactMaterial。

### 5.5 `internal/operation`

实现 C6 acceptance 与 orchestration，不拥有协议 delivery。

处理顺序：

```text
validate contract/profile
-> validate worldRef/generation/revision fence
-> validate semantic pre-state
-> allocate backendOperationRef
-> dispatch endpoint work when required
-> wait for modeled response/deadline
-> produce backend knowledge result
```

`Runtime requestId` 只做 correlation，不作为 simulator dedupe authority。

### 5.6 `internal/endpoint`

实现 simulated SMF/UPF endpoint behavior。

首片中：

```text
SMF endpoint creates PFCP request candidate
Service Fabric decides delivery
UPF endpoint receives delivered request
UPF commits PFCP resource
UPF creates PFCP response candidate
Service Fabric decides response delivery
SMF endpoint receives delivered response or modeled wait expires
```

Service Fabric machine contract 未 READY 前，`fabric_port.go` 只能定义**本仓消费需要的最小内部 port/interface**，不能发布成跨仓 authority；owner contract READY 后由 adapter 实现。

### 5.7 `internal/fixture`

只保存：

- deterministic initial seed；
- explicit endpoint/reference-behavior fixture。

不得把 protocol drop/delay/reorder 放回 simulator fixture。

## 6. 构造与生命周期

推荐 composition：

```text
cmd/ca-5gc-sim
  -> WorldStore
  -> FactReader
  -> OperationService
  -> EndpointRegistry
  -> SchedulerPort
  -> FabricPort
```

启动阶段：

1. 校验本进程支持的 C2/C6 contract/profile；
2. 构造空 WorldStore；
3. 等待 Sandbox/Environment composition 创建或绑定 world；
4. 安装 deterministic seed；
5. 注册 simulated endpoints；
6. 只有 owner bindings 可用后才进入 ready。

`process alive != simulation ready`。

Reset：

```text
old generation fenced
-> pending old-generation work invalidated/cancelled by owner mechanics
-> endpoint registrations invalidated
-> new worldGeneration created
-> seed reapplied
-> new bindings registered
```

不得把旧 material/ref 重新标成 current。

## 7. 首个 vertical slice 的实施顺序

|顺序|交付|关键产物|对应验收|
|---|---|---|---|
|0|Contract gate|初始化 go.mod；schema validator、fixture loader、schema.lock、canonical/digest、cross-record assertions|S0-01～S0-05|
|1|Legacy characterization|KEEP/CHANGE/MOVE/DROP inventory|S1-01～S1-05|
|2|World core|generation/revision/atomic commit/reset|S2-01～S2-04|
|3|C2 fact/read|typed read、SourceFact、negative semantics|S2-05～S2-09|
|4|C6 operation core|acceptance、pre-state、idempotent no-op、backend refs|S2-10～S2-14|
|5|Local endpoints|SMF/UPF/PFCP commit model|S2-15～S2-17|
|6|C1/C3/C4 integration|shared scheduler + Fabric simulated lane|S3-01～S3-08|
|7|C5 response-loss fault|preinstalled lease + response drop receipt|S3-09～S3-11|
|8|Sandbox composition|world/binding/reset ownership split|S4-01～S4-05|
|9|Runtime binding|C2 read + C6 mutation + Network Observation|S5-01～S5-06|
|10|Reliability closure|UNKNOWN/reconcile/recovery/replay|S6-01～S6-08|
|11|Legacy removal|consumer switch + hidden-consumer search|S7-01～S7-05|

任何一步依赖的 owner contract 未 READY，对应 case 标 `BLOCKED`，不允许通过临时复制 owner schema“继续推进”。

## 8. S0 — Contract gate

详细实现设计以 [`../design/contract-gate.md`](../design/contract-gate.md) 为唯一正文。本节只保留阶段摘要。

S0 首先初始化最小 Go module 与中央 layout profile，然后补齐当前缺失的正向 fixtures：

```text
C2 registration FOUND + SourceFactMaterial
C2 PDU_SESSION KNOWN_ABSENT + SourceFactMaterial
C2 PFCP_RESOURCE FOUND count=1
C2 PFCP_RESOURCE FOUND count>1
C2 ordinary/evaluator-only negative pair
C6 normal create COMPLETED
C6 endpoint REJECTED
C6 INVALID_PRESTATE / NOT_DISPATCHED
C6 cleanup existing resource
C6 expected revision mismatch
```

随后建立：

- strict YAML/JSON parse；
- Draft 2020-12 schema validation 与 offline local `$ref` closure；
- derived `schema.lock.json`；
- fixture manifest + positive/negative validation；
- C2/C6 cross-record invariant tests；
- canonical JSON / schema profile digest / SourceFact content digest helper；
- unknown enum/version/profile/field fail-closed tests。

S0 通过前不写 World/FactReader/OperationService/endpoint 等 simulator 业务实现。

## 9. S1 — Legacy characterization

对 `ca-sandbox/simulator` 当前行为逐项建立 characterization，不直接复制代码。

每项分类：

```text
KEEP
CHANGE
MOVE_TO_FABRIC
MOVE_TO_SANDBOX
DROP
```

至少覆盖：

- registration；
- session create/modify/release；
- PFCP/resource；
- QoS/connectivity；
- response-loss / unknown；
- known absent vs unavailable；
- reset；
- legacy GroundTruth/Observation naming。

结果是迁移输入，不是新 contract。

## 10. S2 — Owner-local minimal core

S2 的目标是**完全不依赖未冻结的跨仓 wire API，也能证明 C2/C6 本地语义正确**。

完成条件：

```text
same seed + same inputs
  -> same semantic state/revision/result

read
  -> no hidden mutation

stale generation/revision
  -> fail closed

invalid pre-state
  -> no endpoint dispatch

UPF PFCP commit
  -> explicit world revision

WAIT_EXPIRED
  -> no generic committed/notCommitted truth
```

S2 测试必须直接使用 canonical schema fixtures，不建立另一套 test-only DTO。

## 11. S3 — Service Fabric simulated lane

S3 只有在 [machine-contract-ledger.md](machine-contract-ledger.md) 中 C1/C3/C4/C5 对首片达到所需状态后才能做 authoritative integration。

连接必须保持：

```text
ca-5gc-sim endpoint
  -> C3 Fabric-owned acquisition input
  -> Service Fabric SIMULATED
  -> C4 FabricEvent/disposition
  -> destination endpoint only when delivered
```

response-loss：

```text
request delivered
-> UPF domain commit
-> response candidate emitted
-> Fabric drops response
-> BoundaryFaultReceipt proves boundary effect
-> simulator C6 returns WAIT_EXPIRED
```

不允许 endpoint 通过 `suppressResponse=true` 自己模拟网络丢包。

## 12. S4 — Sandbox composition

Sandbox 只负责 Environment + deterministic scheduler/composition。

必须证明：

- Environment identity 与 simulator world binding 显式关联；
- simulator 与 Fabric 消费同一 schedulerBindingRef；
- reset 后旧 generation 的 read/operation/message/schedule 全部失效；
- Sandbox 不 relay 5GC fact；
- Sandbox 不 relay protocol fault lease/receipt。

## 13. S5 — Runtime integration

Runtime adapter 必须明确区分：

```text
C7 Runtime Provider dispatch
!= C6 backendEffectDispatch

Runtime Outcome
!= C6 OperationResult

Runtime ObservationSource
!= ca-5gc-sim SourceFact authority
```

Mutation：

```text
Runtime Capability
-> ProviderBinding
-> C6 OperationRequest
-> endpoint/Fabric
-> C6 OperationResult
-> Runtime Outcome
```

Read/Assurance：

```text
Runtime read-only Capability ─┐
                              ├-> C2 fact/read
Runtime ObservationSource ────┘
```

## 14. S6 — Reliability closure

首片必须至少闭合：

1. happy create；
2. happy release；
3. PFCP response loss after UPF commit；
4. Runtime `OUTCOME_UNKNOWN`；
5. no blind retry；
6. reconcile using admitted domain + network evidence；
7. controlled cleanup/retry recovery；
8. recovery 后续事务不受历史 UNKNOWN 污染；
9. reset/replay determinism；
10. offline typed owner evidence closure。

Benchmark 不要求把某一种 recovery branch 当作普遍唯一答案；但首个 reference implementation 固定提供一条可验证的 cleanup/retry branch 便于验收。

## 15. S7 — Legacy removal

删除 legacy path 前必须同时满足：

```text
new ca-5gc-sim implementation complete for migrated scope
Service Fabric simulated lane accepted
Sandbox composition switched
Runtime Provider/read/ObservationSource switched
required S6 cases PASS
hidden consumer/import/search clean
migration-only compatibility unused
cleanup evidence complete
```

任一项未满足，legacy 保留但标明 deprecated/compatibility；不得“先删再修”。

## 16. 测试分层

```text
schema tests
  -> YAML schema shape / fixture validation

contract tests
  -> C2/C6 invariants / fail-closed / canonicalization

component tests
  -> real ca-5gc-sim process or production packages

cross-repo tests
  -> actual Sandbox/Fabric/Runtime/Engine owner implementations

system reliability tests
  -> response-loss / UNKNOWN / reconcile / recovery / replay

migration tests
  -> legacy consumer switch / removal gate
```

mock 可以用于 adapter 开发，但不能把要求 CROSS_REPO/SYSTEM_E2E 的 case 标 PASS。

## 17. 失败处理

实现中发现设计无法落地时：

```text
stop at the conflicting boundary
-> identify owner/canonical contract
-> update ADR/design/schema when required
-> update machine-contract-ledger
-> then resume implementation
```

禁止：

- 在代码里悄悄改变 enum 意义；
- 为了跑通临时复制造 owner DTO；
- 用 string/map passthrough 绕过 typed contract；
- 把 BLOCKED 记为 PASS；
- 用 wall-clock sleep 代替 deterministic scheduler semantic。

## 18. Definition of Done

首个 N4/PFCP slice 只有在以下条件同时满足时才算完成：

```text
S0 required cases PASS
S1 characterization complete
S2 required cases PASS
S3 required cases PASS
S4 required cases PASS
S5 required cases PASS
S6 required cases PASS
required evidence manifests valid
cleanup complete
WORK updated with exact commits/dependencies/evidence
```

S7 是迁移删除 Gate；没有完成 S7 不影响“新 slice 已可运行”的结论，但不能宣称 legacy migration 完成。
