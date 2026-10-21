# Open5GS Semantic Alignment

Status: Accepted

Version: v0.4

Date: 2026-10-20

Scope status: first-slice semantic/observable-view baseline Accepted; QoS flow collection + UP connectivity owner-native read implemented; broader real_nf parity remains deferred

## 1. 目的

本文定义 `env-5gc-sim` 如何参考 Open5GS 的 5GC 状态与生命周期语义，同时避免把某个 Open5GS 版本的内部 C struct、pool id、list/hash 组织方式或实现细节直接升级成本仓长期 public contract。

目标关系：

```text
Open5GS real implementation semantics
              │ reference
              ▼
      env-5gc-sim domain model
              │
              ├─ deterministic reference behavior
              └─ stable ConnectionAgent-facing semantic expectations
```

后续真实 5GC 接入由 `env-5gc-real` 通过所选真实 5GC 实际提供且允许使用的外部协议/API/只读 inspection surface 做适配；`env-open5gs` 负责 pristine Open5GS 的构建、配置和环境生命周期。不得为 Provider 修改 Open5GS 源码、加入 CA 专用 patch 或进程内 export。Simulator 与 real adapter 应尽可能满足相同的 ConnectionAgent semantic contract，但它们不共享内部数据结构，也不共享环境生命周期职责。

## 2. 当前 upstream baseline

本轮设计核对使用：

```text
repository: open5gs/open5gs
branch: main
commit: 3fcf0d0a2395cfd19b4aa9a2a10d4443f3c25012
date: 2026-09-17
```

重点核对文件：

```text
src/amf/context.h
src/amf/gmm-sm.c
src/amf/ue-info.c
src/smf/context.h
src/smf/pdu-info.c
```

后续若升级 Open5GS baseline，必须重新检查本文列出的 semantic mapping；不能只更新 commit SHA。

2026-09-20 已再次按上述固定 commit 核对 `src/amf/context.h`、`src/amf/gmm-sm.c`、`src/amf/ue-info.c`、`src/smf/context.h`、`src/smf/pdu-info.c`。首片依赖的 GMM steady/procedure state、CM state、security-context validity、SMF session/QoS 分层以及 `pdu_state` 派生语义与本文映射一致。该复核只提升首片 human semantic baseline，不代表 real_nf adapter 或 parity test 已实现。

## 3. Alignment 级别

本仓只承诺三种层次中的前两种：

```text
Level A — semantic alignment
  关键 5GC 概念、状态区分、生命周期关系与真实 Open5GS 保持可解释映射

Level B — observable-view alignment
  对 Agent/Runtime/Benchmark 真正有价值的读取视图可以与 Open5GS 稳定可观察信息互相映射

Level C — implementation-structure alignment
  struct 布局、字段名、内存组织、pool/list/hash、内部函数/宏完全对应
```

目标：

```text
Level A = REQUIRED
Level B = REQUIRED where used by ConnectionAgent
Level C = NOT A GOAL
```

## 4. AMF UE Context 对齐

Open5GS `amf_ue_t` 同时持有：

```text
UE identity
GMM FSM
registration/de-registration NAS context
security context
serving RAN/CM relation
location
requested / allowed S-NSSAI
AM policy-related state
PDU-session references / AMF session contexts
```

因此 `env-5gc-sim` 不把“UE”压成：

```text
registered: bool
```

而采用分维度模型：

```text
AmfUeContext
  ├─ identity
  ├─ registration management state
  ├─ current registration procedure phase
  ├─ CM/access state
  ├─ security-context summary
  ├─ slice/location summary where modeled
  └─ AMF session-context references
```

### 4.1 Registration state 与 procedure phase 分离

Open5GS GMM FSM 至少存在稳定状态：

```text
deregistered
registered
```

以及过程状态：

```text
authentication
security_mode
initial_context_setup
ue_context_will_remove
exception
```

因此 simulator 采用：

```text
RegistrationManagementState
  = REGISTERED | DEREGISTERED

RegistrationProcedurePhase
  = independent transition/procedure dimension
```

首版 phase 名称会参考 Open5GS，但不保证逐个 handler 一一公开；只公开对可靠性、观察或 Benchmark 有价值的阶段。

