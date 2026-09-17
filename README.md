# ca-5gc-sim

`ca-5gc-sim` 是 ConnectionAgent 的 5GC reference simulator 仓库。

当前阶段先建立仓库边界与文档治理；5GC domain model、Open5GS 语义对齐、Capability/Observation contract、从 `ca-sandbox` 的 simulator 迁移方案尚未冻结实现。

## 文档入口

开发或评审前按以下顺序阅读：

1. [`docs/WORK.md`](docs/WORK.md) — 当前真实进度、已冻结事项和未完成项；
2. [`docs/README.md`](docs/README.md) — 文档地图、固定阅读顺序和 canonical source map；
3. [`docs/DOCUMENTATION.md`](docs/DOCUMENTATION.md) — 文档治理、目录职责、状态和清理规则；
4. [`AGENTS.md`](AGENTS.md) — 本仓实施与文档维护规则。

后续 architecture/design/decision/migration 正文只在对应目录形成唯一 canonical source；README 只做入口，不复制规范正文。

## 当前状态

```text
Documentation governance       ACCEPTED
Repository/domain boundaries   TO DESIGN
Open5GS-aligned domain model   NOT STARTED
Sandbox simulator migration    NOT STARTED
Implementation                 NOT STARTED
```

具体状态以 [`docs/WORK.md`](docs/WORK.md) 为准。
