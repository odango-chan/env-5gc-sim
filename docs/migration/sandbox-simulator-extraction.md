> **RETIRED: historical extraction plan.** The first-slice migration is complete; current ownership and evidence are indexed by `../WORK.md` and `../TRACEABILITY.md`. This document remains for migration history.

# ca-sandbox 5GC Simulator 抽取迁移

Status: Accepted  
Version: v0.7  
Date: 2026-09-20  
Scope status: first-slice legacy-to-owner migration baseline Accepted; broader migration follows future scope  
Execution status: NOT EXECUTED

## 1. 目的

本文定义如何把当前 `ca-sandbox/simulator` 中属于 5GC reference world 的实现迁入 `ca-5gc-sim`，同时：

```text
保留 Sandbox 的 Environment generation / scheduler / Sandbox-owned control responsibilities
把 resource materialization 留给 ca-lab
把 Benchmark Case/GroundTruth/FaultProfile authoring 留给 ca-benchmarks
把 intervention orchestration / Oracle / Verdict 留给 ca-benchmark-engine
移除 Sandbox 对普通 5GC Observation 的长期中转
把 protocol/network Observation 与 boundary-fault enforcement 收敛到 Service Fabric
```

迁移不是：

```text
mv ca-sandbox/simulator ca-5gc-sim
```

而是：

```text
inventory
-> classify ownership
-> define new domain/state/fact/protocol contracts
-> extract 5GC state + endpoint behavior
-> route protocol exchange through Service Fabric
-> switch Runtime Provider/read/Observation consumers
-> adapt Sandbox Environment composition + Benchmark intervention/evaluation bindings
-> acceptance
-> delete legacy copies/relays/shortcuts
```

## 2. 迁移后 authority

```text
ca-5gc-sim
  = simulated 5GC state / NF behavior / 5GC fact source

ca-service-fabric
  = simulated + real Network Observation
  = protocol-boundary fault enforcement

ca-sandbox
  = Environment generation / lifecycle semantics
  = deterministic scheduler / clock
  = Sandbox-owned Environment / control Source Facts

ca-lab
  = process / resource materialization

ca-benchmarks
  = Benchmark Case / GroundTruth / FaultProfile authoring

ca-benchmark-engine
  = Intervention orchestration / Oracle / Validity / Verdict

ca-runtime
  = ProviderBinding / read binding / ObservationSource
  = Assurance / Outcome / Reconcile / Tool eligibility
```

Sandbox MCP 继续退役。

## 3. Legacy source inventory

当前 `ca-sandbox/simulator` 至少包含：

```text
environment.go
registration.go
simulation.go
observation.go
groundtruth.go
types.go
相关 tests
```

以及：

```text
surface/
managed/
mcp/  # legacy / retired target
```

按 ownership 拆，不按目录整体搬。

## 4. `registration.go`

目标：**SPLIT / REWRITE INTO ca-5gc-sim**。

迁入：

```text
UE/registration source state
registration deterministic state transitions
registration fact/read behavior
```

不直接迁：

```text
bool double truth
Predicate PASS/FAIL helpers as simulator authority
legacy ToolRef dispatch shape
```

Runtime Predicate verdict 保持在 Runtime。

## 5. `simulation.go`

这是混合 ownership 文件。

迁到 `ca-5gc-sim`：

```text
5GC world state
AMF/SMF/UPF-like endpoint behavior
PDU Session state
PFCP/resource state
QoS/connectivity state
5GC operation primitives
5GC fact/read primitives
simulated protocol message generation
```

按 owner 保留/迁移：

```text
ca-sandbox
  - Environment generation/lifecycle wiring
  - deterministic scheduler
  - Sandbox-owned control/composition facts
  - weather/file/group/Wi-Fi 等仍属 Sandbox 的非 5GC workload

ca-benchmarks
  - FaultProfile / GroundTruth authoring

ca-benchmark-engine
  - intervention orchestration / evaluation lifecycle
```

如果旧 `Run` 同时装这些状态，必须 composition 拆分，不复制 god object。

## 6. `observation.go`

Legacy 同时包含：

```text
5GC source-state reads
Sandbox Observation transport/provenance
non-5GC source reads
```

迁移目标：

```text
5GC source-state reads
  -> ca-5gc-sim stable fact/read contract

Sandbox Environment/control reads
  -> remain Sandbox-owned as needed

Network/protocol observations
  -> ca-service-fabric
```

5GC ordinary Observation 不再经过 Sandbox relay。

