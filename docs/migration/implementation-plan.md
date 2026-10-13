> **RETIRED: historical first-slice execution plan.** S0–S7 completed acceptance is recorded in `../WORK.md` and `../TRACEABILITY.md`; keep this file only to interpret the original execution sequence and preserved manifests. Do not use it as a current implementation queue.

# ca-5gc-sim 实施与验收计划

Status: Accepted  
Version: v0.3  
Date: 2026-09-18

## 1. 文档职责

本文把已经冻结的 `ca-5gc-sim` human/machine design 翻译成**可以直接实施的顺序、包边界、依赖 Gate 和交付物**。

它不重新定义 C2/C6 语义，也不复制 C1/C3/C4/C5/C7/C8 owner contract。

配套文档：

- [phase-acceptance.md](phase-acceptance.md)：唯一行为验收编号与通过条件；
- [acceptance-evidence.md](acceptance-evidence.md)：验收证据落盘规则；
- [machine-contract-ledger.md](machine-contract-ledger.md)：跨仓 machine contract 依赖与当前阻塞；
- [sandbox-simulator-extraction.md](sandbox-simulator-extraction.md)：legacy `ca-sandbox/simulator` 抽取迁移；
- [../design/contract-gate.md](../design/contract-gate.md)：S0 executable design；
- [../design/owner-local-core.md](../design/owner-local-core.md)：S2 executable design；
- [../design/versioning-and-compatibility.md](../design/versioning-and-compatibility.md)：apiVersion/contractVersion/schemaDigest/HTTP route compatibility；
- [../design/process-and-bindings.md](../design/process-and-bindings.md)：process/config/readiness/C2-C6 HTTP/external binding seam；
- [../WORK.md](../WORK.md)：唯一实时进度与 PASS/FAIL/BLOCKED 状态来源。

Accepted implementation plan 不等于实现完成。实际状态只看 `WORK.md`。

## 2. 开工原则

新开发者不需要先理解完整 ConnectionAgent，但必须遵守下面四条：

1. **schema 驱动**：C2/C6/process Go/HTTP 类型与行为由 `schemas/v1alpha1/**`、OpenAPI 和 canonical design 驱动，不从 legacy struct 反推新 contract；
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

S0 Contract Gate 是首次可执行代码阶段，因此在 S0 初始化 Go module，并在同一变更中按中央规范登记仓库。S0 只引入 contract tooling，不创建假 simulator service；S2 才开始 World/C2/C6 owner-local production implementation。

S0 最小目录：

```text
internal/contractcodec/
internal/contracttest/
```

S2 详细目录、依赖方向与构造方式以 [`../design/owner-local-core.md`](../design/owner-local-core.md) 为唯一施工正文。S2 主要增加：

```text
internal/contract/
internal/world/
internal/pfcp/
internal/scheduler/
internal/endpoint/
internal/smf/
internal/upf/
internal/fact/
internal/operation/
internal/fixture/
internal/testkit/
```

其中：

```text
internal/scheduler/
  = C1 未 READY 前的 private consumer-side seam

internal/endpoint/fabric_port.go
  = C3 未 READY 前的 private consumer-side seam

internal/testkit/
  = deterministic local scheduler/fabric/ref/evidence test composition
  = production packages must not import it
```

S2 **不要求创建 `cmd/ca-5gc-sim`**。正式 process lifecycle/config/readiness/C2-C6 transport 已由 [`../design/process-and-bindings.md`](../design/process-and-bindings.md) 冻结；它属于 S2 之后、S3 authoritative integration 之前可独立实现的 owner-process preparation。C1/C3/C4/C7 wire adapter 仍受 ledger Gate 约束。

`internal/amf/` 也不属于 S2 first slice 的必需目录；首片 registration 使用 deterministic registered-UE seed，动态 registration FSM 后续再进入对应 feature。

不得新增 `pkg/`。

## 5. S2 package 职责摘要

详细设计见 [`../design/owner-local-core.md`](../design/owner-local-core.md)。本页只保留实施摘要。

