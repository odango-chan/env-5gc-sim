# Simulator Observation Semantics

Status: Accepted

Version: v0.9

Date: 2026-10-01

Machine status: C2 CANONICAL SCHEMA PRESENT / PRODUCER IMPLEMENTED (including PDU_SESSION_ACTIVITY); consumer integration remains downstream

## 1. 目的

本文定义 `env-5gc-sim` 的 5GC source facts、Runtime read-only Capability、Runtime Assurance、Service Fabric Network Observation 与离线评测保真的边界。

核心：

```text
env-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation.
ca-runtime owns observation binding/acquisition governance and Predicate verdict.
ca-sandbox does not relay ordinary 5GC facts in the target architecture.
```

跨仓完整流程见 `odango-chan/connectionagent/docs/simulation-end-to-end.md`；S2 FactReader/SourceFact producer 的 owner-local 实现拓扑见 `owner-local-core.md`；轨迹/离线评测原则见 `odango-chan/connectionagent/docs/trajectory-and-offline-evaluation.md`。

## 2. 四层必须区分

```text
Layer 1 — 5GC Source Fact
  = simulator world 当前真实业务状态

Layer 2 — Network Observation
  = Service Fabric 对协议/网络边界的事实

Layer 3 — Runtime NormalizedObservation / Evidence
  = Runtime 从 admitted fact source 获取并归一化

Layer 4 — Predicate Verdict
  = Runtime 得出 PASS / FAIL / UNKNOWN
```

Agent 还有：

```text
ToolResult = planning input
```

保持：

```text
Source Fact != Network Observation
Source Fact != Runtime Evidence
ToolResult != Predicate verdict
Network Observation != business-state verdict
```

## 3. 5GC fact/read seam

`env-5gc-sim` 应稳定读取：

```text
UE identity/context summary
registration state
security-context summary
AMF session context
SMF/PDU Session context
PFCP/resource summary
QoS flows
user-plane reachability
```

要求：

```text
read-only
no hidden mutation
deterministic for fixed world revision
known absence != unavailable
source/world identity + revision/fence available
evaluator-only Source Fact not leaked through ordinary reads
```

Transport 可以是 typed API / HTTP / gRPC 等，语义不随 transport 改变。

### 3.1 C2 world / fact-read 最小合同

首个 N4/PFCP slice 冻结以下 human semantics：

~~~text
worldRef
worldGeneration
worldRevision
factRef / materialRef
recordFamily / recordType
schema/profile identity
subject/query identity
resolution
value
correlationRefs
~~~

定义：

~~~text
worldRef
  = one materialized simulated 5GC world incarnation

worldGeneration
  = reset/recreate fence
  = Runtime/evaluator must reject stale material from another generation

worldRevision
  = monotonic env-5gc-sim domain-state revision inside one generation
  = advances after committed mutable domain-state change
  != Fabric sequence
  != scheduler sequence
  != global trajectory order

factRef
  = reference to one concrete fact/read material
  = must be resolvable back to its world/generation/revision/type
~~~

Read resolution 至少：

~~~text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE
INVALID_QUERY
~~~

KNOWN_ABSENT 是“权威查询成功且目标不存在”，不是 404-style unknown。

对于同一次 read/material，Agent read-only Capability 与 Runtime Assurance 可以复用同一 source material，但必须保留相同 world/generation/revision/provenance；不能复制成 planning-only 中间记录；模型侧只引用/消费同一 owner-native source material。

### 3.2 C2 设计对象

C2 首版只需要四个 owner-local machine role。这里的名称是设计类型名，不提前冻结最终 schema 文件名或 transport：

```text
WorldHandle
  = 当前 env-5gc-sim world identity / generation / revision view

FactReadRequest
  = 对一个明确 world + subject + fact semantic 的只读查询

FactReadResult
  = 本次查询的 acquisition/result envelope

SourceFactMaterial
  = 查询成功建立的 owner-native authoritative fact material
```

保持：

```text
FactReadResult
  != SourceFactMaterial

UNAVAILABLE / INVALID_QUERY
  -> may have a read-result/audit record
  -> must NOT be promoted into an authoritative SourceFactMaterial
```

只有能够由 source authority 明确建立的：

```text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
```

才形成可供 Runtime/Evaluator 引用的 authoritative Source Fact material。

### 3.3 WorldHandle / fence 语义

首版 machine contract 必须能机械表达：

```text
sourceAuthority = env-5gc-sim
worldRef
worldGeneration
worldRevision
schedulerBindingRef   # external C1 ref; env-5gc-sim does not own its semantics
```

