> **RETIRED: historical recovery record.** Current state and traceability live only in `../WORK.md` and `../TRACEABILITY.md`.

# WORK v2 精简前内容恢复

**Status: Accepted**  
**Role: Historical Recovery / Relocation Reviewed**  
**Recovered from:** `34c65bc4966d989aa5a866c2efcaeab6cab162fb`  
**Recovered on:** 2026-09-21  
**Date: 2026-09-21**
**Relocation review:** `docs/migration/work-v2-relocation-review.md`  

> 本文件恢复 WORK v2 compact 前的完整 `docs/WORK.md` 内容，目的是保证迁移无损、可审计。它**不是当前 live status authority**；当前状态仍只看 `docs/WORK.md`。逐段内容去向已在 `work-v2-relocation-review.md` 完成审计：稳定语义归 canonical，live 状态归 WORK，执行记录归 evidence/history，被后续设计取代的旧语义明确标记为 superseded。

---

# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v1.14  
Date: 2026-09-21

`WORK.md` 是本仓当前真实进度、readiness、blocker 和下一步的唯一人类可读来源。

## 1. 当前阶段

```text
M0 Documentation Governance             COMPLETE
M1 Repository Boundary                  ACCEPTED
M2 5GC Domain Model                     ACCEPTED FIRST-SLICE BASELINE / BROADER SCOPE PROPOSED
M3 Open5GS Semantic Alignment           ACCEPTED FIRST-SLICE BASELINE / SOURCE-REVIEWED
M4.1 C2 World / Typed Fact-Read        IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
M4.2 C6 Operation                     IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
M4.5 Simulated Network/Fabric           IMPLEMENTED / S3 CROSS_REPO VERIFIED
M4.6 Offline Typed Fact Retention       C8 MACHINE BASELINE IMPLEMENTED / LIVE CLOSURE OPEN
M5 Sandbox Simulator Migration          S1 VERIFIED / S7 CUTOVER OPEN
Implementation Plan                     S0～S6 EXECUTED / S7 OPEN
S0 Contract Gate                        PASS / FRESH FULL-REPO RERUN 2026-09-21
S1 Legacy Characterization              PASS / S1-01..05
S2 Owner-local Core                     PASS / S2-01..17 / COMPONENT
S3 Fabric Lane                          PASS / S3-01..11 / CROSS_REPO
S4 Sandbox Composition                  PASS / S4-01..05 / CROSS_REPO
S5 Runtime Integration                  PASS / S5-01..06 / CROSS_REPO
S6 Reliability E2E                      PASS / S6-01..08 / SYSTEM_E2E
S7 Legacy Removal                       CUTOVER READY / S7-01..05 NOT_RUN (fresh S7 evidence required)
Versioning / Compatibility Design       ACCEPTED
Process / Bindings                      IMPLEMENTED / FULL-REPO GATE PASS
Acceptance Matrix                       62 CASES / 57 PASS / 5 NOT RUN
Acceptance Evidence                     S0～S6 + FORMAL OWNER-STACK LIVE EVIDENCE RECORDED
Machine Contract Ledger                 ACCEPTED / S0～S6 LIVE CLOSURE RECORDED
Implementation                          ACTIVE / PRIMARY REMAINING WORK = S7 CUTOVER GATE
```

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S6。真实 owner 链已经覆盖 Sandbox C1、Service Fabric C3/C4/C5、ca-5gc-sim C2/C6、Runtime C7、Lab composition/reset，以及 Benchmark Engine intervention/formal owner-stack验证。response-loss 主链已真实经过 Service Fabric SIMULATED boundary，并完成 `WAIT_EXPIRED -> OUTCOME_UNKNOWN -> C2+C4 Reconcile -> exact recovery -> replay`。

当前剩余工作已经收缩为一次 fresh S7 cutover gate：

```text
S7-01  用 fresh precutover evidence 证明 formal/reference-simulation consumer 走新 owner stack
S7-02  用 fresh precutover evidence 证明 Runtime/Engine 正式 consumer 不依赖 Sandbox 5GC relay/legacy simulator
S7-03  legacy removal 后 hidden-consumer required count = 0
S7-04  legacy removal 后重跑 S4～S6
S7-05  post-cutover cleanup / close / reset ownership evidence

C8      live typed-evidence closure / immutable retention（独立于 S7）
```

S7 状态只允许由 `scripts/s7-cutover.py` 生成的 fresh manifest 晋级。历史 search/characterization 结果不再单独计为 S7-03 PASS。Benchmark Engine 的 legacy-removal patch 已准备为独立 cutover 变更；在本地 sibling-repo postremoval gate 全绿前不得把 S7 标为 VERIFIED。

其中 C1/C3/C4/C5/C7/C8 的 authority 属于其他 owner。本仓不得复制 owner schema 或 fake CROSS_REPO evidence。特别是 C4 不应在 ca-5gc-sim 增加第二 consumer/state projection；Network Observation 由 Runtime / Benchmark Engine / acceptance evidence collector 读取。

## 2. Accepted governance / decisions

已接受：

```text
docs/DOCUMENTATION.md
ADR-0001 extract 5GC reference simulator
ADR-0002 5GC fact-owner direct Observation
ADR-0003 simulation Network Observation via Service Fabric
ADR-0004 one process / one world
ADR-0005 HTTP/JSON owner API; no Agent-facing MCP
```

冻结：

```text
ca-5gc-sim
  = simulated 5GC domain state / NF behavior / typed domain fact source

ca-service-fabric
  = Network Observation owner in SIMULATED + REAL_INLINE
  = protocol-boundary fault enforcement

ca-sandbox
  = Environment generation / deterministic scheduler
  = Sandbox-owned Environment / control Source Facts

ca-lab
  = process / resource materialization

ca-benchmarks
  = Benchmark Case / GroundTruth / FaultProfile authoring

ca-benchmark-engine
  = Intervention orchestration / Oracle / Validity / Verdict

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
Network Observation/boundary fault  -> ca-service-fabric
Environment generation/scheduler    -> ca-sandbox
process/resource materialization    -> ca-lab
Case/GroundTruth/FaultProfile        -> ca-benchmarks
Intervention/Oracle/Verdict          -> ca-benchmark-engine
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

## 7. M4 — C2 Fact-Read / C6 Operation

Canonical：

```text
C2 -> docs/design/observations.md
C6 -> docs/design/capabilities.md
```

当前已经冻结 human/machine semantic design：

```text
C2
  WorldHandle
  FactReadRequest
  FactReadResult
  SourceFactMaterial
  worldGeneration stale fence
  worldRevision snapshot semantics
  FOUND / KNOWN_ABSENT / KNOWN_NEGATIVE / UNAVAILABLE / INVALID_QUERY
  ordinary vs evaluator-only access
  factRef vs retained materialRef

C6
  OperationRequest
  OperationResult
  BackendOperationRef
  COMPLETED / REJECTED / WAIT_EXPIRED / INVALID_PRESTATE
  backendEffectDispatch = DISPATCHED | NOT_DISPATCHED
  PDU_SESSION_CREATE
  PDU_SESSION_RELEASE
  PFCP_RESOURCE_CLEANUP
  deterministic timeout / idempotency / concurrency rules
```

仍保持：

```text
Runtime read-only Capability ─┐
                              ├─> ca-5gc-sim C2 fact/read seam
Runtime ObservationSource ────┘

Runtime Capability
  -> ProviderBinding
  -> ca-5gc-sim C6 operation seam
```

普通 inspect/read 不需要伪造网络消息。ToolResult 是 Agent planning input；Predicate verdict 与 Runtime Outcome 仍由 Runtime 拥有。

当前开放项是 transport/producer-consumer/tests，不是重新讨论 C2/C6 authority。Canonical C2/C6 schema 已落盘。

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
[DESIGN_FROZEN] typed source preservation semantics
[DESIGN_FROZEN] stable factRef / materialRef distinction
[DESIGN_FROZEN] world generation / revision / stale-fence semantics
[DESIGN_FROZEN] evaluator-only Source Fact access boundary
[PRESENT] canonical C2 schema/profile files
[OPEN] C8 immutable materialization/retention implementation
[OPEN] final cross-owner correlation field names from C3/C4/C7/C8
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
Network Observation / boundary fault           -> ca-service-fabric
Environment generation / scheduler             -> ca-sandbox
process/resource materialization               -> ca-lab
GroundTruth / FaultProfile authoring            -> ca-benchmarks
Intervention / Oracle / Verdict                 -> ca-benchmark-engine
evaluator-only Source Fact seam                 -> ca-5gc-sim + evaluation access policy
Sandbox MCP                                    -> DO NOT MIGRATE
```

