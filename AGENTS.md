# AGENTS.md

本文件适用于 `ca-5gc-sim` 全仓。

## 1. 修改前必读

按顺序阅读：

1. `docs/WORK.md`
2. `docs/README.md`
3. `docs/DOCUMENTATION.md`
4. 与当前任务直接相关的 architecture/design/ADR/migration canonical 正文；
5. 任何 machine contract 修改先读 `docs/design/versioning-and-compatibility.md`；进入 S0 时读 `docs/design/contract-gate.md`；进入 S2 时必须再读 `docs/design/owner-local-core.md`；进入 process preparation 时读 `docs/design/process-and-bindings.md`；进入 S3～S5 读 `docs/design/cross-repo-integration.md`；进入 S6 读 `docs/design/reliability-e2e.md`；进入 S7 读 `docs/design/legacy-removal.md`；最后再结合 `docs/migration/implementation-plan.md`、`docs/migration/machine-contract-ledger.md`、`docs/migration/phase-acceptance.md`、`docs/migration/acceptance-evidence.md`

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

一次性调查、review、prompt、短期 inventory 优先留在 Issue/PR/review/local scratch；只有跨多个 PR/Agent 的长期实施工作才进入 `docs/migration/` 或经 `docs/DOCUMENTATION.md` 登记的 `docs/work/<workstream>/`，结束后提炼到 canonical 正文并清理过程件。

## 3. 目录职责

```text
docs/architecture/ = 稳定边界、ownership、authority、domain high-level model
docs/design/       = ca-5gc-sim 自己拥有的具体契约和行为
docs/decisions/    = ADR / why
docs/migration/    = legacy -> target 的实施、依赖台账、验收、证据、兼容和删除 Gate
schemas/           = 本仓 owning 的 canonical JSON Schema / OpenAPI / fixtures
docs/WORK.md       = current truth about progress/readiness
```

不要把 migration checklist 塞进 architecture，也不要把当前实现完成度写进长期 design 语义。

## 4. Cross-repo authority

本仓不得重新定义：

```text
ca-runtime execution / Outcome / Predicate verdict / Tool eligibility
ca-mcp Agent-facing MCP semantics
ca-sandbox Environment generation / deterministic scheduler / Sandbox-owned control facts
ca-lab process / resource materialization
ca-benchmarks Benchmark Case / GroundTruth / FaultProfile authoring
ca-benchmark-engine Intervention orchestration / Oracle / Validity / Verdict
ca-service-fabric Network Observation / protocol-boundary enforcement / BoundaryFaultReceipt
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
clear separation of 5GC Source Fact / Network Observation / Benchmark GroundTruth / Runtime Outcome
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

实施与验收额外遵守：

```text
implementation plan defines delivery order
phase-acceptance defines stable caseIds and required behavior
acceptance-evidence defines proof shape
WORK records only actual execution results
```

`BLOCKED` / `NOT_RUN` / `ENVIRONMENT_BLOCKED` 不能写成 PASS。组件或 mock 通过不能替代要求 CROSS_REPO/SYSTEM_E2E 的 case。

## 8.1 Machine schema

C2/C6/process 已有 canonical schema，owner HTTP 已有 OpenAPI 后：

```text
schema field/wire shape
  > prose example

Accepted semantic design
  = schema 含义 / authority / invariants 的解释来源

schema present
  != producer implemented
  != consumer integrated
  != VERIFIED
