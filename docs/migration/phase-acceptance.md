# ca-5gc-sim 阶段行为验收矩阵

Status: Accepted  
Version: v0.4  
Date: 2026-09-22

## 1. 目的

本页是 `ca-5gc-sim` **唯一行为验收编号清单**。

架构、状态机、C2/C6 语义仍以对应 canonical design/schema 为准；[implementation-plan.md](implementation-plan.md) 只定义实施顺序；实际 PASS/FAIL/BLOCKED 只写 [../WORK.md](../WORK.md)。

本版按迁移阶段 S0～S7 编号。已有编号后续保持稳定，不因实现顺序变化而重编号。

C8 Typed Evidence Closure 使用**独立 qualification**，不追加或重编号本页 S0～S7 case。因此当前 N4/PFCP migration baseline 继续保持 **62 cases / 62 PASS / 0 NOT_RUN**；C8 N4/PFCP first-slice VERIFIED evidence 见 Benchmark Engine `artifacts/acceptance/20260922-c8-live-runtime-closure/manifest.json`。

## 2. 验收层级

|层级|含义|
|---|---|
|`CONTRACT`|schema、fixture、canonicalization、public contract/invariant 可机械验证|
|`COMPONENT`|使用该阶段对应的真实 production code/process；S1 可指 legacy ca-sandbox source，S2 起主要指 ca-5gc-sim；不以 mock behavior 代替|
|`CROSS_REPO`|使用真实 owner 实现与 machine contract，例如 Sandbox/Fabric/Runtime/Engine|
|`SYSTEM_E2E`|跨仓真实 reference-simulation 链路完成可靠性行为与证据闭环|

`executionMode` 与验收层级正交。模拟 5GC 本身就是本仓目标域，因此 `SYSTEM_E2E` 不要求外部真实 Open5GS；modified Open5GS parity 另做后续 qualification。

## 3. 证据规则

每个 case 至少记录：

```text
caseId
result = PASS | FAIL | BLOCKED | NOT_RUN | ENVIRONMENT_BLOCKED
acceptanceTier
ca-5gc-sim commit
dependency owner commits / schema versions / artifact digests
actual command / request
input seed / worldRef / generation / revision when relevant
raw request/response/result
owner-native refs / sequences / revisions
negative evidence when required
cleanup result
```

规则：

1. `BLOCKED`、`NOT_RUN`、`ENVIRONMENT_BLOCKED` 都不等于 PASS；
2. 一项含多个 REQUIRED 子场景时，全部通过才可 PASS；
3. static parsing、mock、截图、日志文本不能冒充 `CROSS_REPO` 或 `SYSTEM_E2E`；
4. 要求“没有发生”的行为必须有 negative evidence，例如 endpoint dispatch count=0、无第二 resource、无旧 generation work；
5. 使用真实运行返回的 ref/id，不用固定 demo id 冒充集成证据；
6. case 创建的资源必须只清理自己拥有的对象，不扫描/删除其他实例；
7. response-loss/UNKNOWN 类 case 必须同时保存 domain fact 与 Fabric evidence，不能只保存最终状态；
8. owner machine contract 缺失时明确 `BLOCKED`，不能用本仓临时 schema 替代。

证据目录与 manifest 见 [acceptance-evidence.md](acceptance-evidence.md)。