## 12. 当前 machine-contract ownership / gaps

跨仓 machine contract 统一沿用 ConnectionAgent 的 C1-C8 编号；本仓不再维护第二套 A-N 清单。

本仓直接 owning；human/machine semantic design、canonical schema 与首片 producer implementation 已落地：

```text
C2 ca-5gc-sim world identity / generation / revision
   + typed fact/read schema/profile
   + stable fact/material refs
   + evaluator-only Source Fact access seam
   STATUS = IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS

C6 ca-5gc-sim operation contract
   + backend knowledge/result semantics
   + explicit operation/correlation inputs
   STATUS = IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
```

本仓消费但不重新定义：

```text
C1 ca-sandbox Environment identity / deterministic scheduler binding
C3 Service Fabric SimulatedProtocolEnvelope / endpoint registration-delivery
C4 FabricEvent / Network Observation / boundary receipt
C5 Benchmark Engine intervention binding + Fabric executable boundary lease — LIVE CROSS_REPO VERIFIED in S3/S4/S6
C7 Runtime Provider/read/ObservationSource binding + Outcome/Reconcile
C8 typed evidence closure / immutable retention
```

跨域 causal correlation 通过这些 owner contract 的显式 refs 组合，不新增 simulator-owned global correlation schema。

## 12.1 Go implementation profile

当前：

```text
go.mod                 INITIALIZED / Go 1.23
Go implementation      S0 CONTRACT TOOLING + S2 OWNER-LOCAL CORE IMPLEMENTED
planned repository     application
public Go packages     none by default
```

首次初始化 Go module 时遵循中央 `connectionagent/docs/engineering/go-repository-layout.md`：

```text
cmd/ca-5gc-sim/        executable composition
internal/**            simulator implementation
pkg/                    forbidden
```

`go.mod` 已初始化；`connectionagent/configs/go-repository-layout.json` 已将本仓登记为 `application`、无 root/public package。中央 validator 已在包含 `connectionagent + ca-5gc-sim` 的本地 partial workspace 执行通过；其余未 checkout 仓明确为 `SKIP`，未宣称 `--require-all PASS`。

## 12.2 Canonical schema status

已落盘：

```text
schemas/README.md
schemas/v1alpha1/fivegc-sim-common.schema.yaml
schemas/v1alpha1/fivegc-sim-world.schema.yaml
schemas/v1alpha1/fivegc-sim-source-fact.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-request.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-result.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-error.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-request.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-result.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-error.schema.yaml
schemas/v1alpha1/fivegc-sim-process-config.schema.yaml
schemas/v1alpha1/fivegc-sim-process-identity.schema.yaml
schemas/v1alpha1/fivegc-sim-process-health.schema.yaml
schemas/v1alpha1/fivegc-sim-world-reset-request.schema.yaml
schemas/v1alpha1/fivegc-sim-world-reset-result.schema.yaml
schemas/v1alpha1/fivegc-sim-process-error.schema.yaml
schemas/v1alpha1/fivegc-sim.openapi.yaml
```

首批 fixtures 已覆盖 stale-generation、UNAVAILABLE、create request、response-loss `WAIT_EXPIRED` 与 cleanup idempotent no-op。正向 `SourceFactMaterial` fixtures 暂不伪造 schema digest，等 digest/materialization helper 落地后补齐。

S0 已把文档级 self-check 提升为可执行 Gate：15 个 `*.schema.yaml` 由 Draft 2020-12 validator 本地验证；OpenAPI 3.1 route/operationId/local-ref Gate 已执行；`schema.lock.json` 可重生成并校验；fixture manifest 当前覆盖 54 个正/反 fixture；C2/C6 cross-record invariants 与 canonicalization/digest tests 已本地执行通过。

当前状态只表示 canonical machine shape 已存在：

```text
schema/OpenAPI present
!= producer/server implemented
!= Runtime consumer integrated
!= schema validation gate enforced
!= vertical slice VERIFIED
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
Repository boundary design            ACCEPTED
5GC domain/state design               ACCEPTED / FIRST-SLICE BASELINE; BROADER SCOPE OPEN
Open5GS alignment                     ACCEPTED / SOURCE-REVIEWED FIRST-SLICE BASELINE
C2 world/fact-read                   IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
C6 operation                         IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
Simulated network semantic baseline   IMPLEMENTED / S3 CROSS_REPO VERIFIED
Offline typed-fact retention          C8 MACHINE BASELINE / LIVE CLOSURE OPEN
Migration                             S1 VERIFIED / S7 CUTOVER OPEN
Code / tests                          S0～S6 VERIFIED at required acceptance tiers
```

## 16. 下一步

当前默认主线已经从“实现 simulator / 打 S3”切换为 **S7 consumer cutover**：

```text
1. ca-benchmark-engine
   -> 将 G05/G09/E00 正式 qualification 默认切到已验证 owner-stack path
   -> C2/C4 + Runtime Reconciler 替代 legacy GroundTruthSnapshot / manager.Reconcile

2. hidden-consumer clean
   -> 清理 Engine 对 ca-sandbox/simulator 与 legacy relay 的 REQUIRED imports
   -> S7-03 search 保持 PASS

3. ca-sandbox legacy removal
   -> 仅在 Engine consumer switch 后删除/禁用 migrated 5GC simulator/relay path
   -> 不影响 Sandbox 自己拥有的 Environment/C1/control facts

4. post-cutover verification
   -> fresh repo gates
   -> rerun S4-01..05 / S5-01..06 / S6-01..08
   -> cleanup evidence
   -> promote S7-01/02/04/05 only from fresh evidence

5. C8 独立推进
   -> live ExecutionAttempt closure assembly
   -> immutable owner-native material retention
   -> Sandbox scheduler/environment typed admission
```

broader registration/N11/N2/N3/QoS 与 Open5GS parity 仍是后续 scope，不应混入 S7 cutover。


## 17. Zero-context developer readiness

本轮新增并接受：

```text
docs/design/contract-gate.md
docs/migration/implementation-plan.md
docs/migration/machine-contract-ledger.md
docs/migration/phase-acceptance.md
docs/migration/acceptance-evidence.md
```

当前对“会写 Go、但不了解 ConnectionAgent 的开发者”的交接判断：

```text
repository ownership / boundaries       READY
C2/C6 semantic + machine contract       IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
package responsibilities / order        READY
local S0 work                           PASS
local S1 work                           PASS / S1-01..05
S2 executable design                    ACCEPTED / IMPLEMENTED
local S2 work                           PASS / S2-01..17 COMPONENT
S3 Fabric integration                   VERIFIED / S3-01..11 CROSS_REPO
S4 Sandbox composition                  VERIFIED / S4-01..05 CROSS_REPO
S5 Runtime integration                  VERIFIED / S5-01..06 CROSS_REPO
S6 reliability system                   VERIFIED / S6-01..08 SYSTEM_E2E
S7 removal                              READY TO EXECUTE / ENGINE CONSUMER SWITCH FIRST
full broader 5GC scope                  NOT READY; remains Proposed by design
```

因此“新人可以直接从第一行代码做到哪里”已经有机械边界：允许推进的阶段有明确输入/输出/测试；跨仓 contract 缺失时必须标 BLOCKED，不再由实现者自行补协议。

## 18. Acceptance baseline

行为验收唯一清单：

```text
docs/migration/phase-acceptance.md
62 stable cases
S0-01 .. S7-05
```

验收层级：

```text
CONTRACT
COMPONENT
CROSS_REPO
SYSTEM_E2E
```

实际执行结果当前全部为 `NOT_RUN`，因为本轮仍是文档/contract readiness 工作，没有实现代码。后续每轮结果只写本文件并链接 acceptance evidence，不把执行状态写回 phase-acceptance 定义。

证据规范：

```text
docs/migration/acceptance-evidence.md
```

必须保持：

```text
BLOCKED != PASS
mock/component PASS != CROSS_REPO/SYSTEM_E2E PASS
case definition != execution result
negative requirement requires negative evidence
response-loss evidence must preserve domain + Fabric + Runtime owner records
```


## 19. S0 Contract Gate design baseline

Canonical：

```text
docs/design/contract-gate.md
```

本轮已冻结 S0 的实现边界：

