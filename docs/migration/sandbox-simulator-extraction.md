# ca-sandbox 5GC Simulator 抽取迁移

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义如何把当前 `ca-sandbox/simulator` 中属于 5GC reference world 的实现迁移到 `ca-5gc-sim`，同时保留 Sandbox 自己的 Environment / Fault / Observation / GroundTruth / Control authority。

迁移目标不是：

```text
mv ca-sandbox/simulator ca-5gc-sim
```

而是：

```text
inventory
  -> classify ownership
  -> define target domain contract
  -> extract 5GC implementation
  -> adapt Sandbox/Runtime consumers
  -> verify semantic parity
  -> delete legacy 5GC copies
```

## 2. 迁移前不变量

```text
ca-sandbox remains Environment lifecycle owner.
ca-sandbox remains fault orchestration/FaultReceipt owner.
ca-sandbox remains Environment Observation/GroundTruth/Control publication owner.
ca-5gc-sim becomes simulated 5GC source-state/reference-behavior owner.
ca-runtime remains Provider/Assurance/Outcome/Tool-eligibility authority.
Sandbox MCP remains retired target and is not recreated in ca-5gc-sim.
```

## 3. 当前 source inventory

当前 `ca-sandbox/simulator` 至少包含：

```text
environment.go
environment_test.go
registration.go
simulation.go
simulator_test.go
observation.go
observation_test.go
groundtruth.go
groundtruth_test.go
types.go
file_transfer_test.go
```

此外 Sandbox 还有：

```text
surface/
managed/
mcp/              # legacy / retired target
```

这些路径不能按目录整体迁移。

## 4. 文件级初始分类

### 4.1 `simulator/registration.go`

当前主要内容：

```text
registrationState
registration mutation behavior
query registration behavior
registration predicate fixture helpers
```

目标：**SPLIT / REWRITE INTO ca-5gc-sim**。

应迁语义：

```text
UE/registration source state
registration deterministic transitions
registration query/read-model semantics
```

不直接迁：

```text
current bool-based state schema
Runtime Predicate PASS/FAIL helper as authority
legacy tool-ref dispatch shape
```

`evaluateRegistrationPredicate()` 属于当前 fixture convenience；新设计中 Runtime Predicate verdict 不应下沉到 simulator authority。

### 4.2 `simulator/simulation.go`

这是**混合 ownership 文件**，禁止整体复制。

其中应抽入 `ca-5gc-sim` 的类别：

```text
5GC world state storage
PDU Session domain state
5GC mutation transitions
5GC-specific pending disposition/reference behavior
5GC source read/query primitives
```

应留在/迁回 Sandbox 或其他 domain owner 的类别：

```text
Environment lifecycle wiring
fault orchestration policy
weather state
object/download workload state
virtual-group / Wi-Fi / non-5GC workload simulation
Sandbox-specific receipt/publication concerns
```

如果这些 concern 当前共用 `Run` struct，迁移时应通过 composition 拆开，而不是在新仓复制一个更大的 god object。

### 4.3 `simulator/observation.go`

当前同时包含：

```text
Observation transport-neutral request/result/provenance type
Sandbox ObservationSource identity
5GC source-state reading
weather/file/group/wifi source-state reading
```

目标：**SPLIT**。

迁入 `ca-5gc-sim`：

```text
5GC source-query/read-model logic
registration/session/connectivity source facts
```

留在 Sandbox：

```text
Environment Observation contract
Observation provenance
Environment ID / RuntimeRunID / Invocation correlation
ObservedAt / trusted publication
cross-domain Observation routing
```

因此未来链路为：

```text
ca-5gc-sim read model
  -> ca-sandbox Observation adapter
  -> current Sandbox Observation contract
```

### 4.4 `simulator/groundtruth.go`

目标：**KEEP IN ca-sandbox**, 但删除对旧 simulator private struct 的直接耦合。

Sandbox GroundTruth 可以通过 `ca-5gc-sim` private/trusted oracle seam 获取 5GC hidden truth。

GroundTruth access control 和 publication 不能迁入新仓。

### 4.5 `simulator/environment.go`

目标：原则上 **KEEP IN ca-sandbox**。

Environment creation/reset/close、EnvironmentID、lifecycle state 属于 Sandbox。

需要改造为：

```text
Sandbox Environment
  contains/binds
ca-5gc-sim Instance/World handle
```

而不是 simulator 自己成为 Environment manager。

### 4.6 `simulator/types.go`

当前是高度混合文件，包括：

```text
InvocationRequest / InvocationResult
FaultReceipt / FaultSpec
Scenario / InitialState
EnvironmentView
RegisteredUE / PDUSessionState
WeatherResponse
Registry / SchemaValidator
PredicateObserver
```

目标：**SPLIT BY AUTHORITY**。

迁入/重定义于 `ca-5gc-sim` 的语义：

```text
5GC initial state/fixtures
5GC public source/domain types
simulation operation request/result only if truly simulator-owned
```

留在 Sandbox：

```text
EnvironmentView
FaultReceipt / Fault administration types
cross-domain Scenario/Environment lifecycle types
Observation publication types
```

需要重新评审 ownership：

```text
InvocationRequest / InvocationResult
Registry / SchemaValidator
```

它们当前受 legacy Provider/MCP/tool registry 历史影响，不能原样升级成新仓长期 contract。

### 4.7 `mcp/`

