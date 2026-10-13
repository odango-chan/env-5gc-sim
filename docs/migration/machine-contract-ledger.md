# ca-5gc-sim Machine Contract Dependency Ledger

Status: Accepted  
Version: v0.6  
Date: 2026-09-22

## 1. 目的

本文是 `ca-5gc-sim` 的工程依赖台账，回答四个问题：

1. 每个实施阶段依赖哪个 owner；
2. 需要哪些 machine contract；
3. 当前 READY / PARTIAL / BLOCKED 到什么程度；
4. contract 未 READY 时本仓最多允许开发到哪一层。

如果本文与 owner machine contract 或 [../WORK.md](../WORK.md) 冲突，以 owner contract 与 WORK 为准，并同步修本文。

## 2. 状态定义

```text
READY
  = required machine identity/schema/error semantics 已足够 authoritative integration

PARTIAL
  = 部分 machine shape/consumer 已存在，但不能完成全部 required behavior

BLOCKED
  = 关键 machine contract 缺失，不允许实现 authoritative cross-repo path

DEFERRED
  = 当前首片明确不要求

CONTRACT_READY / IMPL_OPEN
  = 本仓 owning machine contract 已冻结，但 producer/consumer implementation 尚未完成
```

Human contract frozen 不自动等于 READY。

## 2.1 本仓 process seam readiness

跨仓 machine contract 状态不变，但本仓已经冻结：

```text
docs/design/process-and-bindings.md
schemas/v1alpha1/fivegc-sim-process-*.schema.yaml
schemas/v1alpha1/fivegc-sim-world-reset-*.schema.yaml
schemas/v1alpha1/fivegc-sim.openapi.yaml
```

因此可以在 owner contract READY 前先实现：

```text
one-process-one-world shell
strict process config backed by canonical schema
C2/C6 HTTP owner API backed by OpenAPI + canonical payload schemas
identity/health/readiness
host-only reset
C1SchedulerAdapter seam
C3FabricAdapter seam
```

owner machine contract 未达到对应 case 的 required readiness 时，不得自行发明 authoritative wire mapping，也不能把 local adapter/component PASS 记成 CROSS_REPO PASS。当前首个 N4/PFCP slice 的 C1/C3 owner contract、production consumer、fresh repository Gate 与真实 live composition 均已通过；后续 contract 变化仍需重新执行对应 Gate。

## 3. C1～C8 总表

|Contract|Owner|首片所需能力|当前状态|ca-5gc-sim 当前允许做|
|---|---|---|---|---|
|C1|ca-sandbox|Environment identity/generation、schedulerBindingRef、logical ordering/tie-break/reset fence|READY / S3+S4 LIVE VERIFIED|保持 owner authority；S7 不删除 Sandbox C1/Environment control owner|
|C2|ca-5gc-sim|WorldHandle、FactRead、SourceFact、generation/revision/fact refs|IMPLEMENTED FIRST-SLICE / S2+S5+S6 LIVE VERIFIED|producer、本地 component 与 Runtime consumer 已闭合；保持 SourceFact identity / retention compatibility|
|C3|ca-service-fabric|SimulatedProtocolEnvelope、endpoint registration/delivery/ACK|READY / S3 LIVE VERIFIED / S7 REGRESSION PASS|真实 Fabric composition 与 post-removal regression 已闭合；继续保持 explicit submit / no-bypass semantics|
|C4|ca-service-fabric|FabricEvent、delivery disposition、BoundaryFaultReceipt、Network Observation refs|READY / Runtime PRODUCTION CONSUMER / S3+S5+S6 LIVE VERIFIED|ca-5gc-sim 不实现 C4 state consumer；S7 保持 Runtime/Engine 直接消费 owner records|
|C5|ca-benchmark-engine + ca-service-fabric|InterventionInstance binding、executable one-shot boundary lease install/cancel/recovery|READY FIRST-SLICE / S3+S4+S6 LIVE VERIFIED|protocol fault继续走 Engine→Fabric；不得回退 Sandbox relay|
|C6|ca-5gc-sim|OperationRequest/Result/Error、backend knowledge/dispatch semantics|IMPLEMENTED FIRST-SLICE / S2+S5+S6 LIVE VERIFIED|producer、本地 component 与 Runtime binding 已闭合；保持 backend dispatch 与 Runtime dispatch authority 分层|
|C7|ca-runtime|Provider/read/ObservationSource binding、Outcome/Reconcile、Runtime dispatch identity|READY FIRST-SLICE / S5+S6 LIVE VERIFIED / S7 CUTOVER VERIFIED|Runtime owner stack 已成为正式路径；legacy simulator consumer 已删除并完成 post-removal regression|
|C8|ca-benchmark-engine / evidence owners|typed owner-native retention、closure manifest/digest/sufficiency|VERIFIED / N4-PFCP FIRST SLICE / CROSS_REPO|C2 SourceFact pre/post、world/generation/revision 与 C3 runtimeInvocationRef 已进入 immutable closure；更宽 evidence domain 属 downstream/later scope|