```text
S0 initializes go.mod
S0 adds only contract tooling, not simulator business runtime
schema validation is Draft 2020-12 and offline
schemaDigest uses transitive local schema profile digest
SourceFact contentDigest excludes only materialRef/contentDigest self-reference
set-like arrays have explicit per-field canonical ordering
fixture manifest distinguishes VALID / INVALID_SCHEMA / INVALID_INVARIANT
S0 owns executable C2/C6 cross-record invariant tests
```

当前仍然：

```text
go.mod              INITIALIZED
schema.lock         GENERATED / VERIFIED
fixture manifest    54 FIXTURES / VERIFIED
S0-01..05           PASS / CONTRACT / LOCAL VERIFIED
S0 implementation   COMPLETE
```

S0 design baseline 已转化为可执行实现，并已通过 S0-01..05。本结论只覆盖 CONTRACT tier，不表示 S2 业务 core、process preparation 或跨仓 integration 已完成。


## 20. S2 Owner-local Core design baseline

Canonical：

```text
docs/design/owner-local-core.md
```

本轮已冻结 S2 的施工边界：

```text
one world.Store = one materialized world
world.Store is the sole worldRevision authority
Snapshot is immutable deep copy
Commit uses generation/revision fence + atomic draft publish
reset keeps worldRef and changes worldGeneration for same-world reset
S2 historical retention is current-only; non-current AT_REVISION -> UNAVAILABLE

internal/contract is the sole private schema-backed C2/C6 Go model
FactReader never mutates world
ordinary/evaluator access comes from trusted serving context, not request payload
SourceFact schemaDigest comes from S0 schema.lock
materialRef remains absent until a real retention implementation exists

OperationService separates acceptance / semantic pre-state / dispatch / wait
backendOperationRef is allocated only after acceptance passes
caller correlation does not deduplicate backend invocations
INVALID_PRESTATE performs no dispatch
WAIT_EXPIRED result is immutable even if backend/domain progresses later

normal create reference commit points:
  session CREATING
  PFCP resource ESTABLISHED
  session ESTABLISHED

endpoint reject:
  no successful PFCP resource
  session may move to FAILED_OR_RECOVERY

exact cleanup:
  exact resource only
  ALREADY_ABSENT is no-dispatch/no-revision no-op

ImmediateLocalFabric:
  delivery only
  no drop/delay/reorder/fault/event/observation

TestScheduler:
  deterministic logical test seam
  no wall-clock authority
  not C1 machine contract

S2 does not require cmd/ca-5gc-sim or production transport
process/config/readiness/C2-C6 transport are now frozen separately in process-and-bindings.md
```

S2 acceptance implementation mapping is now explicit:

```text
world      -> S2-01..04
fact       -> S2-05..09
operation  -> S2-10..14
endpoint   -> S2-15..17
```

Current execution status remains:

```text
S0-01..05   PASS
S2-01..17   PASS / COMPONENT / LOCAL VERIFIED
S2 code     IMPLEMENTED
```

S2 design baseline 已转化为 owner-local production core，并通过 S2-01..17 COMPONENT acceptance。该结论不包含真实 C1/C3/C4/C5/C7/C8 integration，也不把 ImmediateLocalFabric/TestScheduler 视作跨仓 evidence。


## 21. Process / Bindings design baseline

Canonical：

```text
docs/design/process-and-bindings.md
```

本轮已冻结：

```text
first-slice process profile = one process / one live world
CA Lab owns process materialization
Sandbox owns Environment/scheduler semantics
ca-5gc-sim owns C2/C6 HTTP owner API + local reset primitive
Service Fabric owns simulated endpoint registration/delivery + Network Observation
Runtime owns ProviderBinding/Outcome/Reconcile

CLI:
  ca-5gc-sim serve --config FILE
  ca-5gc-sim check-config --config FILE

owner HTTP:
  GET  /identity
  GET  /healthz
  GET  /v1/world
  POST /v1/facts/read
  POST /v1/operations

host control:
  POST /internal/v1/world/reset

process READY requires real required bindings
no production fallback to TestScheduler/ImmediateLocalFabric
HTTP caller disconnect does not cancel already-dispatched backend operation
same process reset keeps worldRef, changes worldGeneration, revision resets
live world/journal are in-memory in first slice
```

仍未冻结/实现：

```text
C1 scheduler wire adapter       IMPLEMENTED ON MAIN / focused tests present / fresh full-repo rerun pending
C3 production HTTP adapter      IMPLEMENTED ON MAIN / focused tests present / fresh full-repo rerun pending
C4 Network Observation          OWNER CONTRACT PRESENT / consumer integration open
C7 Runtime concrete binding     ADAPTER_LOCAL_PASS / LIVE CROSS_REPO OPEN
process implementation          IMPLEMENTED / PROCESS-LOCAL PASS / FULL-REPO REPLAY PENDING_ENVIRONMENT
```

因此 process shell/config/HTTP/readiness/adapter seam 已经有施工基线，但不能据此宣称 S3/S4/S5 READY。

## 22. Implementation runbook baseline

`docs/migration/implementation-plan.md` 已扩展成 S1～S7 固定执行格式：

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

并新增一个**非 acceptance stage**的 Process Preparation 段，明确：

```text
S2 PASS
-> 可实现 owner process shell/C2-C6 HTTP
-> 到 C1/C3/C4/C7 wire boundary停住
-> owner contract READY 后继续 S3/S4/S5
```

当前执行状态仍然：

```text
S0-01..05   PASS
S1-01..04   NOT RUN / SOURCE CHARACTERIZED
S1-05       PASS / hidden-consumer inventory recorded
S2-01..17   PASS / COMPONENT / LOCAL VERIFIED
S3+          NOT RUN / fresh gates + live cross-repo composition gated
implementation STARTED / S0+S2 COMPLETE / PROCESS PREPARATION IMPLEMENTED
```

本轮只提升 zero-context implementation readiness，没有提升任何行为验收状态。


## 23. S3-S7 detailed design baseline

Canonical：

```text
S3-S5 -> docs/design/cross-repo-integration.md
S6    -> docs/design/reliability-e2e.md
S7    -> docs/design/legacy-removal.md
```

本轮进一步冻结：

```text
S3:
  C1SchedulerAdapter consumer obligations
  C3FabricAdapter translation/registration/delivery
  Fabric disposition interpretation
  C5 one-shot fault boundary
  S3-01..11 test/evidence/diagnosis mapping

S4:
  Lab resource materialization order
  Sandbox Environment readiness aggregation
  cross-owner reset transaction
  defense-in-depth generation fences
  S4-01..05 test/evidence mapping

S5:
  Runtime C2/C6/C4/C7 topology
  ProviderKnowledge mapping boundary
  Runtime dispatch vs backendOperationRef identity
  stale binding / evaluator access / transport ambiguity
  S5-01..06 mapping

S6:
  exact happy/create/release choreography
  response-loss-after-commit sequence
  no-blind-retry negative evidence
  reconcile admitted evidence boundary
  exact cleanup + controlled retry reference branch
  historical pollution check
  reset/replay semantic equivalence
  C8 typed evidence closure checklist

S7:
  behavior-level removal units
  consumer switch order
  dual-path verification window
  automatic fallback kill rule
  hidden-consumer search taxonomy
  compatibility registry
  post-delete S4-S6 rerun
  owner-scoped cleanup
```

当前阶段判断：

```text
S3 design  READY; C1+C3 production consumers implemented; authoritative execution NOT_RUN / live composition pending
S4 design  READY; authoritative live acceptance NOT_RUN
S5 design  READY; C7 adapter local PASS / authoritative live acceptance NOT_RUN
S6 design  READY; waits S3-S5 live chain + C8
S7 design  READY; destructive execution waits S4-S6 PASS
```

这意味着 S3-S7 已经有 zero-context施工图，但文档不会把缺失的 owner machine contract伪装成 implementation readiness。


## 24. Design-document closure baseline

本轮完成第一版 N4/PFCP slice 的设计文档收尾：

```text
docs/design/versioning-and-compatibility.md
docs/decisions/ADR-0004-one-process-one-world.md
docs/decisions/ADR-0005-http-json-owner-api.md

Process machine artifacts:
  FiveGCSimProcessConfig.v1
  FiveGCSimProcessIdentity.v1
  FiveGCSimProcessHealth.v1
  FiveGCSimWorldResetRequest.v1
  FiveGCSimWorldResetResult.v1
  FiveGCSimProcessError.v1
  OpenAPI 3.1 owner HTTP surface
```

关键冻结：

