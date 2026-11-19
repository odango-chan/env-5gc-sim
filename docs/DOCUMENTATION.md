# env-5gc-sim 文档规范与唯一正文

Status: Accepted  
Version: v1.4  
Date: 2026-11-19

## 1. 目的

本文定义 `env-5gc-sim` 的文档治理、目录职责、唯一正文、状态、跨仓引用和清理规则。

目标：

```text
一个主题只有一份 canonical 正文
设计状态与实现状态分离
跨仓 authority 只引用、不复制
Git history 取代 v2/final/latest 平行文档
```

本规范参考 `ca-lab`、`ca-console`、`ca-mcp`，但按本仓当前阶段保持轻量。

## 2. 目录职责

```text
README.md
  = 仓库薄入口

docs/README.md
  = 阅读顺序 / canonical source map

docs/DOCUMENTATION.md
  = 文档治理唯一正文

docs/WORK.md
  = 当前真实状态 / readiness / blocker / next step

docs/public-docs.yaml
  = 本仓对 CA Docs 的公开文档来源与 publish 白名单；不改变 machine contract authority

docs/architecture/
  = 稳定 ownership / authority / domain high-level relationship

docs/design/
  = 本仓具体语义与实现 contract

docs/decisions/
  = ADR

docs/migration/
  = 从 legacy 到 target 的迁移路径、实施计划、machine-contract ledger、行为验收、证据规范、兼容与删除 Gate

schemas/
  = 本仓 owning 的 canonical JSON Schema / OpenAPI / contract fixtures；payload shape 与 HTTP route/status/body binding authority

docs/work/<workstream>/
  = 仅在跨多个 PR/Agent 且确需长期协作时使用的过程工作；结束后提炼并删除
```

不创建空目录占位。

## 2.1 Public docs export

`docs/public-docs.yaml` 只声明本仓**明确允许** CA Docs 读取和公开派生的信息。

规则：

- OpenAPI / JSON Schema 本身仍由 `schemas/v1alpha1/` owning；
- manifest 必须逐个声明 source path、role 与 `publish` 白名单；
- `implementation-check` 只允许发布实现摘要，不允许复制 private 源码正文；
- 字段级公开文档引用的本地 Schema 必须完整出现在 manifest 中，不能由 consumer 沿 `$ref` 自行扩大公开范围；
- manifest 由 `scripts/contract_gate.py` 做 owner-local 校验；
- CA Docs 可以消费派生结果，但不得成为第二份契约 authority。

## 3. 唯一正文

README 只导航，不写第二套架构。

遇到冲突：

1. 找本仓 canonical human contract；
2. 找真正 owner 的 machine contract；
3. 看 `WORK.md` 判断当前实现状态；
4. 实现证明设计不可行时先修 canonical/ADR，再改代码；
5. 未解决前不得自行挑一份“看起来更新”的文档实施。

## 4. 文档状态

正式 architecture/design/ADR/migration 使用：

```text
Status: Draft | Proposed | Accepted | Deprecated
Version: vX.Y
Date: YYYY-MM-DD
```

```text
Draft       = 不可作为实施基线
Proposed    = 可评审，未冻结
Accepted    = 当前 human design/decision baseline
Deprecated  = 不用于新实现
```

始终：

```text
Accepted design
!= machine contract ready
!= implementation complete
!= integration verified
```

实际完成度只看 `WORK.md`。

## 5. Architecture 与 Design

### architecture/

只记录长期稳定的：

```text
component role
repository boundary
ownership / authority
trust boundary
5GC domain high-level relationships
cross-repo dependency direction
prohibited responsibility
```

### design/

记录本仓拥有的具体语义，例如：

```text
UE / registration / session state model
state transition semantics
simulation operation semantics
stable fact/read semantics
simulated protocol-message producer contract
Open5GS semantic mapping
Service Fabric integration boundary
```

Service Fabric 的 `FabricEvent`/Network Observation machine schema 仍由 Service Fabric owner 冻结，本仓只引用。

