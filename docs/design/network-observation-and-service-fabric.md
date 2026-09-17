# Simulated Protocol 与 Service Fabric 边界

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 如何产生模拟协议交互，以及这些交互如何通过 `ca-service-fabric` 形成统一的 Network Observation 与协议边界故障语义。

跨仓完整端到端流程以 `odango-chan/connectionagent/docs/simulation-end-to-end.md` 为 authority；本文只定义 `ca-5gc-sim` 一侧的局部 contract。

核心原则：

```text
ca-5gc-sim owns simulated NF/domain behavior.
ca-service-fabric owns Network Observation and protocol-boundary fault enforcement.
```

因此本仓不创建第二套 `FabricEvent` / `NetworkObservation` authority。

## 2. 两类事实必须分开

`ca-5gc-sim` 直接拥有：

```text
UE registration state
AMF/SMF session context
PFCP/resource state
QoS state
user-plane reachability
simulated endpoint/NF behavior
```

Service Fabric 拥有：

```text
message candidate observed at mediated boundary
message forwarded / dropped / delayed / reordered / mutated
protocol transaction correlation
message/network ordering
capture/artifact refs when available
```

例如：

```text
ca-5gc-sim:
  PFCP resource exists = true

Service Fabric:
  PFCP Session Establishment Response was dropped
```

两者可以同时为 Runtime/Benchmark 提供 Evidence，但互不替代。

## 3. 不允许的 shortcut

新的 simulator 不应继续用旧式：

```text
UnknownDisposition
StateMutation
responseSuppressed
```

之类字段直接把“协议边界故障 + domain effect + caller knowledge”揉成一个 simulator mutation result。

特别是：

```text
transition commits but response is lost
```

必须通过真实的模拟 endpoint + Service Fabric 边界表达，而不是由 simulator 一次调用直接伪造。

## 4. Simulated Protocol Message/Envelope

`ca-5gc-sim` 在需要模拟协议交互时，应产生一个稳定的 protocol-message/envelope seam。

machine 名称尚未冻结，human contract 至少需要表达：

```text
source endpoint ref
destination endpoint ref
interface
protocol
message kind
direction
transaction/session correlation material
subject refs when available
causal parent ref
logical ordering/time material
semantic payload or encoded payload descriptor
```

该 envelope 表示：

> simulated source endpoint 正准备在某协议边界发送一条消息。

它不是 Network Observation；是否真正 delivered、是否应用 fault、最终 Fabric event ref 由 Service Fabric 决定。

## 5. Endpoint / Network 分工

一个需要 mediation 的协议 exchange：

```text
source simulated endpoint
  -> build message candidate
  -> Service Fabric simulated lane
  -> forwarding/fault disposition
  -> destination simulated endpoint if delivered
```

因此：

```text
ca-5gc-sim endpoint
  = protocol participant behavior + domain state transition

ca-service-fabric
  = protocol boundary mediation + Network Observation + boundary fault
```

Service Fabric 不直接修改 AMF/SMF/UPF domain state；它只决定消息是否/何时/以什么允许的变体到达 destination endpoint。

## 6. Request/Response Commit Point

Simulator 必须明确每类 simulated NF 的 commit point。

以 PFCP Establishment 为例：

```text
SMF emits request
  -> no UPF resource exists yet

Fabric forwards request
  -> UPF endpoint receives request

UPF handles request
  -> PFCP resource transition commits

UPF emits response
  -> response delivery is a separate network fact
```

因此：

```text
response dropped
!= UPF resource rolled back
```

这为 Runtime `OUTCOME_UNKNOWN` + reconcile 提供真实的非原子边界。

## 7. Happy Path

```text
simulated SMF
  -> PFCP Establishment Request candidate

Service Fabric
  -> OBSERVE request
  -> FORWARD request

simulated UPF
  -> validate
  -> create PFCP resource
  -> PFCP Establishment Response candidate

Service Fabric
  -> OBSERVE response
  -> FORWARD response

simulated SMF
  -> consume response
  -> advance SM session state
```

Network Observation 来自 Service Fabric；PFCP resource / SM Session facts 来自 `ca-5gc-sim`。

## 8. Response-loss Fault

```text
simulated SMF
  -> PFCP request

Service Fabric
  -> FORWARD

simulated UPF
  -> commits PFCP resource
  -> response candidate

Service Fabric
  -> matches one-shot fault
  -> DROP response
  -> produces Network Observation / FaultReceipt

simulated SMF
  -> remains without successful response knowledge
```

此时 simulator private/domain truth 与 caller knowledge可以不同：

```text
UPF domain truth:
  resource exists

SMF/provider-visible knowledge:
  response not received

Runtime:
  may become OUTCOME_UNKNOWN
```

`ca-5gc-sim` 不应把 Runtime Outcome 写进自己的 world state。

## 9. Fault 分类

### 9.1 Protocol-boundary fault