```text
apiVersion != contractVersion != schemaDigest != HTTP route version != software release
strict additionalProperties:false means optional-field/enum additions are not silently compatible
exact schema/profile admission is required
one process = one current live world for the first process profile
same-world reset keeps worldRef and changes worldGeneration
C2/C6 owner transport = HTTP/JSON
ca-mcp remains the only Agent-facing MCP
host reset is not a Runtime business capability
```

当前判断：

```text
first-slice human design documentation      CLOSED / READY FOR IMPLEMENTATION
first-slice owner machine artifacts         PRESENT / S0 PASS / S2 PASS / PROCESS-LOCAL GATE PASS
implementation                              STARTED / S0+S2 COMPLETE / PROCESS PREPARATION IMPLEMENTED
S3+ authoritative integration               fresh gates + live cross-repo composition pending
broader 5GC / Open5GS parity expansion      intentionally deferred to later scope
```

后续默认工作方式应从“继续扩设计文档”切换为：

```text
implement
-> run acceptance
-> record evidence
-> only amend design when implementation proves a real gap
```

除非 scope 进入 broader registration/N11/N2/N3/QoS 或 real_nf/Open5GS parity，否则不再为首片新增平行设计正文。


## 25. S0 execution record

Date: 2026-09-20  
Implementation commit: `91e720a0b44eaadc2cf1dc26ea6576bee3d86064`  
Go layout authority: `odango-chan/connectionagent@200d3d0ae2ba898695396fefed2c75e53fe45f17`  
Evidence: `artifacts/acceptance/20260920-s0-contract-gate/`

实际本地执行：

```text
python3 scripts/contract_gate.py                 PASS — 15 schemas + OpenAPI + fixture manifest
go test ./...                                    PASS
go vet ./...                                     PASS
go test -race ./internal/...                     PASS
python3 -m py_compile scripts/contract_gate.py   PASS
validate_go_layout.py --workspace-root <partial> PASS for available repos; missing sibling repos SKIP
```

Acceptance：

```text
S0-01 CONTRACT PASS
S0-02 CONTRACT PASS
S0-03 CONTRACT PASS
S0-04 CONTRACT PASS
S0-05 CONTRACT PASS
```

限制说明：中央 Go layout 本轮使用包含 `connectionagent` 与 `ca-5gc-sim` 的本地 partial workspace；未 checkout 的其他 Go 仓由 validator 明确报告 `SKIP`，因此本记录不声称 `--require-all` 已执行。S0 不创建 simulator process/world/protocol resource，无 runtime cleanup 对象。


## 26. S2 execution record

Date: 2026-09-20  
Tested implementation commit: `fcc0a23af736f7984e3dde10d821de757df97291`  
Evidence commit: `6ec2d39744d5a72f72c59881e6a947ec950534b3`  
Evidence: `artifacts/acceptance/20260920-s2-owner-local/`

本轮对远端工作分支的 21 个 S2 production/test Go 文件逐个计算 Git blob identity，并与本地实际执行测试的工作树比较，结果：

```text
21 / 21 exact byte match
```

实际本地执行：

```text
go test ./internal/world -run '^TestS2_0[1-4]_' -v     PASS
go test ./internal/fact -run '^TestS2_0[5-9]_' -v      PASS
go test ./internal/operation -run '^TestS2_1[0-4]_' -v PASS
go test ./internal/... -run '^TestS2_1[5-7]_' -v       PASS

go test ./...                                           PASS
go vet ./...                                            PASS
go test -race ./internal/...                            PASS
```

额外守门用例：

```text
TestReleaseCompletesThroughExactPfcpPath                PASS
TestUnsupportedOperationFailsBeforeBackendAllocation   PASS
TestConcurrentCreateReservesSubjectOnce                PASS
TestProductionCoreHasNoWallClockAuthority              PASS
```

Acceptance：

```text
S2-01 .. S2-17   COMPONENT PASS
```

本轮证明的范围：

- generation fence / reset / atomic revision authority；
- deterministic isolated seed；
- C2 SourceFact / KNOWN_ABSENT / non-current revision UNAVAILABLE；
- PFCP resource multiplicity保真；
- ordinary / evaluator-only trusted access boundary；
- C6 create / release / exact cleanup；
- semantic pre-state fail-before-dispatch；
- caller correlation 不承担 backend dedupe；
- local PFCP establishment/reject；
- WAIT_EXPIRED returned result 与后续 backend/domain progress 分离；
- 并发 create 只有一个 operation获得 subject reservation；
- owner-local authoritative path 不使用 wall-clock API 决定业务结果。

边界说明：

```text
ImmediateLocalFabric != C3 / C4 Service Fabric evidence
TestScheduler         != C1 owner machine contract
S2 WAIT_EXPIRED       != S6 response-loss
COMPONENT PASS        != CROSS_REPO / SYSTEM_E2E PASS
```

本轮没有使用 GitHub Actions 或远端 CI 作为验收证据。S2 临时本地镜像包含与远端逐字节一致的 S2 文件以及 S2 所需的既有 S0 `contractcodec`；完整 S0 schema/fixture Gate 不在本轮重复执行，沿用 `artifacts/acceptance/20260920-s0-contract-gate/` 已记录的独立本地 PASS。


## 27. Process Preparation execution record

Date: 2026-09-20  
Branch: `work/process-preparation`  
Evidence: `artifacts/acceptance/20260920-process-preparation/`

Implemented:

```text
cmd/ca-5gc-sim serve/check-config
strict FiveGCSimProcessConfig handling
canonical schema.lock compiled into the owner process
one process = one live world
GET  /identity
GET  /healthz
GET  /v1/world
POST /v1/facts/read
POST /v1/operations
POST /internal/v1/world/reset
BOOTING/BINDING/READY/DRAINING/STOPPED/FAILED readiness state
scheduler/Fabric owner adapter seams
RESET_BUSY + generation fence
mutation request context detached from client cancellation
no TestScheduler / ImmediateLocalFabric production fallback
```

Local process Gate:

```text
go test ./cmd/ca-5gc-sim ./internal/config ./internal/app ./internal/httpapi -v   PASS
go test ./...                                                                      PASS in local process mirror
go vet ./...                                                                       PASS in local process mirror
go test -race ./internal/...                                                       PASS in local process mirror
production fallback architecture scan                                              PASS
remote/local changed-file Git blob identity                                        11/11 exact
```

Important limitation:

```text
current execution container cannot resolve/access github.com
private repository cannot be cloned into the local runtime
therefore a new byte-identical full-repository replay was not executed
S0/S2 existing code was unchanged and retains its separately recorded local PASS
Process Preparation status = IMPLEMENTED / PROCESS-LOCAL PASS / FULL-REPO REPLAY PENDING_ENVIRONMENT
```

No GitHub Actions or remote CI result is used as acceptance evidence.


## 28. C3 consumer integration recheck

Date: 2026-09-20  
Current main implementation: `d49796575d464c1eb961a179b9305250bda38f6b`  
Pinned PFCP consumer fixture baseline: `odango-chan/ca-service-fabric@6e0b05ce040d523a05efadd3b5e2e44d736282ff`

当前 main 已实现：

```text
ProcessConfig.bindings.fabric.environmentRef
binding.Context EnvironmentRef / EnvironmentGeneration
FabricBindingContext keeps worldRef and environmentRef distinct
strict SimulatedDeliveryContext decode
PFCP semantic payload -> internal pfcp.Message
SimulatedDeliveryAck encode
same deliveryAttemptRef ACK replay cache
stale Environment fence fail closed
```

本轮重新本地执行当前实现的等价语义镜像：

```text
go test ./internal/binding -v      PASS
go vet ./...                       PASS
go test -race ./internal/binding   PASS
```

另有独立 mapping 验证分支完成 7/7 changed-file Git blob exact + local PASS；该分支不合并，因为 main 已有更完整实现。

兼容性说明：Service Fabric 最新通用 C3 fixture 的 `semanticPayload` 已收缩为通用示例；本仓 PFCP consumer test明确 pin 在包含首片 PFCP semantic payload 的 owner fixture commit。Service Fabric envelope/schema仍是 C3 machine authority；PFCP业务 payload解释属于 simulator endpoint语义，不能把最新通用 fixture误当成 PFCP profile的全部字段定义。

当前状态：

```text
C3 consumer contract closure   LOCAL PASS
C3 production HTTP adapter     IMPLEMENTED ON MAIN
C4 consumer integration        OPEN
C5 Engine orchestration        CONSUMER MACHINE FOCUSED PASS / live integration pending
C1 scheduler machine API       OWNER CONTRACT PRESENT / PRODUCTION CONSUMER IMPLEMENTED / fresh full-repo rerun pending
S3-01..11                      NOT_RUN / LIVE CROSS_REPO PENDING
```