规则：

```text
(worldRef, worldGeneration)
  = one live world fence

worldGeneration
  = equality fence
  = not a cross-world ordering counter

worldRevision
  = monotonic uint-like revision inside one generation
  = advances once for each committed simulator domain-state mutation batch
  = read-only query does not advance revision
  = Fabric message observation/delivery alone does not advance revision
    unless the delivered input causes a simulator domain transition
```

Reset/recreate 必须产生新的 world fence：

```text
new worldRef
or
same logical world identity + new worldGeneration

old generation material
  -> stale for new execution
  -> never silently rebound to the new world
```

新 generation 可以从新的 initial revision 开始；revision 只在同一 generation 内有顺序意义。

### 3.4 FactReadRequest

首片查询至少需要表达：

```text
worldRef
worldGeneration
factSemantic
subjectRef
query parameters
optional exact-revision requirement
caller correlation refs when explicitly supplied
```

首片 semantic 至少覆盖：

```text
registration
PDU/SM session
PFCP resource
```

查询规则：

```text
CURRENT
  -> evaluate against one mechanically identified current worldRevision

AT_REVISION
  -> only valid when that revision is still available/retained
  -> if unavailable, return UNAVAILABLE
  -> never silently fall back to CURRENT
```

`worldGeneration` 不匹配必须 fail closed；不得为了“尽量返回数据”读取当前 generation。

### 3.5 FactReadResult 与 SourceFactMaterial

`FactReadResult` 至少需要机械区分：

```text
resolution:
  FOUND
  KNOWN_ABSENT
  KNOWN_NEGATIVE
  UNAVAILABLE
  INVALID_QUERY

materialRef? / factRef?
worldRef / worldGeneration
evaluatedWorldRevision?
reasonCode?
summary?
```

当 resolution 可以建立 authoritative Source Fact 时，`SourceFactMaterial` 至少包含：

```text
sourceAuthority
factRef
recordFamily
recordType
schema/profile identity + immutable version/digest
worldRef
worldGeneration
worldRevision
subjectRef
query identity
resolution
typed value when applicable
explicit correlation refs when known
content digest when immutable material is retained
access class determined by the serving surface
```

值约束：

```text
FOUND
  -> typed value required

KNOWN_ABSENT
  -> authoritative target absence
  -> no fake zero-value object

KNOWN_NEGATIVE
  -> authoritative negative domain value
  -> preserve its typed negative value/code

UNAVAILABLE
  -> no authoritative fact material

INVALID_QUERY
  -> no authoritative fact material
```

`factRef` 是一份 owner-native fact material 的稳定引用，**不是** UE/PDU/PFCP domain entity identity。Domain entity/subject identity 单独表达，不能靠解析 `factRef` 获得。

### 3.6 Snapshot / consistency 规则

每一份 `SourceFactMaterial` 必须绑定一个明确 `worldRevision`。

如果未来提供 batch read：

```text
same-snapshot batch
  -> all returned materials share one declared worldRevision

multi-read aggregation
  -> each material carries its own revision
  -> consumer must not assume cross-item atomicity
```

禁止：

```text
read session at revision 20
read PFCP at revision 23
-> silently package as if both were revision 23 的同一快照
```

需要一致快照时，由 C2 明确提供 same-revision acquisition，而不是由 Runtime/Benchmark 通过时间邻近猜测。

### 3.7 Ordinary / evaluator-only access

访问级别由**服务面/binding/authorization**决定，不由查询者在 payload 中请求提升。

目标：

```text
ordinary fact-read surface
  -> Runtime read-only Capability
  -> Runtime ObservationSource

evaluator-only source-fact surface
  -> trusted evaluation binding only
```

明确禁止：

```text
includeHidden: true
accessClass: evaluator
oracle: true
```

这类由普通 caller 自报即可扩大权限的字段。

同一底层 world fact 可以被不同受权 surface 读取，但返回 material 必须保留真实 sourceAuthority / world fence / schema identity；访问路径不转移事实 ownership。

### 3.8 Retention / materialization

Live `factRef` 不等于永久 archive。

如果 Environment teardown/reset 后还需要离线复判：

```text
C2 SourceFactMaterial
  -> C8/evaluation retention freezes immutable material
  -> assign/retain materialRef + contentDigest
  -> preserve original sourceAuthority / schema / world fence / subject
```

因此：

```text
archive copy
  != new Source Fact authority

factRef
  != materialRef by definition
```

若 owner-native material 未被保留且 world 已销毁，consumer 必须承认 material unavailable，不能用 derived SemanticEvidence 反向伪造原始 Source Fact。