## 6. Open5GS 原则

```text
Open5GS implementation detail
!= env-5gc-sim stable domain contract
```

文档必须说明哪些语义参考 Open5GS、哪些是 CA reference abstraction、哪些只是 implementation detail。

引用上游行为时记录可定位 revision/ref；升级时重新评审 mapping。

## 7. Cross-repo ownership

```text
env-5gc-sim
  = simulated 5GC domain state / NF behavior / domain fact source

env-fabric
  = Network Observation / protocol-boundary mediation / network-fault enforcement

ca-sandbox
  = Environment generation / deterministic scheduler / Sandbox-owned Environment/control facts

ca-lab
  = process / resource materialization

ca-benchmarks
  = Benchmark Case / GroundTruth / FaultProfile authoring

ca-benchmark-engine
  = Intervention orchestration / Oracle / Validity / Verdict

ca-runtime
  = Capability / ProviderBinding / ObservationSource / Evidence /
    Assurance / Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing MCP

env-5gc-real
  = real 5GC operation/fact adapter

connectionagent
  = cross-repo semantic architecture authority
```

跨仓完整 simulation flow 见：

```text
odango-chan/connectionagent/docs/simulation-end-to-end.md
```

## 8. 三类事实 authority

### 8.1 5GC domain fact

```text
simulation -> env-5gc-sim
real_nf    -> real 5GC owner through env-5gc-real
```

Runtime read-only Capability 与 ObservationSource 可直接消费事实 owner。

### 8.2 Network Observation

```text
simulation -> env-fabric SIMULATED
real_nf    -> env-fabric REAL_INLINE
```

`env-5gc-sim` 只产生 simulated protocol event/message candidate，不成为 Network Observation owner。

### 8.3 Environment / intervention / fault facts

```text
ca-sandbox
  = Environment lifecycle/status
  = deterministic scheduler binding
  = Sandbox-owned control/composition Source Facts

ca-benchmark-engine
  = InterventionInstance / orchestration lifecycle

env-fabric
  = ExecutableBoundaryLease
  = BoundaryFaultReceipt
  = protocol-boundary enforcement facts
```

Environment Observation 是事实类别，不等于 Sandbox 天然拥有所有业务状态；fault authoring、intervention orchestration 与 concrete boundary enforcement 也不能重新合并进 Sandbox。

## 9. Tool / Observation / Verdict

```text
Runtime read-only Capability / Tool
  = Agent-facing governed semantic entry

env-5gc-sim fact/read seam
  = simulated 5GC fact authority

Service Fabric Network Observation
  = protocol/network fact authority

Runtime ObservationSource
  = acquisition/normalization governance

Predicate
  = Runtime assurance verdict authority

GroundTruth
  = ca-benchmarks authored gold expected result

Oracle / Verdict
  = ca-benchmark-engine evaluation authority
```

所以：

```text
ToolResult != Predicate verdict
Network Observation != 5GC business state
ordinary Observation != GroundTruth
Runtime OUTCOME_UNKNOWN != simulator truth unknown
```

## 10. Protocol fault 文档规则

新设计中：

```text
FaultProfile / authored intervention
  -> ca-benchmarks

Intervention orchestration / binding
  -> ca-benchmark-engine

network drop/delay/reorder/mutate + BoundaryFaultReceipt
  -> env-fabric

simulated NF reject/resource failure
  -> env-5gc-sim endpoint behavior
```

禁止把 legacy `UnknownDisposition / StateMutation / responseSuppressed` 直接升级成新 simulator public contract。

## 11. 迁移规则

```text
new canonical design
-> migration mapping
-> compatibility decision
-> consumer switch
-> acceptance
-> delete old copy/relay/shortcut
```

迁移正文不能成为最终 contract 的第二正文。

旧实现未删前明确：

```text
legacy source
replacement target
remaining consumer
removal gate
```

