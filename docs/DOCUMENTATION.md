# ca-5gc-sim 文档规范与唯一正文

Status: Accepted  
Version: v0.2  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 的文档治理、目录职责、唯一正文、状态、迁移和清理规则。

目标是让本仓从一开始就保持：

```text
一个主题只有一份 canonical 正文
设计状态与实现状态分离
跨仓 authority 只引用、不复制
历史通过 Git 追溯，不保留 v2/final/latest 平行文档
```

本规范参考 `ca-lab`、`ca-console`、`ca-mcp` 当前治理方式，但按本仓当前阶段保持轻量；只有当真实实施需要时才引入更重的 machine-contract ledger、phase acceptance、evidence contract 等文档。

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
  = 本仓自己拥有的具体实现契约、状态机、API/数据模型与集成设计

docs/decisions/
  = ADR；记录为什么作出重要架构决定

docs/migration/
  = 从旧实现迁移到当前设计的计划、兼容关系、删除 Gate

docs/user-guide.md
  = 仅在出现稳定可用的用户/开发者操作面后建立；只描述已交付能力

docs/notes/
  = 临时调查/讨论；不得成为长期 canonical source
```

Git 不保存空目录；尚无正文的目录不创建占位。

## 3. 唯一正文原则

README 只做导航，不写第二份架构规范。

一个主题只允许一份长期可编辑的 canonical 正文。其他文档只能引用该正文，不复制状态机、字段表、ownership 规则或长期可变的实现状态。

遇到冲突时：

1. 找本仓 canonical human contract；
2. 找真正 owner 的 machine contract；
3. 找 `WORK.md` 判断当前实现状态；
4. 若实现证明设计不可行，先更新 canonical/ADR，再改代码；
5. 未解决前不得自行选择一份“看起来更新”的文档实施。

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

README、AGENTS、CHANGELOG、纯导航文件可以不使用上述元数据。

## 5. Architecture 与 Design 的边界

### architecture/

只记录长期稳定的：

```text
component role
repository boundary
ownership / authority
trust boundary
5GC domain objects and their high-level relationships
cross-repo dependency direction
prohibited responsibilities
```

Architecture 不放：

```text
阶段 checklist
临时 API
迁移步骤
测试命令
当前 blocker
```

### design/

记录 `ca-5gc-sim` 自己拥有的具体契约，例如：

```text
UE / registration / session state model
state transition semantics
Capability behavior
Observation semantics
simulation clock / determinism rules
fault interaction with simulated state
Open5GS semantic mapping
public API / integration surface
```

Design 可以引用 Open5GS、3GPP 或 ConnectionAgent owner contract，但不能复制并篡改外部 authority。

## 6. 本仓与 Open5GS 的文档原则

`ca-5gc-sim` 参考 Open5GS 的 5GC 状态与生命周期语义，但必须区分：

```text
Open5GS implementation detail
!= ca-5gc-sim stable domain contract
```

文档应说明：

```text
哪些语义参考 Open5GS
哪些是 ConnectionAgent 为 reference simulation 抽象出的稳定 domain concept
哪些只是 simulator implementation detail
```

禁止把 Open5GS 某个内部 C struct、字段名或进程内数据结构直接升级成本仓长期 public contract，除非明确通过 ADR 接受这种耦合。

若引用上游 Open5GS 行为，必须记录可定位的版本/ref 或文档来源；后续升级时必须重新做 semantic review，不能只更新 SHA。

## 7. Cross-repo ownership

本仓只拥有 5GC reference simulation domain，不重新定义其他仓 authority。

当前边界基线：

```text
ca-5gc-sim
  = simulated 5GC domain state / deterministic reference behavior

ca-sandbox
  = Environment lifecycle / fault orchestration / trusted Observation surface /
    GroundTruth / Control

ca-runtime
  = Capability admission / Authorization / Assurance / Procedure /
    ProviderBinding / Outcome / Reconcile / Tool eligibility

ca-mcp
  = single Agent-facing ConnectionAgent MCP protocol adapter