## 4. C1 — Sandbox Environment / Scheduler

### Owner

`ca-sandbox`

### 首片最低 machine facts

```text
environmentRef
environmentGeneration
schedulerBindingRef
schedulerProfileRef/version/digest
logicalNow / deterministic duration semantics
generation fence
deterministic same-time tie-break
reset invalidation
```

### 当前判断

Owner machine contract 已发布，`ca-5gc-sim/main` 已实现 production C1 HTTP consumer，并有 focused tests 覆盖 deterministic schedule/claim/complete、wait budget、WorkRef dedup/material drift、generation fence 与 owner-binding readiness loss/recovery。

因此：

```text
S2 owner-local deterministic tests      PASS independently
C1 consumer implementation             IMPLEMENTED / focused local tests present
fresh full-repository consumer Gate    PASS
S3 shared scheduler live acceptance    PASS
S4 authoritative reset live acceptance PASS
```

这表示“缺 machine API”的历史 blocker 已解除，且 fresh verification 与真实 Sandbox + simulator + Fabric composition 已在首片验收中通过。后续变更只需维持 regression，不允许在本仓复制第二套 scheduler contract。

### 禁止

- 在 ca-5gc-sim 创建第二个 authoritative scheduler；
- 以 `time.Now` / sleep race 代替 owner scheduler；
- 复制 Sandbox scheduler state machine 到本仓 schema。

### 退出条件

C1 versioned owner contract、consumer binding、generation/reset semantics、fresh repository Gate 与 S3/S4 CROSS_REPO evidence 均已具备；当前只保留回归要求。

## 5. C2 — World / Fact Read

### Owner

`ca-5gc-sim`

### Canonical machine contract

```text
schemas/v1alpha1/fivegc-sim-world.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-request.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-result.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-error.schema.yaml
schemas/v1alpha1/fivegc-sim-source-fact.schema.yaml
```

### 当前判断

```text
human semantic     ACCEPTED
machine schema     PRESENT
producer           IMPLEMENTED FIRST-SLICE
component evidence S2-01..09 PASS
Runtime consumer   C7 LIVE VERIFIED via S5/S6
fresh repo Gate    PASS
```

C2 owner-local producer 与真实 Runtime consumer 已闭合，S5/S6 CROSS_REPO/SYSTEM_E2E 已通过；当前工作是维持 contract/repository Gate、SourceFact canonical identity 与 retention compatibility。

### 退出条件

S0-01～05 + S2-01～09 PASS。

## 6. C3 — Simulated Acquisition

### Owner

`ca-service-fabric`

### 首片最低 machine facts

```text
message/envelope identity
sourceEndpointRef
destinationEndpointRef
environmentGeneration
schedulerBindingRef
interface/protocol/messageKind/direction
transaction/session correlation
typed match fields
endpoint registration
delivery input/result
```

### 当前判断

Service Fabric machine schema/profile 已发布到 owner main，ca-5gc-sim consumer codec/fixture tests 与 production C3 adapter 已落到 main。fresh owner/consumer Gate、S3-01..11 CROSS_REPO、S7 post-removal regression 均已通过。

因此 C3 当前不是 blocker；后续只需保持 owner contract、explicit C3 submit、delivery ACK/replay 与 runtimeInvocationRef correlation 的回归。

### 本仓允许提前做

- 内部 endpoint abstraction；
- `FabricPort` interface；
- semantic PFCP endpoint tests；
- adapter contract tests using owner fixture once published。

### 禁止

