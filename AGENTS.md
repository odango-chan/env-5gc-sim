# env-5gc-sim 仓库协作规则

## Scope

`env-5gc-sim` 是 deterministic reference 5GC simulator owner，负责模拟 5GC domain state / NF behavior / domain fact source。它不是 Runtime、Benchmark、Sandbox、Service Fabric 或真实 5GC Provider 的第二 authority。

## Mandatory reading

每项非纯格式化工作都先读：

1. `docs/WORK.md` — 当前状态与已知限制；
2. `docs/README.md` — canonical source map；
3. `docs/DOCUMENTATION.md` — 文档治理与 ownership；
4. `docs/TRACEABILITY.md` — 本仓 scope 到 contract/code/test/acceptance/evidence 的索引。

再读当前改动直接涉及的 architecture/design/schema/acceptance 文档。修改 machine contract 时必须读 `docs/design/versioning-and-compatibility.md` 与 `docs/design/contract-gate.md`；修改 process/binding、owner core、跨仓集成或可靠性时，分别读对应的 `process-and-bindings.md`、`owner-local-core.md`、`cross-repo-integration.md`、`reliability-e2e.md`。S7 仅在迁移/删除范围内参考 `legacy-removal.md`。验收时查 `phase-acceptance.md` 和 `acceptance-evidence.md`。已完成迁移计划与依赖快照是历史资料，当前状态不从中推断。

canonical 文档与代码冲突时，先判断 design drift / implementation drift / migration intermediate state，再修正确 owner；不要自行选一边成为新 authority。

## Ownership invariants

本仓不得重新定义：

- Runtime execution / Outcome / Predicate verdict / Tool eligibility；
- Agent-facing MCP；
- Sandbox Environment generation / deterministic scheduler / control facts；
- Lab process/resource lifecycle；
- Benchmark Case / GroundTruth / FaultProfile / Oracle / Validity / Verdict；
- Service Fabric Network Observation / protocol-boundary enforcement；
- real 5GC integration；
- cross-repo architecture。

需要这些语义时引用 owner contract，只在本仓定义 simulator owner-local 部分。

## Protocol Codec ownership (2026-12-03 reset)

Mock AMF must not own a parallel NAS or N2 Codec implementation. The only target is the Free5GC-backed Go facade in ca-client-tools/protocol/codec, shared in-process by Provider and Mock AMF. Track the migration in env-5gc-sim#92, with the facade in ca-client-tools#55 and central decision in ca-agent-next#197.

- NAS family-level Decode covers Create C1/C2/C3, Modify C9/CA/CB/CC/CD, Release D1/D2/D3/D4.
- N2 SM Transfer family-level Decode covers Setup / Modify / Release Request and Response roots.
- Use the same facade's Encode helpers for trusted Mock AMF protocol construction; do not write local APER offsets or fallback encoders.
- Do not add per-message Tools, Python Worker / IPC, local NAS/N2 codecs or compatibility wrappers.
- The existing protocol/nas5gsm and internal/mockamf/n2transfer code in main is deprecated pending consumer migration. Preserve raw fixtures and C Oracle evidence; delete duplicate executable code after the shared facade is available.
- Do not modify env-openamsm upstream.

## Open5GS alignment

Open5GS 是语义参考，不是源码模板。

修改 Open5GS-aligned 状态/生命周期前必须：

1. 核对实际 upstream source/docs；
2. 在 `docs/design/open5gs-alignment.md` 记录 baseline/ref 与映射；
3. 区分 upstream implementation detail 与 env-5gc-sim stable domain concept；
4. 对 intentional simplification/divergence 明确记录；
5. 不凭记忆发明字段或状态。

## Simulator hard rules

目标是 deterministic reference simulator，不是完整复刻 Open5GS。优先保证 stable domain semantics、deterministic transitions、reproducible fixtures、fault-controllable behavior 和 observable current state。

当前产品验证主线是 `env-open5gs` + `env-5gc-real`。本仓保持 stable deterministic reference backend / maintenance mode；新增 simulator 能力应服务确定性回归、故障复现或明确的 simulator contract，不追随真实 Open5GS 功能逐项扩展。不得因此删除现有确定性语义或模拟能力。

