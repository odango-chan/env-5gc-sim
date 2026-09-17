# ca-sandbox 5GC Simulator 抽取迁移

Status: Proposed  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义如何把当前 `ca-sandbox/simulator` 中属于 5GC reference world 的实现迁移到 `ca-5gc-sim`，同时保留 Sandbox 自己的 Environment / Fault / GroundTruth / Control authority，并移除 Sandbox 对 5GC domain Observation 的长期中转职责。

迁移目标不是：

```text
mv ca-sandbox/simulator ca-5gc-sim
```

而是：

```text
inventory
  -> classify ownership
  -> define target domain/fact contract
  -> extract 5GC implementation
  -> switch Runtime Provider/ObservationSource consumers
  -> adapt Sandbox lifecycle/fault/oracle composition
  -> verify semantic parity
  -> delete legacy 5GC copies and relay paths
```

## 2. 迁移前不变量

```text
ca-sandbox remains Environment lifecycle owner.
ca-sandbox remains fault orchestration/FaultReceipt owner.
ca-sandbox keeps only Sandbox-owned environment/fault observations.
ca-sandbox remains evaluator GroundTruth access/publication and Control owner where applicable.
ca-5gc-sim becomes simulated 5GC source-state/reference-behavior/fact owner.
ca-runtime consumes 5GC facts directly through Provider/read adapters and ObservationSource bindings.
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
registration stable fact/read semantics
```

不直接迁：

```text
current bool-based state schema
Runtime Predicate PASS/FAIL helper as authority
legacy tool-ref dispatch shape
```

`evaluateRegistrationPredicate()` 属于 legacy fixture convenience；新设计中 Predicate verdict 只由 Runtime 拥有。

### 4.2 `simulator/simulation.go`

这是混合 ownership 文件，禁止整体复制。

应抽入 `ca-5gc-sim`：

```text
5GC world state storage
PDU Session domain state
5GC mutation transitions
5GC-specific pending disposition/reference behavior
5GC source fact/read primitives
```

应留在 Sandbox 或其他 domain owner：

```text
Environment lifecycle wiring
fault orchestration policy
weather state
object/download workload state
virtual-group / Wi-Fi / non-5GC workload simulation
Sandbox-specific receipt/publication concerns
```

如果这些 concern 当前共用 `Run` struct，迁移时通过 composition 拆开，而不是在新仓复制更大的 god object。

### 4.3 `simulator/observation.go`

当前同时包含：

```text
Observation request/result/provenance types
Sandbox ObservationSource identity
5GC source-state reads
weather/file/group/wifi source-state reads
```

目标：**SPLIT + REMOVE 5GC RELAY**。

迁入 `ca-5gc-sim`：

```text
5GC source fact/read logic
registration/session/connectivity read model
source/world identity and revision material needed for trusted acquisition
```

留在 Sandbox：

```text
Environment/fault-owned Observation semantics
FaultReceipt/public environment facts
non-5GC source reads that remain Sandbox-owned
Sandbox-specific publication/access concerns
```

不再保留为目标路径：

```text
ca-5gc-sim read
  -> Sandbox Observation wrapper
  -> Runtime
```

目标改为：

```text
Runtime read-only Capability
  -> ca-5gc-sim fact/read seam

Runtime ObservationSource
  -> ca-5gc-sim fact/read seam
```

旧 `:8789` Observation HTTP surface 中属于 5GC domain 的 refs 只作为迁移兼容；消费者切换完成后删除对应 relay handler/binding。

### 4.4 `simulator/groundtruth.go`

目标：**KEEP EVALUATOR ACCESS/PUBLICATION IN ca-sandbox**, 但删除对旧 simulator private struct 的直接耦合。

`ca-5gc-sim` 提供最小 private/trusted oracle seam；Sandbox/Benchmark evaluator 负责谁能访问、如何发布和如何形成 GroundTruth evidence。

GroundTruth 不进入 ordinary Runtime ObservationSource，也不迁成 Agent Tool。

### 4.5 `simulator/environment.go`

目标：原则上 **KEEP IN ca-sandbox**。

Environment creation/reset/close、EnvironmentID、composition/lifecycle state 属于 Sandbox。

改造为：

```text
Sandbox Environment
  contains/binds
ca-5gc-sim world/instance handle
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

迁入/重定义于 `ca-5gc-sim`：

```text
5GC initial state/fixtures
5GC domain/source-fact types
simulation operation request/result only if truly simulator-owned
source/world revision/fence material where required
private oracle types only behind trusted seam
```

留在 Sandbox：

```text
EnvironmentView
FaultReceipt / Fault administration types
cross-domain Scenario/Environment lifecycle types
Environment/fault observation publication types
```

`InvocationRequest / InvocationResult / Registry / SchemaValidator` 受 legacy Provider/MCP/tool registry 历史影响，不能原样升级成新仓长期 contract。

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

迁移后目标：

```text
Sandbox Environment
  ├─ ca-5gc-sim world
  ├─ workload/reference service state
  └─ fault/control/evaluation composition
