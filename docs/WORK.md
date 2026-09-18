# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v0.7  
Date: 2026-09-18

`WORK.md` 是本仓当前真实进度、readiness、blocker 和下一步的唯一人类可读来源。

## 1. 当前阶段

```text
M0 Documentation Governance             COMPLETE
M1 Repository Boundary                  PROPOSED / REVIEW REQUIRED
M2 5GC Domain Model                     PROPOSED / REVIEW REQUIRED
M3 Open5GS Semantic Alignment           PROPOSED / SOURCE-REVIEWED
M4 Capability / Observation Design      PROPOSED / REVIEW REQUIRED
M4.5 Simulated Network/Fabric Design    SEMANTIC BASELINE FROZEN / CONTRACT OPEN
M4.6 Offline Typed Fact Retention       DESIGN READY / CONTRACT OPEN
M5 Sandbox Simulator Migration          PROPOSED / REVIEW REQUIRED
Implementation                          NOT STARTED
```

本轮进一步冻结首个 N4/PFCP vertical slice：response-loss 必须真实经过 Service Fabric SIMULATED boundary；SimulatedProtocolEnvelope 为 Service Fabric acquisition input，不是 simulator projection。当前仍未开始实现。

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
  = simulated 5GC domain state / NF behavior / typed domain fact source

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

首个 N4/PFCP vertical slice 基线：

```text
odango-chan/connectionagent/docs/simulation-n4-pfcp-vertical-slice.md
```

跨仓完整 simulation flow：

```text
odango-chan/connectionagent/docs/simulation-end-to-end.md
```

轨迹/离线评测：

```text
odango-chan/connectionagent/docs/trajectory-and-offline-evaluation.md
```

这些文档已经描述 Environment materialization、Agent read、mutation、simulated protocol exchange、Fabric acquisition、Assurance、fault、PFCP response-loss、OUTCOME_UNKNOWN、Reconcile、Benchmark、reset/correlation/deterministic scheduling，以及 owner-native typed evidence retention。

它们是 human contract，不代表 machine API 已存在。

## 4. M1 — Repository Boundary

Canonical：`docs/architecture/ca-5gc-sim-architecture.md`。

```text
5GC state/NF behavior/domain facts -> ca-5gc-sim
Network Observation/network fault   -> ca-service-fabric
Environment/fault intent/control    -> Sandbox/Lab side
Runtime execution/assurance         -> ca-runtime
real 5GC integration                -> ca-provider-5gc
```

旧的“Sandbox 直接让 simulator suppress response / 指定 commit”不是目标模型。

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

首版 `Level 1 = semantic protocol envelope`，先支撑 N4/PFCP request/response、drop/delay/reorder、transaction correlation、response-loss、OUTCOME_UNKNOWN；以后按需加 Level 2 encoded packet/message。

## 9. M4.6 — Offline Typed Fact Retention

目标不是新增 simulator trajectory，而是让离线 Benchmark 能保留/恢复 5GC source facts 的原始类型与世界身份。

必须支持的 human semantics：

```text
sourceAuthority = ca-5gc-sim
recordFamily / recordType
schema/profile identity + version/digest
stable factRef / materialRef
worldRef + world revision/fence
subject/query identity
content digest when retained
causal/correlation refs
```

保持：

```text
Typed 5GC source fact
  -> may derive SemanticEvidence

SemanticEvidence
  != source fact archive

Offline retention copy
  != authority transfer
```

当前状态：

```text
[DESIGN_READY] typed source preservation semantics
[OPEN] machine fact/read schema/profile
[OPEN] stable fact/material refs
[OPEN] world revision/fence contract
[OPEN] immutable materialization/retention shape
[OPEN] correlation to Runtime invocation / Fabric transaction
[OPEN] oracle material identity/access boundary
```

## 10. PFCP response-loss reference flow

```text
SMF-sim -> PFCP Request -> Fabric -> UPF-sim
UPF-sim commits PFCP resource
UPF-sim -> PFCP Response -> Fabric --DROP-->
Runtime receives no success knowledge
Runtime -> OUTCOME_UNKNOWN
Runtime -> domain fact + Network Evidence -> reconcile
```