```text
internal/contract
  = canonical C2/C6 schema-backed private Go representation

internal/world
  = one materialized world
  = generation/revision authority
  = immutable snapshot
  = atomic commit/reset fence

internal/fact
  = C2 read-only acquisition
  = SourceFact producer

internal/operation
  = C6 acceptance/pre-state/dispatch/wait/result
  = private backend-operation journal

internal/pfcp
  = simulator-local PFCP semantic message/transaction vocabulary

internal/smf / internal/upf
  = first-slice endpoint behavior and explicit domain commit points

internal/scheduler
  = private consumer-side deterministic wait/schedule seam
  != C1 machine contract

internal/endpoint
  = private endpoint registry/FabricPort seam
  != C3/C4 machine contract

internal/fixture
  = deterministic seed + endpoint-local behavior fixture

internal/testkit
  = S2 component composition only
```

S2 必须保持：

```text
read never mutates world
one Store.Commit -> at most one revision increment
reset -> new generation fence + revision reset
old-generation callback -> commit rejected
duplicate PFCP resources remain visible
WAIT_EXPIRED result is immutable
LocalFabric has no drop/delay/reorder/fault semantics
TestScheduler has no wall-clock authority
```

## 6. 构造与生命周期

S2 不定义正式进程启动协议。owner-local component composition 固定由 `internal/testkit/composition.go` 组装：

```text
SeedSpec
  -> world.Store

world.Store
  -> fact.Reader

TestScheduler
  -> scheduler.Port

endpoint.Registry
  <- smf.Controller
  <- upf.Endpoint

ImmediateLocalFabric
  -> endpoint.Registry

smf.Controller / upf.Endpoint
  -> world.Store
  -> pfcp
  -> private FabricPort
  -> private SchedulerPort

operation.Service
  -> world.Store
  -> smf/upf
  -> SchedulerPort
  -> RefFactory
  -> operation.Journal
```

S2 reset 的硬安全边界：

```text
new generation published
-> any old-generation read/operation/callback commit fails closed
```

主动 cancel pending work 是资源清理优化，不是正确性的唯一防线。

正式：

```text
process start/stop
configuration
readiness
endpoint registration across process boundary
Sandbox world binding
C2/C6 transport
Runtime adapter target
```

均不属于 S2；S2 PASS 后按已冻结的 [`../design/process-and-bindings.md`](../design/process-and-bindings.md) 进入 Process Preparation，实现 owner process/config/C2-C6 HTTP 与 adapter seam。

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

详细施工图：[`../design/owner-local-core.md`](../design/owner-local-core.md)。本节只保留阶段目标。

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


## 19. 阶段执行 Runbook

本节是 S1～S7 的**唯一开发执行表**，固定使用：

```text
Inputs
Files/packages to implement
Owner contracts required
Implementation steps
Commands
Acceptance cases
Expected evidence
Common failure / diagnosis
Exit criteria
```

S0 与 S2 的详细施工规则仍分别以 `contract-gate.md`、`owner-local-core.md` 为准；本节不复制第二份算法正文。

### 19.1 S1 — Legacy Characterization

**Inputs**

```text
ca-sandbox/simulator/**
docs/migration/sandbox-simulator-extraction.md
docs/design/owner-local-core.md
docs/design/process-and-bindings.md
S1-01..05
```

**Files/packages to implement**

优先不修改 legacy production code。若现有测试不足以证明行为，可只在 `ca-sandbox/simulator/*_characterization_test.go` 增加 characterization tests。

长期结论写回：

```text
docs/migration/sandbox-simulator-extraction.md
```

至少维护一张 inventory：

```text
legacy symbol/file
observed behavior
classification = KEEP | CHANGE | MOVE_TO_FABRIC | MOVE_TO_SANDBOX | DROP
target package/owner
acceptance case
remaining consumers
removal gate
```

**Owner contracts required**

无新增 owner machine contract要求。S1 是 legacy事实调查。

**Implementation steps**

1. 固定 legacy commit；
2. 跑现有 simulator tests；
3. 对 registration/session/PFCP/QoS/connectivity/reset逐项 characterization；
4. 单独重现 `UnknownDisposition/StateMutation/responseSuppressed`；
5. 记录 known-absent / unavailable / generic UNKNOWN 差异；
6. inventory所有 import/caller/HTTP/MCP/Observation/GroundTruth consumer；
7. 给每项分类和 target owner；
8. 只记录事实，不让 legacy行为反向修改新设计。

**Commands**

典型：