必须保持事实边界：

```text
5GC Source Fact != Network Observation != Benchmark GroundTruth != Runtime Outcome
```

simulator 内部状态不得自动升级为跨仓 public contract。

从 legacy simulator 迁移必须按：

```text
inventory -> target design -> mapping -> compatibility
-> consumer migration -> acceptance -> delete legacy
```

不得先复制/删除再补设计。

## Machine contract

schema / OpenAPI / profile 已存在时：

```text
schema field / wire shape > prose example
schema present != producer implemented != consumer integrated != VERIFIED
```

修改 `schemas/**` 前按 `docs/design/versioning-and-compatibility.md` 分类，并同步检查 schema fixtures、OpenAPI、lock/profile digest、对应 design、WORK 与已知 consumers。

禁止在 Go 里另起长期 DTO 再让 schema 追代码；实现必须由 canonical contract 驱动或通过 contract tests 证明一致。

## Implementation gates

实现默认按 S0～S7 顺序推进。跨仓 adapter 前检查 `machine-contract-ledger.md` 中冻结的 contract 边界；它是历史快照，live readiness 必须向 owning repo 确认。

依赖为 `BLOCKED` 时可以写 owner-neutral port/interface、adapter skeleton 和 component tests；不可以：

- 发明 owner wire DTO；
- 复制第二份 schema authority；
- 用 mock 冒充 CROSS_REPO/SYSTEM_E2E PASS；
- 用 wall clock/sleep 替代 deterministic scheduler。

每阶段结束按 `phase-acceptance.md` 跑对应 case，并按 `acceptance-evidence.md` 保存证据。

## S2 / process invariants

Owner-local core 必须保持：

- one `world.Store` = one materialized world；
- `world.Store` 独占 `worldRevision`；
- `FactReader` read-only；
- `OperationService` 分离 acceptance/prestate/dispatch/wait；
- `ImmediateLocalFabric` 无 drop/delay/reorder/fault；
- `TestScheduler` 无 wall-clock authority；
- old-generation callback commit fail closed；
- historical `OperationResult` immutable。

正式 process/binding：

```text
one process = one live world
C2/C6 owner API = HTTP + canonical JSON
route/status/body = OpenAPI 3.1
Lab owns process lifecycle
Sandbox owns Environment/scheduler
Service Fabric owns simulated delivery/Network Observation
Runtime owns ProviderBinding/Outcome/Reconcile
```

production process 禁止 fallback 到 TestScheduler / ImmediateLocalFabric。依赖 readiness 不足时保持 `BLOCKED / NOT_RUN`，不得用 local adapter 升级为跨仓 PASS。

## Go layout

Repository class = `application`。

```text
cmd/<binary>/ = executable composition only
internal/**   = simulator implementation by default
public package = none by default
pkg/          = forbidden
```

新增 public package 必须有真实跨仓 Go consumer、明确 compatibility commitment 与 owner contract，并同步 central Go layout profile。

## Local validation

默认本地执行，不用 GitHub Actions 代替开发/验收：

```bash
go test ./...
go vet ./...
```

并发/状态机相关阶段按 design 额外运行：

```bash
go test -race ./internal/...
```

以及阶段要求的 targeted tests / central Go layout validator。环境不足时记录 `BLOCKED / NOT_RUN / ENVIRONMENT_BLOCKED`；静态阅读、远端 status、mock 或编译猜测不能替代要求的真实执行。

## Documentation & WORK

详细规则以 `docs/DOCUMENTATION.md` 为准。

- README 只导航；一个主题一份 canonical source。
- `docs/WORK.md` 只保存 current snapshot，状态原位刷新，不追加日期流水。
- 已膨胀 WORK 按 `Inventory -> Classify -> Migrate before delete -> Verify -> Compact`；唯一 authority/index 先迁移再删除。
- implementation plan 定义交付顺序；phase acceptance 定义 stable caseId；acceptance evidence 定义 proof shape；WORK 只记录实际结果。
- `Accepted != implemented != PASS != VERIFIED`。
- 跨仓 live status 只引用 owner，不复制第二份。
- 不创建 `v2/final/latest/new` 平行正文。

## Implementation traceability