### 4.2 CM state 分离

Open5GS `CM_CONNECTED` / `CM_IDLE` 由当前 RAN UE context 关系判断。

因此 simulator 保持：

```text
RegistrationManagementState
!= ConnectionManagementState
```

例如：

```text
REGISTERED + IDLE
```

是合法状态。

### 4.3 Security context

Open5GS 的 security context 不只是一个“已建立”布尔值，还区分 context availability、有效性以及已选择的 integrity/ciphering algorithm 等。

simulator 首版不复制密钥材料，但应至少能表达：

```text
ABSENT
PRESENT_BUT_NOT_USABLE
VALID
```

以及在测试真正需要时提供 selected algorithm summary。

## 5. Open5GS `/ue-info` 与 simulator read model

当前 Open5GS AMF 的 `/ue-info` 已暴露稳定的人类/机器可读视图，包括：

```text
supi / suci / pei
cm_state
mm_state
guti / m_tmsi
gNB summary
location
security.valid + selected algorithms
AMBR
PDU-session summary
requested / allowed slices
```

其中 `mm_state` 是从真实 GMM FSM 派生出的字符串，明确用于区分：

```text
steady registered/deregistered
vs
in-progress authentication/security/initial-context transitions
```

这给 `env-5gc-sim` 一个重要设计参考：

> 对外稳定 read model 可以是内部复杂 context 的派生视图；不需要把内部 struct 原样暴露。

但 simulator 不直接复制 `/ue-info` JSON 成自己的 wire contract。最终字段由 `design/observations.md` / public API design 冻结。

## 6. SMF Session Context 对齐

Open5GS `smf_sess_t` 包含的语义维度包括：

```text
session FSM / procedure state
SUPI / PSI
SM Context refs
S-NSSAI
DNN
PDU Session Type / SSC mode
PAA / UE IP
UP connection state
N4/PFCP session context
N3 tunnel-related information
QoS bearer/flow collection
resource/release flags
```

因此 simulator 不使用单一：

```text
PduSession.State = ACTIVE
```

作为完整 source truth。

目标 `SmSessionContext` 至少分开：

```text
SM lifecycle/procedure state
UP connection state
PFCP/N4 resource state
N3/tunnel summary where modeled
QoS flows
PDU address
DNN / S-NSSAI
```

## 7. Open5GS `/pdu-info` 与 derived session state

当前 Open5GS SMF `/pdu-info` 输出：

```text
PSI
DNN
IPv4
S-NSSAI
QoS flows {QFI, 5QI}
N3 gNB / UPF endpoint summary
pdu_state
UE activity
```

尤其值得注意：`pdu_state` 本身不是一个独立 source field，而是从多个内部事实推导：

```text
resource released
or UP connection deactivated
or N1/N2 released
or no N3 TEID
  -> inactive
else
  -> active
```

因此本仓明确：

```text
PduSessionView.state
  = derived business view
  != single mutable source-of-truth field
```

这直接支持 `architecture/domain-model.md` 中“AMF session、SMF session、PFCP resource、connectivity 分离”的设计。

## 8. PFCP / N4 Alignment

### 8.1 PFCP UDP process wire baseline

The process transport follows the session-related PFCP framing and mandatory
Session Establishment Request material in 3GPP TS 29.244 V18.6.0 Release 18:
session messages carry the S flag; when the receiving peer SEID is not yet
known, Session Establishment Request carries SEID=0 while CP F-SEID identifies
the control-plane session. The implemented first slice emits Node ID, CP
F-SEID, Create PDR, and Create FAR using the maintained `free5gc/pfcp` codec.
Deletion uses the remote UP F-SEID and response correlation uses the local CP
SEID. See ETSI TS 29.244 clauses 7.2.2.4.2 and 7.5.2.1.

Open5GS' SMF N4 request builder derives Node ID/F-SEID and creates PFCP rules
from its SMF session context; its UPF N4 handler applies the received rules and
builds the response. The simulator preserves that owner boundary while using a
deliberately smaller PDR/FAR set. It does not copy Open5GS internal structs,
and it does not add a PFCP IE for CA correlation. Wire metadata and simulator
correlation remain separate.