## 7. `groundtruth.go`

旧文件名可以作为迁移 inventory，但其内容必须按冻结术语拆分，不能继续把 Source Fact、GroundTruth 与 Oracle 合在一起。

目标：

```text
ca-5gc-sim
  -> evaluator-only Source Fact seam

ca-benchmarks
  -> GroundTruth / gold expected result

ca-benchmark-engine
  -> Oracle / comparison / Verdict
```

普通 Runtime ObservationSource 不可使用 evaluator-only Source Fact seam；文件名兼容不构成 GroundTruth ownership。

## 8. `environment.go`

Environment lifecycle 留在 Sandbox。

目标 composition：

```text
Sandbox Environment
  ├─ ca-5gc-sim world binding
  ├─ Service Fabric SIMULATED lane binding
  ├─ shared deterministic ordering/scheduler context
  ├─ Sandbox-owned control facts
  └─ non-5GC workloads

ca-lab
  └─ materializes/process-hosts the required resources

ca-benchmark-engine
  └─ resolves/installs intervention bindings separately
```

Environment create/reset/close 不迁进 simulator。

## 9. `types.go`

按 authority 拆：

迁入/重定义于 `ca-5gc-sim`：

```text
5GC initial state/fixture
5GC domain/fact types
simulator operation types where truly owned
simulated endpoint/message-producer inputs as needed
```

留 Sandbox：

```text
EnvironmentView
Environment lifecycle/composition types
deterministic scheduler types
Sandbox-owned control/Observation publication types
```

转到 Benchmark owners：

```text
ca-benchmarks
  - FaultProfile / GroundTruth authoring types

ca-benchmark-engine
  - InterventionInstance / evaluator lifecycle types
```

迁到/由 Service Fabric 定义：

```text
protocol-boundary delivery/fault disposition
Network Observation / FabricEvent
message-level FaultReceipt
```

## 10. Legacy FaultSpec / UnknownDisposition 处理

这是迁移中必须主动改变的部分。

旧模型里类似：

```text
UnknownDisposition
StateMutation
ResponseSuppressed
RequestDropped
DelayMs
```

可能让 simulator 一次 invocation 同时决定：

```text
network fault
+ domain commit
+ caller visibility
```

新架构禁止这种混合 authority。

### 10.1 网络故障迁到 Service Fabric

```text
request/response drop
network delay
network reorder
message-level mutation/corruption
```

目标：

```text
ca-benchmarks FaultProfile
  -> ca-benchmark-engine resolves InterventionInstance / executor binding
  -> pre-install Service Fabric ExecutableBoundaryLease
  -> concrete simulated protocol event match
  -> enforcement + Network Observation / BoundaryFaultReceipt
```

首个 PFCP response-loss 属于 Fabric-local intervention：trigger fact owner 与 effect executor 都是 Service Fabric，因此 Sandbox/Lab 不参与事件后的 protocol intervention relay。

### 10.2 Domain commit 回到 endpoint state machine

例如：

```text
UPF-sim receives PFCP request
  -> commits PFCP resource
  -> generates response
```

是否收到 response 由 Fabric delivery 决定，不能通过 `StateMutation=COMMIT + ResponseSuppressed=true` shortcut 直接造。

### 10.3 Endpoint failure fixture 可保留

例如：

```text
UPF rejects request
resource unavailable
policy/subscription failure
```

这些属于 simulator endpoint behavior，不归 Service Fabric。

## 11. Sandbox MCP

`mcp/` **DO NOT MIGRATE**。

```text
Sandbox MCP = retired target
ca-5gc-sim does not create MCP server
Agent-facing MCP remains ca-mcp
```

## 12. Non-5GC workload

```text
weather
file/object/download
virtual group
Wi-Fi transfer
```

不因为共用 legacy `Run` 就迁进 `ca-5gc-sim`。

目标：

```text
Sandbox Environment
  ├─ ca-5gc-sim world
  ├─ other workload backends
  ├─ Service Fabric lane(s)
  └─ fault/control/evaluation composition
```

## 13. Target integration

### 13.1 Runtime read

```text
Runtime read-only Capability
  -> ca-5gc-sim fact/read seam
```

### 13.2 Runtime Assurance

```text
Predicate
  -> Runtime ObservationSource
  -> ca-5gc-sim domain fact
     and/or Service Fabric Network Observation
```

### 13.3 Mutation