**DO NOT MIGRATE**。

```text
ca-sandbox/mcp = legacy cleanup residue
```

新仓不建立 MCP server；Agent-facing MCP 仍只有 `ca-mcp`。

## 5. 非 5GC workload

当前 simulator 混有：

```text
weather
file/object/download
virtual group
Wi-Fi transfer
```

这些不应因为与 5GC 状态共用一个 `Run` 就一起迁进 `ca-5gc-sim`。

迁移后建议：

```text
Sandbox Environment
  ├─ ca-5gc-sim world
  ├─ workload/reference service state
  └─ fault/control/observation orchestration
```

具体 non-5GC state 是否继续留 Sandbox 或以后拆独立 backend，另行决定。

## 6. Target integration shape

### 6.1 In-process reference composition

首版优先允许：

```text
ca-sandbox
  -> ca-5gc-sim Go/public library contract
```

Runtime-side reference adapter 可以：

```text
ca-runtime adapter
  -> Sandbox-owned business façade
  -> ca-5gc-sim
```

或在明确 ownership 后：

```text
ca-runtime adapter
  -> ca-5gc-sim public business contract
```

二者选择由后续 integration design 决定；不能因此让 Runtime 直接读取 simulator private state。

### 6.2 Cross-process

若未来需要独立进程部署，可以增加 stable typed HTTP/gRPC/native bridge，但：

```text
transport choice != simulator semantic contract
```

不因为跨进程需求恢复 Sandbox/Simulator MCP。

## 7. Migration phases

### S0 — Documentation freeze

要求：

```text
architecture boundary Accepted
domain model Accepted
Open5GS alignment Accepted
state-machine semantics Accepted
capability/observation boundary Accepted
```

当前状态：NOT COMPLETE。

### S1 — Legacy inventory and characterization

建立可执行 characterization：

```text
registration happy/failure states
session create/modify/release
response-loss / unknown disposition
connectivity
QoS
known-absent vs unknown query behavior
```

这些测试记录 legacy behavior，但不表示每个 legacy behavior 都要 KEEP。

### S2 — New domain core

在 `ca-5gc-sim` 实现：

```text
world/domain types
state transition engine
read model
fixture/seed model
private deterministic truth
```

先不接 Runtime/Agent。

### S3 — Sandbox composition migration

Sandbox Environment 改为 materialize `ca-5gc-sim` instance，并把：

```text
Observation
GroundTruth
Fault
Control
```

适配到新 source state。

### S4 — Runtime reference provider migration

Runtime-side reference adapter 改用新 simulation contract，验证：

```text
read-only capabilities
governed mutations
Outcome/UNKNOWN/reconcile cases
```

### S5 — Consumer parity / Benchmark

同一 certified case 至少能够在：

```text
reference simulation
```

上保持预期语义；为后续 `real_nf = modified Open5GS` parity 建立公共 case vocabulary。

### S6 — Legacy deletion

只有以下成立后删除旧 5GC simulation source：

```text
no live consumer imports legacy 5GC state
required simulation acceptance PASS
Sandbox Observation/GroundTruth/Fault integration PASS
Runtime reference Provider integration PASS
hidden-consumer search clean
```

## 8. Semantic changes planned during migration

以下 legacy 行为不应机械保留：

```text
registered bool + registrationState.Registered double truth
single session State=ACTIVE as broad authority
single FiveQi pointer instead of QoS flows
PDU NOT_FOUND + exists:false mixed semantics
Predicate evaluation helpers treated like simulator authority
legacy ToolRef dispatch as domain API
```

这些属于有意的 **CHANGE**，不是 migration regression。

## 9. Compatibility strategy

不建议长期维护两套 simulator API。

允许短期 adapter：

```text
legacy Sandbox call shape
  -> compatibility adapter
  -> new ca-5gc-sim contract
```

但 adapter 必须：

```text
marked migration-only
covered by compatibility tests
have a deletion gate
not become a second canonical API
```

## 10. Acceptance focus

迁移验收至少覆盖：

```text
A. deterministic replay
B. registration state/procedure/CM separation
C. session/SM/PFCP/connectivity separation
D. known absent vs unknown
E. response loss with committed/not-committed hidden truth
F. Runtime OUTCOME_UNKNOWN can reconcile without simulator leaking oracle truth
G. Observation provenance still owned by Sandbox
H. GroundTruth remains evaluator-only
I. Sandbox MCP gains no new dependency
J. non-5GC workload behavior is not accidentally moved/broken
```

具体 numbered acceptance cases 在实施前再建立；当前不提前复制 ca-console 那套重型 evidence structure。

## 11. Removal gate

旧实现删除必须满足：

```text
new ca-5gc-sim domain implementation complete
Sandbox composition switched
Runtime reference integration switched
required tests PASS
all repo imports/search clean
migration-only compatibility path unused
WORK updated
```

Git history用于保留旧实现，不在工作树保留 duplicate legacy copy。

## 12. 不变量

```text
Do not move ca-sandbox/simulator wholesale.
Split files by ownership, not by current package boundary.
Environment/Observation/GroundTruth/Fault platform authority remains in Sandbox.
5GC source state/reference behavior moves to ca-5gc-sim.
Legacy Sandbox MCP is not migrated.
Intentional semantic cleanup is recorded as CHANGE, not hidden compatibility.
Delete legacy only after replacement acceptance and hidden-consumer search.
