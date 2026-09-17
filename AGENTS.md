# AGENTS.md

本文件适用于 `ca-5gc-sim` 全仓。

## 1. 修改前必读

按顺序阅读：

1. `docs/WORK.md`
2. `docs/README.md`
3. `docs/DOCUMENTATION.md`
4. 与当前任务直接相关的 architecture/design/ADR/migration canonical 正文

如果 canonical 文档与当前代码冲突，不要自行选择一边作为新 authority；先确认这是 design drift、implementation drift 还是 migration 中间态，并更新正确的 owner 文档。

## 2. 文档治理

必须遵守：

```text
one topic -> one canonical source
README = navigation only
WORK = current implementation-status authority
Accepted design != implementation complete
Git history replaces v2/final/latest copies
```

禁止创建：

```text
*-v2.md
*-final.md
*-latest.md
*-new.md
```

除非这些字符串本身就是稳定业务标识。

临时调查优先使用 issue/PR；必须落盘时使用 `docs/notes/`，议题关闭后提炼到 canonical 正文并删除过程件。

## 3. 目录职责

```text
docs/architecture/ = 稳定边界、ownership、authority、domain high-level model
docs/design/       = ca-5gc-sim 自己拥有的具体契约和行为
docs/decisions/    = ADR / why
docs/migration/    = legacy -> target 的实施、兼容和删除 Gate
docs/WORK.md       = current truth about progress/readiness
```

不要把 migration checklist 塞进 architecture，也不要把当前实现完成度写进长期 design 语义。

## 4. Cross-repo authority

本仓不得重新定义：

```text
ca-runtime execution / Outcome / Predicate verdict / Tool eligibility
ca-mcp Agent-facing MCP semantics
ca-sandbox Environment lifecycle / GroundTruth / Control authority
ca-service-fabric Network Observation authority
connectionagent cross-repo architecture authority
ca-provider-5gc real 5GC integration authority
```

需要这些语义时引用 owner contract，并只在本仓定义 simulator 自己拥有的部分。

## 5. Open5GS 对齐规则

Open5GS 是重要语义参考，不是本仓源码模板。

在引入或修改任何 Open5GS-aligned 状态/生命周期前：

1. 核对实际 Open5GS upstream 源码/文档；
2. 在 `docs/design/open5gs-alignment.md` 记录 baseline/ref 与映射；
3. 区分 Open5GS implementation detail 与 ca-5gc-sim stable domain concept；
4. 对 intentional simplification/divergence 明确写出原因；
5. 不凭记忆发明 Open5GS 状态字段。

## 6. 模拟器原则

目标是 deterministic reference simulator，不是完整复刻 Open5GS。

优先保证：

```text
stable domain semantics
deterministic state transitions
reproducible fixtures
fault-controllable behavior
observable current state
clear separation of business state / observation / ground truth / runtime outcome
```

禁止把 simulator 内部状态直接升级成跨仓 public contract，除非 canonical design 明确冻结。

## 7. 迁移原则

从 `ca-sandbox/simulator` 迁移时：

```text
inventory
-> target design
-> mapping
-> compatibility
-> consumer migration
-> acceptance
-> delete legacy
```

不得先复制/删除再补设计。

保留无关并发修改；不要覆盖其他 Agent/开发者未相关工作。

## 8. 状态更新

每次完成一个有意义的阶段，至少检查并按需更新：

```text
docs/WORK.md
docs/README.md canonical source map
相关 architecture/design/ADR/migration
```

如果只完成文档，不得把代码/集成状态标记为 VERIFIED。