```text
Runtime Provider Adapter
  -> ca-5gc-sim business operation
  -> simulated NF endpoint
  -> Service Fabric for modeled protocol exchange
  -> destination endpoint
```

### 13.4 Benchmark fault

```text
ca-benchmarks FaultProfile
  -> ca-benchmark-engine Intervention Controller
  -> Service Fabric ExecutableBoundaryLease
  -> simulated message match
  -> drop/delay/reorder/...
  -> BoundaryFaultReceipt
```

## 14. Migration phases

本节只定义 legacy→target 的迁移语义与阶段边界。详细实施顺序、package map 与 DoR/DoD 以 [implementation-plan.md](implementation-plan.md) 为准；稳定行为验收编号以 [phase-acceptance.md](phase-acceptance.md) 为唯一 authority；实际结果只写 [../WORK.md](../WORK.md)。

### S0 — First-slice contract gate

首个 N4/PFCP slice 不再等待整个 5GC domain 全量 Accepted。开工前要求的是：

```text
repository boundary                         Accepted
C2 world / fact-read semantic design       Accepted / design frozen
C6 operation semantic design               Accepted / design frozen
Network Observation / Service Fabric       Accepted semantic baseline
cross-repo N4/PFCP vertical slice          frozen
N4/PFCP subset of domain/state-machine     frozen
```

以下可以继续保持 Proposed，不阻塞首片：

```text
broader registration model
full N11/N2/N3 behavior
broader QoS/connectivity expansion
full Open5GS parity mapping beyond used slice
```

但任何实现一旦需要超出冻结首片的语义，必须先回到对应 canonical design 评审，而不是在代码里自行扩 scope。

### S1 — Characterize legacy behavior

至少：

```text
registration
session create/modify/release
QoS/connectivity
response loss / unknown disposition
known absent vs unavailable
fault behavior
```

标记每项：

```text
KEEP
CHANGE
MOVE TO FABRIC
DROP
```

#### S1 固定交付格式

S1 的长期结果直接维护在本文，不再创建独立的 `legacy-characterization-v2/final` 文档。

每个 legacy 行为至少一行：

|字段|要求|
|---|---|
|`legacy_source`|文件 + symbol/test，可定位到旧实现|
|`observed_behavior`|实际行为，不写目标设计|
|`classification`|`KEEP / CHANGE / MOVE_TO_FABRIC / MOVE_TO_SANDBOX / DROP`|
|`target_owner`|目标 repository/owner|
|`target_package_or_contract`|已知时写具体 package/contract；未知但 owner contract BLOCKED 时写 BLOCKED，不猜|
|`acceptance_case`|对应 S1/S2/S3/S4/S5/S6/S7 case|
|`remaining_consumers`|当前调用方/引用方|
|`removal_gate`|何时可删除 legacy|
|`evidence`|characterization test/search locator|

S1 inventory 至少分组：

```text
registration
PDU session create/query/release
PFCP/resource semantics
QoS/connectivity
fault/UnknownDisposition/StateMutation/responseSuppressed
Observation/Predicate helper
GroundTruth-named evaluator access
Environment/reset
MCP/provider compatibility
non-5GC workload
```

要求：

```text
no unclassified legacy 5GC behavior
no owner-less MOVE target
no DROP without consumer search
no KEEP solely because old tests pass
```

原始测试输出与搜索结果按 acceptance-evidence 规则落盘；本文只保留稳定结论和 evidence locator。

### S2 — C2/C6 machine artifacts + minimal domain core

C2/C6 canonical schema 已落盘；本阶段从 schema/fixtures 开始实现最小 domain core，而不是重新设计 DTO：

```text
C2 schema/profile consumer + contract tests
C6 schema/profile producer/consumer + contract tests
world/domain types
worldRef / generation / revision fence
minimal SM/PFCP state machine
OperationRequest / OperationResult implementation
fact/read model + SourceFactMaterial
registered UE fixture/seed
evaluator-only Source Fact access seam
```

Go module 已在 S0 Contract Gate 初始化并纳入中央 application profile。S2 只新增 owner-local production packages，不要求 `cmd/ca-5gc-sim`；正式 process shell 在 S2 PASS 后按 `docs/design/process-and-bindings.md` 的 Process Preparation 实现。Go types 必须与 `schemas/v1alpha1/**` 一致，不能以 legacy `ca-sandbox/simulator` struct 反向定义新 contract。

### S3 — Simulated protocol + Service Fabric lane

实现并验证消费 owner contract：