### 3.9 C2 首片 acceptance

C2 canonical schema/implementation 后至少验证：

```text
[ ] read has no hidden domain mutation
[ ] stale worldGeneration fails closed
[ ] one read binds exactly one worldRevision
[ ] reset never makes old fact material look current
[ ] FOUND / KNOWN_ABSENT / KNOWN_NEGATIVE / UNAVAILABLE / INVALID_QUERY remain distinguishable
[ ] UNAVAILABLE / INVALID_QUERY do not become authoritative SourceFactMaterial
[ ] same world/revision/query yields deterministic typed semantic result
[ ] ordinary surface cannot request evaluator-only expansion
[ ] factRef is resolvable to type/schema/world fence while retained
[ ] required first-slice material can be frozen for C8 offline evidence closure
```

### 3.10 C2 v1 contract family

首片 schema generation 使用以下 machine family identity；这些名称用于版本治理，不改变 owner：

```text
FiveGCSimWorld.v1
  -> WorldHandle

FiveGCSimFactRead.v1
  -> FactReadRequest
  -> FactReadResult
  -> FactReadAcceptanceError

FiveGCSimSourceFact.v1
  -> SourceFactMaterial
```

`v1` 兼容规则：

```text
optional additive field with unchanged meaning
  -> compatible when old consumer can safely ignore

required field addition
enum meaning change
field semantic reuse
resolution reinterpretation
world fence reinterpretation
  -> breaking; requires a new major family version
```

未知 `resolution`、未知 required profile 或无法验证的 schema/profile identity 必须 fail closed；不得把未知值降级成 `FOUND`。

evaluator-only 访问不创建第二套 Source Fact authority。若 evaluator-only material 包含 ordinary profile 没有的 typed record，其 `recordType/schemaProfile` 必须显式不同，但仍属于 `FiveGCSimSourceFact.v1` 的 env-5gc-sim owner family。

### 3.11 C2 primitive field typing

首片 schema 生成时采用以下类型约束：

| 字段 | 机器语义 | 约束 |
|---|---|---|
| `worldRef` | world identity | opaque non-empty string；consumer 不解析内部结构 |
| `worldGeneration` | reset/recreate equality fence | opaque non-empty string；只比较相等，不排序 |
| `worldRevision` | generation 内 domain revision | unsigned monotonic integer semantic；JSON profile 使用十进制字符串，避免跨语言整数精度漂移 |
| `schedulerBindingRef` | C1 scheduler binding | opaque external ref；不由本仓解释 |
| `factRef` | live/source fact material ref | opaque owner-local ref；不得当 subject id |
| `materialRef` | retained immutable material ref | optional；由 retention/C8 materialization 建立 |
| `subjectRef` | 5GC domain subject | typed object；不得只靠拼接字符串解析 |
| `recordFamily` | fact family | stable closed identifier for v1 profile |
| `recordType` | concrete typed record | stable versioned identifier |
| `correlationRefs` | explicit external refs | pass-through/reference only；不形成 GlobalCorrelation authority |

所有 map/set-like collection 在需要 digest/fixture 比较时必须按 schema 定义的 stable identity 排序后 canonicalize；不得使用 Go map iteration order。

`worldRevision` 的十进制字符串是 wire/canonical JSON 规则，不意味着 Runtime/Go 内部不能使用 `uint64` 等等价表示。

`correlationRefs` 使用显式 ref entry，不允许自由字符串拼接：

```text
ExplicitRef:
  authority: non-empty stable owner id
  type: non-empty ref type
  ref: opaque non-empty value
```

canonicalization 时按 `(authority, type, ref)` 排序并去重。它只携带 caller/source 已经明确知道的 ref，不允许 env-5gc-sim 根据时间、payload 相似度或当前默认 Context 推断缺失关联。

### 3.12 首片 factSemantic / SubjectRef profile

首个 N4/PFCP slice 冻结三个查询语义；owner-native Skill prerequisite read 追加 `UE_REGISTRATION_CONTEXT` / `USER_PLANE_CONNECTIVITY` 并扩展 `PDU_SESSION` value：

