# ca-sandbox 5GC Simulator 抽取迁移

Status: Proposed  
Version: v0.4  
Date: 2026-09-18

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

### S0 — Documentation freeze

Required Accepted docs:

```text
repository boundary
domain model
Open5GS alignment
state-machine
capability/fact semantics
Network Observation / Service Fabric boundary
simulation E2E flow
```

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

### S2 — New ca-5gc-sim domain core

实现：

```text
world/domain types
state machines
endpoint behavior
fact/read model
fixture/seed
evaluator-only Source Fact seam
```

### S3 — Simulated protocol + Service Fabric lane

实现：

```text
SimulatedProtocolEnvelope
endpoint identity/correlation
Service Fabric SIMULATED acquisition
forward/drop/delay/reorder
Network Observation/FaultReceipt
shared deterministic ordering/scheduler
```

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