```bash
(cd ../ca-sandbox && go test ./simulator)
(cd ../ca-sandbox && go test -race ./simulator)

rg -n "simulator|UnknownDisposition|StateMutation|ResponseSuppressed|GroundTruth|ObservePredicates"   ../ca-sandbox ../ca-runtime ../ca-benchmark-engine ../ca-lab ../connectionagent
```

如果 workspace路径不同，调整路径，不把路径本身变成 contract。

**Acceptance cases**

```text
S1-01 .. S1-05
```

**Expected evidence**

```text
legacy commit
test commands/stdout
characterization test names
KEEP/CHANGE/MOVE/DROP inventory
hidden-consumer search result
negative evidence proving legacy shortcut location
```

**Common failure / diagnosis**

```text
把 legacy test PASS 当新 contract PASS
-> 错；S1 只证明旧行为

发现旧 simulator 有功能就直接 KEEP
-> 先检查 owner boundary

search 只查 ca-sandbox
-> 错；必须查 known cross-repo consumers
```

**Exit criteria**

S1-01～05 全 PASS，且每个 legacy行为都有 target/removal结论。

### 19.2 Process Preparation — S2 后、S3 前

这不是新的 acceptance stage，而是跨进程集成前的本仓 preparation。

**Inputs**

```text
S0 PASS
S2 PASS
docs/design/process-and-bindings.md
```

**Files/packages to implement**

```text
cmd/ca-5gc-sim/
internal/app/
internal/config/
internal/httpapi/
internal/binding/
canonical process config/identity/health/reset/error schemas + OpenAPI contract tests
```

**Owner contracts required**

实现 owner-process shell/C2-C6 HTTP **不要求** C1/C3/C4/C7 READY。

真实 scheduler/Fabric wire adapters要求：

```text
C1 READY
C3 READY
```

否则只做到 adapter seam。

**Implementation steps**

1. 按 `FiveGCSimProcessConfig.v1` 实现 strict config decode/validate，并实现 `check-config`；
2. 实现一进程一 world composition；
3. 按 Managed Node contract 实现 `/management/v1/identity`、`/management/v1/healthz`、`/management/v1/readyz`；
4. 按 Provider OpenAPI 实现 `GET /v1/world`；
5. 按 canonical C2/C6 schema + OpenAPI 实现 HTTP；
6. 按 `FiveGCSimWorldResetRequest/Result.v1` 实现 host-only reset；
7. 实现 readiness/drain；
8. 实现 client disconnect 与 dispatched backend lifecycle解耦；
9. 建 scheduler/fabric adapter seam；
10. 禁止 TestScheduler/LocalFabric production fallback。

**Commands**

```bash
go test ./internal/config ./internal/httpapi ./internal/app ./internal/binding
go test ./...
go vet ./...
go test -race ./internal/...
```

**Acceptance cases**

没有新增 S 编号。它是 S3/S4/S5 的 implementation prerequisite，不可独立宣称跨仓 PASS。

**Expected evidence**

```text
process config fixture/digest
OpenAPI route/status/body contract validation
identity/health canonical responses
C2/C6 HTTP round-trip
typed acceptance errors
reset before/after generation
client-disconnect test
graceful-drain test
```

**Exit criteria**

满足 `process-and-bindings.md` owner-process DoD；process JSON Schema/OpenAPI contract tests PASS；C1/C3 adapter未 READY时显式保留 BLOCKED。

### 19.3 S2 — Owner-local Core

**Inputs**

```text
S0 PASS
docs/design/owner-local-core.md
canonical C2/C6 schemas
```

**Files/packages to implement**

```text
internal/contract
internal/world
internal/fact
internal/operation
internal/pfcp
internal/smf
internal/upf
internal/endpoint
internal/scheduler
internal/fixture
internal/testkit
```

**Owner contracts required**

仅 C2/C6，本仓 owning。C1/C3/C4/C5/C7/C8 不阻塞 S2。

**Implementation steps / Commands / Evidence / Diagnosis**