| `factSemantic` | `subjectRef` 最小键 | `FOUND` typed value | absence 语义 |
|---|---|---|---|
| `UE_REGISTRATION` | `supi` | RM state + first-slice必要 registration summary | 未知 UE -> `KNOWN_ABSENT` |
| `UE_REGISTRATION_CONTEXT` | `supi` | registration-context readiness + consistency view | 未知 UE -> `KNOWN_ABSENT` |
| `PDU_SESSION` | `supi` + `pduSessionId` | SM lifecycle + minimal DNN/S-NSSAI/UP summary + derived established/QoS view | 无目标 session -> `KNOWN_ABSENT` |
| `PDU_SESSION_ACTIVITY` | `supi` + `pduSessionId` | independent `{active, serviceClass?}` application service activity | exact session without activity -> `KNOWN_ABSENT` |
| `USER_PLANE_CONNECTIVITY` | `supi` + `pduSessionId` | derived user-plane availability view | 无目标 session -> `KNOWN_ABSENT` |
| `PFCP_RESOURCE` | `supi` + `pduSessionId` | `resourceCount >= 1` + stable `resourceRef[]` + lifecycle summary | 无目标 PFCP resource -> `KNOWN_ABSENT` |
| `VIRTUAL_GROUP` | `transferId`，可选 `groupId` 进一步限定 | transfer-owned VG identity/state/member summary | 无匹配 group -> `KNOWN_ABSENT` |
| `TRANSFER_QOS` | `transferId` | transfer-owned QoS boost state | 无目标 transfer/group -> `KNOWN_ABSENT` |

`PFCP_RESOURCE` 的 `FOUND` 必须允许表达 `resourceCount > 1`，因为 duplicate resource 是可靠性验收需要发现的异常，不能被 adapter 自动压成“取第一条”。返回的 `resourceRef[]` 必须按稳定 identity 排序。

第一片中：

```text
KNOWN_ABSENT
  = authority 确认目标不存在

KNOWN_NEGATIVE
  = 保留给确实存在的 predicate-like domain fact 的明确负值
  = 不用来表示 UE/session/resource 不存在
```

因此 session/PFCP 的“不存在”统一用 `KNOWN_ABSENT`，避免 `KNOWN_NEGATIVE` 和 absence 重叠。

#### 3.12.1 Owner-native Skill prerequisite reads

`ca-sandbox` 不再转发 5GC domain observation（`odango-chan/ca-sandbox#18`，ADR-0002）；`5gc-file-transfer` / `ue-registration` / `ensure-session-qos` 的 prerequisite predicates 需要 `env-5gc-sim` 以 owner-native fact 表达下表内容。Owner value shape 是本节 authority：

| Skill observation ref | owner `factSemantic` | scope | owner value（`SourceFact.spec.value`） |
|---|---|---|---|
| `ue.registration.snapshot` | `UE_REGISTRATION` | `{supi}` | `{registrationManagementState}` ∈ `REGISTERED` \| `DEREGISTERED` |
| `ue.registration_context.snapshot` | `UE_REGISTRATION_CONTEXT` | `{supi}` | `{contextState, consistency}`；`contextState` ∈ `READY` \| `NOT_READY`；`consistency` ∈ `CONSISTENT` \| `INCONSISTENT` |
| `pdu.session.snapshot` | `PDU_SESSION` | `{supi, pduSessionId}` | `{supi, pduSessionId, smLifecycle, dnn, sNssai, upConnectionState?, established, qosSatisfied, required5qi?, resolved5qi?, qosFlows?}` |
| `pdu.session.activity.snapshot` | `PDU_SESSION_ACTIVITY` | `{supi, pduSessionId}` | `{active, serviceClass?}` |
| `user.plane.connectivity.snapshot` | `USER_PLANE_CONNECTIVITY` | `{supi, pduSessionId}` | `{available}` |

`PDU_SESSION_ACTIVITY` is independently seeded owner state. Its value is never inferred from session lifecycle, DNN, QoS, or user-plane connectivity. A query must name one exact `PDU_SESSION`; no activity record for an existing session is authoritative `KNOWN_ABSENT` with no value. `INDETERMINATE` retains its owner behavior reason and carries no `SourceFact`.

派生字段语义（只读派生，不是第二份 mutable truth）：

```text
established
  = smLifecycle == ESTABLISHED

qosSatisfied
  = QoSFlows 非空
   且（required5qi 未建模 或 存在 fiveQi == required5qi 的 installed flow）
  = false when no installed QoS flow

resolved5qi
  = 最低 QFI installed flow 的 5QI（default flow），无 flow 时不出现

available
  = smLifecycle == ESTABLISHED 且 upConnectionState == ACTIVATED
  != "session object exists"
```

`qosFlows` 是 installed QoS flow collection（`{qfi, fiveQi}`，按 QFI 升序），对齐 Open5GS `/pdu-info` 的 `qos_flows` 形态；不允许把 QoS 压成单个 session-level `fiveQi`。