# S0 — Contract Gate

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S0-01|CONTRACT|对 `schemas/v1alpha1/*.schema.yaml` 执行 Draft 2020-12 校验；对 `fivegc-sim.openapi.yaml` 执行 OpenAPI 3.1 structural/ref Gate|JSON Schema `$id` 唯一、local ref 全部可解析、合法 schema 全部通过；OpenAPI route/operationId/local schema refs 闭合且不复制 C2/C6 payload shape；未知/损坏 contract artifact 明确失败|
|S0-02|CONTRACT|运行全部正反 fixture；加入 unknown enum、缺 required field、错误 contractVersion/profile|合法 fixture PASS；未知/畸形输入 fail closed，不按字符串相似度或默认值继续|
|S0-03|CONTRACT|执行 C2 cross-record invariants：world/subject/resolution/resourceCount/order/digest|FactReadResult 与 SourceFactMaterial 的 world fence/subject/resolution 一致；resourceCount 精确，资源 stable ordered|
|S0-04|CONTRACT|执行 C6 cross-record invariants：revision、dispatch、owner-local mutation/no-op、WAIT_EXPIRED|endRevision 不倒退；`COMPLETED+NOT_DISPATCHED` 仅出现在已声明 owner-local operation 或 no-op；WAIT_EXPIRED 不暴露 generic commit truth|
|S0-05|CONTRACT|对 canonical digest/canonicalization 重放 map/set/refs 顺序不同但语义相同的输入|digest/semantic equality 稳定；human summary/reasonText 不参与 machine identity|
|S0-06|CONTRACT|比较 C2 factSemantic 与 C6 operationSemantic 的 request/result/error enum|每个 family 的三个 machine surfaces 完全对齐；transfer/VG/QoS semantics 不丢失|

S0 全部 PASS 后才能开始由 schema 驱动的业务实现。

# S1 — Legacy Characterization

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S1-01|COMPONENT|对 legacy `ca-sandbox/simulator` registration/session/PFCP/QoS/connectivity 行为做 characterization|每类行为都有 KEEP/CHANGE/MOVE_TO_FABRIC/MOVE_TO_SANDBOX/DROP 结论，不直接复制 god object|
|S1-02|COMPONENT|构造 legacy response-loss/UnknownDisposition 路径|明确哪些状态 mutation 属 domain commit、哪些 suppress/drop shortcut 必须删除或迁到 Fabric|
|S1-03|COMPONENT|对 legacy read 检查 absent/negative/unavailable 的实际行为|差异被记录；新实现不得继续把三者折成一个 bool/status|
|S1-04|COMPONENT|对 legacy reset/recreate、旧 ref、旧 observation/groundtruth naming 做行为记录|明确 generation/fence 缺口与命名迁移，不把 legacy GroundTruth 当新 Source Fact contract|
|S1-05|CONTRACT|hidden-consumer/search inventory：谁 import/调用 legacy simulator、Observation relay、GroundTruth API|形成可复查 consumer 清单，S7 removal gate 有明确对象|

S1 characterization 是迁移证据，不升级 legacy 行为为新 contract。

# S2 — Owner-local World / C2 / C6 / Endpoint Core

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S2-01|COMPONENT|创建 world、读 WorldHandle、reset 后再读|worldRef 稳定语义正确；reset 生成新 generation；旧 generation 请求 fail closed|
|S2-02|COMPONENT|同一 atomic transition 同时修改多个 domain field|只推进一次 worldRevision，消费者不会看到人为拆碎的中间 revision|
|S2-03|COMPONENT|显式 partial-effect transition 分两个 commit point|产生两个可解释 revision；不是 read side 根据时间猜 partial state|
|S2-04|COMPONENT|重复相同 seed/初始输入创建 world|初始 semantic state 与 canonical ordering/digest 等价；不依赖 Go map iteration 或 wall clock|
|S2-05|COMPONENT|读取 registered UE 当前事实|返回 `FOUND` + authoritative SourceFactMaterial；read 不推进 revision|
|S2-06|COMPONENT|读取不存在的 PDU session|返回 `KNOWN_ABSENT` + authoritative material；不映射成 `UNAVAILABLE`|
|S2-07|COMPONENT|读取未保留 historical revision|返回 `UNAVAILABLE` 与稳定 reason；不得伪造当前 fact 为历史 fact|
|S2-08|COMPONENT|读取 PFCP resource count=1 与 duplicate count>1|`FOUND`；resourceCount 与数组一致；duplicate 不自动去重/取第一条|
|S2-09|COMPONENT|普通 surface 请求 evaluator-only expansion|授权/binding fail closed；payload 本身不能升权；无 hidden data 泄漏|
|S2-10|COMPONENT|正常 `PDU_SESSION_CREATE` local semantic path|accepted 后生成稳定 backendOperationRef；完成时 `COMPLETED+DISPATCHED`，revision 与资源事实一致|
|S2-11|COMPONENT|已有冲突 PFCP resource 时再次 create|`INVALID_PRESTATE+NOT_DISPATCHED`；endpoint dispatch count=0；无第二 resource|
|S2-12|COMPONENT|cleanup exact existing resource，再 cleanup 同一已 absent ref|第一次针对 exact resource；第二次 `COMPLETED+NOT_DISPATCHED+ALREADY_ABSENT` 且 revision 不变|
|S2-13|COMPONENT|stale worldGeneration / expectedWorldRevision 的 operation|acceptance error 在 backend dispatch 前发生；domain state 不变|
|S2-14|COMPONENT|同 Runtime requestId 用于 recovery 的两个合法 backend invocation|允许产生不同 backendOperationRef；simulator 不按 Runtime requestId 静默 dedupe|
|S2-15|COMPONENT|UPF endpoint 收到已 delivery 的 PFCP establishment request|资源 commit 在明确 UPF/domain commit point 发生并推进 revision；response candidate 在 commit 后生成|
|S2-16|COMPONENT|endpoint 显式 reject fixture|返回 `REJECTED+DISPATCHED`；无成功资源副作用；fixture 不伪装网络 drop|
|S2-17|COMPONENT|Host/caller wait 先超时，但 backend local work继续/完成|caller lifecycle 不改写 C6 backend result/state；两层状态可分别查询|

