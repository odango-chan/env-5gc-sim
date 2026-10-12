# ca-5gc-sim

`ca-5gc-sim` 是 ConnectionAgent 的 deterministic 5GC reference simulator 仓库。

它将原先内嵌在 `ca-sandbox` 中的 5GC source state / reference behavior 独立出来，并以 Open5GS 的真实 5GC 状态与生命周期语义为重要参考，为后续 modified Open5GS `real_nf` 集成建立可对照的 semantic baseline。

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7：owner-local core、真实 C1/C3/C4/C5/C7 跨仓链、Lab composition/reset、Runtime mutation/Observation、response-loss→OUTCOME_UNKNOWN→Reconcile→recovery/replay 与 legacy cutover 均已有 committed acceptance evidence，62/62 cases PASS。C8 N4/PFCP typed-evidence first slice 也已完成真实 owner stack retained/offline qualification。#4 已确认现有 SUPI-anchored C2 identity anchors 足够，并移除重复 alias→IMSI directory；用户可见 identity mapping authority 仅属于 `ca-provider-common`。broader 5GC 与 real_nf/Open5GS parity 仍按后续 scope 推进。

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
Simulated Network/Fabric design       IMPLEMENTED / S3 CROSS_REPO VERIFIED
Sandbox simulator migration           S1 VERIFIED / S7 LEGACY REMOVAL VERIFIED
Implementation plan                   S0～S7 EXECUTED / VERIFIED
S0 Contract Gate                      PASS / FRESH FULL-REPO
S1 Legacy Characterization            PASS / S1-01..05
S2 Owner-local Core                   PASS / S2-01..17 / COMPONENT
S3 Fabric Lane                        PASS / S3-01..11 / CROSS_REPO
S4 Sandbox Composition                PASS / S4-01..05 / CROSS_REPO
S5 Runtime Integration                PASS / S5-01..06 / CROSS_REPO
S6 Reliability E2E                    PASS / S6-01..08 / SYSTEM_E2E
S7 Legacy Removal                     PASS / S7-01..05 / VERIFIED
Acceptance matrix                     62 cases / 62 PASS
Machine-contract dependency ledger    ACCEPTED / S0～S7 closure recorded
First-slice reliability execution     VERIFIED THROUGH S7
Implementation                        FIRST-SLICE CLOSED / no active implementation blocker
```

具体状态以 [`docs/WORK.md`](docs/WORK.md) 为准。

### Local topology v1 quick start (Issue #26 / P2.5)

`ca-5gc-sim` 只有一种正常启动方式：`serve`。唯一 runtime 配置是
[`examples/local-topology-v1.json`](examples/local-topology-v1.json)，kind 为
`FiveGCSimProcessConfig`；其中只声明 `process`、`world` 和 `n4`。

```text
owner HTTP   10.30.20.1:8080
SMF N4 local 10.30.20.4:8805
SMF N4 peer  10.30.20.7:8805  (UPF address; never a Fabric management address)
UPF N4 local 10.30.20.7:8805
```

在已配置这些本机地址的拓扑中，从仓库根目录执行：

```bash
GOWORK=off go run ./cmd/ca-5gc-sim check-config --config examples/local-topology-v1.json
GOWORK=off go run ./cmd/ca-5gc-sim serve --config examples/local-topology-v1.json --log-level info
```

进程使用的地址为 owner HTTP `10.30.20.1:8080`、SMF N4 `10.30.20.4:8805`、SMF peer/UPF N4 `10.30.20.7:8805`。启动无需先启动 Service Fabric、Sandbox 或 Lab。`READY` 表示配置有效、World 与 operation service 已初始化、owner HTTP listener 和 SMF/UPF PFCP UDP sockets 已绑定。它不证明 N4 network path 已验证，也不证明流量透明经过 Fabric；P3 才会验证 Fabric interception。无响应时 operation 按配置期限返回 `WAIT_EXPIRED`，不会重试或切换进程内 transport。`/healthz` 只报告 simulator 自己拥有的本地 readiness。

P2 的 PDU Session Establishment/Deletion 使用标准 PFCP/UDP。协议 pending correlation 与超时在 simulator 本地维护；Service Fabric 的网络观测和 fault authority 不在本仓。

C2/C6/process canonical machine schema 与 owner HTTP OpenAPI 入口：[`schemas/README.md`](schemas/README.md)。

### API 名称说明：`GET /identity` 不是 UE 身份查询

`GET /identity` 是 **ca-5gc-sim 进程 / 服务握手接口**：用于说明当前模拟器实例、World 以及它支持的 owner contracts。可以把它理解为“这个模拟器进程是谁、能提供什么”。

它**不负责**把 `UE-A`、`UE-B`、姓名或别名解析成 SUPI/IMSI。用户可见 subject identity 的权威归 `ca-provider-common`：

```text
UE-B
  -> ca-provider-common
  -> POST /v1/subject-identities/lookup
  -> subjectRef + identities["5gc.supi"]
  -> ca-5gc-sim fact / operation
```

因此两个仓都可以有 `GET /identity` 作为 owner-process handshake，但真正的 subject/alias lookup 只在 `ca-provider-common`。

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