## 12. 修改同步规则

Architecture/domain boundary 变化至少检查：

```text
docs/README.md
docs/WORK.md
related design / ADR / migration
connectionagent / ca-sandbox / ca-runtime / env-fabric / env-5gc-real
```

State/fact/protocol behavior 变化至少检查：

```text
state-machine.md
capabilities.md
observations.md
network-observation-and-service-fabric.md
contract-gate.md        # 若影响 schema/fixture/canonicalization/invariant
owner-local-core.md     # 若影响 S2 world/read/operation/endpoint commit semantics
process-and-bindings.md   # 若影响 process/config/readiness/C2-C6 transport/binding seam
cross-repo-integration.md # 若影响 S3-S5 owner integration order/seam
reliability-e2e.md        # 若影响 S6 response-loss/reconcile/recovery/evidence choreography
legacy-removal.md         # 若影响 S7 consumer switch/fallback/removal
sandbox-simulator-extraction.md
WORK.md
```

Open5GS alignment 变化至少检查：

```text
upstream baseline/ref
semantic mapping
domain model
fact/read mapping
protocol-event mapping where relevant
```

## 13. Canonical Source Map

| 主题 | 唯一正文 | 状态 |
|---|---|---|
| 文档治理 | `docs/DOCUMENTATION.md` | Accepted |
| 当前状态 | `docs/WORK.md` | Accepted status source |
| 阅读/地图 | `docs/README.md` | Accepted navigation |
| 抽离 simulator | `docs/decisions/ADR-0001-extract-5gc-reference-simulator.md` | Accepted |
| 5GC fact-owner direct | `docs/decisions/ADR-0002-fact-owner-direct-observation.md` | Accepted |
| Network Observation 经 Service Fabric | `docs/decisions/ADR-0003-network-observation-via-service-fabric.md` | Accepted |
| One process / one world | `docs/decisions/ADR-0004-one-process-one-world.md` | Accepted |
| HTTP/JSON owner API / no Agent-facing MCP | `docs/decisions/ADR-0005-http-json-owner-api.md` | Accepted |
| 仓库边界 | `docs/architecture/env-5gc-sim-architecture.md` | Accepted |
| 5GC domain model | `docs/architecture/domain-model.md` | Accepted / first-slice baseline; broader scope Proposed |
| Open5GS alignment | `docs/design/open5gs-alignment.md` | Accepted / source-reviewed first-slice baseline; broader parity deferred |
| state machine | `docs/design/state-machine.md` | Accepted / first-slice baseline; broader scope Proposed |
| C6 operation semantics | `docs/design/capabilities.md` | Accepted / owner-local producer and current Runtime consumer implemented |
| C2 domain fact/read semantics | `docs/design/observations.md` | Accepted / canonical schema and owner-local read implementation present |
| simulated protocol / Service Fabric | `docs/design/network-observation-and-service-fabric.md` | Accepted / semantic baseline |
| Mock AMF HTTP/2 SBI test peer | `docs/design/mock-amf-sbi-peer.md` | Proposed / #66; design only, not implemented |
| Versioning / Compatibility | `docs/design/versioning-and-compatibility.md` | Accepted |
| S0 Contract Gate | `docs/design/contract-gate.md` | Accepted / implemented and PASS; CI contract gate active |
| S2 Owner-local Core | `docs/design/owner-local-core.md` | Accepted / implemented; owner-local component acceptance PASS |
| Process / Bindings | `docs/design/process-and-bindings.md` | Accepted / canonical YAML process implemented; the former standalone profile is historical |
| S3～S5 Cross-repo Integration | `docs/design/cross-repo-integration.md` | Accepted / first-slice CROSS_REPO cases PASS; changed candidates still require fresh owner acceptance |
| S6 Reliability E2E | `docs/design/reliability-e2e.md` | Accepted / first-slice SYSTEM_E2E evidence PASS |
| S7 Legacy Removal | `docs/design/legacy-removal.md` | Historical stable case semantics / phase complete and retained evidence PASS |
| 实施顺序 / package map / DoR-DoD | `docs/migration/implementation-plan.md` | RETIRED historical first-slice execution plan |
| Machine contract 依赖台账 | `docs/migration/machine-contract-ledger.md` | RETIRED historical dependency snapshot; resolve live readiness from owning repositories |
| 行为验收编号 | `docs/migration/phase-acceptance.md` | Accepted |
| 验收证据规范 | `docs/migration/acceptance-evidence.md` | Accepted |
| Sandbox extraction migration | `docs/migration/sandbox-simulator-extraction.md` | RETIRED completed first-slice migration plan; broader scope is future work |
| Legacy characterization | `docs/migration/legacy-characterization.md` | Historical S1 inventory; completed evidence is retained under artifacts/acceptance |

