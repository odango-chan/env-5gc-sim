# ca-sandbox 5GC Simulator 抽取迁移

Status: Proposed  
Version: v0.3  
Date: 2026-09-17

## 1. 目的

本文定义如何把当前 `ca-sandbox/simulator` 中属于 5GC reference world 的实现迁入 `ca-5gc-sim`，同时：

```text
保留 Sandbox 的 Environment/Fault/Control/evaluator responsibilities
移除 Sandbox 对普通 5GC Observation 的长期中转
把 protocol/network Observation 与 fault enforcement 收敛到 Service Fabric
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
-> adapt Sandbox environment/fault/oracle composition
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
  = Environment lifecycle/composition
  = fault policy/trigger/scheduling intent
  = Sandbox-owned Environment/Fault facts
  = Control / evaluator GroundTruth access where configured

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

留在 Sandbox/其他 owner：

```text
Environment lifecycle wiring
fault policy/scheduling
weather/file/group/Wi-Fi 等非 5GC workload
Sandbox receipt/control/publication concerns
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

Sandbox Environment/Fault reads
  -> remain Sandbox-owned as needed

Network/protocol observations
  -> ca-service-fabric
```

5GC ordinary Observation 不再经过 Sandbox relay。

## 7. `groundtruth.go`

GroundTruth access/publication 原则上留在 evaluation/Sandbox side，但删除对旧 simulator private struct 的直接耦合。

改为：

```text
Evaluator
  -> trusted/private ca-5gc-sim oracle seam
```

普通 Runtime ObservationSource 不可自动使用该 private seam。

## 8. `environment.go`

Environment lifecycle 留在 Sandbox。

目标 composition：

```text
Sandbox Environment
  ├─ ca-5gc-sim world
  ├─ Service Fabric SIMULATED lane
  ├─ shared deterministic ordering/scheduler context
  ├─ non-5GC workloads
  └─ fault/control/evaluator composition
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
Fault policy/admin types
Environment lifecycle/composition types
Sandbox-owned Observation publication types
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
Sandbox/Benchmark fault intent
  -> Service Fabric fault lease
  -> concrete simulated protocol event match
  -> enforcement + Network Observation/FaultReceipt
```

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
Case/Sandbox control
  -> Service Fabric fault lease
  -> simulated message match
  -> drop/delay/reorder/...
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
private oracle seam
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

Sandbox Environment 改为 materialize/bind：

```text
ca-5gc-sim world
Service Fabric simulation lane
shared scheduler/order domain
fault plans
private evaluator binding
```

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
J. GroundTruth remains evaluator-only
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
Environment lifecycle/fault intent/control/evaluator concerns remain Sandbox/Lab side.
Runtime owns execution/assurance/outcome.
Legacy network-fault shortcuts are not new simulator contracts.
Delete legacy only after replacement acceptance.


## GroundTruth legacy naming

迁移期间可以保留 `groundtruth.go`、`:8790` 等既有名称作为 compatibility inventory，但长期语义以跨仓冻结基线为准：

```text
GroundTruth = Benchmark gold answer
legacy sandbox/simulator groundtruth material = evaluator-only Authoritative Source Facts
```

文件名兼容不构成新的 GroundTruth ownership。