PFCP cleanup follow-up was checked against `open5gs/open5gs` `main` at
`a0755241062b3fde0176b4f3abcbf09017224cec` on 2026-10-14:
[`src/smf/pfcp-path.c`](https://github.com/open5gs/open5gs/blob/a0755241062b3fde0176b4f3abcbf09017224cec/src/smf/pfcp-path.c)
sets the Session Deletion Request header SEID from `sess->upf_n4_seid`, and
[`src/smf/n4-handler.c`](https://github.com/open5gs/open5gs/blob/a0755241062b3fde0176b4f3abcbf09017224cec/src/smf/n4-handler.c)
stores the UP F-SEID from the accepted establishment response. The UPF
[`src/upf/n4-handler.c`](https://github.com/open5gs/open5gs/blob/a0755241062b3fde0176b4f3abcbf09017224cec/src/upf/n4-handler.c)
rejects deletion when no session context matches. These implementation details
confirm the wire mapping above; the simulator-only exact-resource recovery
mapping below remains an intentional simplification.

Open5GS' SMF learns and retains the UP F-SEID from a successful Session
Establishment Response; Session Deletion Request uses that remote UP F-SEID in
the PFCP header, while its response is correlated with the SMF's local CP
SEID. The reference simulator preserves those wire identities. Its process
transport additionally retains the UPF-generated SEID under the owner-local
`pfcpResourceRef` before emitting the response. This is an intentional
reference-simulator recovery simplification: an explicitly admitted exact
cleanup can still address the modeled UPF resource after Fabric drops the
response, without claiming the SMF received or observed the lost response.
The mapping is private process transport state, not a wire extension or public
domain fact. It does not claim that an external SMF can delete a real UPF
session without learning its UP F-SEID.

Open5GS SMF session 内嵌 PFCP session context，并维护 N4/local-remote session identity、PDR/FAR 等资源。

ConnectionAgent 当前有大量与 PFCP response loss、OUTCOME_UNKNOWN、reconcile 相关的可靠性场景，因此 simulator 必须保留：

```text
SM context may exist
PFCP session/resource may or may not be committed
caller may or may not know the result
```

三个维度的独立性。

但首版 simulator 不需要完整实现所有 PFCP IE；只实现能够支撑：

```text
establish / modify / release resource semantics
commit / not-commit / unknown-to-caller scenarios
resource summary observation
```

的最小 reference model。

## 9. QoS Alignment

Open5GS 在 Session 下维护 bearer/QoS flow collection，并在 `/pdu-info` 以：

```text
qos_flows:
  - qfi
  - 5qi
```

形式暴露。

因此 simulator 首版从当前：

```text
session.fiveQi
```

升级为：

```text
PDU Session
  -> 0..N QoS Flow
       - QFI
       - 5QI
       - additional attributes only when a supported case needs them
```

不为“看起来完整”一次性复制所有 3GPP QoS 参数。

当前实现（owner-native C2 read，见 `observations.md` §3.12.1）：session state 持有 installed `qosFlows[]`（QFI + 5QI）与 optional `required5qi`；C2 `PDU_SESSION` fact 发布 `qosFlows`、`required5qi`、derived `resolved5qi`（lowest-QFI default flow）与 derived `qosSatisfied`（requirement 与 installed flow 匹配）。`PDU_SESSION_CREATE` 可带 optional `fiveQi`，成功 establishment 时安装一个 deterministic default flow（QFI 1）。

Intentional simplification（记录 divergence）：首片只建模一个 default QoS flow，不实现完整 QoS rule/QoS flow template set；QFI 1 只是 owner-local deterministic default，不是从 upstream 复制的 pool 分配策略。

## 10. Connectivity 不等于 Session Active

Open5GS 的 session context、N3 resource 与真实 user-plane traffic 是不同事实。

因此 simulator 明确：

```text
SM session exists
!= PFCP/N3 resources complete
!= user-plane traffic reachable
```

`ConnectivityView` 代表实际 reference environment 中的 traffic/reachability fact；它不能由 `session exists` 直接赋值推导。

当前实现（owner-native C2 read）：`USER_PLANE_CONNECTIVITY` fact 从 session 的 authoritative `UPConnectionState`（ACTIVATED/DEACTIVATED/UNKNOWN）加 committed lifecycle 派生 `available`；成功 N4 establishment 把 UP connection 置为 ACTIVATED。它明确 `session exists != user-plane available`，且不读 Service Fabric 的 Network Observation。

在真实 Open5GS 适配中，也应允许：

```text
session/control-plane view
+
probe/traffic evidence
```

共同证明 connectivity，而不是只看 SMF session object。

## 11. 采用与不采用的 Open5GS 概念

首版建议采用：

```text
SUPI / SUCI / PEI semantic identity distinctions
GMM registered/deregistered + transient procedure distinction
CM connected/idle distinction
security-context usable/valid distinction
AMF session vs SMF session distinction
PSI / DNN / S-NSSAI / PDU address
UP connection state
PFCP/N4 resource relationship
QoS flows QFI/5QI
N3 resource summary where needed
```

首版不承诺完整采用：

```text
all Open5GS timers
all NAS/GMM events
all NGAP handover states
all AM policy internals
all PFCP PDR/FAR/QER fields
all roaming H-SMF/V-SMF internals
all charging state
all Open5GS pool/list/hash identities
```

## 12. Intentional abstraction layer

目标映射：

```text
Open5GS implementation concept
        ↓ semantic adapter
env-5gc-sim stable domain concept
        ↓ derived read model
ConnectionAgent Capability / Observation semantics
```

例如：

```text
Open5GS GMM FSM handlers
        ↓
RegistrationManagementState + ProcedurePhase

Open5GS smf_sess_t + embedded PFCP state
        ↓
SmSessionContext + PfcpSessionContext

Open5GS /pdu-info pdu_state heuristic
        ↓
PduSessionView.state (derived)
```

## 13. Unmodified Open5GS integration target

真实 5GC 适配目标是 `env-open5gs` 部署的 **未修改 Open5GS**。`env-open5gs` 拥有 pristine upstream、native build、配置和环境生命周期；`env-5gc-real` 是预期的 Runtime-facing Provider / fact-source adapter。两者职责不同：环境仓不承载 Runtime Provider 业务实现，Provider 也不接管环境仓的构建与进程生命周期。

真实集成必须使用所选 upstream release 和部署中实际提供、可访问且获准使用的外部协议/API/只读 inspection surface。当前 pinned source 中的候选 read surface 包括：

```text
AMF /ue-info
SMF /pdu-info
```

源码中存在对应实现，不等于每个部署都已启用、可达或通过验收；必须验证实际路由与读取行为。不得为补齐 Provider 所需事实而修改 Open5GS 源码、添加 CA 专用接口或进程内 export。若所需事实没有受支持的外部来源，应记录 contract gap，并将对应能力保持 unsupported / deferred。

```text
real query API schema
!= env-5gc-sim internal schema
```

两边应通过 `env-5gc-real` / Observation adapter 映射到同一 ConnectionAgent semantic contract，而不是复制内部数据结构。Sandbox 已接受 `env-5gc-real` 作为目标仓库身份；物理 rename 仍等待 Sandbox#2 的 address/config/consumer gate。当前 owner issue 仍通过旧仓库 URL 访问。本文只定义语义边界，不把文档身份迁移表述为 adapter 实现完成。

## 14. Upgrade rule

升级 Open5GS baseline 时至少检查：

```text
AMF GMM FSM state changes
AMF UE/session context semantic changes
SMF session lifecycle changes
UP connection/resource-state changes
PFCP context changes relevant to reliability
/ue-info and /pdu-info output semantics
QoS representation changes
```

若仅是内部字段重排且不改变语义，本仓 contract 不需要跟着变化。

若 upstream 语义变化影响本仓 domain concept：

```text
update this mapping
-> update domain/state design if needed
-> add ADR for breaking semantic choice when appropriate
-> update fixtures/tests
```

## 15. 不变量

```text
Open5GS is a semantic reference, not a struct-copy source.
Registration state, procedure phase and CM state remain separate.
SM session, PFCP resource and user-plane reachability remain separate.
Open5GS derived info endpoints are reference views, not simulator source-of-truth schemas.
Simulator and unmodified Open5GS target semantic parity, not implementation parity.
Open5GS baseline upgrades require semantic review, not only SHA replacement.
```