全部以 `owner-local-core.md` `34～40 为准，不在本页复制。

**Acceptance cases**

```text
S2-01 .. S2-17
```

**Exit criteria**

S2-01～17 全部达到 COMPONENT PASS，且 repository/race/layout Gate满足。

### 19.4 S3 — Shared Scheduler / Service Fabric Lane

详细施工正文：[`../design/cross-repo-integration.md`](../design/cross-repo-integration.md)。本 runbook 只保留执行清单。

**Inputs**

```text
S2 PASS
owner-process preparation complete
C1 machine contract
C3 machine contract
C4 machine contract
C5 machine contract for S3-09..11
```

**Files/packages to implement**

本仓主要：

```text
internal/binding/scheduler_*.go
internal/binding/fabric_*.go
Fabric delivery adapter
endpoint registration lifecycle
consumer contract fixtures/tests
```

owner repo的 schema/producer实现必须先存在；本仓只写 consumer adapter。

**Owner contracts required**

```text
S3-01      C1
S3-02..08  C1 + C3 + C4
S3-09..11  C1 + C3 + C4 + C5
```

任一缺失，对应 case = BLOCKED。

**Implementation steps**

1. 锁定 owner contract version/digest；
2. 导入 owner fixture，不复制 schema；
3. 写 consumer decode/validation test；
4. 实现 C1SchedulerAdapter；
5. 实现 C3FabricAdapter；
6. process READY前注册 SMF/UPF endpoint；
7. 删除 production LocalFabric/TestScheduler路径；
8. 验证 request/response都实际经 Fabric；
9. 接 C4 owner-native event/disposition refs；
10. C5 READY 后接 executable one-shot lease；
11. 重跑 S2，确保 owner-local语义未被 adapter改写。

**Commands**

本仓至少：

```bash
go test ./internal/binding ./internal/httpapi
go test ./...
go test -race ./internal/...
```

跨仓 authoritative command在 owner contract发布后记录进 WORK/evidence；未发布前不编造命令。

**Acceptance cases**

```text
S3-01 .. S3-11
```

**Expected evidence**

```text
C1 scheduler binding identity
simulator/Fabric same generation + schedulerBindingRef
endpoint registration refs
C3 message/envelope refs
C4 FabricEvent/disposition refs
request delivered evidence
response delivered/drop evidence
C5 leaseRef + BoundaryFaultReceipt for S3-09..11
negative proof that simulator did not self-drop
```

**Common failure / diagnosis**

```text
process READY但 Fabric registration失败
-> readiness bug

LocalFabric仍在 production composition
-> integration bypass

Fabric FORWARDED被当作 UPF commit
-> authority mixing

response drop fixture放在 simulator endpoint
-> fault boundary regression
```

**Exit criteria**

S3-01～11 全 CROSS_REPO PASS；无 local fake被计为 owner evidence。

### 19.5 S4 — Sandbox Composition / Reset

详细施工正文：[`../design/cross-repo-integration.md`](../design/cross-repo-integration.md)。

**Inputs**

```text
S3 PASS
C1 Environment/scheduler binding READY
process-and-bindings owner reset primitive
CA Lab managed-process lifecycle
```

**Files/packages to implement**

主要跨仓：

```text
ca-sandbox Environment composition/reset
ca-lab ca-5gc-sim process adapter/materialization
ca-5gc-sim reset/binding hooks as needed
```

本仓不得新增 Environment manager。

**Owner contracts required**

```text
C1
C3/C4 for endpoint/Fabric reset lineage
Lab Instance lifecycle contract
```

**Implementation steps**

1. Lab Ensure启动 simulator/Fabric等受管资源；
2. Sandbox创建 Environment identity/generation/scheduler binding；
3. materialize simulator process config；
4. verify process identity/health；
5. establish Fabric/scheduler bindings；
6. Environment仅在全部 binding READY后进入 READY；
7. reset先停 workload，再 invalid old generation；
8. simulator reset world；
9. Fabric reset/reregister；
10. Runtime binding/cache由其 owner失效；
11. cleanup只处理该 Environment拥有对象。

**Commands**

至少执行各 owner repository的标准 test/Gate；本仓：

```bash
go test ./...
go test -race ./internal/...
```

具体 Sandbox/Lab authoritative命令从 owner WORK/acceptance读取并记录 evidence。

**Acceptance cases**

```text
S4-01 .. S4-05
```

**Expected evidence**

```text
Lab instanceRef/process identity
Environment ref/generation
schedulerBindingRef
simulator worldRef/generation
Fabric registration refs
ready transition
reset before/after lineage
old-generation negative evidence
cleanup ownership
```

**Common failure / diagnosis**

```text
PID alive -> Environment READY
-> 错；缺 binding readiness