旧 shortcut：

```text
UnknownDisposition
StateMutation
responseSuppressed
```

不进入新长期 contract。

离线评测时不能只留下一个 `response_loss=true`；必须分别保留 typed Fabric facts、typed 5GC domain fact、Runtime typed Outcome/Reconcile facts 和GroundTruth case identity +必要 evaluator-only Source Fact refs。

## 11. M5 — Sandbox extraction

Canonical：`docs/migration/sandbox-simulator-extraction.md`。

```text
registration/session/PFCP/QoS/connectivity state -> ca-5gc-sim
5GC fact/read logic                            -> ca-5gc-sim
simulated protocol endpoint/message producer   -> ca-5gc-sim
Network Observation / network fault            -> ca-service-fabric
Environment lifecycle / fault intent/control   -> Sandbox/Lab
evaluator-only Source Fact access policy       -> owning source + evaluation access policy
Sandbox MCP                                    -> DO NOT MIGRATE
```

## 12. 当前 machine-contract gaps

进入实现前还需冻结：

```text
A. ca-5gc-sim operation contract
B. ca-5gc-sim typed fact/read contract
C. SimulatedProtocolEnvelope
D. endpoint identity
E. Service Fabric SIMULATED acquisition + delivery disposition
F. FabricEvent / Network Observation typed schema
G. fault instruction/lease + boundary FaultReceipt
H. deterministic scheduler binding
I. world/source identity + revision/fence
J. evaluator-only Source Fact seam
K. Runtime Provider/read/ObservationSource binding
L. stable 5GC fact/material refs + type/schema identity
M. offline immutable materialization/retention
N. explicit Runtime/Fabric/5GC causal correlation refs
```

## 13. 建议首个 implementation slice

不要一次实现整个 5GC。

优先：

```text
1. Environment creates one ca-5gc-sim world
2. one UE registered seed
3. SMF/UPF minimal PDU Session state
4. N4 PFCP semantic request/response envelope
5. Service Fabric SIMULATED forward/drop
6. typed pdu/PFCP fact reads + world revision
7. Runtime create-session binding
8. response-loss -> OUTCOME_UNKNOWN
9. reconcile based on domain + network evidence
10. freeze typed source refs/material for offline evaluation
11. reset/replay deterministic
```

这条 slice 闭环后，再扩 registration dynamic flow、N11、N2/N3、QoS 等。

## 14. 当前禁止事项

```text
直接搬整个 ca-sandbox/simulator
把 Open5GS struct 当 public schema
重建 Sandbox/Simulator MCP
让 ca-5gc-sim 发布第二套 Network Observation
让 protocol fault 通过 simulator outcome shortcut 实现
把 Benchmark GroundTruth 或 evaluator-only Source Facts 暴露给普通 Runtime/Agent
用 wall-clock proximity 做跨组件 correlation
建立 generic simulator trajectory/event 作为离线证据
只保留 Benchmark derived value 而丢掉 5GC source type/schema/world revision
在 machine contract 未冻结前宣称 integration ready
```

## 15. 当前验收判断

```text
Documentation governance              PASS
Extraction decision                   ACCEPTED
Fact-owner Observation decision       ACCEPTED
Network Observation/Fabric decision   ACCEPTED
Repository boundary design            PROPOSED / NOT FROZEN
5GC domain/state design               PROPOSED / NOT FROZEN
Open5GS alignment                     PROPOSED / SOURCE-REVIEWED
Capability/domain-observation design  PROPOSED / NOT FROZEN
Simulated network semantic baseline   FROZEN / MACHINE CONTRACT OPEN
Offline typed-fact retention design   DESIGN READY / NOT IMPLEMENTED
Migration design                      PROPOSED / NOT EXECUTED
Code / tests                          NOT STARTED
```

## 16. 下一步

下一步仍然是文档/contract review：

```text
review remaining domain + state-machine beyond first slice
-> N4/PFCP E2E semantic slice = FROZEN
-> design machine contracts in C1-C8 dependency order
-> include typed evidence retention from first vertical slice
-> promote selected Proposed docs to Accepted
-> only then implement
```