```

## 6. Target integration shape

### 6.1 Runtime mutation path

```text
ca-runtime Provider Adapter
  -> ca-5gc-sim stable operation contract
```

Sandbox 不应成为 5GC mutation 的长期业务中转层，除非某个 Environment composition 明确需要生命周期代理；即便如此，语义 authority 仍在 `ca-5gc-sim` / Runtime binding 两端。

### 6.2 Runtime read / Agent inspect path

```text
ca-runtime read-only Capability
  -> ca-5gc-sim stable fact/read contract
  -> ToolResult
```

### 6.3 Runtime Assurance path

```text
Predicate
  -> Runtime ObservationSource
  -> ca-5gc-sim stable fact/read contract
  -> NormalizedObservation / Evidence
  -> PASS / FAIL / UNKNOWN
```

Read-only Capability 与 Assurance 可以共用底层 source read，但 ToolResult 不成为 Predicate verdict。

### 6.4 Sandbox path

```text
ca-sandbox
  -> ca-5gc-sim lifecycle attachment
  -> fault intervention seam
  -> private oracle seam when evaluator requires
```

Sandbox 只为自己拥有的 Environment/Fault facts 保留 Observation publication。

### 6.5 Cross-process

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
legacy Sandbox 5GC Observation refs/consumers
```

这些测试记录 legacy behavior，但不表示每个 legacy behavior 都要 KEEP。

### S2 — New domain core

在 `ca-5gc-sim` 实现：

```text
world/domain types
state transition engine
stable fact/read model
fixture/seed model
private deterministic truth seam
```

先不接 Agent。

### S3 — Sandbox composition migration

Sandbox Environment 改为 materialize `ca-5gc-sim` instance，并只适配：

```text
Environment lifecycle
Fault
GroundTruth evaluator access
Control
Sandbox-owned observations
```

不再为 5GC domain facts建立长期 Observation relay。

### S4 — Runtime Provider/read migration

Runtime-side reference integration 改用：

```text
mutation -> ca-5gc-sim operation contract
read-only Capability -> ca-5gc-sim fact/read contract
Assurance ObservationSource -> ca-5gc-sim fact/read contract
```

验证 Agent inspect 与 Runtime Assurance 可共用 source acquisition，但 authority 独立。

### S5 — Remove 5GC Observation relay

在 Runtime consumer 全部切换后：

```text
remove Sandbox 5GC Observation bindings/handlers
remove 5GC refs from Sandbox-owned Observation catalog where applicable
retain only Sandbox-owned environment/fault facts
```

不得提前删除仍有消费者的 legacy path。

### S6 — Consumer parity / Benchmark

同一 certified case 至少能够在 reference simulation 上保持预期语义，并为后续 `real_nf = modified Open5GS` parity 建立公共 vocabulary。

### S7 — Legacy deletion

只有以下成立后删除旧 5GC simulation source：

```text
no live consumer imports legacy 5GC state
required simulation acceptance PASS
Runtime Provider/read integration PASS
Sandbox lifecycle/fault/oracle integration PASS
5GC Observation relay consumers = 0
hidden-consumer search clean
```

## 8. Semantic changes planned during migration

以下 legacy 行为不机械保留：

```text
registered bool + registrationState.Registered double truth
single session State=ACTIVE as broad authority
single FiveQi pointer instead of QoS flows
PDU NOT_FOUND + exists:false mixed semantics
Predicate evaluation helpers treated like simulator authority
legacy ToolRef dispatch as domain API
Sandbox as mandatory 5GC Observation relay
```

这些属于有意 **CHANGE**，不是 migration regression。

## 9. Compatibility strategy

不长期维护两套 simulator/fact APIs。

允许短期 adapter：

```text
legacy Sandbox business/read/Observation shape
  -> compatibility adapter
  -> new ca-5gc-sim operation/fact contract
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
G. Runtime Agent-read and Assurance consume same fact owner correctly
H. Sandbox no longer relays 5GC Observation after cutover
I. Sandbox keeps Environment/Fault/GroundTruth/Control ownership
J. Sandbox MCP gains no new dependency
K. non-5GC workload behavior is not accidentally moved/broken
```

## 11. Removal gate

旧实现/relay 删除必须满足：

```text
new ca-5gc-sim domain implementation complete
Sandbox composition switched
Runtime Provider/read/ObservationSource bindings switched
required tests PASS
all repo imports/search clean
migration-only compatibility path unused
WORK updated
```

Git history保留旧实现，不在工作树保留 duplicate legacy copy。

## 12. 不变量

```text
Do not move ca-sandbox/simulator wholesale.
Split files by ownership, not by current package boundary.
5GC source state/fact reads move to ca-5gc-sim.
Runtime consumes 5GC facts directly; Sandbox relay is migration-only.
Sandbox keeps Environment lifecycle, fault orchestration, environment/fault facts, GroundTruth access policy and Control.
Legacy Sandbox MCP is not migrated.
Intentional semantic cleanup is recorded as CHANGE, not hidden compatibility.
Delete legacy only after replacement acceptance and hidden-consumer search.
