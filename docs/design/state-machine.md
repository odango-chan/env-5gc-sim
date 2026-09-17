# 5GC Simulator State-Machine Design

Status: Proposed  
Version: v0.1  
Date: 2026-09-17

## 1. 目的

本文定义 `ca-5gc-sim` 首版状态机的建模规则。

它不是 Open5GS FSM 的逐状态复制，也不是 3GPP 全流程模拟器；目标是保留 ConnectionAgent 当前 Skill、Harness、故障恢复和 Benchmark 所需要的关键中间状态，使同一可靠性问题可以在 reference simulation 与 modified Open5GS 上做语义对照。

## 2. 总体原则

所有状态变化遵守：

```text
Command / Capability invocation
        ↓
validate identity + pre-state
        ↓
enter / advance procedure phase
        ↓
apply deterministic domain transition
        ↓
update one authoritative source fact
        ↓
produce public operation result
```

必须分开：

```text
domain truth
procedure progress
public response
caller knowledge
```

尤其：

```text
public response lost
!= domain transition rolled back

caller receives OUTCOME_UNKNOWN
!= simulator ground truth unknown
```

## 3. Registration state machine

### 3.1 长期 RM state

```text
DEREGISTERED
REGISTERED
```

这是稳定业务状态。

### 3.2 Procedure phase

首版建议：

```text
IDLE
IDENTITY
AUTHENTICATION
SECURITY_MODE
INITIAL_CONTEXT_SETUP
DEREGISTRATION
REMOVING
EXCEPTION
```

这些 phase 参考 Open5GS GMM FSM 的语义区分，但不是其 handler 名的 public ABI。

### 3.3 典型注册流程

```text
DEREGISTERED / IDLE
  -> IDENTITY
  -> AUTHENTICATION
  -> SECURITY_MODE
  -> INITIAL_CONTEXT_SETUP
  -> REGISTERED / IDLE-or-CONNECTED
```

失败可以：

```text
procedure phase -> EXCEPTION
RM state remains previous committed value
```

例如 authentication 失败不能先把 RM state 改成 REGISTERED 再靠补偿修回。

### 3.4 CM state

独立维度：

```text
IDLE
CONNECTED
```

合法组合包括：

```text
REGISTERED + CONNECTED
REGISTERED + IDLE
DEREGISTERED + CONNECTED   # transient/procedure situations may exist
DEREGISTERED + IDLE
```

是否允许某个具体 transient 组合由 transition invariant 约束，而不是简单依靠 enum 排斥。

### 3.5 Security context summary

建议：

```text
ABSENT
PRESENT
VALID
INVALID
```

首版只模拟影响流程判定的语义，不模拟真实密钥推导。

注册完成的业务判定不能只看：

```text
procedure phase == IDLE
```

至少应由：

```text
RM state == REGISTERED
+ required context consistency
```

派生。

## 4. PDU Session / SM state machine

PDU Session 不用一个 `ACTIVE` enum 覆盖所有事实。

### 4.1 SM lifecycle

首版概念状态建议：

```text
ABSENT
CREATING
ESTABLISHED
MODIFYING
RELEASING
FAILED_OR_RECOVERY
```

这是 simulator 的稳定 semantic abstraction，不保证与 Open5GS `smf_gsm_state_*` 一一对应。

Open5GS 当前实际 FSM 包含诸如：

```text
initial
wait_pfcp_establishment
operational
wait_pfcp_deletion
exception
```

因此保留创建/等待 PFCP/operational/release 中间阶段是必要的。

### 4.2 UP connection state

独立维度：

```text
ACTIVATED
DEACTIVATED
UNKNOWN
```

不能从 SM lifecycle 自动等价推导。

### 4.3 PFCP resource state

首版建议：

```text
ABSENT
ESTABLISHING
ESTABLISHED
MODIFYING
DELETING
UNKNOWN_TO_CALLER
```

注意 `UNKNOWN_TO_CALLER` 不是“simulator 不知道”。simulator 内部仍应有 private disposition，例如：

```text
COMMITTED
NOT_COMMITTED
```

只是不把该 private truth直接暴露给 SUT/Agent。

更准确的实现可以将：

```text
resource source state
+
caller knowledge state
```

拆成两个字段，避免把 epistemic state 写进业务 state enum。

## 5. Session establishment

概念流程：

```text
SM ABSENT
  -> create request admitted by simulator business surface
  -> SM CREATING
  -> allocate semantic session identity/config
  -> PFCP ESTABLISHING
  -> PFCP disposition committed
  -> PFCP ESTABLISHED
  -> N3 / UP resource summary established as modeled
  -> SM ESTABLISHED
```

