# Owner `UPN.MODIFY_UP_SESSION` QoS delta（Scheme C 第 1 步）

状态：**Owner 能力已落地并可构建**；不声明 Scheme C E2E。配套设计见
`docs/scheme-c-ue-modify-design.md`（PR #19）。

## 1. 内容

`patches/openamsm/0006-owner-qos-delta.patch` 在既有 `UPN.MODIFY_UP_SESSION` 上补一个闭合的
typed QoS delta transaction，不新增 `UPN.MODIFY_QOS_FLOWS`：

```
qos_flows_delta = "1"
qfi             = 1..63
five_qi         = known GBR 5QI (optional)
gfbr_ul/gfbr_dl = bits/s
mfbr_ul/mfbr_dl = bits/s
```

- 严格校验：QFI 存在且有 QER、GBR 5QI、完整/一致的 GBR/MBR、`gbr <= mbr`、非零、无溢出；
  非 GBR flow 只有在给出完整目标集合时才允许转 GBR；
- 目标已存在 → `ALREADY`，不发 PFCP；否则复用 `smf_bearer_qos_update()` 与既有 PFCP QoS
  modification 路径，发送真实 Update QER（52/53），PFCP accept 后完成；N1/N2 发送失败时返回
  `PFCP_APPLIED_N1N2_FAILED`，绝不报成功；
- PFCP 发送前失败/响应拒绝 → 恢复 QoS/QER 快照；outstanding Frame 或非空
  `qos_flow_to_modify_list` → 拒绝；
- `/pdu-info` 增加只读的 per-flow `gbr_ul/gbr_dl/mbr_ul/mbr_dl`，供独立验收读取。

该实现源自已评审的 D5 Owner interface（`env-openamsm-d5` `docs/d5-owner-modify-interface.md`），
但本 PR 把它作为独立的 Owner 能力提交，不依赖 D5 profile/分支，也不使用 D5 的隔离配置。

## 2. 验证

- `./bin/env-openamsm build`：PASS，patch identity
  `f99b38f35bb7f0bac7fb5d1d747da5c8c5a630abd423235791191bfd739f1533`；
- `./tests/run_unit_tests.sh`：PASS（平台独立测试集）；
- 补丁对 `upstream/openamsm` 干净副本 `patch -p1 --dry-run` 通过；
- `/pdu-info` 投影随 patch 编译进 SMF（字段只在有 QoS flow 时输出）。

## 3. 尚未完成（本 PR 不声明）

1. `SSM` 的 N1 `0xC9` 解析 Operation（把原始 N1 变为 typed delta）；
2. NW-Agent facade 的 Modify transaction 编排（parse → UPN → signal）；
3. N1 `0xCB` + N2 `PDU_RES_MOD_REQ` 的 SSM 发送与 N2/N1 完成回调关联；
4. Scheme C 真实 E2E 与 `/pdu-info`/PFCP 证据；
5. CA-SL/Provider/CA Agent 更新（必须等 Owner 契约稳定）。

在这些完成前，`SCHEME_C_NW_AGENT_MODIFY_E2E` 保持 **NOT_RUN**。

## 4. SSM N1 parse branch（同一 PR 的第二个提交）

`patches/openamsm/0007-ssm-n1-modify-parse.patch` 在既有 `SSM.SIGNAL_UE_AN` 上增加一个**只读**
分支，避免为“解析 N1”新增 Catalog Operation：

```
parse_n1 = "1"
n1_sm    = hex(原始 5GSM PDU Session Modification Request 0xC9)
```

行为：用 pinned OpenAMSM `ogs_nas_5gsm_decode` + `ogs_nas_parse_qos_flow_descriptions` 解码，
输出 `qfi`、`five_qi`、`gfbr_ul/gfbr_dl`、`mfbr_ul/mfbr_dl`（bits/s）与
`requested_kind=qos_flow_descriptions`；要求恰好一个 QoS flow description。任何解码失败、
非 `0xC9`、缺少 requested QoS flow descriptions、多 flow 或不支持的参数都返回 VALIDATE。

它**不**修改 session state、不启动 PFCP、不发送 N1/N2；Agent 把输出绑定给
`UPN.MODIFY_UP_SESSION`，由后者执行真实 QER 修改，再由 SSM 的信令步骤发送 N1/N2。

构建验证：`./bin/env-openamsm build` PASS，patch identity
`cae11df4a1aa02f550d6be7da98aee327bf3c0de04f289db8c9ea5bc69f308cc`。

## 5. NW-Agent Scheme C Modify 编排（同一 PR 的第三个提交）

`patches/openamsm/0008-nw-agent-scheme-c-modify.patch` 修改 `tools/nw-agent`：