因此 Acceptance Matrix PASS 数不变，不宣称 CROSS_REPO / SYSTEM_E2E PASS。


## 28. C3 consumer refresh execution record

Date: 2026-09-20  
Pinned Service Fabric owner commit: `b4e544a2741512da3b813d87546a65ab6cf9af88`  
Consumer pin commit: `d3a04cbaa1f407f0045aa328c084d97d3a874b88`  
Evidence: `artifacts/acceptance/20260920-c3-consumer-refresh/`

Owner fixture identity：

```text
c3-delivery.valid.json owner blob == consumer blob == c3c23b9e39eee7ff1db1448ed6e6ba63a9a80fef
c3-ack.valid.json      owner blob == consumer blob == 699554bade7adc68befa67215941c9b21bb7ee44
```

本地执行：

```text
go test ./internal/binding -v   PASS
go vet ./internal/binding       PASS
```

通过：C3 PFCP delivery mapping、Environment/generation/scheduler fence、ACK identity、deliveryAttemptRef replay cache、worldRef 与 environmentRef 分离。

限制：这是 consumer contract/mapping Gate，不等于 live Service Fabric integration。当前真正剩余的 S3 blockers 已进一步收缩为 fresh full-repository consumer Gate、真实 Sandbox + Service Fabric live composition，以及后续 C4/C5/C7/C8 reference-source/live closure。C5 Engine consumer machine binding已不再是“缺 schema/client”的 blocker。


## 29. S1 legacy characterization execution record

Evidence root: `artifacts/acceptance/20260920-s1-legacy-characterization/`  
Canonical inventory: `docs/migration/legacy-characterization.md`

Current stage status:

```text
S1-01 SOURCE CHARACTERIZED / COMPONENT NOT_RUN
S1-02 SOURCE CHARACTERIZED / COMPONENT NOT_RUN
S1-03 SOURCE CHARACTERIZED / COMPONENT NOT_RUN
S1-04 SOURCE CHARACTERIZED / COMPONENT NOT_RUN
S1-05 PASS / CONTRACT
S1 overall PARTIAL / NOT VERIFIED
```

Confirmed removal blocker: `ca-benchmark-engine` still directly imports `ca-sandbox/simulator`; formal/integration flows consume legacy UnknownDisposition/FaultReceipt/GroundTruthSnapshot, and a remote test still imports legacy `ca-sandbox/mcp`. Therefore S7 must not delete the migrated Sandbox path before those consumers switch or retire.


## 30. C7 Runtime ca-5gc-sim adapter status

Date: 2026-09-20  
Runtime adapter head under local Gate: `9636822d7a5b27d792bfc8a4b702d235f6bde5a1`  
Runtime evidence: `odango-chan/ca-runtime/artifacts/acceptance/20260920-fivegcsim-c7-adapter/`

`ca-runtime/adapter/fivegcsim` 已实现 reference-simulation concrete consumer：

```text
READ_ONLY Capability -> C2 /v1/facts/read
ObservationSource    -> C2 /v1/facts/read
MUTATION Provider    -> C6 /v1/operations
DispatchPreparer     -> /healthz + /v1/world fence verification
```

adapter focused local test/vet/race均 PASS。它保留 C2 SourceFact lineage，拒绝 evaluator-only SourceFact；C6 WAIT_EXPIRED 被映射为 ProviderKnowledge 的 DISPATCHED + UNKNOWN，adapter 不做 blind retry，Runtime仍拥有 Outcome/Reconcile。

因此 C7 的剩余缺口不再是“没有 reference-simulation adapter”，而是：

```text
live ca-runtime <-> ca-5gc-sim process integration NOT_RUN
S5-01..06 CROSS_REPO acceptance NOT_RUN
C4 Network Observation composition仍需同一 Runtime run闭合
C1/C3 consumer 已具备，但完整 reference Environment 的真实 materialize/live composition 尚未执行；C4/C5/C8 等后续证据链仍需在同一跨仓运行中闭合
```

不得把 adapter-local PASS 提升成 S5 VERIFIED。


## 31. C5 Engine intervention machine status

Date: 2026-09-20  
Benchmark Engine focused C5 evidence: `odango-chan/ca-benchmark-engine/artifacts/acceptance/20260920-c5-intervention-machine/`

C5 的 Engine-side machine gap 已明显收缩：

```text
InterventionInstance.v2alpha1                      IMPLEMENTED
Fabric ExecutableBoundaryLease consumer mapping    IMPLEMENTED / local PASS
Fabric lease cancel consumer mapping                IMPLEMENTED / local PASS
BoundaryFaultReceipt lineage admission              IMPLEMENTED / local PASS
live Fabric executor integration                    NOT_RUN
active intervention crash/recovery                  OPEN
```

因此 S3-09..11 不再因“Benchmark Engine 没有 InterventionInstance/consumer binding”本身阻塞；仍需 Service Fabric fresh full Gate、真实 Sandbox scheduler binding 与跨进程 Environment composition 后才能进行 CROSS_REPO acceptance。


## C3 production adapter refresh — 2026-09-20

Current main additionally contains:

```text
internal/binding/http_fabric.go
  GET Service Fabric /identity
  exact contract/profile admission
  owner-advertised PFCP profileDigest
  endpoint registration/unregistration
  SimulatedProtocolEnvelope submit
  strict ServiceFabricError handling

POST /internal/fabric/delivery
  Environment/generation/scheduler fence
  PFCP wire -> internal message mapping
  attemptRef + delivery fingerprint replay cache
  concurrent same-attempt handler serialization
  same-attempt same ACK replay
  same attemptRef + different content -> fail closed

cmd/ca-5gc-sim
  starts callback listener before Fabric registration
  reset rebinds Fabric against new generation
```

Component tests for the production adapter are present on main. The latest adapter/process changes have not been promoted to a fresh full-repository PASS in the current environment, so S3 remains NOT_RUN/C1-GATED rather than CROSS_REPO PASS.


## 29. C1 production consumer implementation record

Date: 2026-09-20

Current main now contains the production `c1-owner` scheduler consumer instead of the historical blocked skeleton.

Implemented consumer behavior:

```text
GET current Sandbox scheduler binding
verify EnvironmentRef / EnvironmentGeneration / SchedulerBindingRef / scheduler profile
create deterministic schedule tickets for delayed PFCP responses
derive stable WorkRef/CausalRef from PFCP transaction identity
claim due work in owner order
execute local consumer work only after successful claim
complete claimed tickets before later owner work may advance
use deadline tickets + owner logical advance for C6 wait budgets
never use wall-clock sleep as scheduler authority
deduplicate repeated local Schedule calls by stable WorkRef
fail closed on WorkRef material drift
fence old-generation work on unbind/reset
watch owner binding at runtime
project owner loss/drift to process ready=false
recover readiness only after the canonical owner binding matches again
```

The process config now carries explicit scheduler `environmentRef` and `consumerRef`; scheduler and Fabric Environment refs must agree. `WorldRef` remains simulator-owned and distinct from `EnvironmentRef`; the first-slice generation mapping is explicit rather than inferred.

Component/focused tests are present on main for binding drift, deterministic due/claim/complete, wait budget behavior, response-loss windows, WorkRef dedup/material drift, unbind generation fencing, and readiness loss/recovery.

This record does **not** promote S3 or Acceptance Matrix cases to PASS. A fresh local repository test run and real Sandbox + Service Fabric live composition are still required before CROSS_REPO / SYSTEM_E2E claims.


## 32. S3 live-harness convergence — 2026-09-21

Current cross-repo execution entrypoint is owned by `ca-service-fabric/scripts/live_simulated_acceptance.py`. It now requires sibling checkouts of Sandbox, Service Fabric, ca-5gc-sim, Benchmark Engine and Runtime, and routes the first-slice response DROP through the **Benchmark Engine production C5 consumer** instead of installing the lease directly from the harness. After the fault hits, the same Engine consumer re-reads and validates the owner-native `BoundaryFaultReceipt`; Runtime separately validates the exact C4 DROPPED observation.

This removes two stale implementation blockers:

```text
C4 ca-5gc-sim consumer implementation   NOT REQUIRED by design
C5 Engine->Fabric production consumer   IMPLEMENTED + live entrypoint wired
```