Public result 可以在不同点被 fault layer 抑制。

例如 response loss：

```text
PFCP request applied
PFCP truth = ESTABLISHED
SM transition may already continue
public response suppressed
Runtime knowledge = OUTCOME_UNKNOWN
```

这正是 simulator 需要独立 PFCP/SM state 的原因。

## 6. Session modification

```text
ESTABLISHED
  -> MODIFYING
  -> validate target QoS/config
  -> update affected QoS flow / PFCP resource
  -> ESTABLISHED
```

修改失败默认保留最后一个 committed stable state；若 fault case 故意制造 partial effect，则 partial fact 必须明确落在对应 domain object，不使用一个 generic `FAILED` 覆盖真实状态。

## 7. Session release

```text
ESTABLISHED
  -> RELEASING
  -> PFCP DELETING
  -> PFCP ABSENT
  -> remove/deactivate dependent N3/UP resources
  -> SM ABSENT
```

`SM context removed`、`PFCP resource removed`、`traffic no longer reachable` 可以在故障场景中处于不同步的短暂阶段。

## 8. QoS transitions

QoS 变化以 flow 为单位：

```text
Session
  -> QoSFlow[qfi]
```

首版至少支持：

```text
create default flow
modify 5QI or supported QoS profile
remove flow where required
```

Session-level `qosSatisfied` 之类状态应为派生判断，不作为第二份 mutable truth。

## 9. Connectivity state

Connectivity 代表实际模拟用户面是否能够满足 probe/traffic test。

建议 source state 最少：

```text
REACHABLE
UNREACHABLE
```

查询层可以额外返回：

```text
UNKNOWN / NOT_OBSERVABLE
```

但 Unknown 属于 observation/acquisition 语义，不是 simulator world 必须持有的业务状态。

Connectivity 的 deterministic derivation 可以依赖：

```text
required UP/PFCP resources exist
N3 endpoint/resource available
explicit fault / traffic gate state
```

但不能只写：

```text
SM ESTABLISHED -> REACHABLE
```

否则无法模拟“控制面成功但用户面失败”。

## 10. Fault application seam

Sandbox 仍拥有 fault orchestration；simulator 只提供确定性的干预点。

建议干预语义分为：

```text
BEFORE_TRANSITION
AFTER_TRANSITION_BEFORE_RESPONSE
RESPONSE
```

典型 effect：

```text
DELAY
RETURN_ERROR_WITHOUT_COMMIT
COMMIT_AND_SUPPRESS_RESPONSE
SKIP_SPECIFIC_STATE_EFFECT      # only for explicit qualification fixture
```

具体机器 schema 后续与 Sandbox migration 共同冻结。

原则：

> fault effect 应明确改变“transition / response / caller knowledge”中的哪一层，不能只用一个 `Outcome` 字符串让实现自己猜。

## 11. Reconcile 支持

Simulator 可以提供 trusted state/query primitive 帮助 Runtime Reconciler 判断外部效果，但：

```text
reconcile policy belongs to ca-runtime
```

simulator 只回答受控世界事实，例如：

```text
PFCP resource exists?
SM session exists?
QoS flow current value?
user-plane reachable?
```

Runtime 决定：

```text
continue
compensate
controlled retry
safe stop
```

## 12. Derived business predicates

Simulator 可以提供稳定 read model，但不直接拥有 Runtime Predicate PASS/FAIL/UNKNOWN。

例如：

```text
RegistrationView.registered
  <- RM state

PduSessionView.established
  <- SM lifecycle + required resource criteria

ConnectivityView.reachable
  <- traffic/reference UP state
```

Runtime Predicate 再基于这些 trusted facts形成 assurance verdict。

## 13. Determinism

相同：

```text
initial state
command sequence
fault script
simulation clock/seed
```

必须得到相同：

```text
source-state transition sequence
public results
private GroundTruth input facts
```

Wall-clock 时间不得偷偷决定业务 outcome。需要时间行为时使用 simulator clock / deterministic scheduler。

## 14. 不变量

```text
Committed domain state and caller knowledge are separate.
Registration RM state, procedure phase, CM state and security state are separate.
SM lifecycle, PFCP resource state, UP connection state and traffic reachability are separate.
One mutable fact has one authoritative storage location.
Faults state explicitly whether they affect transition, response or both.
Reconcile policy remains in Runtime; simulator only supplies deterministic facts/operations.
Derived business views are not secondary mutable state.