```

修改 `schemas/**` 时必须先按 `docs/design/versioning-and-compatibility.md` 分类 NON_WIRE / EXACT_PROFILE_CHANGE / CONTRACT_BREAKING / API_PROFILE_BREAKING，并同时检查：

```text
docs/design/observations.md   # C2
docs/design/capabilities.md   # C6
schemas/v1alpha1/fixtures/
schemas/v1alpha1/fivegc-sim.openapi.yaml
schema.lock/profile digest impact
docs/WORK.md
known Runtime/Sandbox/Fabric consumers
```

禁止在 Go 实现里另起一套长期 DTO 再让 schema 追着代码改。实现应由 canonical schema/profile 驱动，或至少通过 contract tests 证明完全一致。

## Cross-repository Documentation Governance

跨仓统一文档治理以 `odango-chan/connectionagent/docs/documentation.md` 的 **跨仓统一文档治理 Profile** 为基线。本仓可以补充更严格的本地规则，但不得建立冲突的第二套生命周期或 authority 模型。

执行文档任务时遵守：

- `README.md` 只做仓库定位、Quick Start 和导航，不复制第二套架构正文；
- `docs/README.md`（存在时）是文档地图和固定阅读顺序；
- `docs/DOCUMENTATION.md`（存在时）维护本仓 Canonical Source Map、目录职责和局部例外；
- `docs/WORK.md`（存在时）是当前实现/readiness/blocker/acceptance evidence 的唯一 live source，不承担长期设计 authority；
- 长期边界/ownership 放 `docs/architecture/`，本仓实现契约放 `docs/design/`，why 放 `docs/decisions/`，迁移/compatibility/acceptance 放 `docs/migration/`，示例放 `docs/examples/`；没有内容时不为模板创建空目录；
- canonical prose 的设计状态统一为 `Draft | Proposed | Accepted | Deprecated`；`Accepted` 只表示 human-readable development baseline，不等于代码已实现、machine contract ready、integration ready 或 VERIFIED；
- 新建文档前先搜索现有 canonical topic；已有正文则原地更新，不创建 `final/latest/v2/detailed-design/review` 等平行副本；
- machine schema/public types/executable behavior/canonical fixture/immutable result 高于 prose；发现冲突时修 canonical contract/prose，不以 consumer 文档或示例覆盖 owner authority；
- 一次性 review、prompt、短期 inventory 优先留在 PR/Issue/review/local scratch；需要跨多个 PR/Agent 的长期实施工作再进入 migration/workstream 机制；
- 现存目录、状态或重复文档问题属于治理债务；除非当前任务就是 documentation-governance cleanup，不顺手大规模搬迁/重命名旧文档；
- 文档变更后运行本仓已有的 docs/link/schema validation；没有自动检查时至少核对 canonical source、相对链接、状态元数据和引用闭合。未实际执行的 Gate 必须报告 `NOT RUN`，不得写成 PASS。



## 9. Go Repository Layout

跨仓 Go source-layout authority 是 `odango-chan/connectionagent/docs/engineering/go-repository-layout.md`。

本仓已初始化 `go.mod` 并进入实现阶段：S0 Contract Gate 与 S2 Owner-local Core 已落地，正式 `cmd/ca-5gc-sim`、process/C2-C6 HTTP 与 C1/C3 production consumer 也已存在。Go layout 仍以 `docs/design/contract-gate.md` 和中央 profile 为约束；后续新增目录或 public package 不得绕过既有 layout/contract Gate。当前采用：

```text
repository class = application
cmd/<binary>/    = executable composition only
internal/**      = simulator implementation by default
public package   = none by default
pkg/             = forbidden
```

S0 已落地：

```text
internal/contractcodec/
internal/contracttest/
```

S2 及后续 process preparation 已实际出现：

```text
cmd/ca-5gc-sim/
internal/world/
internal/amf/
internal/smf/
internal/upf/
internal/pfcp/
internal/fact/
internal/operation/
internal/endpoint/
internal/fixture/
```

只有出现真实跨仓 Go consumer、明确 compatibility commitment 和 owner contract 时，才允许新增 public package。`go.mod` 初始化必须与 `connectionagent/configs/go-repository-layout.json` 的 application profile 同步，并运行中央 Go layout validation。若中央 profile 尚未合入，则 S0 不得宣告最终 PASS。


## 10. Zero-context Implementation Rule

代码任务默认按 `docs/migration/implementation-plan.md` 的 S0～S7 顺序执行。S0 的具体实现规则以 `docs/design/contract-gate.md` 为准；S2 的具体实现规则以 `docs/design/owner-local-core.md` 为准；正式进程、配置、C2/C6 HTTP 与 external binding seam 以 `docs/design/process-and-bindings.md` 为准；S3～S5、S6、S7 分别以 `cross-repo-integration.md`、`reliability-e2e.md`、`legacy-removal.md` 为施工正文。

开始跨仓 adapter 前必须先检查 `docs/migration/machine-contract-ledger.md`。如果依赖标记为 `BLOCKED`：

```text
可以：
  写内部 port/interface
  写 owner-neutral adapter skeleton
  写 component test
  等 owner fixture 后写 consumer contract test

不可以：
  自己发明 owner wire DTO
  复制第二份 schema authority
  用 mock 冒充跨仓 PASS
  用 wall clock/sleep 替代 deterministic scheduler
```

每个实现阶段结束时按 `docs/migration/phase-acceptance.md` 跑对应 case，并按 `docs/migration/acceptance-evidence.md` 保存原始证据。没有证据的“看起来能跑”不算完成。


## 11. S2 Owner-local Core Rule

S2 只实现本仓 owner-local production core，不借机发明正式 process/binding。

必须保持：

```text
one world.Store = one materialized world
world.Store alone owns worldRevision
FactReader is read-only
OperationService separates acceptance/prestate/dispatch/wait
ImmediateLocalFabric has no drop/delay/reorder/fault
TestScheduler has no wall-clock authority
old-generation callback commits fail closed
historical OperationResult is immutable
```

S2 本身不要求 `cmd/ca-5gc-sim`、HTTP/readiness/Environment binding；这些已在 S2 PASS 后按 `docs/design/process-and-bindings.md` 的 Process Preparation 落地。进入 S3+ 时，以 ledger 的当前 owner readiness 为准；未达到对应 acceptance case 所需 readiness 的依赖必须保持 `BLOCKED / NOT_RUN`，不得用 local adapter 或 mock 冒充跨仓 PASS。


## 12. Process / Binding Rule

首片采用：

```text
one ca-5gc-sim process = one live world
C2/C6 owner API = HTTP + canonical JSON
ProcessConfig/Identity/Health/Reset/Error = canonical JSON Schema
HTTP route/status/body binding = OpenAPI 3.1
Lab owns process lifecycle
Sandbox owns Environment/scheduler semantics
Service Fabric owns simulated delivery/Network Observation
Runtime owns ProviderBinding/Outcome/Reconcile
```

生产进程禁止自动 fallback 到 S2 的 TestScheduler / ImmediateLocalFabric。任何 C1/C3/C4/C7 owner binding 未达到当前 ledger 对相应 acceptance case 的 required readiness 时，都不得自行发明 wire contract，也不得把 local consumer PASS 升级为 CROSS_REPO PASS。

HTTP transport cancellation不得改写已经越过 backend dispatch barrier 的 C6 operation lifecycle。


## 13. Local Verification Rule

本仓**不以 GitHub Actions / 远端 CI 作为默认开发与验收执行环境**。

所有实现阶段在提交、合并或把 acceptance case 标记为 `PASS` 前，必须由执行者在本地工作区真实运行对应命令并检查结果。默认至少包括：

```text
go test ./...
go vet ./...
```

进入含并发/状态机的实现阶段后，按设计要求额外运行：

```text
go test -race ./internal/...
阶段 canonical design / implementation-plan / phase-acceptance 要求的 targeted tests
中央 Go repository layout validator（首次初始化 go.mod 或 layout 变化时）
```

规则：

- 不创建、依赖或等待 GitHub Actions 来替代本地验证；
- 本地测试失败时先修复并重跑，不把未经执行的结果写成 PASS；
- 本地环境缺依赖、工具链或跨仓运行条件时，明确记录实际 blocker，并把对应 case 保持为 `BLOCKED / NOT_RUN / ENVIRONMENT_BLOCKED`；
- 不以静态阅读、远端 status、mock、编译猜测替代要求的真实本地执行；
- 提交前至少记录本轮实际执行的命令与结果；验收证据仍遵循 `docs/migration/acceptance-evidence.md`。


### WORK 刷新模板（必须原位刷新，不追加日志）

每次完成实现、验收、blocker 变化或 scope 关闭时，只按下面模板刷新现有区块：

```markdown
# <repo> 当前工作状态

Updated: YYYY-MM-DD

## 1. Overall

一句话说明当前阶段与最主要剩余工作。

## 2. Current scope matrix

| Scope | Implementation | Acceptance | Remaining |
| --- | --- | --- | --- |
| <scope> | NOT_STARTED / PARTIAL / IMPLEMENTED | NOT_RUN / BLOCKED / FAIL / PASS | <一句话；完成则写 —> |

## 3. Open work

### P0
- <当前必须先完成的 1～5 项>

### P1
- <后续项；没有则省略>

## 4. Blockers

- <blocker -> owner/dependency -> 解除条件>
- 无 blocker 时写 `None.`

## 5. Next actions

1. <下一步>
2. <下一步>
3. <下一步>

## 6. Authority / evidence links

- Design: <canonical path>
- Acceptance: <matrix/ledger path>
- Latest evidence: <artifact locator>
- Cross-repo owner: <owner WORK/path，若适用>
```

刷新规则：

- **实现进度变化**：改 `Current scope matrix` 对应行；不要追加“implementation update”段落。
- **case 执行完成**：改对应行的 `Acceptance`，必要时更新 `Latest evidence`；不要把完整 run report 粘进 WORK。
- **出现 blocker/解除 blocker**：原位修改 `Blockers`；解除后删除旧 blocker，不保留历史说明。
- **阶段关闭**：从 `Open work` 删除该项，并把 matrix 改为 `IMPLEMENTED/PASS` 或 `VERIFIED` 对应事实；不要追加“阶段完成记录”。
- **下一步变化**：直接重排 `Next actions`；旧顺序不保留。
- **设计/契约变化**：先改 canonical design/ADR/schema，再更新 WORK 当前状态；WORK 不承载设计正文。
- **跨仓依赖变化**：引用 owner 当前状态，不复制 owner 的整张状态表。

除非是在新增一个全新的当前 scope，否则 WORK 更新默认应表现为**替换/删除现有内容**，而不是增加文件长度。


## WORK.md v2 — 当前状态文档硬规则

`docs/WORK.md` 只描述当前事实，不承担工程日志、历史时间线或完整验收报告。WORK 只回答：当前职责、总体状态、已完成、未完成、blocker、下一步。

统一状态：
```text
Design:          PROPOSED | ACCEPTED
Implementation:  NOT_STARTED | PARTIAL | IMPLEMENTED
Acceptance:      NOT_RUN | BLOCKED | FAIL | PASS
Roll-up:         VERIFIED | DEFERRED | RETIRED
```
`ACCEPTED != IMPLEMENTED`；`IMPLEMENTED != PASS`；只有 REQUIRED acceptance 全部 PASS 才能写 `VERIFIED`。

禁止在 WORK 末尾追加按日期排列的实施日志、完整测试输出、临时目录/端口、旧 correction、raw evidence、architecture/design/ADR 正文。历史过程由 Git/PR/Issue 保留，raw evidence 放 `artifacts/acceptance/<run-id>/`，active migration detail 放 `docs/migration/` 或 `docs/work/<workstream>/`。

WORK 目标约 200～300 行；超过 400 行必须先治理再追加。状态变化时原位改写旧结论；关闭项从 Open work 删除；跨仓 owner live status 只引用，不手抄第二份。

### WORK 刷新模板（必须原位刷新，不追加日志）

```markdown
# <repo> 当前工作状态

Updated: YYYY-MM-DD

## 1. Overall
一句话说明当前阶段与最主要剩余工作。

## 2. Current scope matrix
| Scope | Implementation | Acceptance | Remaining |
| --- | --- | --- | --- |
| <scope> | NOT_STARTED / PARTIAL / IMPLEMENTED | NOT_RUN / BLOCKED / FAIL / PASS | <一句话；完成则写 —> |

## 3. Open work
### P0
- <当前必须先完成的 1～5 项>
### P1
- <后续项；没有则省略>

## 4. Blockers
- <blocker -> owner/dependency -> 解除条件>
- 无 blocker 时写 `None.`

## 5. Next actions
1. <下一步>
2. <下一步>
3. <下一步>

## 6. Authority / evidence links
- Design: <canonical path>
- Acceptance: <matrix/ledger path>
- Latest evidence: <artifact locator>
- Cross-repo owner: <owner WORK/path，若适用>
```

刷新规则：实现变化改 matrix；case 执行只更新 Acceptance 和 evidence locator；blocker 原位增删；阶段关闭删除 open item；下一步直接重排；设计变化先改 canonical；跨仓依赖只引用 owner 当前状态。
除非新增全新当前 scope，否则 WORK 更新默认应让文件长度持平或缩短。


### 现有 WORK.md 迁移流程（先迁移，再压缩）

对已经膨胀的 `docs/WORK.md` 做治理时，**禁止直接摘要后覆盖原文件**。必须按以下顺序执行：

```text
1. Inventory
   - 读取改动前完整 WORK
   - 标出每一段当前唯一承载的信息

2. Classify
   - 当前状态 / open work / blocker / next action -> 留在 WORK
   - 稳定语义 / 长期约束 -> architecture/design
   - 决策原因 -> ADR
   - 仍在进行的迁移细节 -> migration/workstream
   - acceptance case 当前结果 -> acceptance ledger/matrix
   - raw evidence / run detail -> artifacts/acceptance
   - 已结束的纯过程流水 -> Git/PR/Issue history

3. Migrate before delete
   - 某段若仍是唯一的人类可读 authority/index，先迁移到正确 canonical 文档
   - 确认目标文档存在且引用可追踪后，才允许从 WORK 删除
   - 不得用“Git 里还能找”替代尚未迁移的当前 authority

4. Verify
   - 检查 caseId / evidence locator / canonical links 没有丢失
   - 检查没有把历史 PASS 冒充 current PASS
   - 检查跨仓 owner 状态改为引用而不是复制

5. Compact
   - 最后才按 WORK v2 六区块模板重写 snapshot
   - compact 后 WORK 只保存 current truth
```

迁移时必须保留的信息类型：
- 仍被 acceptance matrix 引用的 case/result/evidence locator；
- 尚未进入其他 canonical 文档的稳定约束或边界；
- 当前 migration/cutover 的执行条件、删除 gate、兼容条件；
- 当前 blocker 的解除条件；
- 仍需后续复验的历史 evidence 基线。

可以直接依赖 Git history 而不另建 archive 的内容：
- 已关闭且已被当前结论完全取代的逐日修复流水；
- 临时端口、PID、scratch 目录等一次性执行细节；
- 已有 immutable artifact 保存的完整 stdout/stderr；
- 已被 canonical ADR/design 吸收的讨论过程。

**判断不清时默认先迁移/保留，不默认删除。**