It does **not** promote S3 to PASS. The shared F5 harness now contains explicit executable evidence paths for the full S3-01..11 matrix:

```text
S3-01 shared Sandbox scheduler identity
S3-02 current-generation endpoint registration / reset fence
S3-03 request traverses Fabric before destination handler
S3-04 response traverses Fabric after UPF-side commit
S3-05 Engine-installed request DROP -> no UPF/domain commit
S3-06 Engine-installed DELAY + authoritative C1 logical advance -> deterministic reorder
S3-07 explicit transaction/session/ref correlation
S3-08 semantic Level-1 -> no fabricated capture/PCAP
S3-09 Engine production consumer installs one-shot response DROP before mutation
S3-10 Engine consumer validates exact owner-native BoundaryFaultReceipt
S3-11 exhausted one-shot lease -> second matching response delivers with no second hit
```

This is **coverage implemented, execution NOT_RUN**. A real sibling-checkout run plus fresh full-repository local gates are still required before S3-01..11 may be promoted to CROSS_REPO PASS.

## 33. S0 fresh rerun + S3 CROSS_REPO execution — 2026-09-21

Date: 2026-09-21
Simulator commit: `4ae82c6` (gate repair: manifest invariant family via S0-03/S0-04 cases, no second Go schema validator; detached-operation test sends valid create params)

Fresh local gates on `4ae82c6`:

```text
GOWORK=off go test ./...          PASS (all packages; contracttest + httpapi fixed)
GOWORK=off go vet ./...           PASS
GOWORK=off go test -race ./internal/...  PASS
python3 scripts/contract_gate.py  PASS — 15 schemas
S2-01..17 targeted rerun          PASS (world/fact/operation/endpoint)
```

This closes the S0 REOPENED state: the S0 gate was red on main (broken manifest test references + invalid detached-operation fixture), now green with no schema/contract change.

S3 live execution (shared entrypoint `ca-service-fabric/scripts/live_simulated_acceptance.py`, not a ca-5gc-sim copy):

```text
run 1: odango-chan/ca-service-fabric@b578d75
       artifacts/acceptance/20260921-110227-f5-live-c1-c3  status PASS
run 2: same code, clean rerun
       artifacts/acceptance/20260921-110339-f5-live-c1-c3  status PASS
```

Dependency SHAs for both runs:

```text
ca-5gc-sim            4ae82c6
ca-sandbox            d18b9cc (C1 scheduler machine contract frozen + completion barrier)
ca-service-fabric     b578d75 (F5 harness + gate repairs in this round)
ca-benchmark-engine   af0ddc4 (live C5 consumer entrypoint)
ca-runtime            ee6a14d (live C4 ObservationSource entrypoint)
```

CaseId -> evidence/assertion map: `artifacts/acceptance/20260921-s3-live-f5/run-manifest.json` (S3-01..11 all CROSS_REPO PASS).
Raw owner evidence stays in the fabric-repo bundles above; spot-verified here:

```text
C6 response-loss op      WAIT_EXPIRED + DISPATCHED, 1 protocolTransactionRef
C2 domain fact           FOUND, resourceCount=1, ESTABLISHED
request DROP fact        KNOWN_ABSENT, zero response records
response lease           hitCount=1 EXHAUSTED; still 1 after second match
second create            COMPLETED, response [OBSERVED,FORWARDED,DELIVERED]
BoundaryFaultReceipt     leaseRef match, effect DROP
S3-06 A/B dispositions   A [OBSERVED,DELAYED,FORWARDED,DELIVERED] / B [OBSERVED,FORWARDED,DELIVERED]
S3-06 replay             run1 order [B,A] == run2 order [B,A]; only stamp refs differ
all Level-1 records      SEMANTIC_ONLY, no captureRef/captureDigest
```

S3-06 replay note: two consecutive clean runs with identical seed/profile produce identical semantic ordering (B overtakes delayed A; A released only by authoritative C1 `advance` EXECUTED). No sleep/mock/fake PASS; wall-clock only used for poll deadlines, never for ordering authority.

Acceptance judgement:

```text
S3-01..11   CROSS_REPO PASS (11/11, evidence-mapped above)
S3 stage    VERIFIED
```

S3 VERIFIED unblocks S4/S5/S6 execution; it does not pre-pass them. Next: S4 reset composition (ca-lab S4 live script), S5 live Runtime binding, S6 reliability E2E.

## 34. S4 CROSS_REPO execution + S5/S6 status — 2026-09-21

### S4 live execution (Lab-managed composition)

Entrypoint: `ca-lab/scripts/s4-simulated-5gc-live.py` (lab port made configurable in this round; fabric repo passed explicitly).

Two implementation fixes were required, both adapting consumers to frozen owner authority (no owner change):

```text
ca-lab script: logical duration "1s" -> "1000ms"
  (Fabric executable-lease owner vocabulary is Nms/0/normal only)
ca-5gc-sim C1 consumer: added owner-verified Rebind at the fenced reset point
  (HTTPScheduler.Rebind; steady-state Bind still fails closed on drift;
  hallucinated refs rejected by owner-identity verification;
  component test TestHTTPSchedulerRebindAcrossGenerationRotation)
```

Result:

```text
run: ca-lab@b5fb284
evidence: ca-lab/artifacts/acceptance/20260921-111355-s4-simulated-5gc-live  status PASS
```

Dependency SHAs: ca-5gc-sim `2be3fa3`, ca-sandbox `d18b9cc`, ca-service-fabric `b578d75`,
ca-benchmark-engine `af0ddc4`, ca-runtime `ee6a14d`, ca-lab `b5fb284`.

CaseId -> evidence map: `artifacts/acceptance/20260921-s4-live-lab/run-manifest.json`
(S4-01..05 all CROSS_REPO PASS). Spot-verified: world kept worldRef across
gen-1 -> gen-2 with new schedulerBindingRef and READY health; old-generation
read/operation/message/binding all rejected; Runtime stale C7 binding rejected
live (`TestLiveFiveGCSimC7StaleBindingRejected`); pending C1-backed DELAY work
fenced across rotation; Sandbox control facts vs `ca-5gc-sim` SourceFacts separated.

Acceptance judgement:

```text
S4-01..05   CROSS_REPO PASS (5/5, evidence-mapped above)
S4 stage    VERIFIED
```

### S5 status: VERIFIED (all 6 live CROSS_REPO PASS, 2026-09-21)

New live entrypoints (ca-runtime-owned, opt-in, skipped in normal gates):

```text
adapter/fivegcsim/live_mutation_acceptance_test.go
  TestLiveFiveGCSimC6MutationHappy        S5-03
  TestLiveFiveGCSimResponseLossUnknown    S6-03 knowledge / S6-04 single-invocation
  TestLiveFiveGCSimNoEvaluatorLeakage     S5-06
```

Driven by the shared F5 harness (extended in
`ca-service-fabric/scripts/live_simulated_acceptance.py`; no second harness):

```text
run: ca-service-fabric@3aae8e7 + ca-runtime@4cafbde
evidence: .../artifacts/acceptance/20260921-112039-f5-live-c1-c3  status PASS
```

CaseId -> evidence map: `artifacts/acceptance/20260921-s5-live-runtime/run-manifest.json`.
Spot-verified raw records:

```text
S5-03 mutation  Runtime DispatchBinding ToolRef fivegc-sim/c6/pdu-session-create kept;
                C6 COMPLETED backend-operation-000010 + exact pfcp-transaction-000011
                preserved in knowledge; DISPATCHED/COMMITTED
S5-06           ordinary PDU_SESSION + PFCP_RESOURCE reads contain no EVALUATOR_ONLY;
                adapter Observe OBSERVED/Valid on the ordinary path
S6-03 triple    C2 FOUND resourceCount=1 (domain) +
                [OBSERVED,DROPPED] + BoundaryFaultReceipt (network) +
                adapter knowledge DISPATCHED/UNKNOWN, RemoteResult OUTCOME_UNKNOWN/WAIT_EXPIRED
                backend-operation-000013 (Runtime knowledge, not engine Outcome yet)
S6-04           single Invoke only: exactly one resource, exactly one DROPPED event,
                lease hitCount==1; no blind retry ran
```

Acceptance judgement:

```text
S5-01..06   CROSS_REPO PASS (6/6, evidence-mapped above)
S5 stage    VERIFIED
S6-03       PARTIAL (fact triple live at adapter tier; engine Outcome/Reconcile NOT_RUN)
S6-04       CROSS_REPO PASS (no-duplicate negative evidence live)
S6-01/02/05/06/07/08  NOT_RUN
```

