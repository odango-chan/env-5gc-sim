# ADR-0001 — 从 ca-sandbox 抽离 5GC Reference Simulator

Status: Accepted  
Version: v0.1  
Date: 2026-09-17

## Context

当前 `ca-sandbox` 同时承担 Sandbox 平台职责与内嵌 5GC reference simulation：

```text
Environment lifecycle
fault orchestration
trusted Observation / GroundTruth / Control
+
simulated UE/registration/session state
5GC deterministic business behavior
```

随着 ConnectionAgent 后续要接入 modified Open5GS，继续把 5GC domain model 固定在 Sandbox 内部会造成两个问题：

1. Sandbox 平台演进与 5GC domain 演进互相耦合；
2. simulation 与 real Open5GS 很难建立一份独立、稳定、可验证的 semantic parity contract。

## Decision

建立独立仓：

```text
odango-chan/ca-5gc-sim
```

长期职责：

```text
ca-5gc-sim
  = deterministic 5GC reference simulator
  = simulated 5GC source-state owner
  = deterministic 5GC reference behavior owner
```

Sandbox 保留：

```text
Environment lifecycle
fault orchestration / FaultReceipt
trusted Environment Observation publication
private GroundTruth publication/access control
Control
```

Runtime 保留：

```text
ProviderContract / ProviderBinding
Authorization / Assurance
Outcome / Reconcile
Predicate verdict
Tool eligibility
```

Agent-facing MCP 仍由 `ca-mcp` 统一提供；不会在 `ca-5gc-sim` 重建 MCP Server。

## Open5GS relationship

`ca-5gc-sim` 的 domain model 参考 Open5GS 的真实 5GC 状态和生命周期语义，但：

```text
semantic alignment != implementation mirroring
```

因此不复制 Open5GS 内部 C struct 作为 simulator public contract。

长期目标：

```text
same ConnectionAgent semantic expectation
              │
        ┌─────┴─────┐
        ▼           ▼
  ca-5gc-sim    ca-provider-5gc
                    │
                    ▼
             modified Open5GS
```

## Consequences

正面：

- 5GC domain model 可以独立演进和测试；
- Sandbox 回归平台/环境职责；
- simulator 可以针对 registration/session/PFCP/QoS/connectivity 建更真实的分层状态；
- Benchmark 可以逐步形成 simulation / real_nf 语义 parity；
- Open5GS 升级影响集中在 semantic mapping，而不是污染 Sandbox 平台模型。

代价：

- 需要拆分当前 `ca-sandbox/simulator` 中混合的 5GC 与非 5GC 状态；
- Sandbox Observation/GroundTruth/Fault 需要适配新 simulator contract；
- Runtime reference Provider integration 需要迁移；
- 需要短期 compatibility adapter 和明确删除 Gate。

## Rejected alternatives

### A. 继续把 simulator 留在 ca-sandbox

拒绝。会继续混合平台 ownership 与 5GC domain ownership，并妨碍 real Open5GS parity。

### B. 直接 fork/copy Open5GS 作为 simulator

拒绝。目标是 deterministic reference model，不是再维护一个简化版 Open5GS fork；完整协议/NF implementation 与 reference simulator 的复杂度和用途不同。

### C. 复制 Open5GS internal structs 作为公共模型

拒绝。内部实现变化会不必要地破坏 simulator、Skill、Benchmark 和 adapter contract。

### D. 新仓直接提供 Agent MCP

拒绝。ConnectionAgent 的单一 Agent-facing MCP surface 已由 `ca-mcp` owning；simulator 是 Runtime 后端/reference world。

## Invariants

```text
5GC domain state/reference behavior moves out of Sandbox.
Environment lifecycle/Observation publication/GroundTruth/Fault/Control remain Sandbox-owned.
Runtime execution/assurance authority does not move.
ca-mcp remains the single Agent-facing MCP surface.
Open5GS provides semantic reference, not public-struct authority.
Legacy code is removed only after replacement integration is verified.
