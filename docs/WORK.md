# env-5gc-sim 当前工作状态

Updated: 2026-12-03

> **当前 Codec 方向已纠偏；本仓的旧 Mock AMF Codec 仍在 main，但不再是目标实现。**
> 中央决策：https://github.com/odango-chan/ca-agent-next/issues/197
> Provider 实施：https://github.com/odango-chan/ca-client-tools/issues/55
> 本仓迁移：https://github.com/odango-chan/env-5gc-sim/issues/92
> 旧状态快照：archive/WORK-20261129.md

## 1. 当前仓库定位

env-5gc-sim 继续作为 deterministic reference simulator / maintenance-mode backend，负责模拟 5GC domain state、NF reference behavior 和确定性回归。真实 5GC 验证主线仍为 env-open5gs + env-5gc-real。

Mock AMF 是独立 HTTP/2 SBI test peer，不是第二个 SMF、Runtime 或业务编排引擎。本次 reset 不改变现有 WorldStore、PFCP/UDP、C2/C6 或 simulator machine contracts。

## 2. Codec 当前状态（重要）

main 当前仍保留旧实现：
- NAS：从 ca-client-tools/protocol/nas5gsm 导入的手写 5GSM parser / encoder；
- N2：本仓 internal/mockamf/n2transfer 中的本地 APER parser / encoder；
- 这些实现曾支持部分 Create / Modify / Release 场景，但不是统一协议能力。

它们已被 2026-12-03 reset 判定为重复实现，不得继续扩展或作为兼容 fallback。当前代码尚未删除，原因是消费者迁移必须与新的 Provider facade 按跨仓顺序完成；这不代表旧实现仍是目标。

唯一目标：
- ca-client-tools/protocol/codec 提供 Free5GC-backed Go facade，固定 NAS v1.3.1 / NGAP v1.2.0；
- Provider 和 Mock AMF 在 Go 进程内复用同一 facade；
- NAS family-level Decode 覆盖 Create C1/C2/C3、Modify C9/CA/CB/CC/CD、Release D1/D2/D3/D4；
- N2 SM Transfer family-level Decode 覆盖 Setup / Modify / Release Request / Response roots；
- Mock AMF 使用同一 facade 的 Encode / Decode helper，不再维护本地协议实现；
- 不启动 Python Worker，不新建 Codec Manager，不按单个 message type 创建 Tool。

ePCO 如果 Free5GC projection 不能无损 re-encode，必须保留原始 N1 bytes，标记 projection-only / NOT_QUALIFIED；不得回退旧 NAS encoder。N2 extension additions 无法保真时 fail closed。

## 3. 已完成的历史验收（不得扩大解释）

以下证据仍有效，但只证明当时固定源码、补丁和测试场景：

- D3 / Establishment 及 Mock AMF 独立进程的部分 Owner-local / live SBI 测试曾通过。
- UE-requested Release 在六个 OpenAMSM support patches 的特定 build 上曾通过；未打补丁基线 BLOCKED。
- network-requested Release 的真实 SMF context 清理曾失败，历史 blocker 为 env-openamsm#10。
- 旧 Mock AMF 的 N1 0xC9 / 0xCB、0xD1 / 0xD3 / 0xD4 和本地 N2 APER tests 属于历史实现证据，不等于新 Codec family-level qualification。
- 旧 Scheme A UE Modify / Release E2E 及本地 C Oracle 结果不得冒充当前统一 Codec 的完整 Create → Modify → Release E2E。

完整原始状态、run manifests、OpenAMSM patch delivery 和当时的阻塞项保存在 archive/WORK-20261129.md 及 artifacts/acceptance/ 下。不得修改 env-openamsm 上游或将临时 patch 说成上游已合入。

## 4. Issue / PR 收敛

- 中央 reset：ca-agent-next#197。
- 统一 Codec Provider：ca-client-tools#55。
- 本仓 Mock AMF 迁移：env-5gc-sim#92。
- 旧 UE Modify-only issue #78、Phase C1 issue #85 已关闭并由 #92 取代。
- 旧 Phase C1 PR #86 已关闭；不再按 Phase C1/Modify-only 拆分。
- 本仓不另开 message-specific Codec issue。

## 5. 后续顺序

1. 等 ca-client-tools#55 提供 family-level Go facade 与可 pin 的 immutable commit。
2. 在本仓 #92 迁移 Mock AMF：NAS 与 N2 一起迁移，移除 protocol/nas5gsm import 和 internal/mockamf/n2transfer。
3. 保留 raw fixtures、OpenAMSM C Oracle 和 golden vectors 作为证据；删除重复可执行 parser / encoder。
4. 对 Create / Modify / Release 完整 lifecycle 跑本地 Mock AMF regression。
5. 真实 OpenAMSM/SCP E2E 单独执行并报告，不得从 Mock PASS 推断。

## 6. Non-claims

- 新的统一 Codec 尚未在本仓实现或合入。
- 本仓尚未删除旧 NAS / N2 实现。
- Provider 3.0.0 尚未发布，Host invoke 尚未验证。
- 当前不声明新的完整 Create → Modify → Release PASS。
- 不修改 env-openamsm 上游，不创建第二套协议实现。