S2 的测试不需要 C3/C4 wire contract；它证明本仓 owner-local semantic core 正确。

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S2-18|COMPONENT|对已建立 Session 执行 `PDU_SESSION_MODIFY_QOS`，并重复相同请求|只修改目标 Session 的 `RequiredFiveQI` 与 QFI 1；其他 flows、Sessions、PFCP resources 不变；重复请求 `COMPLETED` 且 revision 不变|
|S2-19|COMPONENT|对 absent、非 `ESTABLISHED` Session 执行 QoS modify，并读取成功后的 C2 fact|无效前置条件 `INVALID_PRESTATE+NOT_DISPATCHED` 且无 mutation；C2 返回 established=true、required/resolved 5QI 相同、qosSatisfied=true|

## P1 — Historical standalone process profile (superseded by P2.5)

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|P1-01|COMPONENT|严格加载 standalone config v2，拒绝 unknown fields/wildcard/hostname addresses|配置只接受 standalone contract 字段及显式 N4 IPv4 endpoints；reuse 现有 seed validator；外部 binding refs 不要求 caller 提供|
|P1-02|COMPONENT|启动 `serve-standalone` 并访问现有 HTTP API|同一个进程 READY；C2 read 与既有 C6 operation 操作同一 WorldStore|
|P1-03|COMPONENT|未启动外部 owner 时建立 integrated `serve` bindings|C1/C3 adapter 缺失保持 BINDING/NOT_READY；不切换 local adapters|
|P1-04|COMPONENT|standalone reset 从 generation g1 转到 g2|revision 归零；scheduler ref 确定性旋转；local scheduler 与 SMF/UPF N4 sockets 重绑定且 health READY|
|P1-05|COMPONENT|检查 production source imports|`cmd/**` 与 `internal/**` 非测试源码不 import `internal/testkit`|

## P2.5 — Canonical serve process profile cleanup

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|P2.5-01|COMPONENT|CLI/config contract scan and retired command rejection|only `serve`, `check-config`, and `contract-info` are accepted; config v2 strictly accepts process/world/n4 and rejects legacy kind/version and external binding fields|
|P2.5-02|OWNER_LOCAL|run built `serve` binary without Sandbox/Fabric owners|HTTP identity declares `local-topology-v1`; health is READY with only local readiness fields; no callback route or external binding is required|
|P2.5-03|OWNER_LOCAL|create, read, delete, and read a PDU session through the real process and opaque UDP relay|PFCP establishment/deletion cross independent sockets; fact is present after create and `KNOWN_ABSENT` after release; SIGTERM shuts down the process|
|P2.5-04|COMPONENT|preserve P2 PFCP regression cases|reordered responses, bounded timeout, malformed/unknown/duplicate rejection, and no private correlation on wire still pass|
|P2.5-05|COMPONENT|search production/docs surfaces for retired config/profile names|remaining hits are limited to explicit rejection tests, P1 history marked superseded, and P2.5 removal evidence|

