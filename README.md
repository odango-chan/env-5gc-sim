# ca-5gc-sim

`ca-5gc-sim` 是 ConnectionAgent 的 deterministic 5GC reference simulator 仓库。

它将当前内嵌在 `ca-sandbox` 中的 5GC source state / reference behavior 独立出来，并以 Open5GS 的真实 5GC 状态与生命周期语义为重要参考，为后续 modified Open5GS real_nf 集成建立可对照的 semantic baseline。

当前仍处于**文档设计阶段**，尚未开始代码迁移。

## 文档入口

开发或评审前按以下顺序阅读：

1. [`docs/WORK.md`](docs/WORK.md) — 当前真实进度、已冻结事项和未完成项；
2. [`docs/README.md`](docs/README.md) — 固定阅读顺序和 canonical source map；
3. [`docs/DOCUMENTATION.md`](docs/DOCUMENTATION.md) — 文档治理、目录职责、状态和清理规则；
4. [`AGENTS.md`](AGENTS.md) — 本仓实施与文档维护规则。

核心设计正文统一由 [`docs/README.md`](docs/README.md) 导航；README 不复制第二份规范。

## 当前状态

```text
Documentation governance             ACCEPTED
Simulator extraction decision        ACCEPTED
Repository boundary design           PROPOSED
5GC domain/state model               PROPOSED
Open5GS semantic alignment           PROPOSED / source-reviewed
Capability / Observation design      PROPOSED
Sandbox simulator migration design   PROPOSED
Implementation                       NOT STARTED
```

具体状态以 [`docs/WORK.md`](docs/WORK.md) 为准。

## 最短心智模型

```text
ca-5gc-sim
  = simulated 5GC source-state/reference-behavior owner

ca-sandbox
  = Environment lifecycle / fault orchestration /
    Environment Observation publication / GroundTruth / Control owner

ca-runtime
  = ProviderBinding / Assurance / Outcome / Reconcile / Tool eligibility authority

ca-mcp
  = single Agent-facing ConnectionAgent MCP surface

ca-provider-5gc
  = real 5GC integration adapter family -> modified Open5GS
```

目标是 simulator 与 modified Open5GS **语义可对照**，不是复制 Open5GS 内部 C struct 或实现结构。
