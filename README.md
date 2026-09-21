# ca-5gc-sim

`ca-5gc-sim` 是 ConnectionAgent 的 deterministic 5GC reference simulator 仓库。

它将原先内嵌在 `ca-sandbox` 中的 5GC source state / reference behavior 独立出来，并以 Open5GS 的真实 5GC 状态与生命周期语义为重要参考，为后续 modified Open5GS `real_nf` 集成建立可对照的 semantic baseline。

首个 N4/PFCP vertical slice 已进入实装阶段：S0 Contract Gate 与 S2 Owner-local Core 已完成本地验收，正式 process/C2-C6 HTTP、C1 Sandbox scheduler consumer 与 C3 Service Fabric consumer 已落到 `main`；当前重点是 fresh full-repository Gate 与 S3 真实跨仓 composition。legacy cutover 尚未执行，broader 5GC 与 real_nf/Open5GS parity 仍按后续 scope 推进。

## 文档入口

开发或评审前：

1. [`docs/WORK.md`](docs/WORK.md) — 当前真实进度、已冻结事项和 blocker；
2. [`docs/README.md`](docs/README.md) — 固定阅读顺序和 canonical source map；
3. [`docs/DOCUMENTATION.md`](docs/DOCUMENTATION.md) — 文档治理；
4. [`AGENTS.md`](AGENTS.md) — 实施与维护规则。

跨仓完整 reference-simulation 流程位于：

```text
odango-chan/connectionagent/docs/simulation-end-to-end.md
```

本仓只维护 simulator 自己拥有的局部 contract，不复制第二份跨仓总流程。

## 当前状态

```text
Documentation governance              ACCEPTED
Simulator extraction decision         ACCEPTED
Fact-owner direct Observation ADR     ACCEPTED
Network Observation via Fabric ADR    ACCEPTED
One-process-one-world ADR              ACCEPTED
HTTP/JSON owner API ADR                ACCEPTED
Repository boundary design            ACCEPTED
5GC domain/state model                ACCEPTED / first-slice baseline; broader scope open
Open5GS semantic alignment            ACCEPTED / source-reviewed first-slice baseline
C2 world / typed fact-read           IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
C6 operation                         IMPLEMENTED FIRST-SLICE / S2 COMPONENT PASS
Simulated Network/Fabric design       C3 PRODUCTION HTTP ADAPTER IMPLEMENTED / LIVE COMPOSITION PENDING
Sandbox simulator migration design    ACCEPTED / legacy source characterized / cutover not executed
Implementation plan                   ACCEPTED / S0+S2 EXECUTED / S1 PARTIAL / S3-S7 OPEN
S0 Contract Gate                      REOPENED / post-process+C3 fresh rerun pending
S2 Owner-local Core                   PASS / S2-01..17 / COMPONENT / LOCAL VERIFIED
Versioning/compatibility design       ACCEPTED
Process/bindings                      IMPLEMENTED LOCAL / C1+C3 OWNER ADAPTERS WIRED / FRESH FULL-REPO RERUN PENDING
S3-S5 integration design              ACCEPTED / S3 LIVE EXECUTION PENDING
S6 reliability E2E design             ACCEPTED / execution owner-chain gated
S7 legacy removal design              ACCEPTED / destructive execution gated
Acceptance matrix                     ACCEPTED / 62 cases / 22 PASS / 40 NOT RUN
Machine-contract dependency ledger    ACCEPTED / live blocker view
First-slice design documentation      CLOSED
Implementation                        STARTED / S0+S2 COMPLETE / PROCESS PREPARATION IMPLEMENTED
```

具体状态以 [`docs/WORK.md`](docs/WORK.md) 为准。

C2/C6/process canonical machine schema 与 owner HTTP OpenAPI 入口：[`schemas/README.md`](schemas/README.md)。

零背景实施入口：[`docs/migration/implementation-plan.md`](docs/migration/implementation-plan.md)；版本兼容规则：[`docs/design/versioning-and-compatibility.md`](docs/design/versioning-and-compatibility.md)；S0 详细设计：[`docs/design/contract-gate.md`](docs/design/contract-gate.md)；S2 详细设计：[`docs/design/owner-local-core.md`](docs/design/owner-local-core.md)；进程与绑定：[`docs/design/process-and-bindings.md`](docs/design/process-and-bindings.md)；S3～S5：[`docs/design/cross-repo-integration.md`](docs/design/cross-repo-integration.md)；S6：[`docs/design/reliability-e2e.md`](docs/design/reliability-e2e.md)；S7：[`docs/design/legacy-removal.md`](docs/design/legacy-removal.md)；行为验收入口：[`docs/migration/phase-acceptance.md`](docs/migration/phase-acceptance.md)；跨仓阻塞以 [`docs/migration/machine-contract-ledger.md`](docs/migration/machine-contract-ledger.md) 为准。

## 最短心智模型

```text
ca-5gc-sim
  = simulated 5GC domain state / fact owner
  = deterministic AMF/SMF/UPF-like reference behavior
  = simulated protocol message/envelope source

ca-service-fabric
  = Network Observation owner
  = protocol-boundary mediation / network-fault enforcement
  = SIMULATED + REAL_INLINE acquisition

ca-sandbox
  = reference-simulation Environment generation
  = deterministic scheduler / clock semantic owner
  = Sandbox-owned Environment / control Source Facts

ca-lab
  = Environment process / resource materialization

ca-benchmarks
  = Benchmark Case / GroundTruth / FaultProfile authoring

ca-benchmark-engine
  = Intervention orchestration
  = Oracle / Validity / Verdict

ca-runtime
  = Provider/read/ObservationSource bindings
  = Evidence / Assurance / Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing MCP

ca-provider-5gc
  = real 5GC operation + fact-source adapter -> modified Open5GS
```

### 5GC domain fact

```text
Runtime read-only Capability ─┐
                              ├─> ca-5gc-sim fact/read seam
Runtime ObservationSource ────┘
```

### Network Observation

```text
ca-5gc-sim simulated endpoint
  -> semantic/encoded protocol envelope
  -> ca-service-fabric SIMULATED
  -> FabricEvent / Network Observation
```

所以：

```text
ca-5gc-sim owns 5GC domain facts.
ca-5gc-sim does NOT own Network Observation.
```

## 关键可靠性语义

PFCP response-loss 必须自然表达为：

```text
SMF-sim -> Request -> Fabric -> UPF-sim
UPF-sim commits PFCP resource
UPF-sim -> Response -> Fabric --DROP-->
Runtime -> OUTCOME_UNKNOWN
Runtime -> domain fact + Network Evidence -> reconcile
```

不再把 `commit + suppress response` 做成 simulator mutation shortcut。

目标是 simulator 与 modified Open5GS **语义可对照**，而不是复制 Open5GS 内部 C struct、协议栈或实现结构。
