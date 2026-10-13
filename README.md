# env-5gc-sim

`env-5gc-sim` 是 ConnectionAgent 的 deterministic 5GC reference simulator 仓库。

它将原先内嵌在 `ca-sandbox` 中的 5GC source state / reference behavior 独立出来，并以 Open5GS 的真实 5GC 状态与生命周期语义为重要参考，为后续 modified Open5GS `real_nf` 集成建立可对照的 semantic baseline。

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7：owner-local core、真实 C1/C3/C4/C5/C7 跨仓链、Lab composition/reset、Runtime mutation/Observation、response-loss→OUTCOME_UNKNOWN→Reconcile→recovery/replay 与 legacy cutover 均已有 committed acceptance evidence，62/62 cases PASS。C8 N4/PFCP typed-evidence first slice 也已完成真实 owner stack retained/offline qualification。#4 已确认现有 SUPI-anchored C2 identity anchors 足够，并移除重复 alias→IMSI directory；用户可见 identity mapping authority 仅属于 `ca-provider-common`。broader 5GC 与 real_nf/Open5GS parity 仍按后续 scope 推进。

## 快速启动：PFCP/UDP reference process

`serve` 使用严格的 process config，在同一进程内启动 deterministic scheduler、Provider/Control HTTP listeners 与独立 SMF/UPF PFCP UDP sockets。拓扑需要时，Service Fabric 可在配置的 SMF peer 与 UPF socket 之间进行网络级转发；它不是 simulator 内的 callback 或 in-process endpoint。

```bash
go run ./cmd/env-5gc-sim serve \
  --config configs/examples/local-topology-v1.yaml
```

示例的 Provider/Control 分别监听 `127.0.0.1:8787` 与 `127.0.0.1:8788`，以本机 UDP sockets 演示 SMF→UPF PFCP 请求/响应；它不会生成 Fabric Network Observation。

启动后可先确认 readiness：

```bash
curl http://127.0.0.1:8788/management/v1/readyz
```

配置示例只用于本地启动，不是第二份 machine-contract authority；字段定义以 [`FiveGCSimProcessConfig.v3`](schemas/v1alpha1/fivegc-sim-process-config.schema.yaml) 和 [process/binding design](docs/design/process-and-bindings.md) 为准。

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

C2/C6/process canonical machine schema 与 owner HTTP OpenAPI 入口：[`schemas/README.md`](schemas/README.md)。

Provider routes and their OpenAPI are served at `http://127.0.0.1:8787`; Control lifecycle routes and their OpenAPI are served at `http://127.0.0.1:8788`. Root `/identity` and `/healthz` aliases are absent. Managed Node process identity is available at `/management/v1/identity`; user-visible subject identity resolution remains owned by `ca-provider-common`.

零背景实施入口：[`docs/migration/implementation-plan.md`](docs/migration/implementation-plan.md)；版本兼容规则：[`docs/design/versioning-and-compatibility.md`](docs/design/versioning-and-compatibility.md)；S0 详细设计：[`docs/design/contract-gate.md`](docs/design/contract-gate.md)；S2 详细设计：[`docs/design/owner-local-core.md`](docs/design/owner-local-core.md)；进程与绑定：[`docs/design/process-and-bindings.md`](docs/design/process-and-bindings.md)；S3～S5：[`docs/design/cross-repo-integration.md`](docs/design/cross-repo-integration.md)；S6：[`docs/design/reliability-e2e.md`](docs/design/reliability-e2e.md)；S7：[`docs/design/legacy-removal.md`](docs/design/legacy-removal.md)；行为验收入口：[`docs/migration/phase-acceptance.md`](docs/migration/phase-acceptance.md)；跨仓阻塞以 [`docs/migration/machine-contract-ledger.md`](docs/migration/machine-contract-ledger.md) 为准。

## 最短心智模型

```text
env-5gc-sim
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
                              ├─> env-5gc-sim fact/read seam
Runtime ObservationSource ────┘
```

### Network Observation

```text
env-5gc-sim simulated endpoint
  -> PFCP over UDP to configured semantic UPF peer
  -> optional transparent Service Fabric topology mediation
  -> Fabric-owned Network Observation, when its owner path records one
```

所以：

```text
env-5gc-sim owns 5GC domain facts.
env-5gc-sim does NOT own Network Observation.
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