reset只清 simulator map
-> 错；必须跨 scheduler/Fabric/Runtime generation fence

Sandbox重新包装 C2/C4事实
-> ownership regression
```

**Exit criteria**

S4-01～05 CROSS_REPO PASS，Environment READY/reset/cleanup lineage可复查。

### 19.6 S5 — Runtime Provider / Read / Observation

详细施工正文：[`../design/cross-repo-integration.md`](../design/cross-repo-integration.md)。

**Inputs**

```text
S4 usable Environment
C7 Runtime binding contract
C2/C6 owner HTTP endpoint
C4 Network Observation source
```

**Files/packages to implement**

主要在 `ca-runtime`：

```text
ca-5gc-sim Provider adapter
C2 read adapter
ObservationSource binding
C4 network evidence adapter
ProviderKnowledge mapping
binding/fence validation
```

ca-5gc-sim只修 owner API bug，不复制 Runtime语义。

**Owner contracts required**

```text
C7
C4
C2/C6 already owned here
```

**Implementation steps**

1. Runtime admission冻结 exact Environment/process binding；
2. C2 read adapter保留 owner provenance；
3. ObservationSource复用同一 C2 owner material；
4. C6 mutation映射为 ProviderKnowledge；
5. Runtime dispatch identity与 C6 backendOperationRef并存；
6. stale generation/binding fail closed；
7. C4 evidence作为独立 owner source接入；
8. ordinary Runtime拒绝 evaluator-only Source Fact；
9. 验证 transport disconnect不触发 blind retry。

**Commands**

以 ca-runtime owner Gate为主；同时重跑本仓：

```bash
go test ./...
```

**Acceptance cases**

```text
S5-01 .. S5-06
```

**Expected evidence**

```text
ProviderBinding ref/digest
Runtime invocation/dispatch ref
C6 backendOperationRef
C2 SourceFact refs
C4 Fabric refs
Runtime normalized observation/evidence refs
stale binding negative evidence
evaluator access denial
```

**Common failure / diagnosis**

```text
C6 WAIT_EXPIRED直接映射成固定 Runtime Outcome
-> Runtime policy/knowledge边界错误

Runtime复制 C2 value成无 provenance map
-> Source Fact lineage丢失

HTTP endpoint reachable就 admission
-> binding authority错误
```

**Exit criteria**

S5-01～06 CROSS_REPO PASS；C2/C4/C6/C7 authority没有互相覆盖。

### 19.7 S6 — Reliability System E2E

详细施工正文：[`../design/reliability-e2e.md`](../design/reliability-e2e.md)。

**Inputs**

```text
S3 PASS
S4 PASS
S5 PASS
C8 evidence closure machine representation READY enough for required retention
Benchmark Case/FaultProfile
Engine intervention orchestration
```

**Files/packages to implement**

不应以新增 ca-5gc-sim shortcut为主。主要工作分布：

```text
ca-benchmarks       case/fault authoring
ca-benchmark-engine intervention/evaluation
ca-runtime          Outcome/Reconcile
ca-service-fabric   drop/evidence
ca-sandbox/lab      Environment/reset
ca-5gc-sim          domain facts/backend operation
```

**Owner contracts required**

首片相关 C1～C8 owner chain全部达到对应 case所需状态。

**Implementation steps**

按固定顺序：

```text
happy create
-> happy release
-> install response-drop lease
-> create
-> prove UPF commit
-> prove Fabric response drop
-> obtain C6 WAIT_EXPIRED
-> Runtime OUTCOME_UNKNOWN
-> prove no blind retry
-> reconcile C2 + C4
-> exact cleanup
-> controlled retry
-> prove next transaction clean
-> reset
-> replay
-> freeze evidence closure
```

**Commands**

由 Benchmark/Engine的真实 case runner驱动；不得手工拼几条 curl就宣称 SYSTEM_E2E PASS。

本仓仍需：

```bash
go test ./...
go test -race ./internal/...
```

防止 E2E修复破坏 component invariants。

**Acceptance cases**

```text
S6-01 .. S6-08
```

**Expected evidence**

严格按 `acceptance-evidence.md`，尤其 S6-03至少：

```text
C6 request/backendOperationRef
PFCP request correlation
Fabric request delivered
UPF SourceFact + commit revision
PFCP response candidate
Fabric DROP + BoundaryFaultReceipt
C6 WAIT_EXPIRED
Runtime OUTCOME_UNKNOWN
world/generation lineage
```

**Common failure / diagnosis**

```text
只有最终 PFCP resource存在
-> 无法证明 response-loss路径

