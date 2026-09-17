# ca-5gc-sim 当前工作状态

Status: Accepted  
Version: v0.1  
Date: 2026-09-17

`WORK.md` 是本仓当前真实进度、readiness、blocker 和下一步的唯一人类可读来源。

## 1. 当前阶段

```text
M0 Documentation Governance        COMPLETE
M1 Repository Boundary             NEXT
M2 5GC Domain Model                NOT STARTED
M3 Open5GS Semantic Alignment      NOT STARTED
M4 Capability / Observation Design NOT STARTED
M5 Sandbox Simulator Migration     NOT STARTED
Implementation                     NOT STARTED
```

M0 只表示文档治理骨架已建立，不表示 5GC simulator 的架构或实现已经冻结。

## 2. M0 已完成

已建立：

```text
README.md
AGENTS.md
docs/README.md
docs/DOCUMENTATION.md
docs/WORK.md
```

已冻结治理规则：

```text
one topic -> one canonical source
README = navigation only
architecture != design != migration != current status
Accepted design != implementation complete
WORK = current implementation-status authority
Git history replaces v2/final/latest copies
cross-repo authority is referenced, not duplicated
Open5GS implementation structs are not automatically ca-5gc-sim contracts
```

## 3. 当前意图，尚未全部冻结

当前讨论形成的方向：

```text
ca-5gc-sim
  = independent deterministic 5GC reference simulator
  = extracted from ca-sandbox's current embedded simulator role
  = owns simulated UE / registration / PDU session / related 5GC domain state
  = uses Open5GS semantics as an important reference
```

但以下问题仍需 canonical architecture/design 正文明确后才能进入实现：

```text
repository exact ownership
what remains in ca-sandbox
what is public vs internal simulator state
Open5GS semantic baseline and mapping level
UE / Registration / Session / PFCP / QoS / connectivity state model
Capability boundary
Observation boundary
GroundTruth relationship
fault ownership and injection seam
real modified-Open5GS parity target
```

## 4. 下一阶段 M1：Repository Boundary

需要先建立：

```text
docs/architecture/ca-5gc-sim-architecture.md
```

至少回答：

```text
1. ca-5gc-sim 是什么 / 不是什么
2. 与 ca-sandbox 的边界
3. 与 ca-runtime / ca-provider-5gc / ca-service-fabric 的边界
4. simulated world state 的 authority
5. Capability、Observation、GroundTruth 分别由谁拥有
6. reference simulator 与 modified Open5GS 的长期关系
7. 哪些现有 ca-sandbox/simulator 资产计划迁入
8. 哪些资产明确不迁入
```

M1 完成后再进入具体状态模型，避免“先搬代码，再沿用旧抽象”。

## 5. M2：5GC Domain Model

计划建立：

```text
docs/architecture/domain-model.md
docs/design/state-machine.md
```

重点对象预计包括，但尚未冻结：

```text
UE identity / subscriber-facing identity
registration / authentication / security context
PDU Session / SM context
DNN / S-NSSAI / QoS
PFCP / user-plane resource relationship
connectivity / traffic validation
```

目标是得到稳定的 reference domain semantics，而不是复制 Open5GS 内部 C struct。

## 6. M3：Open5GS Semantic Alignment

计划建立：

```text
docs/design/open5gs-alignment.md
```

至少记录：

```text
upstream Open5GS baseline/ref
which state/lifecycle semantics are referenced
mapping from Open5GS concepts to ca-5gc-sim domain concepts
intentional simplifications
intentional divergences
upgrade/review rule
```

该阶段需要基于实际 Open5GS 源码/文档核对，不能凭记忆冻结字段或状态。

## 7. M4：Capability / Observation

计划建立：

```text
docs/design/capabilities.md
docs/design/observations.md
```

必须与当前 ConnectionAgent 边界一致：

```text
Agent -> ca-mcp -> RuntimeHost -> ca-runtime

ca-runtime
  -> Provider Adapter / ObservationSource
  -> ca-5gc-sim / ca-sandbox fact surface as appropriate
```

Sandbox MCP 仍是退役目标；本仓不会因为 simulator 独立拆仓而重新建立 Agent-facing MCP authority。

## 8. M5：Sandbox Simulator Migration

计划建立：

```text
docs/migration/sandbox-simulator-extraction.md
```

迁移必须按：

```text
inventory
-> target ownership
-> semantic mapping
-> compatibility
-> consumer migration
-> acceptance
-> legacy deletion
```

当前 `ca-sandbox/simulator` 仍是现有实现来源；在 replacement 闭环前不得先删除。

## 9. 当前禁止事项

在 M1-M3 正文冻结前，不做：

```text
直接复制 ca-sandbox/simulator 代码进新仓后再说
把 Open5GS 内部 struct 当 public schema
新增 Sandbox MCP 依赖
让 ca-5gc-sim 拥有 Runtime Outcome / Predicate verdict / Tool eligibility
建立第二份 Observation/GroundTruth authority
为了占位创建空目录/空规范
```

## 10. 当前验收判断

```text
Documentation governance  PASS
Architecture design       NOT RUN
Open5GS alignment         NOT RUN
Migration readiness       NOT RUN
Code / tests              NOT STARTED
```

只有对应 canonical 文档 Accepted，且后续实现/行为证据满足相应 Gate，才能把阶段标记为完成。