- 识别 Update 的 N1 `0xC9` 为新 UE Modify 事务（不是完成回调）；
- 调用 `SSM.SIGNAL_UE_AN` 的 `parse_n1=1` 分支，把原始 N1 hex 交给 Owner 解析；
- 把返回的 `qfi/five_qi/gfbr_*/mfbr_*` 绑定给 `UPN.MODIFY_UP_SESSION`（`qos_flows_delta=1`）；
- N1 `0xCC/0xCD` 或 N2 `PDU_RES_MOD_RSP` 不再启动 Modify 事务，而是转发给 SMF 作为
  native continuation（SMF 的 skip 集合允许这些完成消息在 `agent_step` 下走原生
  N2 modify response / PFCP DL_ONLY 更新）；
- Agent 不解析 NAS、不计算 QER，parse/apply 的 idempotencyKey 绑定 agent transaction。

`python -m py_compile` PASS；三个 patch（0006/0007/0008）对干净 upstream 联合 apply 通过。
真实 C E2E 仍需在 `agent_step` 栈上运行，当前 **NOT_RUN**。

## 6. 与 Scheme A 的非 GBR 对等修正

`patches/openamsm/0009-non-gbr-qos-delta.patch`：native A 对默认 5QI 9 flow 的 bitrate-only
修改会真实发 PFCP Update QER。为满足“A/C 使用同一 N1 向量与等价会话”的约束，C 的 UPN delta
允许 **5QI 不变 + 完整 GBR/MBR 集合** 的非 GBR 目标；5QI 变更为非 GBR、部分集合或反向值仍拒绝。

## 7. 真实 Scheme C E2E（2026-11-22）

`SCHEME_C_NW_AGENT_MODIFY_E2E` **PASS**：真实 `0xC9` → SCP → NW-Agent →
`SSM parse_n1` → `UPN.MODIFY_UP_SESSION` → PFCP 52/53 QER（MBR 500/1000、GBR
200/400）→ N1 `0xCB` + N2 `PDU_RES_MOD_REQ` → UE Complete/N2 Response →
独立 `/pdu-info` 显示精确 GBR/MBR。原始证据：`env-5gc-sim`
`artifacts/acceptance/20261122-scheme-c-ue-modify/`。

## 8. P0 Relay fail-closed 收敛（2026-11-22）

`patches/openamsm/0010-relay-fail-closed.patch` 修复 §7 运行留下的真实缺陷（Issue #22）：
UPN 在 PFCP 接受、N1/N2 交给 Agent Relay 后立即报成功，Relay 的 Namf Transfer 响应
并未参与判定。现在：

- `smf_namf_comm_send_n1_n2_message_transfer()` 返回 `bool`：xact 创建或发送失败即为
  false；`namf_peer=agent_relay` 明确配置时**不再回退 NRF discovery**。
- `mas_ssm_n1n2_transfer()` 传播该失败；n4 handler 只在 handoff 成功时调用
  `mas_upnode_qos_delta_await_namf()`，并保持 delta invoke parked。
- namf handler 先认领该 waiter：仅 `200/201 + N1_N2_TRANSFER_INITIATED` 完成
  `APPLIED`；`200 + N1_MSG_NOT_TRANSFERRED`、`202 ATTEMPTING_TO_REACH_UE`、非 2xx、
  缺失 rsp data、以及错误的 `param_state` 一律 fail closed
  （`PFCP_APPLIED_N1N2_FAILED`）。完成后到达的重复/迟到响应返回 `E_WAIT`，不会重放成功。
- `OGS_TIMER_SBI_CLIENT_WAIT` 对 `namf-comm` 的等待 delta 触发同样的 fail-closed 完成，
  超时不再让 Owner 调用永久 parked。

验证（隔离 `ac` 栈、真实 SMF/UPF/SCP/NW-Agent/Mock AMF）：

- C 单测：`tests/smf-oes` 的 `qos-delta-test` 新增 4 个 await/correlation/reject/late
  用例，全部 PASS；
- 正向 E2E：`await_namf` → `applied`（真实 Transfer ack 后 14 ms），UE Modify 仍 PASS，
  `/pdu-info` GBR 200/400、MBR 500/1000，PFCP 52/53 真实；
- 反向：Relay 返回 `N1_MSG_NOT_TRANSFERRED` 与 Transfer 无响应（10 s client-wait 超时，
  15 s 迟到 200 不再生效）两种运行都得到 `n1n2_failed`、无 `applied`，UE Modification
  Request 以 502 失败；PFCP 已应用的 QoS 按设计保留、不回滚。

证据：`env-5gc-sim artifacts/acceptance/20261122-scheme-c-relay-fail-closed/`。

## 9. P1 UE Release 纯 MAS 编排（2026-11-22）

`patches/openamsm/0011-ue-release-pure-mas.patch` + `0012-nw-agent-scheme-c-release.patch`
把 UE 发起的 PDU Session Release 放进 Scheme C 的 Agent→MAS 主链，不再把原始
Release Update 透传给 native GSM/OES。

### 9.1 Owner（SSM/UPN/PA/SC/SE）

