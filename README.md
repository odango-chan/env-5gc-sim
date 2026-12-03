# env-5gc-sim

`env-5gc-sim` 是 ConnectionAgent 的 deterministic 5GC reference simulator 仓库。

它将原先内嵌在 `ca-sandbox` 中的 5GC source state / reference behavior 独立出来，并以未修改的 Open5GS 作为语义参考。`env-5gc-sim` 现定位为 **stable deterministic reference backend / maintenance mode**，用于可重复的 Runtime 回归、故障注入和语义对照；它不是主要真实 5GC 产品验证路径。新增真实 5GC 集成与事实读取默认走 `env-open5gs` + `env-5gc-real`，需要确定性复现时再扩展 simulator。

首个 N4/PFCP reference-simulation reliability slice 已完成 S0～S7：owner-local core、真实 C1/C3/C4/C5/C7 跨仓链、Lab composition/reset、Runtime mutation/Observation、response-loss→OUTCOME_UNKNOWN→Reconcile→recovery/replay 与 legacy cutover 均已有 committed acceptance evidence，62/62 cases PASS。C8 N4/PFCP typed-evidence first slice 也已完成真实 owner stack retained/offline qualification。#4 已确认现有 SUPI-anchored C2 identity anchors 足够，并移除重复 alias→IMSI directory；用户可见 identity mapping authority 仅属于 `tool-common`。broader 5GC 与 real_nf/Open5GS parity 仍按后续 scope 推进。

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

## Mock AMF test peer

`mock-amf` 是独立进程的 HTTP/2 SBI 测试对端，不属于 `serve`，不接触 WorldStore/C2/C6，也不代表生产 AMF。

> **Codec ownership reset (2026-12-03):** main still contains the historical handwritten NAS package and local N2 Transfer codec, but neither is an active target. Mock AMF will migrate to the single Free5GC-backed Go facade in ca-client-tools/protocol/codec, covering the full PDU Session Create / Modify / Release lifecycle. See docs/WORK.md and env-5gc-sim#92. Do not add new local NAS/N2 codec paths.

```powershell
go build -o mock-amf.exe ./cmd/mock-amf
.\mock-amf.exe --help
.\mock-amf.exe run --config configs/examples/mock-amf-establish.yaml --json
```

场景输入使用语义 NAS/5GSM 和 run-scoped RAN N3 地址/TEID；Create/Update/Release、Namf N1N2 接收、两种路由 profile、reset/tombstone 与事件账本见 [Mock AMF design](docs/design/mock-amf-sbi-peer.md)。当前 D3/D4 真实 E2E 状态以 [`docs/WORK.md`](docs/WORK.md) 为准，不能把 Mock AMF 本地 PASS 当作真实 SMF/MAS 成功。


## 文档入口

组件版本发布与 asset 验证流程见 [`docs/release.md`](docs/release.md)。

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

首个 N4/PFCP reference-simulation slice 的 S0–S7 验收已完成。当前变更、owner gate 与跨仓验收状态以 [`docs/WORK.md`](docs/WORK.md) 为准；实现追溯从 [`docs/TRACEABILITY.md`](docs/TRACEABILITY.md) 进入。契约以 [`schemas/README.md`](schemas/README.md) 及其 schema/OpenAPI 为准。

Provider 和 Control 分别监听 `127.0.0.1:8787` 与 `127.0.0.1:8788`。Managed Node identity 位于 `/management/v1/identity`；用户可见 subject identity 由 `tool-common` 解析。

开发入口：[文档地图](docs/README.md)、[治理规则](docs/DOCUMENTATION.md)、[进程与绑定设计](docs/design/process-and-bindings.md)、[验收矩阵](docs/migration/phase-acceptance.md)。

## 最短心智模型

```text
env-5gc-sim
  = simulated 5GC domain state / fact owner
  = deterministic AMF/SMF/UPF-like reference behavior
  = simulated protocol message/envelope source

env-fabric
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

env-5gc-real
  = real 5GC integration / read-only fact realization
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

目标是 simulator 与 unmodified Open5GS **语义可对照**，而不是复制 Open5GS 内部 C struct、协议栈或实现结构。