非纯格式化任务在读取 `docs/WORK.md` 后必须读取 `docs/TRACEABILITY.md`。每个 WORK scope 必须能沿 canonical contract -> production code/schema -> focused test -> acceptance case -> stable evidence 查证。

- IMPLEMENTED 没有 production locator 不算追溯闭环；
- PASS/VERIFIED 没有 case/evidence locator 不算追溯闭环；
- S3-S6 不得用 mock/component evidence 替代要求的 CROSS_REPO/SYSTEM_E2E；
- code/schema/test/case/evidence 任一变化，同 change set 更新 implementation traceability index。

- Evidence locator 只允许 repo-relative artifact/manifest、CI/release artifact identity 或显式跨仓 `owner-repo:path`；禁止本机绝对路径作为唯一证明。
- 没有真实 evidence 时保持 `NOT_RUN / BLOCKED / ENVIRONMENT_BLOCKED`；代码/单测存在不等于 acceptance PASS。

## Issue / audit trail discipline

发现本仓或其他仓存在**可执行的问题/需求/缺口**（包括实现缺陷、产品/工程需求、feature/change request、文档漂移、缺失 contract/test/evidence、治理遗漏、cleanup/technical debt）时，不得只留在聊天、WORK 或提交说明里：

- 先在真正 owning repository 搜索现有 open Issue；已有等价 Issue 时复用并补充新证据，不重复创建。
- 没有等价 Issue 时，在 owner 仓创建 Issue；跨仓问题以 authority/code owner 仓为主 Issue，consumer 仓直接引用。只有 consumer 自身存在独立实施/验收工作时才额外建 local Issue。
- Issue 至少写清：Observed evidence/locator、Expected/target、影响范围/相关仓、owner、关闭条件/acceptance；blocker 还要写 blocking contract/file 与解除条件。
- 当前任务会修复时，Issue 应在修复前或最迟与第一笔修复提交同时建立；实施 commit message/body 必须引用 Issue（同仓可用 `#N`，跨仓用 `owner/repo#N`）。
- **提交代码不等于可以关 Issue。** 只有修复已进入目标分支，并完成该问题要求的 local/focused/acceptance Gate 后才能关闭。
- 关闭前在 Issue 留下 resolving commit(s)、实际执行的 test/acceptance result、stable evidence locator，以及仍未覆盖的 scope；若只完成部分条件，保持 Issue open。
- 若发现的问题不属于当前任务 scope，不要顺手扩大实现范围；创建/更新 Issue 后保留 open，交给后续 workstream。
- Issue 负责 actionable tracking / 历史审计；`WORK.md` 仍只保存 current snapshot，`TRACEABILITY.md` 仍负责 contract -> code -> test -> acceptance -> evidence。关闭 Issue 不能替代 WORK/TRACEABILITY 同步。
- `WORK.md` 不维护 `Open work` / `Next actions` prose backlog；actionable work、需求与 blocker 进入 owner Issue，WORK 只保留状态与 Issue ref。

## Delivery

保留不相关修改。提交前记录实际执行的命令与结果；没有证据的“看起来能跑”不算完成。

## Agent scratch / temporary storage

本机 `/tmp` 可能是容量有限的 RAM-backed tmpfs。大下载、依赖缓存、解压目录、构建中间产物、浏览器/测试数据、artifact，以及需要跨多个命令保留的状态不得默认放在 `/tmp`。

```bash
AGENT_TMP="${CA_AGENT_TMPDIR:-$PWD/.agent-tmp}"
mkdir -p "$AGENT_TMP"
export TMPDIR="$AGENT_TMP"
export TMP="$AGENT_TMP"
export TEMP="$AGENT_TMP"
```

- 若设置 `CA_AGENT_TMPDIR`，优先使用该目录；它应位于容量充足、非 tmpfs 的磁盘；
- 未设置时使用仓库内 `.agent-tmp/`；
- `/tmp` 只用于小型、短生命周期、随时可丢弃的文件；
- 调试、恢复或跨命令需要的中间状态不要只存在 `/tmp`；
- 长时间或大 IO 任务开始前检查可用空间；
- 只清理由当前任务创建的 scratch；不得扫描、停止或删除其他任务、用户或 Agent 的进程、文件或临时目录。

