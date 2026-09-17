# ca-5gc-sim 文档规范与唯一正文

Status: Accepted  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的文档治理、目录职责、唯一正文、状态、迁移和清理规则。

目标：

```text
一个主题只有一份 canonical 正文
设计状态与实现状态分离
跨仓 authority 只引用、不复制
历史通过 Git 追溯，不保留 v2/final/latest 平行文档
```

本规范参考 `ca-lab`、`ca-console`、`ca-mcp`，但按本仓当前阶段保持轻量；只有真实实施需要时才引入更重的 machine-contract ledger、phase acceptance、evidence contract。

## 2. 文档目录职责

```text
README.md
  = 仓库入口、最短心智模型、文档导航

docs/README.md
  = 固定阅读顺序、canonical source map、当前文档地图

docs/DOCUMENTATION.md
  = 文档治理唯一正文

docs/WORK.md
  = 当前真实实现状态、readiness、blocker 与下一步的唯一来源

docs/architecture/
  = 稳定系统边界、ownership、authority、domain model 高层关系

docs/design/
  = 本仓拥有的具体契约、状态机、fact/read、Capability 与 Open5GS 对齐设计

docs/decisions/
  = ADR；记录为什么做出重要架构决定

docs/migration/
  = 从旧实现迁移到目标设计的计划、兼容关系、删除 Gate

docs/user-guide.md
  = 仅在出现稳定可用操作面后建立；只描述已交付能力

docs/notes/
  = 临时调查/讨论；不得成为长期 canonical source
```

不创建空目录占位。

## 3. 唯一正文原则

README 只做导航，不写第二份架构规范。

一个主题只允许一份长期可编辑 canonical 正文。其他文档只能引用，不复制状态机、字段表、ownership 规则或长期可变实现状态。

遇到冲突：

1. 找本仓 canonical human contract；
2. 找真正 owner 的 machine contract；
3. 找 `WORK.md` 判断当前实现状态；
4. 若实现证明设计不可行，先更新 canonical/ADR，再改代码；
5. 未解决前不得自行挑一份“看起来更新”的文件实施。

## 4. 文档状态

正式 architecture/design/ADR/migration 正文使用：

```text
Status: Draft | Proposed | Accepted | Deprecated
Version: vX.Y
Date: YYYY-MM-DD
```

含义：

```text
Draft       = 尚在整理，不可作为实施基线
Proposed    = 可评审，但尚未冻结
Accepted    = 当前设计/实施基线
Deprecated  = 已被替代，不得用于新实现
```

必须保持：

```text
Accepted design
!= implementation complete
!= integration verified
!= behavior proven
```

实际完成度只看 `docs/WORK.md`。

README、AGENTS、CHANGELOG、纯导航文件可不使用上述元数据。

## 5. Architecture 与 Design 的边界

### architecture/

只记录长期稳定的：

```text
component role
repository boundary
ownership / authority
trust boundary
5GC domain objects and high-level relationships
cross-repo dependency direction
prohibited responsibilities
```

Architecture 不放阶段 checklist、临时 API、迁移步骤、测试命令或当前 blocker。

### design/

记录 `ca-5gc-sim` 自己拥有的具体契约，例如：

```text
UE / registration / session state model
state transition semantics
simulation operation semantics
stable fact/read semantics
fault interaction with simulated state
Open5GS semantic mapping
public integration surface
```

Design 可以引用 Open5GS、3GPP 或 ConnectionAgent owner contract，但不能复制并篡改外部 authority。

## 6. 本仓与 Open5GS 的文档原则

`ca-5gc-sim` 参考 Open5GS 的 5GC 状态与生命周期语义，但：

```text
Open5GS implementation detail
!= ca-5gc-sim stable domain contract
```

文档必须说明：

```text
哪些语义参考 Open5GS
哪些是 ConnectionAgent 为 reference simulation 抽象出的稳定 domain concept
哪些只是 simulator implementation detail
```

禁止把 Open5GS 某个内部 C struct、字段名或进程内布局直接升级成本仓长期 public contract，除非通过 ADR 明确接受耦合。

引用上游 Open5GS 行为时应记录可定位版本/ref；升级时说明语义变化。

## 7. Cross-repo ownership

当前边界基线：

```text
ca-5gc-sim
  = simulated 5GC domain state / deterministic reference behavior / 5GC fact source

ca-sandbox
  = Environment lifecycle / composition / fault orchestration /
    Sandbox-owned environment/fault facts / evaluator GroundTruth access / Control

ca-runtime
  = Capability admission / Authorization / Assurance / Procedure /
    ProviderBinding / ObservationSource governance / Evidence /
    Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing ConnectionAgent MCP protocol adapter

ca-service-fabric
  = network/protocol-boundary observation and interception

ca-provider-5gc
  = real 5GC operation + fact-source adapter family

connectionagent
  = cross-repo architecture / system-control authority
```

