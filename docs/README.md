# env-5gc-sim 文档入口

`env-5gc-sim` 是 deterministic reference 5GC simulator owner。本文只负责阅读顺序与文档地图；domain model、state machine、Open5GS mapping、contract gate、跨仓集成与验收规则只在对应 canonical 文档维护。

当前状态见 [WORK.md](WORK.md)，完整治理与 Canonical Source Map 见 [DOCUMENTATION.md](DOCUMENTATION.md)。对外公开文档来源由 [public-docs.yaml](public-docs.yaml) 显式声明。

组件发布 gate、Linux/Windows asset 和下载后 smoke 见 [release.md](release.md)。

## 1. 第一次进入仓库

1. [WORK.md](WORK.md) — 当前状态。
2. [README.md](README.md) — canonical source map。
3. [DOCUMENTATION.md](DOCUMENTATION.md) — 文档治理与 ownership。
4. [TRACEABILITY.md](TRACEABILITY.md) — contract 到代码、测试和证据的索引。
5. 按变更选择下方对应架构、设计或验收文档；Open5GS 状态变更先读 [design/open5gs-alignment.md](design/open5gs-alignment.md)。

## 2. Core design

- [design/capabilities.md](design/capabilities.md) — C6 operation semantics。
- [design/console-observability.md](design/console-observability.md) — stable one-line console event format and honest protocol logging boundary.
- [design/simulated-ue-identity-anchors.md](design/simulated-ue-identity-anchors.md) — simulated UE identity anchors / Common Provider boundary (#4)。
- [design/observations.md](design/observations.md) — C2 domain fact/read semantics。
- [design/network-observation-and-service-fabric.md](design/network-observation-and-service-fabric.md) — simulated protocol / Service Fabric boundary。
- [design/mock-amf-sbi-peer.md](design/mock-amf-sbi-peer.md) — Accepted v0.5: independent HTTP/2 Mock AMF test peer for real OpenAMSM/NW-Agent/CA Agent E2E (#66), with the conformance record and AMF acceptance matrix in §16.
- [design/mock-amf-lifecycle-codec-migration.md](design/mock-amf-lifecycle-codec-migration.md) — pinned unified lifecycle Codec dependency, full lifecycle coverage matrix and qualification boundaries for the Mock AMF (#92).
- [design/versioning-and-compatibility.md](design/versioning-and-compatibility.md) — schema/profile/version compatibility。
- [design/contract-gate.md](design/contract-gate.md) — S0 Contract Gate。
- [design/owner-local-core.md](design/owner-local-core.md) — S2 owner-local production core。
- [design/process-and-bindings.md](design/process-and-bindings.md) — process/config/readiness/C2-C6 HTTP/external binding seam。
- [design/cross-repo-integration.md](design/cross-repo-integration.md) — S3～S5 owner integration。
- [design/reliability-e2e.md](design/reliability-e2e.md) — S6 reliability E2E。
- [design/legacy-removal.md](design/legacy-removal.md) — S7 destructive removal gate。

## 3. Decisions

- [decisions/ADR-0001-extract-5gc-reference-simulator.md](decisions/ADR-0001-extract-5gc-reference-simulator.md)
- [decisions/ADR-0002-fact-owner-direct-observation.md](decisions/ADR-0002-fact-owner-direct-observation.md)
- [decisions/ADR-0003-network-observation-via-service-fabric.md](decisions/ADR-0003-network-observation-via-service-fabric.md)
- [decisions/ADR-0004-one-process-one-world.md](decisions/ADR-0004-one-process-one-world.md)
- [decisions/ADR-0005-http-json-owner-api.md](decisions/ADR-0005-http-json-owner-api.md)

## 4. Migration / acceptance

- [migration/implementation-plan.md](migration/implementation-plan.md) — retired historical first-slice plan。
- [migration/machine-contract-ledger.md](migration/machine-contract-ledger.md) — retired first-slice dependency snapshot; resolve live readiness from each owner.
- [migration/phase-acceptance.md](migration/phase-acceptance.md) — numbered behavior acceptance。
- [migration/acceptance-evidence.md](migration/acceptance-evidence.md) — evidence manifest / negative evidence / cleanup。
- [migration/sandbox-simulator-extraction.md](migration/sandbox-simulator-extraction.md) — retired completed extraction plan.
- [migration/legacy-characterization.md](migration/legacy-characterization.md) — historical S1 inventory.

## 5. Authority shortcuts

```text
env-5gc-sim          = simulated 5GC domain fact / NF behavior
env-fabric   = Network Observation / protocol-boundary enforcement
ca-sandbox          = Environment / deterministic scheduler / control facts
ca-lab              = process/resource lifecycle
ca-runtime          = Capability / ProviderBinding / Outcome / Reconcile
ca-benchmarks       = Case / GroundTruth / FaultProfile authoring
ca-benchmark-engine = intervention orchestration / Oracle / Validity / Verdict
env-5gc-real      = real 5GC read-only fact-source adapter
```

因此 `ToolResult != Predicate verdict`、`Network Observation != 5GC business state`、`Runtime OUTCOME_UNKNOWN != simulator truth unknown`。

## 6. 修改规则

- 一个主题只维护一份 canonical source；README 只导航。
- Open5GS implementation detail 不自动成为 simulator public contract。
- schema/OpenAPI 已存在后，field/wire/route binding 以 machine contract 为准。
- 实施阶段按 ledger readiness 推进；依赖 BLOCKED 时不得发明 owner wire contract 或用 mock 冒充跨仓 PASS。
- WORK 只保存 current snapshot，不追加历史流水。
- legacy 删除必须先完成 consumer switch、acceptance 与 removal gate。
- 不创建 `v2/final/latest/new` 平行正文。

## 7. 公共文档导出

- [public-docs.yaml](public-docs.yaml) — 声明 CA Docs 可以读取哪些 OpenAPI / JSON Schema / implementation summary，以及允许发布哪些派生内容。
- 该 manifest 不改变本仓 machine contract authority；Schema / OpenAPI 仍以 `schemas/v1alpha1/` 为准。
- `scripts/contract_gate.py` 会检查 manifest 路径、角色、publish 白名单以及公开 Schema 的本地 `$ref` 闭包。

## 8. 本地检查

默认本地运行：

```bash
go test ./...
go vet ./...
```

并按阶段追加 race / targeted / contract / layout tests。没有真实执行证据时保持 `NOT_RUN / BLOCKED / ENVIRONMENT_BLOCKED`。


## Implementation traceability

- [TRACEABILITY.md](TRACEABILITY.md) — 从 WORK 的 M*/C*/S* scope 直达 simulator code/schema、case 与 run manifest/raw evidence。


## Implementation traceability

- [`TRACEABILITY.md`](TRACEABILITY.md) — 从 WORK scope 定位 canonical contract、production code、tests、acceptance case 与 durable evidence；不承担 live status authority。