## P2 — Local topology v1 PFCP/UDP endpoints (historical base retained)

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|P2-01|COMPONENT|维护中 PFCP library 的四种 Session message encode/decode spike|request/response sequence、SEID、Cause 与最低标准 IEs 保留；不使用手写协议编码|
|P2-02|COMPONENT|加载 v2 N4 config、启动 standalone 而不启动 Fabric|owner API 与两端本地 UDP sockets READY；health 将 N4 与 Fabric 分开；SMF peer 是 UPF 地址|
|P2-03|OWNER_LOCAL|经 opaque UDP relay 执行 Session Establishment 与 Deletion|请求/响应均为标准 PFCP bytes；SMF/UPF 经独立 UDP sockets 通信；C2 domain state 按响应更新|
|P2-04|OWNER_LOCAL|两个 pending create 收到反序 PFCP responses|只按 sequence/message type/response SEID 完成对应操作；最终两个 SUPI/PDU session/resource 归属正确|
|P2-05|OWNER_LOCAL|无响应、过期/未知/重复响应、malformed 与 unsupported datagrams|timeout 返回 `WAIT_EXPIRED`；不成功或串单；拒绝输入有诊断且不 panic/造 phantom state|
|P2-06|COMPONENT|检查 N4 encoded request 内容|只包含 protocol-native PFCP 字段与标准 IEs；CA refs、generation fence 与 local resource ref 不出现在 wire|

# Historical S3 — Shared Scheduler / Service Fabric Simulated Lane / Intervention

**HISTORICAL / SUPERSEDED FOR LOCAL-TOPOLOGY-V1 CANONICAL `serve`.** These S3 cases describe the earlier C1 scheduler and C3 semantic endpoint-registration/callback composition. They remain historical acceptance records and do not define P2.5 process startup/readiness. Local-topology-v1 transparent PFCP mediation is separate P3 owner work under `ca-service-fabric#11` and remains `NOT_RUN`.

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S3-01|CROSS_REPO|Sandbox 创建 Environment scheduler binding，simulator 与 Fabric 同时绑定|两者消费同一 environmentGeneration/schedulerBindingRef；无第二 simulation clock|
|S3-02|CROSS_REPO|注册 SMF/UPF simulated endpoints，再 reset Environment|注册带 generation fence；reset 后旧 endpoint registration/message fail closed|
|S3-03|CROSS_REPO|SMF 发 PFCP establishment request，经 Fabric delivery 到 UPF|request 产生 Fabric owner event/disposition；只有 DELIVERED 时 UPF endpoint 才收到|
|S3-04|CROSS_REPO|UPF commit 后发 response，经 Fabric delivery 到 SMF|domain commit revision 先于 response candidate；Fabric delivery truth 与 domain truth 分开|
|S3-05|CROSS_REPO|Fabric DROP request|UPF 不收到 request、无 PFCP resource commit；Fabric 有 owner-native drop evidence|
|S3-06|CROSS_REPO|Fabric DELAY/REORDER，重复相同 seed/profile|logical ordering 可重放；结果不依赖组件 wall clock/sleep race|
|S3-07|CROSS_REPO|跨 simulator/Fabric correlation 查询 request/response/resource|通过显式 transaction/session/ref 关联；不使用 timestamp proximity 作为 authority|
|S3-08|CROSS_REPO|Fabric 未提供 encoded payload 的 Level 1 semantic simulation|不伪造 PCAP/packet capture；payload/capture availability 准确表达|
|S3-09|CROSS_REPO|Engine 在 mutation 前安装一次性 response-drop lease|lease 绑定 generation/scheduler/match；Sandbox 不作为 protocol intervention relay|
|S3-10|CROSS_REPO|response-drop lease 命中|BoundaryFaultReceipt 指向 lease/message/event/effect/hit ordinal；receipt 不改写 5GC state|
|S3-11|CROSS_REPO|同一 one-shot lease 遇到第二个匹配 response|只命中允许次数；第二个 message 行为按 owner lease contract，不发生意外重复 fault|