`Environment Observation` 是事实类别，不等于 Sandbox ownership 标签。

这些边界变化应先更新 owner canonical docs 与必要 ADR，不在本仓静默重定义。

## 8. Direct-first 文档规则

若 owner 已有稳定、语义足够、权限允许的 contract，consumer 优先直接使用；不要仅为统一格式再包装同义 DTO。

保持：

```text
fact/source owner remains fact/source owner
consumer remains consumer
```

本仓当前 Accepted 决策：

```text
5GC fact owner direct to Runtime-side consumer
```

具体见 `docs/decisions/ADR-0002-fact-owner-direct-observation.md`。

它不意味着 Agent Host 直连 backend；Agent-facing Tool 仍统一走 `ca-mcp -> RuntimeHost -> ca-runtime`。

## 9. Tool / Observation / GroundTruth 规则

必须区分：

```text
Runtime read-only Capability / Tool
  = Agent-facing governed semantic entry

ca-5gc-sim fact/read seam
  = simulated 5GC fact authority

Runtime ObservationSource
  = trusted acquisition / normalization governance

Predicate
  = assurance verdict authority

GroundTruth
  = evaluator-only independent truth
```

因此：

```text
ToolResult != Predicate verdict
ordinary Observation != GroundTruth
Sandbox is not a universal 5GC Observation relay
```

## 10. 迁移文档规则

从 `ca-sandbox/simulator` 迁移时：

```text
new canonical design
-> migration mapping
-> compatibility decision
-> consumer update
-> acceptance
-> delete old implementation/relay
```

迁移文档回答“怎么从旧世界走到新世界”，不能成为最终 domain contract 的第二正文。

旧代码/relay 未删除前，必须明确：

```text
legacy source
replacement target
remaining consumers
removal gate
```

## 11. 临时过程件与清理

- 同主题原地修改，不创建 `v2`、`final`、`latest`、`new` 平行正文；
- 临时研究优先进入 issue/PR；必须落盘时放 `docs/notes/`；
- `docs/notes/` 议题关闭后提炼进 architecture/design/ADR/migration，并删除；
- 原则上不保留长期 redirect/shim 文档；路径迁移使用 Git history 和一次性引用更新；
- 文档删除前更新 `docs/README.md`、README、AGENTS 和所有已知仓内引用；
- 历史版本通过 Git 查找，不在工作树保留副本。

## 12. 修改同步规则

Architecture/domain boundary 变化至少检查：

```text
docs/README.md
docs/WORK.md
相关 design / ADR / migration
connectionagent / ca-sandbox / ca-runtime / ca-provider-5gc owner docs
```

State/fact/public behavior 变化至少检查：

```text
state-machine design
Observation semantics
Capability semantics
fixtures/tests when implemented
migration mapping
WORK status
```

Open5GS alignment 变化至少检查：

```text
upstream baseline/ref
semantic mapping
state model
fact/read mapping
compatibility/migration impact
```

## 13. 当前 canonical source map

| 主题 | 唯一正文 | 状态 |
|---|---|---|
| 文档治理 | `docs/DOCUMENTATION.md` | Accepted |
| 当前真实状态 / 下一步 | `docs/WORK.md` | Accepted status source |
| 文档入口 / 阅读顺序 | `docs/README.md` | Accepted navigation |
| 抽离 5GC reference simulator | `docs/decisions/ADR-0001-extract-5gc-reference-simulator.md` | Accepted |
| 5GC fact-owner direct Observation | `docs/decisions/ADR-0002-fact-owner-direct-observation.md` | Accepted |
| 仓库定位 / ownership / 边界 | `docs/architecture/ca-5gc-sim-architecture.md` | Proposed |
| 5GC domain model | `docs/architecture/domain-model.md` | Proposed |
| Open5GS semantic alignment | `docs/design/open5gs-alignment.md` | Proposed |
| state-machine semantics | `docs/design/state-machine.md` | Proposed |
| simulation Capability semantics | `docs/design/capabilities.md` | Proposed |
| fact/read / Observation semantics | `docs/design/observations.md` | Proposed |
| Sandbox simulator extraction | `docs/migration/sandbox-simulator-extraction.md` | Proposed |

一个主题只维护上表对应的一份正文。

## 14. 文档不变量

```text
README is navigation, not a second specification.
One topic has one canonical editable source.
Accepted design does not imply implemented behavior.
WORK is the only current implementation-status authority.
Architecture owns stable boundaries; design owns concrete ca-5gc-sim contracts.
ADRs explain why; migration explains transition.
External owner contracts are referenced, not copied into a new authority.
Open5GS implementation structures are not automatically ca-5gc-sim public contracts.
5GC fact ownership follows the actual fact owner, not Sandbox by default.
Git history replaces v2/final/latest document copies.