- 把本仓 internal `pfcp.Message` 直接宣布成 C3；
- 建 simulator-owned NetworkObservationProjection；
- 为“先跑起来”临时复制 Fabric event DTO。

## 7. C4 — Fabric Event / Network Observation / Fault Receipt

### Owner

`ca-service-fabric`

### 首片最低 machine facts

```text
FabricEvent stable ref
owner sequence/order
acquisitionMode=SIMULATED
message disposition
correlation refs
BoundaryFaultReceipt
capture/payload availability
```

### 当前判断

Owner machine schema/profile 与 SIMULATED runtime 已实现；`ca-runtime` 也已实现 production C4 ObservationSource，并提供由 Service Fabric F5 harness 驱动的 live acceptance entrypoint。

**ca-5gc-sim 不需要、也不应该再实现 C4 consumer。** Canonical S3 design 已规定 simulator 的 domain commit 不依赖 C4；本仓只保留必要显式 correlation（例如 backendOperationRef / protocolTransactionRef / owner messageRef），C4 owner records由 Runtime、Benchmark Engine 或 acceptance/evidence collector读取。

影响：

```text
S3-03..11  -> evidence来自真实 Fabric owner records
S5-05      -> Runtime C4 ObservationSource live acceptance
S6-03..08  -> C2 domain + C4 network evidence closure
```

本仓不得复制 FabricEvent/BoundaryFaultReceipt字段到 WorldStore。

## 8. C5 — Intervention Binding

### Owner

```text
ca-benchmark-engine = intervention orchestration
ca-service-fabric   = executable boundary lease + enforcement receipt
```

### 首片最低 machine facts

```text
InterventionInstance identity
executor binding
leaseRef
environmentGeneration
schedulerBindingRef
trigger/match
offset/expiry
effect
maxHitCount
install result
cancel/recovery semantics
```

### 当前判断

Service Fabric executable boundary lease / BoundaryFaultReceipt runtime 已实现；Benchmark Engine `InterventionInstance` + production `FabricExecutor` consumer 已实现并 focused local PASS。2026-09-21 又新增 opt-in live install/receipt acceptance，并已接入 Service Fabric F5 harness。

首片所需的真实跨仓 one-shot response-loss 执行已通过 S3/S6；DELAY/timed-lease/durable recovery 仍可作为更广 qualification 单独扩展。

protocol response-loss 的 S3-09～11/S6-03 继续不得用 simulator shortcut 代替；现有 VERIFIED evidence 来自 Engine→Fabric owner path。

## 9. C6 — Operation

### Owner

`ca-5gc-sim`

### Canonical machine contract

```text
schemas/v1alpha1/fivegc-sim-operation-request.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-result.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-error.schema.yaml
```

### 当前判断

```text
human semantic     ACCEPTED
machine schema     PRESENT
producer           IMPLEMENTED FIRST-SLICE
component evidence S2-10..17 PASS
Runtime consumer   C7 LIVE VERIFIED via S5/S6
fresh repo Gate    PASS
```

C6 owner-local producer、fresh repository verification、真实 Runtime dispatch integration 与 S5/S6 acceptance 已闭合；当前只保留 contract/regression 与后续更宽业务 scope。

The local-topology F02 slice adds optional `protocolTransactions` to the C6 result as an exact-profile change. The real PFCP/UDP producer records the protocol transaction ref, PFCP establishment/deletion request identity, sequence, and actual source/destination socket tuple. This owner-local mapping is component-tested and contract-gated; it is not by itself F02 CROSS_REPO evidence or an Outcome decision.

### 关键不变量

```text
C6 backendEffectDispatch != Runtime Provider dispatch
WAIT_EXPIRED != committed/notCommitted oracle
Runtime requestId != simulator dedupe key
INVALID_PRESTATE -> no endpoint dispatch
exact cleanup != delete all related resources
```

## 10. C7 — Runtime Binding / Outcome / Reconcile

### Owner

`ca-runtime`

### 首片最低 machine facts

```text
ProviderBinding identity
Runtime invocation/dispatch identity
C6 adapter mapping
C2 read binding
ObservationSource binding
Runtime Outcome
Reconcile action/decision
world/environment binding refs
```

### 当前判断

ca-runtime 已实现 reference-simulation concrete adapter，覆盖 C2 read/ObservationSource、C6 mutation 与 dispatch preflight；除 focused local gate 外，S5 CROSS_REPO、S6 SYSTEM_E2E 与 S7 cutover regression 均已通过。

