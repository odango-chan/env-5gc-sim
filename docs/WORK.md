# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v0.5  
Date: 2026-09-17

`WORK.md` 是本仓当前真实进度、readiness、blocker 和下一步的唯一人类可读来源。

## 1. 当前阶段

```text
M0 Documentation Governance             COMPLETE
M1 Repository Boundary                  PROPOSED / REVIEW REQUIRED
M2 5GC Domain Model                     PROPOSED / REVIEW REQUIRED
M3 Open5GS Semantic Alignment           PROPOSED / SOURCE-REVIEWED
M4 Capability / Observation Design      PROPOSED / REVIEW REQUIRED
M4.5 Simulated Network/Fabric Design    PROPOSED / REVIEW REQUIRED
M5 Sandbox Simulator Migration          PROPOSED / REVIEW REQUIRED
Implementation                          NOT STARTED
```

本轮把 simulation 的端到端链路补齐到 Network Observation / Fault / OUTCOME_UNKNOWN / Reconcile 层，但仍然只是在文档阶段。

## 2. Accepted governance / decisions

已接受：

```text
docs/DOCUMENTATION.md
ADR-0001 extract 5GC reference simulator
ADR-0002 5GC fact-owner direct Observation
ADR-0003 simulation Network Observation via Service Fabric
```

冻结：

```text
ca-5gc-sim
  = simulated 5GC domain state / NF behavior / domain fact source

ca-service-fabric
  = Network Observation owner in SIMULATED + REAL_INLINE
  = protocol-boundary fault enforcement

ca-sandbox / ca-lab
  = Environment lifecycle/composition
  = fault intent/trigger/scheduling
  = Control/evaluator composition

ca-runtime
  = Provider/read/ObservationSource
  = Assurance / Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing MCP
```

## 3. Cross-repo E2E authority

跨仓完整 simulation flow：

```text
odango-chan/connectionagent/docs/simulation-end-to-end.md
```

它已经描述：

```text
Environment materialization
Agent read-only flow
mutation happy path
simulated protocol exchange
Service Fabric SIMULATED acquisition
Runtime Assurance
protocol fault injection
PFCP response-loss -> OUTCOME_UNKNOWN
Reconcile
Benchmark evaluation
reset/cleanup
correlation / deterministic ordering
simulation vs real_nf parity
```

该文档仍为 Proposed human contract，不代表 machine API 已存在。

## 4. M1 — Repository Boundary

Canonical：

```text
docs/architecture/ca-5gc-sim-architecture.md
```

当前边界：

```text
5GC state/NF behavior/domain facts -> ca-5gc-sim
Network Observation/network fault   -> ca-service-fabric
Environment/fault intent/control    -> Sandbox/Lab side
Runtime execution/assurance         -> ca-runtime
real 5GC integration                -> ca-provider-5gc
```

本轮删除了旧的“Sandbox 直接让 simulator suppress response / 指定 commit”作为目标模型的表述。

## 5. M2 — Domain Model

Canonical：

```text
docs/architecture/domain-model.md
docs/design/state-machine.md
```

当前多维事实模型：

```text
AMF UE Context
  - RM state
  - registration procedure phase
  - CM state
  - security
  - AMF-side session context

SMF
  - SM Session lifecycle
  - DNN / S-NSSAI / PDU address
  - UP connection
  - QoS flows

UPF/PFCP
  - PFCP resources
  - N3/resource summary
  - traffic/reachability
```

保持：

```text
AMF session != SMF session != PFCP resource != connectivity
one mutable fact -> one authoritative source
```

## 6. M3 — Open5GS Alignment

Baseline：

```text
open5gs/open5gs
main @ 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
2026-09-17
```

目标：

```text
semantic alignment + observable-view alignment
NOT internal-struct mirroring
```

## 7. M4 — Capability / Domain Observation

Canonical：

```text
docs/design/capabilities.md
docs/design/observations.md
```

已明确：

```text
Runtime read-only Capability ─┐
                              ├─> ca-5gc-sim fact/read seam
Runtime ObservationSource ────┘
```

普通 inspect/read 不需要伪造网络消息。

ToolResult 是 Agent planning input；Predicate verdict 是 Runtime authority。

## 8. M4.5 — Simulated Network / Service Fabric

Canonical：

```text
docs/design/network-observation-and-service-fabric.md
ADR-0003-network-observation-via-service-fabric.md
```