```text
C1 scheduler binding consumption
C3 SimulatedProtocolEnvelope / endpoint registration-delivery
C4 FabricEvent / Network Observation / BoundaryFaultReceipt
C5 executable boundary lease integration
endpoint identity/correlation
Service Fabric SIMULATED acquisition
forward/drop/delay/reorder
shared deterministic ordering/scheduler
```

`ca-5gc-sim` 只实现 producer/consumer 适配，不复制 C1/C3/C4/C5 schema authority。

先至少完成 N4/PFCP reliability path，再扩 N11/N2/N3。

### S4 — Sandbox composition migration

Sandbox Environment 改为绑定：

```text
ca-5gc-sim world
Service Fabric simulation lane
shared scheduler/order domain
Sandbox-owned control facts
```

ca-lab 负责对应 process/resource materialization；Benchmark Engine 在执行前单独 resolve/install intervention；需要隐藏事实时 evaluator 使用 ca-5gc-sim evaluator-only Source Fact seam。

### S5 — Runtime integration migration

切换：

```text
Provider Adapter -> ca-5gc-sim
read-only Capability -> ca-5gc-sim fact/read
ObservationSource -> ca-5gc-sim + Service Fabric
```

并停止 Runtime 读取 Sandbox 5GC Observation relay。

### S6 — Reliability acceptance

至少覆盖：

```text
happy create/release
PFCP response loss after commit
OUTCOME_UNKNOWN
reconcile without GroundTruth cheating
controlled retry/compensation
subsequent transaction not polluted
```

### S7 — Delete legacy paths

满足：

```text
no live consumer imports old 5GC state
no new consumer of Sandbox 5GC Observation relay
new Fabric path accepted
Runtime path switched
required tests PASS
hidden-consumer search clean
```

再删除旧 simulator 5GC copies/relay/shortcut。

## 15. Semantic changes that are intentional

不机械保留：

```text
registered bool + registrationState double truth
single Session ACTIVE as whole truth
single FiveQi pointer instead of QoS flows
NOT_FOUND + exists:false mixed semantics
Predicate helpers as simulator authority
legacy ToolRef as domain API
UnknownDisposition/StateMutation shortcut as protocol fault
Sandbox universal 5GC Observation relay
```

这些是 planned CHANGE，不是 migration regression。

## 16. Acceptance focus

下面只保留迁移层面的高层验收关注点，不再作为独立编号或第二套通过标准。可执行 case 与最低验收层级统一见 [phase-acceptance.md](phase-acceptance.md)。

```text
A. deterministic replay
B. registration/procedure/CM/security separation
C. SM/PFCP/connectivity separation
D. known absent vs unavailable
E. simulated protocol exchange traverses Service Fabric
F. Fabric Network Observation has stable correlation/order
G. response loss can occur after domain commit
H. Runtime reaches OUTCOME_UNKNOWN without oracle truth
I. reconcile uses admitted domain/network evidence
J. GroundTruth remains Benchmark-authored and unavailable to Runtime; evaluator-only Source Facts remain restricted
K. Sandbox MCP gains no new consumer
L. simulation/real_nf share network-event vocabulary
```

## 17. Removal gate

```text
new ca-5gc-sim domain implementation complete
Fabric simulated lane complete for required cases
Sandbox composition switched
Runtime Provider/read/ObservationSource switched
required acceptance PASS
all repo imports/search clean
migration-only compatibility unused
WORK updated
```

## 18. 不变量

```text
Do not move ca-sandbox/simulator wholesale.
Split by ownership, not legacy package boundary.
5GC domain state/NF behavior moves to ca-5gc-sim.
Protocol Network Observation/fault enforcement belongs to Service Fabric.
Environment generation/scheduler and Sandbox-owned control remain with ca-sandbox.
Process/resource materialization remains with ca-lab.
GroundTruth/FaultProfile authoring remains with ca-benchmarks.
Intervention orchestration/Oracle/Verdict remains with ca-benchmark-engine.
Runtime owns execution/assurance/outcome.
Legacy network-fault shortcuts are not new simulator contracts.
Delete legacy only after replacement acceptance.
```

## GroundTruth legacy naming

迁移期间可以保留 `groundtruth.go`、`:8790` 等既有名称作为 compatibility inventory，但长期语义以跨仓冻结基线为准：

```text
GroundTruth = Benchmark gold answer
legacy sandbox/simulator groundtruth material = evaluator-only Authoritative Source Facts
```

文件名兼容不构成新的 GroundTruth ownership。