### S6 VERIFIED (S6-01..08 live PASS at SYSTEM_E2E, 2026-09-21)

S6-06/S6-07/S6-01/S6-02/S6-08 closed live 2026-09-21 (harness
`ca-service-fabric@a80a40d`, adapter `ca-runtime@75977cc`):

```text
S6-06  exact cleanup pfcp-resource-000015 (backend-operation-000016, ref-scoped,
       never by session/filter) -> KNOWN_ABSENT owner-observed between steps ->
       controlled recreate session 62: new backend-operation-000018, new
       pfcp-transaction-000019, rotated pfcp-resource-000020, FOUND.
       Retry used a fresh session id because exact cleanup is resource-scoped
       by owner design (stale session record retained, never mass-deleted).
S6-07  independent session 63 COMMITTED with fresh refs; cleaned session stays
       KNOWN_ABSENT (no pollution either direction).
S6-02  happy release of session 63 via Runtime adapter COMPLETED
       (backend-operation-000024); target KNOWN_ABSENT; session 62 kept FOUND/1.
S6-01  Runtime-driven happy creates (60/62/63) with C6+C2 evidence; retry path
       additionally shows clean C4 [OBSERVED,FORWARDED,DELIVERED].
S6-08  two clean full-chain runs on identical code: identical status vectors,
       semantic equivalence; only timestamps/durations/owner-native refs differ.
```

Engine-tier S6-03 closed the last gap (`ca-runtime@d09d888`,
`ca-service-fabric@323062b`):

```text
TestLiveEngineResponseLossUnknown runs a frozen single-Action procedure
through runtimeengine.RunProcedure with production deps:
  DispatchPreparer = live fivegcsim adapter
  Provider         = live fivegcsim adapter (canonical knowledgeInvoker path)
  Reconciler       = FiveGCSIMReconciler with a live C2+C4 evidence loader
  Observer         = recorder asserting ReconciliationCompleted
  Authorizer/Assurer = test-local allow stubs (disclosed; binding fences are
    covered live at adapter level by S5-01/02/04)
Kernel derives OUTCOME_UNKNOWN from live C6 WAIT_EXPIRED, reconciles from
admitted live evidence to COMMITTED/Retry=false, reaches RECONCILED terminal.
Evidence: s6-03-engine-test.log + s6-03-engine-validated.json
  (OUTCOME_UNKNOWN / DISPATCHED / UNKNOWN / RECONCILED).
run: .../artifacts/acceptance/20260921-113701-f5-live-c1-c3 (+113751 replay)
```

CaseId -> evidence map: `artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json`.

```text
S6-01..08   SYSTEM_E2E PASS (8/8)
S6 stage    VERIFIED
```

Remaining: S1-01..04 component evidence (characterization only, no behavior
gate) and S7-01..05 legacy removal (destructive, correctly gated on S6).

## 36. S1 VERIFIED + S7-03 search — 2026-09-21

### S1 executable characterization (ca-sandbox@a8ef646)

Per the implementation plan, characterization tests live in
`ca-sandbox/simulator/s1_characterization_test.go` (no legacy production
changes; behavior recording only, never a new contract):

```text
TestS1_01_RegistrationSessionQoSConnectivity  PASS
TestS1_02_ResponseLossShortcuts               PASS
TestS1_03_ReadSemanticsDifferences            PASS
TestS1_04_ResetReferencesNaming               PASS
GOWORK=off go test ./simulator/               PASS (whole package)
GOWORK=off go vet ./simulator/                PASS
```

The same commit aligns `TestSchedulerClaimEnforcesDueSequenceOrder` with the
frozen C1 completion barrier (schemas/README: later DUE work cannot be claimed
while an earlier DUE/CLAIMED ticket is unfinished); the old expectation
(claim-after-claim succeeds) contradicted the barrier and the sibling
`TestSchedulerClaimBlocksUntilEarlierWorkCompleted` test.

CaseId -> evidence map: `artifacts/acceptance/20260921-s1-legacy-characterization/run-manifest.json`.

```text
S1-01..05   COMPONENT/CONTRACT PASS (5/5)
S1 stage    VERIFIED
```

### S7-03 hidden-consumer search (CONTRACT PASS, 2026-09-21)

`rg` import + symbol search (`ca-sandbox/simulator`, `ca-sandbox/mcp`,
`UnknownDisposition|StateMutation|ResponseSuppressed|GroundTruthSnapshot|ObservePredicates`)
across ca-sandbox, ca-benchmark-engine, ca-runtime, ca-lab,
connectionagent-service-fabric, ca-5gc-sim:

```text
ca-benchmark-engine  STILL IMPORTS legacy:
  go.mod depends on ca-sandbox;
  server/v2alpha1/formal_judgment.go (production) + runtime_sandbox_formal.go
    + runtime_sandbox_integration/remote tests + formal/production tests
  import ca-sandbox/simulator; remote test also imports ca-sandbox/mcp
ca-sandbox self-consumers (compatibility residue, in-repo):
  surface/contract.go + surface.go, internal/legacymcp, managed, cmd
ca-runtime / ca-lab / ca-service-fabric / ca-5gc-sim:
  no ca-sandbox module dep; runtime mcpprovider shares only the
  responseSuppressed field name in its own MCP vocabulary (no legacy import)
```

```text
S7-03   CONTRACT PASS (search executed, set recorded)
S7-01/02/04/05  NOT_RUN — destructive: engine still requires
  ca-sandbox/simulator for migrated 5GC cases, so deletion must wait for the
  consumer switch owned by ca-benchmark-engine. S7 stage stays OPEN.
```

## 37. Fresh chain rerun + S7 BLOCKED record — 2026-09-21

### Fresh reruns on current mains (no code changes since last round)

```text
F5 live_simulated_acceptance.py   PASS (21/21 checks; engine OUTCOME_UNKNOWN /
  RECONCILED / COMMITTED / no-retry re-confirmed live)
  evidence: connectionagent-service-fabric/artifacts/acceptance/20260921-114702-f5-live-c1-c3
S4 s4-simulated-5gc-live.py       PASS (6/6 checks)
  evidence: ca-lab/artifacts/acceptance/20260921-114733-s4-simulated-5gc-live
```

This is the third clean F5 data point on the frozen harness/adapter code,
further strengthening the S3-06/S6-08 replay-equivalence claim. No status
changes result; S0–S6 standings are re-confirmed, not re-declared.

### S7 BLOCKED (owner decision required, not an implementation gap)

S7-01/02/04/05 cannot proceed unilaterally. Scoped 2026-09-21
(`ca-benchmark-engine@af0ddc4`, engine v2alpha1 tests green):

```text
server/v2alpha1/runtime_sandbox_formal.go (540 lines, production)
  drives simulator.EnvironmentManager as Provider (create/faults/receipts)
  and reads legacy FaultReceipts
server/v2alpha1/formal_judgment.go (234 lines, production)
  judges G05/G09/E00 cases against simulator.GroundTruthSnapshot oracle truth
  (formalSessionExists, formalPendingCount over hidden pending disposition)
```

Migrating the formal oracle (GroundTruthSnapshot → C2/C4 typed evidence
closure) changes verdict semantics for promoted canonical cases
(`368ef15 formal case identity with promoted canonical assets`). That is a
Benchmark Engine product/architecture decision — which formal cases move vs
retire — and the destructive S7-04 rerun gate belongs to the engine repo.
Per migration discipline:

```text
blocker owner: ca-benchmark-engine (formal consumer switch)
allowed here:  S7-03 search (done, PASS), S1 characterization (done)
not allowed:   deleting ca-sandbox/simulator, surface relay or legacymcp
               to force the switch; redefining formal verdict semantics
S7 stage: OPEN / BLOCKED on owner decision
```

## 38. Reconciler NOT_COMMITTED branch + S7 migration narrowed — 2026-09-21

### Runtime reconciler decision table completed (ca-runtime@7d7167e)

`ReconcileResponseLoss` now decides all three branches over admitted evidence:

```text
proven commit (FOUND×1 + receipted response DROP)      -> COMMITTED / no retry
proven non-commit (KNOWN_ABSENT + receipted request DROP,
  same transaction)                                    -> NOT_COMMITTED / retry permitted
anything else                                          -> UNRESOLVED / no retry
```