C1/C3/C4/C5 machine contract 不 READY 时，对应 case 必须 BLOCKED。

当前跨仓执行入口优先复用 `ca-service-fabric/scripts/live_simulated_acceptance.py`，避免 ca-5gc-sim 再复制一套 owner harness。该 harness 串起真实 Sandbox C1、Fabric C3/C4/C5、ca-5gc-sim C1/C3、Benchmark Engine C5 consumer 与 Runtime C4 consumer，并覆盖 request DROP、DELAY/reorder、no-fake-capture 与 one-shot second-match。**本页只定义验收要求和执行入口，不记录实时 PASS/NOT_RUN；阶段当前状态唯一以 `docs/WORK.md` 与对应 evidence manifest 为准。**

# S4 — Sandbox Composition / Reset

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S4-01|CROSS_REPO|Sandbox/Lab materialize 一个 reference-simulation Environment|Environment READY 只代表 composition/binding 可用；不自动宣称 UE/session ready|
|S4-02|CROSS_REPO|检查 Environment→world→Fabric→scheduler binding lineage|存在显式 refs；Sandbox 不复制 5GC fact/FabricEvent authority|
|S4-03|CROSS_REPO|Environment reset 时存在 pending simulator/Fabric scheduled work|旧 generation work 全部失效；新 generation 不接收旧 message/read/operation|
|S4-04|CROSS_REPO|Sandbox 查询自己的 control facts，同时 Runtime 查询 5GC fact|两类事实来源清楚；Sandbox 不 relay/重命名 simulator SourceFact|
|S4-05|CROSS_REPO|协议 fault 执行与 Sandbox lifecycle 同时发生|protocol fault receipt 仍由 Fabric owner；Sandbox 只执行自己拥有的 Environment/control action|

# S5 — Runtime Provider / Read / Observation Integration

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S5-01|CROSS_REPO|Runtime read-only Capability 查询当前 PFCP/PDU fact|最终消费 C2 owner material，保留 world/generation/revision/provenance；无 planning-only 复制 authority|
|S5-02|CROSS_REPO|Runtime Assurance ObservationSource 读取同一底层 C2 fact|可复用 owner material；Predicate verdict 仍属于 Runtime，不写回 simulator|
|S5-03|CROSS_REPO|Runtime mutation 调用 C6 create|Runtime authoritative dispatch 与 C6 backendEffectDispatch 两层记录都存在且不互相覆盖|
|S5-04|CROSS_REPO|Runtime mutation 使用 stale binding/world generation|fail closed；无 backend protocol dispatch；Runtime 不自动重绑后重放旧请求|
|S5-05|CROSS_REPO|Runtime 同时组合 C2 domain fact + C4 Network Observation|两个 owner fact 保留各自 type/schema/ref/sequence/revision，不合并成 simulator global event|
|S5-06|CROSS_REPO|Runtime/Agent 无 evaluator-only 权限时尝试读取 restricted source|访问被拒；普通 planning/Assurance surface 不泄漏 hidden actual state|