因此：

```text
S2                PASS independently
C7 adapter        IMPLEMENTED
S5 authoritative  PASS / CROSS_REPO
S6 UNKNOWN path   PASS / SYSTEM_E2E
```

### 禁止

- simulator 自己输出 Runtime Outcome；
- simulator 根据 WAIT_EXPIRED 推荐 retry；
- adapter 用 C6 backend dispatch 覆盖 Runtime dispatch record。

## 11. C8 — Typed Evidence Closure

### Owner

跨 owner evidence 保留由 Benchmark/Evaluation 体系闭合；原始记录 authority 仍属于各 source owner。

### 首片最低 machine facts

```text
owner sourceAuthority
recordFamily/type
schema/profile identity
stable sourceRef
content digest/material locator
world/generation/revision
causal/correlation refs
closure sufficiency
immutable retention/materialization
```

### 当前判断

N4/PFCP first slice 已完成真实跨仓 typed-evidence closure：Benchmark Engine 使用真实 Runtime / Service Fabric / ca-5gc-sim owner material 组装 ExecutionAttempt closure，完成 immutable retention、ClosureStore LoadAndVerify，并在 owner processes 停止后离线重载得到等价的 VALID/PASS re-evaluation。

该 VERIFIED claim 只覆盖 Runtime/System N4/PFCP first slice。Agent cross-host ModelInput/ModelOutput parity、Secondary Reviewability 与更宽 multi-domain C8 明确 DEFERRED / downstream scope，不是 ca-5gc-sim first-slice blocker。

### ca-5gc-sim 当前应做

- 维持 SourceFactMaterial 稳定 canonicalization；
- 保持 content digest 与 materialRef 解耦，retention locator 不改变 source content identity；
- 保持 world/generation/revision fence/provenance；
- 保持 Runtime invocation -> PFCP -> C3 `runtimeInvocationRef` 显式 correlation；
- live world 销毁后不伪造历史 SourceFact；
- 不在本仓接管 Benchmark closure/retention authority。

### 禁止

- 新建 generic simulator trajectory 作为第二 authority；
- 只保存 Benchmark derived bool/value；
- retention copy 改写 sourceAuthority。

## 12. 阶段依赖总表

|阶段|Required contracts|当前判断|
|---|---|---|
|S0 Contract Gate|C2/C6|PASS / fresh full-repository Gate 2026-09-21|
|S1 Legacy Characterization|legacy sandbox code + current canonical design|PASS / S1-01..05|
|S2 Owner-local Core|C2/C6|PASS / S2-01..17 COMPONENT|
|S3 Fabric Lane|C1/C3/C4/C5/C6|PASS / S3-01..11 CROSS_REPO / replay evidence|
|S4 Sandbox Composition|C1/C2/C3/C4|PASS / S4-01..05 CROSS_REPO / Lab-managed reset|
|S5 Runtime Integration|C2/C4/C6/C7|PASS / S5-01..06 CROSS_REPO|
|S6 Reliability E2E|C1～C8 relevant subset|PASS / S6-01..08 SYSTEM_E2E；C8 qualification 独立于该 62-case matrix|
|S7 Legacy Removal|S4～S6 acceptance + hidden consumer clean|VERIFIED / S7-01..05 PASS on final committed refs; required hidden consumer count 0|

## 13. Developer Rule

开始任一跨仓实现前：

1. 查本 ledger；
2. 打开 owner canonical machine contract；
3. 确认版本/schema/错误语义；
4. 先写 consumer contract fixture/test；
5. 再写 adapter；
6. 执行 [phase-acceptance.md](phase-acceptance.md) 对应 case；
7. 把实际结果写 WORK。

如果 ledger 显示 BLOCKED：

```text
allowed:
  internal port/interface
  component tests
  owner-neutral adapter skeleton
  consumer fixture once owner publishes it

not allowed:
  authoritative wire DTO
  second schema authority
  mock => cross-repo PASS
  hard-coded owner behavior
```

## 14. 更新规则

Owner machine contract 发生变化时，同一轮至少检查：

```text
this ledger
implementation-plan.md
phase-acceptance.md affected case
consumer fixtures/tests
WORK.md
```