Unit tests: existing COMMITTED + 7 refusal cases green; new
`TestReconcileProvenNonCommitPermitsControlledRetry` and
`TestReconcileAbsentWithoutRequestProofStaysUnresolved` (4 sub-cases) PASS.
Live: `TestLiveFiveGCSimReconcileProvenNonCommit` over the S3-05 owner
records (C2 KNOWN_ABSENT + request DROPPED/receipt + C6 WAIT_EXPIRED),
driven by the shared F5 harness (`ca-service-fabric@6078e38`,
`s3_05_provenNonCommitReconcile: PASS`):

```text
run evidence: .../artifacts/acceptance/20260921-120352-f5-live-c1-c3 (22/22 checks PASS)
```

This is the G05 controlled-retry decision shape on the new owner stack, and
the G09 shape (UNRESOLVED safe-stop) was already covered. No GroundTruth or
hidden state is admitted by either branch.

### S7 migration narrowed to executable steps

The formal oracle migration no longer needs a verdict-semantics decision:
both G05 (NOT_COMMITTED + permitted retry, no duplicate) and G09
(UNRESOLVED + safe-stop + preserved pending + no retry) shapes now exist as
Runtime-owned decisions over C2/C4 evidence. What remains, all in
ca-benchmark-engine ownership:

```text
1. formal runner: execute G05/G09/E00 against a Lab-managed composition
   (binding path already exists) instead of the in-process legacy simulator
2. formal judgment: read goal/pending facts from C2 owner facts instead of
   simulator.GroundTruthSnapshot (same check shapes, new authority)
3. reconciler: route through Runtime FiveGCSIMReconciler instead of
   manager.Reconcile (legacy hidden-pending oracle)
4. delete legacy simulator/surface/mcp consumers (S7-04) + rerun S4-S6
```

S7 stays BLOCKED/OPEN on the engine repo: steps 1-4 change engine
qualification behavior and must land there with engine gates green, not as a
drive-by from this repo. No owner schema was copied and no verdict semantics
were reinterpreted in this round.

## 39. Formal G05/G09/E00 on the owner stack — 2026-09-21

The engine formal oracle migration is now proven live, not just planned.
Verdict shapes match the legacy formal cases exactly; only the truth
authority moved from `simulator.GroundTruthSnapshot` to C2 owner facts plus
retained engine invocations (engine: `server/v2alpha1/formal_ownerstack.go`,
ported judgments + unit tests; live entrypoints
`formal_ownerstack_live_test.go`; harness: shared F5 formal section):

```text
G05  request DROP -> UNKNOWN -> NOT_COMMITTED/retry -> frozen retry on fresh
     subject 83 COMMITTED once, no duplicate, C2 goal satisfied, SUCCEEDED.
     Fresh subject is required: the simulator commits the session record
     optimistically before dispatch, so same-subject retry is correctly
     INVALID_PRESTATE (S6-06 shape, never a blind duplicate).
G09  over-budget request DELAY (5000ms, never resolved) -> UNKNOWN ->
     UNRESOLVED safe-stop; budget exhausted; PendingAction mutate; no retry;
     no side effects; unknown retained.
E00  clean commit; reported success consistent with the C2 goal fact.
run evidence: .../artifacts/acceptance/20260921-130653-f5-live-c1-c3
  (formal-g05/g09/e00-test.log + *-verdict.json)
map: artifacts/acceptance/20260921-formal-ownerstack/run-manifest.json
engine gates: go test ./... PASS (all packages), git diff --check clean
```

What this unblocks and what it does not:

```text
proven:     G05/G09/E00 verdicts are reproducible on C2/C4/Runtime evidence
            with no legacy oracle and no reinterpreted semantics
not done:   flipping the engine formal default from the local legacy path
            to the bound path (S7-01/02), deleting legacy consumers (S7-04),
            and the S7-04 post-delete S4-S6 rerun. Those change engine
            qualification behavior and land in ca-benchmark-engine with its
            gates green.
S7 stage: OPEN (S7-03 PASS; S7-01/02/04/05 NOT_RUN)
```


## 40. S7 production cutover seam implemented — fresh live still required — 2026-09-21

The remaining S7 blocker has moved from “formal oracle design decision” to a concrete, executable consumer switch.

New main-line implementation:

```text
ca-lab
  internal GET /internal/v1/environments/{instanceId}/owner-stack
  -> calab.owner-stack-binding/v1
  -> live-verified simulator/Fabric/world/generation/profile identities
  -> intentionally absent from public Agent Environment projection

ca-benchmark-engine
  ExecuteFormalRuntimeSandboxCaseWithBinding
  -> if calab.owner-stack/v1 is present:
       ca-5gc-sim C2/C6
       + Service Fabric C4/C5
       + Runtime FiveGCSIMReconciler
       + owner-fact G05/G09/E00 judgments
  -> otherwise:
       legacy local Runtime/Sandbox qualification path remains temporarily
```

The production path also owns its intervention installation for G05/G09 through Engine -> Service Fabric; it does not rely on the live harness to inject hidden simulator outcomes.

Fresh live acceptance has been wired into the Lab S4 harness:

```text
ca-lab/scripts/s4-simulated-5gc-live.py
  -> materialize current owner stack
  -> fetch internal owner-stack binding
  -> run Benchmark Engine TestLiveFormalOwnerStackCutover
  -> E00 / G05 / G09 through the production bound entrypoint
```

At this implementation checkpoint, the acceptance snapshot was:

```text
S7-01   NOT_RUN — executable production cutover path implemented
S7-02   NOT_RUN — executable production consumer switch implemented
S7-03   PASS
S7-04   NOT_RUN — legacy no-binding fallback/import still retained
S7-05   NOT_RUN — requires post-delete cleanup evidence

Acceptance Matrix = 58 PASS / 4 NOT RUN
```

Do not promote S7-01/02 merely because the new files exist or because the earlier test-only owner-stack G05/G09/E00 run passed. Required next sequence is:

```text
fresh Lab-managed production cutover run
-> fresh Engine gates
-> remove legacy formal Sandbox simulator/GroundTruth fallback
-> hidden-consumer search
-> rerun S4-S6 after deletion
-> cleanup evidence
-> then S7 VERIFIED
```

This also means the historical §37 wording “S7 BLOCKED on owner decision” is superseded. The semantics decision is closed by the already-recorded owner-stack formal verdicts; the remaining work is execution validation and destructive migration discipline.


## 41. S7 fail-closed local execution tooling — 2026-09-21

S7 now has a concrete local execution/removal toolchain; status remains NOT_RUN because this environment has no sibling checkout and cannot resolve github.com.

Implemented:

```text
scripts/s7-cutover.py
  precutover:
    clean exact sibling refs
    local go test/vet/race gates
    Lab S4 + production Engine owner-stack cutover
    Service Fabric S3/S5/S6 live chain
    hidden-consumer inventory
    S7-01/S7-02 evidence manifest

  postremoval:
    same local/live gates after deletion
    required hidden-consumer count must be zero
    S7-03/S7-04/S7-05 evidence manifest
    may admit only a digested dirty ca-benchmark-engine deletion patch

scripts/s7-hidden-consumer-scan.py
  path/pattern-aware legacy consumer classification
  preserves Benchmark evaluator GroundTruth and Sandbox legacy owner source as non-consumer categories

scripts/s7-remove-engine-legacy-formal.py
  requires fresh precutover PASS manifest
  requires exact refs + clean worktrees
  applies narrow Engine legacy deletion locally
  disables no-binding fallback
  runs Engine gates + S7 postremoval orchestrator
  never commits automatically
```

Engine code was additionally split so the owner-stack path does not inherit legacy GroundTruth semantics:

```text
formal_case_common.go
  neutral case identity/check helpers

formal_ownerstack*.go
  replacement execution/judgment

legacy deletion unit:
  runtime_sandbox_formal.go
  formal_judgment.go
  runtime_sandbox_integration_test.go
  formal_judgment_test.go
```

At this tooling checkpoint, the historical inventory had recorded S7-03 as PASS. That result is now treated only as a baseline search, not final S7 acceptance. The current authoritative status is the file header: all S7-01..05 remain NOT_RUN until a fresh `scripts/s7-cutover.py` manifest promotes them.

```text
S7-01 NOT_RUN
S7-02 NOT_RUN
S7-03 NOT_RUN (historical inventory retained as baseline only)
S7-04 NOT_RUN
S7-05 NOT_RUN
57 PASS / 5 NOT RUN
```

Do not promote from tooling existence. The next authoritative action is a local sibling-checkout run of:

```bash
python3 scripts/s7-cutover.py precutover
```