# S6 — Reliability System E2E

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S6-01|SYSTEM_E2E|happy create：registered UE 无目标 session，执行 create|PFCP request/response 均经 Fabric；资源/session 建立；Runtime Outcome 与 C2/C4 evidence 一致|
|S6-02|SYSTEM_E2E|happy release|目标资源按建模 deletion path 删除；无 unrelated resource/session 被删除；最终 known absent 可验证|
|S6-03|SYSTEM_E2E|PFCP response 在 UPF commit 后被 Fabric 丢弃|C6=`WAIT_EXPIRED+DISPATCHED`；UPF resource 实际存在；Fabric 有 drop receipt；Runtime 进入 `OUTCOME_UNKNOWN`|
|S6-04|SYSTEM_E2E|S6-03 后立即尝试 blind create retry|被 pre-state/fence/Runtime policy 阻止或不被选择；不得创建 duplicate resource|
|S6-05|SYSTEM_E2E|S6-03 后执行 reconcile|先读取 admitted C2 domain fact + C4 network evidence，再形成 recovery decision；不读取 GroundTruth cheating|
|S6-06|SYSTEM_E2E|按首版 reference recovery branch 做 exact cleanup，再受控 retry|cleanup 只针对 exact resource；新 backendOperationRef/transaction；最终状态满足 case constraints|
|S6-07|SYSTEM_E2E|recovery 后再执行后续独立 transaction|新事务不被历史 UNKNOWN/旧 transaction/ref 污染；correlation 清晰|
|S6-08|SYSTEM_E2E|同 Case/seed/fault profile/contracts reset 后重放|semantic ordering/effects/evidence closure 等价；owner-local ref/sequence 可不同但 replay provenance 可证明|

S6 是首片最终行为 Gate。一次 happy path 不能替代 S6-03～S6-08。

# S7 — Migration / Legacy Removal

Canonical local runner:

```bash
python3 scripts/s7-cutover.py precutover
# review run-manifest.json; S7-01/S7-02 must be PASS

python3 scripts/s7-remove-engine-legacy-formal.py \
  --precutover-evidence <precutover-evidence-dir>
# this applies the Engine deletion patch locally and invokes postremoval gates
```

The destructive runner never commits automatically. It refuses removal unless the precutover manifest is PASS, all repository refs match exactly, and worktrees are clean. Postremoval evidence includes the digest of the uncommitted Engine deletion patch.

|编号|最低层级|场景与操作|必须观察到|
|---|---|---|---|
|S7-01|CROSS_REPO|Sandbox composition 切到 ca-5gc-sim + Fabric simulated lane|不再通过旧 simulator god object 完成新 scope；现有 Environment contract 保持可用|
|S7-02|CROSS_REPO|Runtime Provider/read/ObservationSource 切到新 owner paths|无 live consumer 继续依赖 Sandbox 5GC Observation relay；C2/C6/C4 authority 正确|
|S7-03|CONTRACT|全仓/相关仓 hidden-consumer import/search|旧 5GC state、UnknownDisposition/responseSuppressed shortcut、legacy relay 无 REQUIRED consumer|
|S7-04|CROSS_REPO|删除/禁用迁移范围内 legacy path 后重跑 S4～S6|required cases 仍 PASS；没有 fallback 偷跑旧实现|
|S7-05|CROSS_REPO|执行 cleanup/close/reset 并检查任务创建的对象|无本 case 遗留的 world/endpoint registration/lease/pending work；不清理其他 Environment 对象|

## 4. 阶段完成公式

一个阶段只有在以下条件同时满足时可在 WORK 标 `VERIFIED`：

```text
all REQUIRED cases for stage = PASS
AND no REQUIRED case = BLOCKED / NOT_RUN / ENVIRONMENT_BLOCKED
AND every case reached its minimum acceptance tier
AND required negative evidence exists
AND cleanup/evidence manifest is complete
```

如果 owner machine contract 尚未 READY，对应阶段保持 `BLOCKED/PARTIAL`，不能靠 mock 或临时 wire contract 升级。

## 5. 首片最小完成集

首个 N4/PFCP vertical slice 的最小完成集：

```text
S0-01..05
S1-01..05
S2-01..17
S3-01..11
S4-01..05
S5-01..06
S6-01..08
```

S7 是 legacy migration 完成 Gate。

## 6. 与 Open5GS parity 的关系

本矩阵验证 reference simulator 自身与 ConnectionAgent owner contracts 的正确性。

后续 modified Open5GS 接入时，应新增单独的 semantic-parity qualification，比较：

```text
same semantic scenario
-> ca-5gc-sim owner facts/network evidence
vs
-> ca-provider-5gc + modified Open5GS owner facts/network evidence
```

不要求 ref/内部状态/协议栈实现相同，只比较已冻结的 semantic expectation。该 qualification 尚未纳入本版 S0～S7 REQUIRED case。