Consumer（Runtime / Lab）normalization/binding 仍归 consumer：

```text
ue.registration.snapshot.registrationState
  <- UE_REGISTRATION.registrationManagementState

ue.registration_context.snapshot.contextState / consistency
  <- UE_REGISTRATION_CONTEXT.contextState / consistency

pdu.session.snapshot.established / qosSatisfied
  <- PDU_SESSION.established / qosSatisfied

user.plane.connectivity.snapshot.available
  <- USER_PLANE_CONNECTIVITY.available
```

`USER_PLANE_CONNECTIVITY` 与 `PDU_SESSION` 的 scope 相同但 fact 独立：`PDU session exists != user-plane available`。`UE_REGISTRATION` 的 `registrationState` 名称差异属于 consumer normalization，owner 不复制第二份同义字段。

Schema profile classification (`docs/design/versioning-and-compatibility.md`)：新增 `factSemantic`/recordType 与 optional value field 属于 `EXACT_PROFILE_CHANGE`；`contractVersion` 保持 `v1`，`schema.lock.json` profile digest 变化，旧 strict consumer 必须显式 admission，不得 fallback。

#### 3.12.2 Owner-native transfer / virtual-group reads

`env-5gc-sim#12` 已把 5GC file-transfer 所需的 transfer / virtual-group / transfer-QoS 资源迁入本 owner。以下 owner shape 是 `virtual_group.snapshot` / `transfer.qos.boost_state` consumer normalization 的 source authority；Runtime 仍拥有 Observation binding 与 Predicate verdict。

| Skill observation ref | owner `factSemantic` | scope | owner value（`SourceFact.spec.value`） |
|---|---|---|---|
| `virtual_group.snapshot` | `VIRTUAL_GROUP` | `{transferId, groupId?}` | `{transferId, groupId, groupState, members?, membersAssigned}` |
| `transfer.qos.boost_state` | `TRANSFER_QOS` | `{transferId}` | `{transferId, groupId?, qosBoostState}` |

`VIRTUAL_GROUP` 的 owner 语义：

~~~text
transferId
  = gateway/business owner 提供的 transfer identity
  = env-5gc-sim 原样保留，不重新分配或别名化

groupId
  = env-5gc-sim 在 create/reconcile-create 后产生并保持稳定的 owner resource identity

groupState
  = owner 当前 VirtualGroup lifecycle state

members
  = 当前 owner state 中已绑定的 member endpoint collection

membersAssigned
  = groupState == MEMBERS_ASSIGNED 的只读派生 Bool
~~~

查询规则：

~~~text
subject.transferId 命中 group
  -> FOUND

subject.transferId + subject.groupId 同时给出
  -> 必须指向同一个 group 才 FOUND

只给 subject.groupId
  -> owner 可按 stable groupId 查找

无匹配 resource
  -> KNOWN_ABSENT
~~~

当前 Runtime reference-simulation normalization 已采用：

~~~text
virtual_group.snapshot.transferId
  <- VIRTUAL_GROUP.transferId

virtual_group.snapshot.groupId
  <- VIRTUAL_GROUP.groupId

virtual_group.snapshot.state
  <- VIRTUAL_GROUP.groupState

virtual_group.snapshot.membersAssigned
  <- VIRTUAL_GROUP.membersAssigned
~~~

因此 consumer predicate 应基于 `state / membersAssigned / groupId` 等 canonical normalized fields；不得在 consumer 侧发明 `exists` / `membershipSatisfied` 之类未冻结的 owner value field。是否把这些 normalized fields 组合成某个 Runtime Predicate，仍由 Runtime + frozen Skill PredicateDefinition 决定，不属于 env-5gc-sim owner truth。

### 3.13 C2 request-acceptance error 与 resolution 分离

在产生 `FactReadResult` 前，contract/binding request 可以失败。首片至少区分：

```text
WORLD_NOT_FOUND
WORLD_GENERATION_MISMATCH
MALFORMED_REQUEST
UNSUPPORTED_CONTRACT_VERSION
UNSUPPORTED_FACT_SEMANTIC
```

这些属于 request acceptance/contract error，不得伪装成 `KNOWN_ABSENT`、`UNAVAILABLE` 或 `INVALID_QUERY`。

`FactReadResult.resolution` 只在 world binding 与 contract 已成功接受后使用：

```text
INVALID_QUERY
  = fact semantic 已支持，但 domain query 参数在该 semantic 下非法/不可解释

UNAVAILABLE
  = query 合法，但 source 当前无法建立该事实
  = 例如 AT_REVISION 指向未保留 revision

KNOWN_ABSENT
  = query 合法且 authority 成功证明目标不存在
```