ca-service-fabric
  = network/protocol-boundary observation and interception

ca-provider-5gc
  = real 5GC integration adapter family

connectionagent
  = cross-repo architecture / system-control authority
```

这些边界后续若发生变化，应先更新 owner canonical docs 与必要 ADR，不在本仓静默重新定义。

## 8. Direct-first 文档规则

若 owner 已有稳定、语义足够、权限允许的 contract，consumer 优先直接使用；不要仅为了“统一格式”再包装一层同义 DTO。

但 direct-first 不改变 authority：

```text
fact/source owner remains fact/source owner
consumer remains consumer
```

尤其本仓不因为模拟了 UE/Session 状态就成为 Runtime Outcome、Predicate verdict、Tool eligibility 或 Benchmark verdict authority。

## 9. 迁移文档规则

从 `ca-sandbox/simulator` 迁移现有 reference simulator 时：

```text
new canonical design
-> migration mapping
-> compatibility decision
-> consumer update
-> acceptance
-> delete old implementation
```

迁移文档回答“怎么从旧世界走到新世界”，不能成为最终 domain contract 的第二正文。

旧代码未删除前，要明确：

```text
legacy source
replacement target
remaining consumers
removal gate
```

## 10. 临时过程件与清理

- 同主题原地修改，不创建 `v2`、`final`、`latest`、`new` 平行正文；
- 临时研究优先进入 issue/PR；必须落盘时放 `docs/notes/`；
- `docs/notes/` 议题关闭后必须提炼进 architecture/design/ADR/migration，并删除过程件；
- 原则上不保留长期 redirect/shim 文档；路径迁移使用 Git history 和一次性引用更新；
- 文档删除前更新 `docs/README.md`、README、AGENTS 和所有已知仓内引用；
- 历史版本通过 Git 查找，不在工作树保留副本。

## 11. 修改同步规则

Architecture/domain boundary 变化至少检查：

```text
docs/README.md
docs/WORK.md
相关 design
相关 ADR
connectionagent / ca-sandbox / ca-runtime / ca-provider-5gc owner docs
```

State model / public behavior 变化至少检查：

```text
state transition design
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
compatibility/migration impact
```

## 12. 当前 canonical source map

| 主题 | 唯一正文 |
|---|---|
| 文档治理 | `docs/DOCUMENTATION.md` |
| 当前真实状态 / 下一步 | `docs/WORK.md` |
| 文档入口 / 阅读顺序 | `docs/README.md` |
| 为什么抽离 5GC simulator | `docs/decisions/ADR-0001-extract-5gc-reference-simulator.md` |
| 仓库定位 / ownership / dependency boundary | `docs/architecture/ca-5gc-sim-architecture.md` |
| 5GC domain objects / fact layering | `docs/architecture/domain-model.md` |
| Open5GS baseline / semantic mapping | `docs/design/open5gs-alignment.md` |
| Registration/Session/PFCP/QoS/connectivity transition semantics | `docs/design/state-machine.md` |
| Simulation operation / Runtime Capability boundary | `docs/design/capabilities.md` |
| simulator source fact / Sandbox Observation / Runtime Evidence boundary | `docs/design/observations.md` |
| 从 `ca-sandbox/simulator` 抽取的迁移方案 | `docs/migration/sandbox-simulator-extraction.md` |

状态由各正文 metadata 表达；当前除 ADR/治理外，核心领域正文仍为 `Proposed`，不能因为已经存在就当作 Accepted 实施基线。

若未来新增 public machine contract、acceptance matrix 或 evidence contract，先在本表登记唯一正文，再开始实现。

## 13. 文档不变量

```text
README is navigation, not a second specification.
One topic has one canonical editable source.
Accepted design does not imply implemented behavior.
WORK is the only current implementation-status authority.
Architecture owns stable boundaries; design owns concrete ca-5gc-sim contracts.
ADRs explain why; migration explains transition.
External owner contracts are referenced, not copied into a new authority.
Open5GS implementation structures are not automatically ca-5gc-sim public contracts.
Git history replaces v2/final/latest document copies.