开发 commit SHA 不长期固化在本文；实际使用版本写入 acceptance evidence。


## 15. 2026-09-20 owner recheck — historical snapshot

本轮重新读取 owner 当前 `main`，旧 ledger 中 C3/C4/C5 “machine contract 不存在”的判断已经过时：

```text
ca-service-fabric
  C3 endpoint registration/envelope/delivery/ACK      owner machine artifacts PRESENT
  C4 FabricEvent/Network Observation                 owner machine artifacts PRESENT
  C5 executable boundary lease/BoundaryFaultReceipt owner machine artifacts PRESENT
  owner Contract Gate                               LOCAL PASS

ca-sandbox
  C1 human semantics                                ACCEPTED
  C1 owner scheduler machine contract               READY
  ca-5gc-sim C1 production consumer                 LIVE VERIFIED
  fresh full-repository + live composition          PASS

ca-runtime
  C7 reference-simulation concrete binding          LIVE VERIFIED / S5+S6
```

当前 `ca-5gc-sim/main` 已有 C3 consumer implementation：

```text
explicit EnvironmentRef / EnvironmentGeneration
world identity kept separately
C3 delivery strict decode
PFCP semantic mapping
ACK encode + SAME_ATTEMPT replay cache
owner fixture pin + consumer tests
```

本地复核（当前 main 行为的本地语义镜像）：

```text
go test ./internal/binding -v      PASS
go vet ./...                       PASS
go test -race ./internal/binding   PASS
```

限制：当前执行容器没有私有 GitHub checkout，故本轮不是完整 main byte-identical repository replay；此前独立 C3 mapping branch 曾完成 7/7 changed-file blob exact + local PASS。两者均不升级为 S3 CROSS_REPO PASS。

当前结论：

```text
C1 production consumer         IMPLEMENTED / focused tests present
C3 production consumer         IMPLEMENTED / focused tests present
C4 consumer integration        OPEN
C5 Engine consumer             LOCAL PASS / live Fabric executor integration pending
C7 Runtime adapter             LOCAL PASS / live integration pending
fresh full-repository Gate     PENDING
S3-01..11                      EXECUTABLE COVERAGE IMPLEMENTED / LIVE CROSS_REPO NOT_RUN
```


## 16. 2026-09-22 S7 cutover closure

The S0～S6 owner contracts above are live-verified. S7 is closed on final committed owner refs. C8 N4/PFCP typed-evidence qualification was completed independently afterwards and does not alter the S0～S7 62-case baseline.

```text
ca-lab internal owner-stack binding      IMPLEMENTED / VERIFIED
Engine bound formal production seam      IMPLEMENTED / VERIFIED
owner-fact G05/G09/E00 semantics         PASS / fresh owner-stack evidence
fresh production bound cutover run       PASS / current-head committed postremoval v7
legacy no-binding simulator fallback     REMOVED / fail-closed retained
post-delete S4-S6 regression             PASS / current-head committed postremoval v7
```

Therefore S7 is closed by **fresh cutover evidence + consumer deletion discipline**, not C1/C3/C4/C5/C7 contract readiness. Earlier readiness blocks are retained only as historical audit snapshots.

## 17. 2026-09-22 C8 N4/PFCP first-slice closure

Independent downstream qualification:

```text
Benchmark Engine live ExecutionAttempt closure    VERIFIED / CROSS_REPO
Runtime owner-native run/invocation material      ADMITTED
Service Fabric event/drop/fault material          ADMITTED
ca-5gc-sim C2 pre/post SourceFact material        ADMITTED
runtimeInvocationRef -> PFCP -> C3 correlation    VERIFIED
immutable retention / digest verification         PASS
owner processes stopped                           YES
offline reload / reconstruction                    PASS
offline re-evaluation                              VALID / PASS
```

Stable evidence:

```text
odango-chan/ca-benchmark-engine/
  artifacts/acceptance/20260922-c8-current-head-runtime-closure/manifest.json
```

Claim boundary:

- VERIFIED only for the Runtime/System N4/PFCP first slice;
- Agent ModelInput/ModelOutput parity is deferred and not required by this slice;
- Secondary Reviewability and broader multi-domain C8 remain downstream scope;
- none of those deferred domains re-open ca-5gc-sim S0～S7 or this N4/PFCP first-slice producer closure.