这样 Runtime 可以区分“请求打错了”“数据源不可用”“目标确实不存在”。

### 3.14 C2 canonical fixture matrix

生成 schema 后至少建立这些 owner fixtures；fixture 是 contract test input/output，不是第二 authority：

| Fixture | 预期 |
|---|---|
| registered UE current read | `FOUND`，revision 不变化 |
| absent PDU session | `KNOWN_ABSENT`，有 authoritative SourceFactMaterial |
| virtual group found by `transferId` | `FOUND`，返回稳定 `groupId/groupState/membersAssigned` |
| virtual group absent / mismatched `groupId` | `KNOWN_ABSENT`；不得伪造 consumer-only existence field |
| one PFCP resource | `FOUND`，`resourceCount=1` |
| duplicate PFCP resources | `FOUND`，`resourceCount>1`，不得自动去重 |
| stale generation read | request error `WORLD_GENERATION_MISMATCH` |
| historical revision not retained | `UNAVAILABLE` + stable reason code |
| malformed subject | request error 或 accepted semantic 下 `INVALID_QUERY`，按 schema gate 固定，不得随机 |
| evaluator-only request through ordinary surface | authorization/binding rejection；不得靠 payload 升权 |
| identical world/revision/query replay | semantic value + canonical material digest deterministic |

首片 contract fixture 必须同时验证 human-readable `summary/reasonText` 不参与事实 identity/digest，避免以后文案调整破坏 machine equality。

## 4. Agent read 与 Assurance 共用 domain fact source

```text
                         env-5gc-sim
                      stable fact/read seam
                         ▲         ▲
                         │         │
        Runtime read-only Capability     Runtime ObservationSource
                         │         │
                         ▼         ▼
                     ToolResult    NormalizedObservation/Evidence
                         │         │
                         ▼         ▼
                       Agent     Predicate
```

允许 Runtime 在机械满足以下条件时复用同一次 read：

```text
same semantic
same environment/world/subject/parameters
same binding/source identity
compatible world revision
valid provenance
freshness requirement satisfied
policy permits reuse
```

## 5. Tool 不拥有事实

```text
Runtime read-only Capability / Tool
  = Agent-facing governed semantic entry

env-5gc-sim
  = simulated 5GC business fact authority

Runtime ObservationSource
  = trusted acquisition/normalization governance
```

不要建立 Tool-local shadow state 或“ToolResult 自动 PASS”。

## 6. Public facts vs evaluator-only Source Fact

```text
ordinary fact/read seam
  = Runtime read-only Capability / ordinary Assurance 可读取

evaluator-only Source Fact seam
  = evaluator-only hidden truth
```

例如 response-loss：

```text
ordinary domain fact:
  PFCP resource exists

Network Observation:
  response dropped

Runtime:
  OUTCOME_UNKNOWN until reconciled

evaluator-only Source Fact:
  exact commit disposition / hidden case truth when needed
```

普通 Runtime 不读取 evaluator-only Source Facts 来完成 reconcile。

## 7. Registration fact view

建议：

```text
subjectKnown
registrationManagementState
registrationProcedurePhase when useful
cmState
securityContextSummary
contextConsistencySummary if retained as derived view
```

`registered` 只能是：

```text
registrationManagementState == REGISTERED
```

的派生字段，不是第二个 mutable truth。

保持：

```text
known UE + DEREGISTERED
!= unknown UE
```

## 8. PDU Session fact view

建议：

```text
subjectKnown
sessionExists
supi
pduSessionId
smLifecycle
upConnectionState
dnn
sNssai
pduAddressSummary
pfcpResourceSummary where admitted
qosFlows
```

`established` 若存在只允许派生。

已知 UE 的合法 PSI 不存在：

```text
query = successfully evaluated
sessionExists = false
```

不能返回和 source unavailable 相同的 `NOT_FOUND` 语义。

## 9. Connectivity fact view

Connectivity 是独立事实：

```text
REACHABLE
UNREACHABLE
```

acquisition/query 层还能是：

```text
UNKNOWN / NOT_OBSERVABLE
```

必须保持：

```text
PDU Session exists
!= user-plane reachable
```

active probe 若产生真实 simulated traffic，其网络部分进入 Service Fabric；纯 inspect 只读 domain state。

## 10. Network Observation

Network Observation 不属于本仓。

Simulation 中：

```text
env-5gc-sim endpoint
  -> simulated protocol message/envelope
  -> ca-service-fabric SIMULATED acquisition
  -> FabricEvent / Network Observation
```