以下由 Service Fabric 执行：

```text
drop
delay
reorder
message-level mutate/corrupt when fidelity supports it
```

Sandbox/Lab owns fault policy/trigger/scheduling intent；Service Fabric owns actual boundary enforcement facts。

### 9.2 Endpoint/reference-behavior fixture

Simulator 可以独立模拟：

```text
NF rejects request
subscription/policy causes deterministic failure
resource exhaustion fixture
unsupported operation
internal deterministic endpoint error
```

这些是 simulated NF behavior，不应记录成“network message dropped”。

首阶段继续排除不受协议边界控制的真实 NF internal timing-window fault，除非后续明确扩 scope。

## 10. Service Fabric Acquisition Mode

Simulation 使用：

```text
Service Fabric acquisitionMode = SIMULATED
```

Real Open5GS 使用：

```text
Service Fabric acquisitionMode = REAL_INLINE
```

二者应投影到相同的 semantic Network Observation vocabulary。

`ca-5gc-sim` 不根据 mode 改写自己的业务事实 contract；mode 只影响 protocol-event acquisition/transport/provenance。

## 11. Fidelity Level

### Level 1 — Semantic protocol

最低必须支持：

```text
interface
protocol
message kind
direction
transaction/correlation refs
semantic fields required for matching
```

目标场景：

```text
drop / delay / reorder
timeout / response loss
OUTCOME_UNKNOWN
correlation / event-trigger DSL
```

### Level 2 — Encoded protocol

按需加入：

```text
real encoded PFCP/SBI/NAS/GTP message or packet
IE/header-level mutation
parser/interoperability behavior
PCAP-like encoded artifacts where meaningful
```

不因为未来 Level 2 需求，让首版 simulator 复制完整 Open5GS protocol stack。

## 12. Deterministic Ordering / Time

`ca-5gc-sim` 与 Service Fabric simulated lane 必须共享 Environment-scoped deterministic ordering/scheduler context。

本仓至少需要接受/传播：

```text
logical sequence or causal token
logical time when required
scheduled-delivery identity
```

本仓不能用本地 wall clock 自行决定 delay/reorder 的 authoritative顺序。

具体 scheduler machine contract 由跨仓设计后续冻结；Environment composition负责保证 simulator 与 Fabric 绑定到同一 ordering domain。

## 13. Correlation

Simulator 只提供自己真正知道的关联信息：

```text
endpoint identity
UE / PDU Session subject refs
protocol transaction/session refs
causal parent message ref when known
Runtime invocation correlation supplied through admitted integration
```

禁止 simulator 或 Fabric 通过 timestamp proximity 猜 `runId` / Product Task identity。

跨域 correlation 必须由显式 ref 建立。

## 14. Agent Read 不自动经过 Fabric

管理/事实查询，例如：

```text
inspect registration
inspect PDU Session
inspect PFCP resource
```

可以直接走 `ca-5gc-sim fact/read seam`，不要求伪造一条 N11/N4 消息。

只有 Capability 的业务语义本身要求真正的协议/traffic action，例如 active user-plane probe，才进入对应 Network Observation path。

## 15. 与 Runtime Assurance 的关系

Runtime 可以同时消费：

```text
ca-5gc-sim domain fact
+
Service Fabric Network Observation
```

例如恢复逻辑可组合：

```text
Network:
  PFCP request forwarded
  PFCP response dropped

Domain:
  PFCP resource exists
```

但是否据此判定 `PASS / FAIL / UNKNOWN` 属于 Runtime Predicate/Assurance，不属于 simulator/Fabric。

## 16. 与 GroundTruth 的关系

private evaluator truth 可以知道：

```text
exact endpoint commit disposition
hidden world state
case-specific oracle material
```

该 private seam 不经过 Service Fabric，也不自动进入普通 Runtime ObservationSource。

Service Fabric 的 `response dropped` 是独立 Network Evidence，不是 GroundTruth 的替代品。

## 17. 首版 machine-contract gap

后续至少冻结：

```text
SimulatedProtocolEnvelope schema
endpoint identity
semantic message vocabulary
Service Fabric simulated delivery result/disposition
logical ordering/scheduler binding
correlation refs
fault match fields
encoded-payload upgrade point
```

这些字段不能由本仓单方面复制成 Service Fabric machine authority；跨仓字段以 owner contract + shared neutral contract 决策为准。

## 18. 不变量

```text
ca-5gc-sim owns simulated endpoint/domain behavior, not Network Observation.
Service Fabric owns Network Observation in simulation and real inline modes.
Network faults are enforced at the Fabric boundary.
Simulator endpoint/domain commit points are independent from response delivery.
Response loss does not roll back an already committed domain transition by definition.
Management fact reads do not need fake protocol traffic.
Simulation Level 1 uses semantic protocol events; full packet encoding is optional later fidelity.
Runtime Outcome and Predicate verdict remain outside ca-5gc-sim.