## 14. 实施与验收文档规则

实施期采用与 ca-lab / ca-console 一致的职责分离：

```text
implementation-plan.md
  = 阶段范围、实现顺序、包职责、Definition of Ready/Done

machine-contract-ledger.md
  = owner 依赖、machine readiness、允许开发到哪一层

phase-acceptance.md
  = 稳定 caseId、最低验收层级、必须观察到

acceptance-evidence.md
  = evidence manifest、negative evidence、cleanup、PASS/FAIL/BLOCKED 规则

WORK.md
  = 本次实际执行结果和 evidence locator
```

必须保持：

```text
case definition != execution result
mock/component PASS != cross-repo/system PASS
BLOCKED != PASS
schema present != producer implemented
```

已有 caseId 不因实现顺序调整而重编号；需要增加场景时在对应阶段追加编号。

## 15. 清理规则

- 同主题原地修改，不建 `v2/final/latest/new`；
- 一次性研究优先 Issue/PR/review/local scratch；跨多个 PR/Agent 的长期工作才进入登记后的 `docs/work/<workstream>/` 或 migration workstream；
- `docs/work/<workstream>/` 或 migration workstream 关闭后提炼并删除；
- 不长期保留 redirect/shim；
- 删除/改路径时同步 README、AGENTS、source map 和仓内引用；
- Git history 是历史归档。

## 16. 文档不变量

```text
README is navigation, not a second specification.
One topic has one canonical editable source.
Accepted design does not imply implemented behavior.
WORK is the only current implementation-status authority.
Architecture owns stable boundaries; design owns concrete simulator semantics.
Service Fabric machine authority is referenced, not copied.
Open5GS internal structs are not simulator public contracts.
env-5gc-sim owns domain facts, not Network Observation.
Git history replaces version-copy documents.
Machine schema field/wire shape outranks prose examples after schema creation.
OpenAPI route/status/body binding outranks prose examples after OpenAPI creation.
Version/compatibility changes follow `docs/design/versioning-and-compatibility.md`; strict schemas make optional-field/enum additions explicit profile changes, not silent compatibility.
Acceptance case definitions live only in phase-acceptance.md; actual case results live only in WORK.md.
Cross-repo BLOCKED boundaries are explicit and cannot be bypassed with local duplicate contracts.
```

## GroundTruth terminology freeze

GroundTruth / Authoritative Source Fact / Evidence / Oracle / Verdict 的跨仓定义由 `odango-chan/connectionagent/docs/benchmark-groundtruth-and-oracle.md` 冻结。本仓不得重新定义；旧 `groundtruth` 命名只作为 migration compatibility。


## Implementation traceability

`docs/TRACEABILITY.md` 是 WORK scope 到 contract/code/schema/test/case/evidence 的实施索引。它不承担 live status，也不复制 Sandbox/Fabric/Runtime/Benchmark 的 owner truth。


## Implementation traceability

- [`TRACEABILITY.md`](TRACEABILITY.md) — 从 WORK scope 定位 canonical contract、production code、tests、acceptance case 与 durable evidence；不承担 live status authority。