例如 `PFCP request forwarded`、`PFCP response dropped`、`N11 request observed` 属于 Service Fabric。

而：

```text
PFCP resource exists
SM Session current state
UE registration state
user-plane reachability
```

属于 `env-5gc-sim` domain facts。

详细见 `network-observation-and-service-fabric.md` 与 ADR-0003。

## 11. Domain fact 与 Network Observation 可以组合

Runtime Predicate/Recovery 可以同时使用：

```text
Network:
  PFCP request forwarded
  PFCP response dropped

Domain:
  PFCP resource exists
```

但 source authority 不改变。

Service Fabric 不能从 `response forwarded` 推导 Session ACTIVE；`env-5gc-sim` 也不能从自己的 domain state 伪造“response observed on network”。

## 12. Sandbox 与 intervention/fault owner 还提供什么事实

Sandbox 只拥有自己的 Environment/control Source Facts：

```text
Environment lifecycle/status
deterministic scheduler binding
environment composition facts
Sandbox-owned control facts
non-5GC workload facts that remain Sandbox-owned
```

Intervention / boundary fault 分属其他 owner：

```text
ca-benchmarks
  -> FaultProfile authoring

ca-benchmark-engine
  -> InterventionInstance / orchestration facts

ca-service-fabric
  -> ExecutableBoundaryLease / BoundaryFaultReceipt / Network Observation
```

Sandbox 不是普通 5GC Observation relay，也不是 protocol intervention relay。

当前 `:8789` 5GC refs/handlers 是 migration compatibility；Runtime 切换后删除。

## 13. Provenance / revision / freshness

Simulator fact/read seam 至少支持：

```text
source/world identity
world revision/fence
subject/query identity
fact family/type
fact value
```

Runtime ObservationSource 管理：

```text
binding identity
source identity validation
normalization
acquiredAt/observedAt
freshness
cache/reuse
Evidence refs
```

Network Observation 则保留 Service Fabric 自己的 owner sequence、message refs、acquisition mode 和 correlation provenance。

## 14. Missing / absent / invalid

必须区分：

```text
KNOWN_ABSENT
KNOWN_NEGATIVE
UNKNOWN / UNAVAILABLE
INVALID_QUERY
```

普通 Assurance 中 source unavailable/stale/invalid 通常进入 Runtime `UNKNOWN`，而不是 adapter 自己形成 PASS/FAIL。

## 15. 离线评测 / typed retention

离线评测需要 5GC domain 事实时，必须保存或冻结 `env-5gc-sim` 的 **owner-native typed source material**，而不是只保留 Benchmark 的归一化值。

每个必要 source fact/read material 至少应可机械确定：

```text
sourceAuthority = env-5gc-sim
recordFamily / recordType
schema/profile identity + version/digest
stable factRef / materialRef
worldRef + world revision/fence
subject/query identity
content digest when immutable material is retained
explicit causal/correlation refs
availability / retention state
```

例如 response-loss case，不应只保存：

```text
pfcpResourceExists = true
```

还应能够知道这是哪个 world/revision、哪个 subject/session/resource、哪类 source fact、由哪个 schema/profile 表达，以及如何与 Runtime invocation / protocol transaction 关联。

Benchmark 可以派生 `SemanticEvidenceRecord`：

```text
5GC typed fact
  -> evaluator semantic value
```

但必须保持：

```text
SemanticEvidence
  -> traceable to original env-5gc-sim typed fact/material
```

如果 live simulator world 在 Environment reset 后会消失，evaluation/retention layer 可以冻结 immutable bytes/content-addressed snapshot；但必须保留原 sourceAuthority、type/schema/ref/world revision/digest。复制 material 不转移 5GC fact authority。

Evaluator-only Source Fact material 若进入 typed evidence closure，仍保持受限访问，不能因此进入 Agent/Runtime ordinary read path；GroundTruth 则来自 frozen Benchmark Case。

## 16. Real Open5GS mapping

Real NF 侧：

```text
5GC domain facts
  -> ca-provider-5gc -> modified Open5GS inspection/probe

Network Observation
  -> Service Fabric REAL_INLINE
```

Simulation：

```text
5GC domain facts
  -> env-5gc-sim

Network Observation
  -> Service Fabric SIMULATED
```

目标是同 semantic expectation，不要求同 source API；离线材料必须保留实际 source implementation/provenance，不能假装 simulation fact 和 real Open5GS fact 是同一个物理类型。

## 17. GroundTruth / evaluator-only Source Fact

跨仓术语已冻结：