只有 Fabric drop
-> 无法证明 domain commit

UNKNOWN后直接 create retry
-> reliability failure

reconcile读取 hidden GroundTruth
-> cheating

replay要求所有 opaque ref逐字相同
-> 错；比较 semantic equivalence + lineage
```

**Exit criteria**

S6-01～08 SYSTEM_E2E PASS，evidence closure完整，没有历史 UNKNOWN污染后续事务。

### 19.8 S7 — Legacy Removal

详细施工正文：[`../design/legacy-removal.md`](../design/legacy-removal.md)。

**Inputs**

```text
S4 PASS
S5 PASS
S6 PASS
S1 hidden-consumer inventory
migration removal gate
```

**Files/packages to implement**

主要删除/收缩：

```text
ca-sandbox/simulator migrated 5GC paths
legacy Sandbox 5GC Observation relay
legacy response suppression/UnknownDisposition/StateMutation
legacy Provider MCP path where no longer required
compat imports/adapters
```

只删除已被新路径替代的 scope。

**Owner contracts required**

前序 owner contracts和实现必须保持 READY。

**Implementation steps**

1. 刷新 hidden-consumer search；
2. 每个 legacy symbol确认 replacement；
3. 先切 consumer；
4. 跑 S4～S6；
5. 再删除 legacy；
6. 再跑 hidden-consumer search；
7. 再跑 S4～S6；
8. 清理 docs/config/flags/tests；
9. 记录 retained compatibility及原因；
10. cleanup本次迁移测试对象。

**Commands**

```bash
rg -n "UnknownDisposition|StateMutation|ResponseSuppressed|sandbox-mcp|ObservePredicates|GroundTruth"   ../ca-sandbox ../ca-runtime ../ca-benchmark-engine ../ca-lab ../connectionagent

go test ./...
```

实际各仓 test命令按 owner Gate执行。

**Acceptance cases**

```text
S7-01 .. S7-05
```

**Expected evidence**

```text
before/after consumer inventory
deleted/retained symbol list
replacement refs
cross-repo test results
S4-S6 rerun
negative search evidence
cleanup result
```

**Common failure / diagnosis**

```text
代码删了但 config/flag/doc仍指 legacy
-> hidden consumer未清

测试通过因为自动 fallback旧实现
-> 必须显式禁用/删除 fallback后重跑

先删除后等 owner contract补齐
-> removal顺序错误
```

**Exit criteria**

S7-01～05 PASS；迁移范围内无 REQUIRED legacy consumer/fallback，S4～S6 在 legacy删除后仍通过。

## 20. Developer stop rules

新人不需要向架构作者确认“是否能继续”，只需要按 ledger 做机械判断：

```text
required owner contract READY?
  yes -> consume exact owner machine contract and continue
  no  -> implement only local seam/preparation
         mark affected acceptance case BLOCKED
         stop before authoritative wire integration
```

禁止用以下方式“解除阻塞”：

```text
临时 JSON
手写 guessed DTO
mock -> CROSS_REPO PASS
README prose -> machine identity
HTTP 200 -> owner readiness
local fake -> Service Fabric/Sandbox evidence
```

## 21. 交接完成标准

一个 zero-context developer接手时，只需按：

```text
WORK
-> implementation-plan
-> current stage detailed design
-> machine-contract-ledger
-> phase-acceptance
-> acceptance-evidence
```

执行。

其中 current stage detailed design：

```text
S0 -> contract-gate.md
S2 -> owner-local-core.md
process preparation -> process-and-bindings.md
S3～S5 -> cross-repo-integration.md + owner machine contracts
S6 -> reliability-e2e.md + owner machine contracts
S7 -> legacy-removal.md + S1 inventory + owner acceptance
```

如果 S3+ owner contract仍 BLOCKED，正确结果是停在明确 seam，不是继续猜。

第一版 slice 的版本/兼容性判断统一使用 `versioning-and-compatibility.md`；禁止用“同为 v1”推断 exact schema compatible。
