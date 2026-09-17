# ca-5gc-sim 文档入口

Status: Accepted  
Version: v0.1  
Date: 2026-09-17

本目录是 `ca-5gc-sim` 的唯一开发文档入口。

仓库当前仍处于设计起点：先冻结文档治理和仓库边界，再定义 5GC domain model、Open5GS 语义对齐、Capability/Observation contract，最后迁移 `ca-sandbox` 现有 simulator。

## 1. 固定阅读顺序

开发、评审或让 Agent 修改本仓前，按以下顺序阅读：

1. [`WORK.md`](WORK.md) — 当前真实进度、已冻结事项、blocker 和下一步；
2. [`DOCUMENTATION.md`](DOCUMENTATION.md) — 文档治理、目录职责、唯一正文和清理规则；
3. 仓库根目录 [`AGENTS.md`](../AGENTS.md) — 实施与文档维护规则；
4. 对应的 architecture/design/ADR/migration canonical 正文。

## 2. 当前文档结构

当前实际存在：

```text
README.md
AGENTS.md
docs/
├── README.md
├── DOCUMENTATION.md
└── WORK.md
```

后续按内容自然生长：

```text
docs/
├── architecture/
├── design/
├── decisions/
├── migration/
├── notes/        # 临时，议题关闭后清理
└── user-guide.md # 仅在有稳定可用 surface 后建立
```

不创建空目录占位。

## 3. Canonical Source Map

当前：

| 主题 | 唯一正文 |
|---|---|
| 文档治理 | [`DOCUMENTATION.md`](DOCUMENTATION.md) |
| 当前真实状态 / 下一步 | [`WORK.md`](WORK.md) |
| 文档地图 / 阅读入口 | 本文件 |

计划中的 canonical 正文：

| 主题 | 计划位置 | 当前状态 |
|---|---|---|
| 仓库定位、ownership、跨仓边界 | `architecture/ca-5gc-sim-architecture.md` | NOT CREATED |
| 5GC domain objects / state relationships | `architecture/domain-model.md` | NOT CREATED |
| Open5GS 语义对齐与 baseline | `design/open5gs-alignment.md` | NOT CREATED |
| 模拟状态机与 transition semantics | `design/state-machine.md` | NOT CREATED |
| Capability contract | `design/capabilities.md` | NOT CREATED |
| Observation semantics | `design/observations.md` | NOT CREATED |
| 从 `ca-sandbox/simulator` 迁移 | `migration/sandbox-simulator-extraction.md` | NOT CREATED |

文件真正建立后再把状态改成当前路径；在此之前，讨论文本不构成正式 contract。

## 4. 当前最短心智模型

目标方向尚未全部冻结，但当前仓库意图是：

```text
ca-5gc-sim
  = deterministic 5GC reference simulator
  = owns simulated 5GC domain state and reference behavior

ca-sandbox
  = owns Environment lifecycle / fault orchestration /
    trusted Observation surface / GroundTruth / Control

ca-runtime
  = owns execution authority / Assurance / ProviderBinding /
    Tool eligibility / Outcome / Reconcile

ca-provider-5gc
  = owns real 5GC integration adapter family
```

后续将重点证明：

```text
same ConnectionAgent semantic contract
            │
      ┌─────┴─────┐
      ▼           ▼
 ca-5gc-sim    modified Open5GS
 reference      real 5GC
 environment    integration
```

但“same semantic contract”的具体边界必须由后续 architecture/design 正文定义，不能从这段摘要直接实现。

## 5. 文档状态与实现状态

```text
Accepted documentation
!= implemented simulator
!= Open5GS parity verified
!= migration completed
```

实际进度只看 [`WORK.md`](WORK.md)。

## 6. 修改规则摘要

- 一个主题只保留一份 canonical 正文；
- 同主题原地修改，用 Git 查历史；
- 不建立 `v2/final/latest/new` 平行正文；
- architecture 写稳定边界，design 写具体契约，ADR 写原因，migration 写迁移；
- 跨仓 authority 只引用 owner contract，不复制成第二 authority；
- Open5GS 内部结构不是天然 public contract；
- 临时过程件进入 issue/PR 或 `docs/notes/`，结束后提炼并清理。

完整规则见 [`DOCUMENTATION.md`](DOCUMENTATION.md)。