目标：

```text
ca-5gc-sim source endpoint
  -> SimulatedProtocolEnvelope
  -> Service Fabric SIMULATED
  -> Network Observation / fault enforcement
  -> destination ca-5gc-sim endpoint when delivered
```

Real target：

```text
modified Open5GS traffic
  -> Service Fabric REAL_INLINE
  -> same semantic Network Observation vocabulary
```

### 首版 fidelity

```text
Level 1 = semantic protocol envelope
```

先支撑：

```text
N4/PFCP request/response
drop / delay / reorder
transaction correlation
response-loss
OUTCOME_UNKNOWN
```

以后按需加 Level 2 encoded packet/message。

## 9. PFCP response-loss reference flow

当前设计基线：

```text
SMF-sim -> PFCP Request -> Fabric -> UPF-sim
UPF-sim commits PFCP resource
UPF-sim -> PFCP Response -> Fabric --DROP-->
Runtime receives no success knowledge
Runtime -> OUTCOME_UNKNOWN
Runtime -> domain fact + Network Evidence -> reconcile
```

因此旧 shortcut：

```text
UnknownDisposition
StateMutation
responseSuppressed
```

不进入新长期 contract。

## 10. M5 — Sandbox extraction

Canonical：

```text
docs/migration/sandbox-simulator-extraction.md
```

关键迁移分类：

```text
registration/session/PFCP/QoS/connectivity state -> ca-5gc-sim
5GC fact/read logic                            -> ca-5gc-sim
simulated protocol endpoint/message producer   -> ca-5gc-sim
Network Observation / network fault            -> ca-service-fabric
Environment lifecycle / fault intent/control   -> Sandbox/Lab
GroundTruth access policy                      -> evaluation side
Sandbox MCP                                    -> DO NOT MIGRATE
```

## 11. 当前 machine-contract gaps

进入实现前还需冻结：

```text
A. ca-5gc-sim operation contract
B. ca-5gc-sim fact/read contract
C. SimulatedProtocolEnvelope
D. endpoint identity
E. Service Fabric SIMULATED acquisition + delivery disposition
F. FabricEvent / Network Observation schema
G. fault instruction/lease + FaultReceipt
H. deterministic ordering/scheduler binding
I. world/source identity + revision/fence
J. private evaluator/oracle seam
K. Runtime Provider/read/ObservationSource binding
```

## 12. 建议首个 implementation slice

不要一次实现整个 5GC。

优先：

```text
1. Environment creates one ca-5gc-sim world
2. one UE registered seed
3. SMF/UPF minimal PDU Session state
4. N4 PFCP semantic request/response envelope
5. Service Fabric SIMULATED forward/drop
6. pdu/PFCP fact reads
7. Runtime create-session binding
8. response-loss -> OUTCOME_UNKNOWN
9. reconcile based on domain + network evidence
10. reset/replay deterministic
```

这条 slice 闭环后，再扩 registration dynamic flow、N11、N2/N3、QoS 等。

## 13. 当前禁止事项

```text
直接搬整个 ca-sandbox/simulator
把 Open5GS struct 当 public schema
重建 Sandbox/Simulator MCP
让 ca-5gc-sim 发布第二套 Network Observation
让 protocol fault 通过 simulator outcome shortcut 实现
把 private GroundTruth 暴露给普通 Runtime/Agent
用 wall-clock proximity 做跨组件 correlation
在 machine contract 未冻结前宣称 integration ready
```

## 14. 当前验收判断

```text
Documentation governance              PASS
Extraction decision                   ACCEPTED
Fact-owner Observation decision       ACCEPTED
Network Observation/Fabric decision   ACCEPTED
Repository boundary design            PROPOSED / NOT FROZEN
5GC domain/state design               PROPOSED / NOT FROZEN
Open5GS alignment                     PROPOSED / SOURCE-REVIEWED
Capability/domain-observation design  PROPOSED / NOT FROZEN
Simulated network design              PROPOSED / NOT IMPLEMENTED
Migration design                      PROPOSED / NOT EXECUTED
Code / tests                          NOT STARTED
```

## 15. 下一步

下一步仍然是文档/contract review：

```text
review domain + state-machine
-> freeze N4/PFCP E2E semantic slice
-> design machine contracts A-K
-> promote selected Proposed docs to Accepted
-> only then implement
```