- `SSM.SIGNAL_UE_AN parse_n1=1` 增加 5GSM `0xd1` 分支：用 pinned OpenAMSM 解码器
  校验 EPD/PSI/PTI/消息类型，输出 `release_intent=ue_requested`、`psi`、`pti`、
  `cause`，只读，不改状态、不发 PFCP。
- 同一 Operation 的 `release=1 mode=build`：由 SSM 构造 N1 Release Command（0xd3）
  与 N2 PDU Session Resource Release Command，以 hex 输出交给 Agent；SSM 记录
  `release_in_progress/command_built/generation/release_txn`，不发送 Namf、
  不 park、不删除 PFCP。重复 `0xd1` 在 Owner 侧拒绝。
- `release_confirm=n1|n2`：N1 Release Complete（0xd4）与 N2
  `PDU_RES_REL_RSP` 是独立的确认；必须与 build 时的 generation + Agent
  transaction 完全一致，重复、乱序、旧 generation 的确认返回 VALIDATE。
  只有两者都到齐才输出 `release_ready=1`。
- `UPN.DELETE_UP_SESSION(trigger=2)` 执行真实 PFCP Session Deletion（54/55）；
  `PA.DELETE_SM_POLICY`、`SE.EMIT_EVENTS`、`SC.RELEASE_SM_CONTEXT` 依次收口。
  SC 的 `finalize=1` 在 Orch 响应发出后清除 SMF Context（等价于 native
  finish 的清理，但不经过 OES workflow）。
- `smf_sbi_send_sm_context_status_notify()` 在 Scheme C 无 AMF client 时跳过
  通知而不是 `ogs_assert`。

### 9.2 Agent（NW-Agent）

- facade 识别 `0xd1`：调用 SSM parse → SSM build，把 Owner 构造的 N1/N2
  放进 `UpdateSMContext` 的 multipart 响应（TS 29.502）；Agent 不解析 NAS、
  不构造 NGAP、不计算 PFCP。
- `0xd4` / `PDU_RES_REL_RSP`：分别交给 SSM 确认；只有 `release_ready=1`
  才按 `PA → UPN → SE → SC` 调用正式 MAS Operation 清理，然后返回 204。
- 重复 `0xd1`、未到命令阶段的 `0xd4`、重复/迟到的 N2 Response 返回 409，
  不会重复删除或提前清理；清理步骤任一失败返回 502，绝不返回成功。

### 9.3 真实验收（2026-11-22）

隔离 `ac` profile、mandatory SCP、真实 OpenAMSM SMF/UPF/UDM/PCF/NW-Agent、
Mock AMF 发送真实 N1：

- 正常：`0xd1` → SCP → NW-Agent → SSM parse/build（0xd3 + N2 REL CMD）→
  `0xd4` + N2 REL RSP → PA DELETE_SM_POLICY → UPN DELETE_UP_SESSION
  （PFCP 54/55，UPF SEID 0xa51）→ SE RELEASED → SC RELEASE_SM_CONTEXT
  （finalize）。最终 `/pdu-info` 空、`[Removed] Number of SMF-Sessions is now 0`、
  `fivegs_upffunction_upf_sessionnbr 0`。
- 负例：命令前 `0xd4` = 409；重复 `0xd1` = 409；N2 RSP 先到 = 204 但无清理；
  重复 N2 RSP = 409；仅一次 PFCP deletion。
- 回归：Scheme C UE Modify（relay accept）仍 PASS。

证据：`ca-5gc-sim artifacts/acceptance/20261122-scheme-c-ue-release/`。

### 9.4 PFCP Deletion 超时/失败闭合（0013）

`patches/openamsm/0013-ue-release-pfcp-timeout.patch`：

- PFCP Session Deletion 无响应时，`sess_5gc_timeout()` 在 Scheme C 无 AMF stream
  的情况下不再 `ogs_assert(stream)`，而是向 parked 的 `DELETE_UP_SESSION` Frame
  投递 `result=TIMEOUT` 的 southbound 事件，Orch 调用以 502 失败结束。
- `SMF_TIMER_PFCP_NO_DELETION_RESPONSE` 不再清除仍有未决删除的 Session；
  保留 SM Context 供读取/恢复，重试的 `DELETE_UP_SESSION` 返回 `E_PFCP`
  而不是永久 park。
- 真实 `ac` 栈验证：删除 UPF 后发起 UE Release，N2/N1 完成请求得到 502
  `failedStep=r-upn`，无 204/成功；`No PFCP session deletion response` 与
  `PFCP deletion unresolved; retain SM context` 出现；`/pdu-info` 仍可见会话；
  再次确认返回 409。

### 9.5 只在成功时收口 SM Context（0014）

`patches/openamsm/0014-release-finalize-success-only.patch`：`SC.RELEASE_SM_CONTEXT` 的
`finalize=1` 只在 Orch 响应为成功时执行 `SMF_SESS_CLEAR`。若 UDM/UECM 收口失败，
Agent 收到失败，SMF 保留真实 Session，避免“失败但 Context 已被删除”的半释放状态。