```text
GroundTruth
  = ca-benchmarks 定义的标准答案 / gold expected result

env-5gc-sim
  = simulated 5GC Authoritative Source Fact owner
```

因此 simulator 的 hidden commit disposition、hidden fixture state、full world state 等不再称为 GroundTruth；如果只允许 Evaluator 读取，它们是：

```text
evaluator-only Source Fact
```

Benchmark Engine 可以把这些 Source Facts 接纳为 Evidence，再由 Oracle 与 Benchmark GroundTruth 比较。访问限制不会转移事实 ownership。

## 18. Migration consequence

Legacy `ca-sandbox/simulator/observation.go` 中：

```text
5GC fact read logic
  -> move/rewrite into env-5gc-sim

Sandbox observation transport/provenance
  -> keep only for Sandbox-owned facts

Network-message/fault evidence
  -> target ca-service-fabric
```

不得把 legacy mixed Observation API 原样搬进新仓，也不得为了离线评测再建立一个 generic simulator trajectory/evidence API。

## 19. C2 machine status

本文件已经冻结 C2 的字段级 semantic profile，当前可以直接生成 canonical schema/fixtures：

```text
[DESIGN_FROZEN] FiveGCSimWorld.v1 family
[DESIGN_FROZEN] FiveGCSimFactRead.v1 family incl. acceptance error
[DESIGN_FROZEN] FiveGCSimSourceFact.v1 family
[DESIGN_FROZEN] worldRef / worldGeneration / worldRevision semantics
[DESIGN_FROZEN] FactReadRequest / FactReadResult / SourceFactMaterial role split
[DESIGN_FROZEN] resolution + request-acceptance error separation
[DESIGN_FROZEN] first-slice factSemantic / SubjectRef profile
[DESIGN_FROZEN] primitive wire/canonicalization rules
[DESIGN_FROZEN] ordinary vs evaluator-only access boundary
[DESIGN_FROZEN] factRef vs materialRef
[SCHEMA_PRESENT] canonical schema/profile files under schemas/v1alpha1
[FIXTURE_PARTIAL] first negative/uncertainty fixtures present; positive SourceFact fixtures still open
[OPEN] transport binding
[OPEN] producer/consumer implementation
[OPEN] C8 immutable retention implementation
```

C3/C4/C7/C8 的具体 cross-owner ref 字段名由对应 owner contract 冻结；C2 只保证能够携带显式 correlation refs，不自行建立 GlobalCorrelation 对象。

在 canonical schema + producer/consumer + tests 完成前，状态仍是：

```text
C2 DESIGN FROZEN
C2 MACHINE CONTRACT NOT IMPLEMENTED
```

## 20. 不变量

```text
env-5gc-sim owns simulated 5GC domain facts.
ca-service-fabric owns Network Observation in simulation and real_nf.
Runtime may consume both fact classes but remains verdict authority.
Agent read and Assurance may share one env-5gc-sim source read.
ToolResult is planning input, not Predicate verdict.
Sandbox is not a universal 5GC Observation relay.
Known absence is not source unavailability.
PDU session existence does not prove connectivity.
GroundTruth remains Benchmark-authored gold truth; evaluator-only Source Facts remain restricted.
Owner-native 5GC fact type/schema/world revision survives offline retention.
Derived SemanticEvidence never replaces the original typed 5GC source material.
No generic simulator trajectory/event intermediate layer is introduced for offline evaluation.
```


## 21. Secondary reviewability

5GC domain fact/read material 若用于人工/Judge LLM 二次判断，至少需要可机械恢复：

~~~text
factRef / materialRef
sourceAuthority
recordFamily / recordType
schema/profile identity + immutable version/digest
worldRef / worldGeneration / worldRevision
subject/query identity
resolution
typed value
transaction/invocation correlation
content digest when retained
summary/reasonText when useful
~~~

resolution 使用稳定机器语义：

~~~text
FOUND
KNOWN_ABSENT
KNOWN_NEGATIVE
UNAVAILABLE
INVALID_QUERY
~~~

schema/profile 必须把这些值的正式含义写清。例如：

~~~text
KNOWN_ABSENT
  = authoritative query succeeded and proved the target does not exist

UNAVAILABLE
  = the source could not establish the requested fact
~~~

不能只靠自由 description 区分二者。

业务 value 保持 typed，例如 resourceCount 为 integer、session state 为 enum/code；不要为了 Judge LLM 阅读方便把所有业务值字符串化。

summary/reasonText 负责可读性，但事实是否成立仍由 typed value + source provenance 决定。
