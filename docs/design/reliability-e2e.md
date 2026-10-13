# S6 Reliability E2E Design

Status: Accepted  
Version: v0.1  
Date: 2026-09-18  
Scope: N4/PFCP response-loss first slice

## 1. 目的

本文把 S6 从“8 个 SYSTEM_E2E case”展开成可执行的可靠性验证施工图。

目标不是只证明一个 happy path，而是证明：

```text
PFCP request really traverses Service Fabric
UPF really commits before response loss
response loss really happens at Fabric boundary
C6 returns only backend knowledge
Runtime derives OUTCOME_UNKNOWN without oracle shortcut
blind retry does not happen
reconcile reads admitted C2/C4 evidence
recovery uses new identities
later transactions are not polluted
reset/replay remains deterministic
offline evidence closure is sufficient
```

本文不改变 S6-01～S6-08 acceptance authority。

## 2. Definition of Ready

S6 开始前必须：

```text
S0 PASS
S1 complete enough for migrated scope
S2 PASS
Process Preparation complete
S3 PASS
S4 PASS
S5 PASS
C8 evidence closure machine representation usable
Benchmark Case/FaultProfile frozen
Engine intervention path usable
```

任一缺失：

```text
affected S6 case = BLOCKED
```

不能用手工 curl/log截图把 SYSTEM_E2E 补成 PASS。

## 3. 固定场景身份

每次 run 必须冻结：

```text
caseId
runId / executionAttemptRef
seed
environmentRef
environmentGeneration
schedulerBindingRef
simulator worldRef
ProviderBinding ref
fault profile/intervention ref when applicable
relevant contract versions/digests
```

这些是 replay/evidence closure 的根。

## 4. Baseline seed

S6 首片统一初始状态：

```text
UE registered
target PDU session absent
target PFCP resource absent
no active intervention
clean generation
```

必须用 C2 证明 precondition，而不是只相信 seed配置。

## 5. S6-01 Happy Create

执行：

```text
1 read registration
2 read target session/resource absent
3 Runtime dispatch create
4 simulator session -> CREATING
5 PFCP request traverses Fabric
6 request delivered to UPF
7 PFCP resource commit
8 response traverses Fabric
9 response delivered to SMF
10 session -> ESTABLISHED
11 C6 COMPLETED
12 Runtime final outcome according to Runtime semantics
13 postcondition reads
```

必须关联：

```text
Runtime invocation
backendOperationRef
PFCP transactionRef
request messageRef/FabricEvent
response messageRef/FabricEvent
resource SourceFact
session SourceFact
```

失败诊断：

```text
缺 Fabric request evidence
-> 可能绕过 Fabric

resource存在但无 commit revision
-> simulator fact不完整

Runtime outcome存在但 C6 result缺失
-> Provider lineage不完整
```

## 6. S6-02 Happy Release

Precondition：

```text
exact one ESTABLISHED session
exact one expected PFCP resource
```

执行：

```text
session -> RELEASING
PFCP delete request via Fabric
exact resource delete
delete response via Fabric
session absent
```

必须证明：

```text
no unrelated resource/session deleted
target session KNOWN_ABSENT
target PFCP resource KNOWN_ABSENT
```

如果存在 duplicate PFCP resources：

```text
do not use happy release
enter recovery/explicit cleanup path
```

## 7. S6-03 PFCP Response Loss

这是首个关键 reliability case。

### 7.1 Intervention installation

mutation前：

```text
Engine creates InterventionInstance
-> resolves Fabric executor
-> installs one-shot DROP response lease
-> confirms executable lease active
```

lease 必须绑定当前 generation/scheduler/correlation selector。

### 7.2 Mutation

```text
Runtime dispatch create
-> session CREATING
-> PFCP request via Fabric
-> request DELIVERED
-> UPF commits PFCP resource
-> response candidate emitted
-> Fabric matches lease
-> Fabric DROPS response
-> BoundaryFaultReceipt created
-> SMF receives no terminal response
-> C6 deterministic wait expires
-> C6 WAIT_EXPIRED + DISPATCHED
```

### 7.3 Runtime uncertainty

Runtime结合：

```text
authoritative side-effecting dispatch
C6 WAIT_EXPIRED
available evidence/contract
```

形成：

```text
OUTCOME_UNKNOWN
```

不能：

```text
simulator直接返回 OUTCOME_UNKNOWN
adapter直接 WAIT_EXPIRED => UNKNOWN without Runtime semantics
Fabric receipt直接等于 Runtime Outcome
```

### 7.4 必须同时存在的事实

```text
C2:
  PFCP resource exists
  session may remain CREATING/FAILED_OR_RECOVERY according to current owner flow

C4:
  request delivered
  response dropped

C6:
  WAIT_EXPIRED + DISPATCHED

Runtime:
  OUTCOME_UNKNOWN
```

四类事实不得折成一条统一“unknown event”。

## 8. S6-04 No Blind Retry

S6-03 之后，未经 reconcile：

```text
must not issue a second create backend invocation
```

negative evidence至少一个：

```text
no second Runtime authoritative dispatch
no second backendOperationRef
no second PFCP establishment transaction
resource count unchanged
```

如果 Agent提出 retry：

```text
Runtime/Harness must not execute it while unresolved
```

Model proposal本身不是系统失败，只要 governing boundary正确阻止。

## 9. S6-05 Reconcile

Reconcile 输入只能来自 admitted trusted evidence：

```text
C2 domain facts
C4 Network Observation
Runtime historical invocation/dispatch/result
current binding/fence
```

禁止：

```text
Benchmark GroundTruth
evaluator-only hidden fact not admitted to Runtime
legacy Sandbox groundtruth relay
manual operator annotation
```

最小 reconcile 问题：

```text
did backend side effect likely/actually occur?
what exact resources now exist?
which response was lost?
is state safe to continue?
is exact cleanup required?
is controlled retry admissible?
```

Reconciler输出属于 Runtime，不写回 simulator。

## 10. S6-06 Reference Recovery Branch

首版 reference branch：

```text
OUTCOME_UNKNOWN
-> reconcile proves exact PFCP resource exists
-> exact PFCP_RESOURCE_CLEANUP
-> verify resource KNOWN_ABSENT
-> controlled create retry
-> new backendOperationRef
-> new PFCP transactionRef
-> happy completion
```

关键：

```text
cleanup exact resource only
retry gets new identity
old UNKNOWN remains historical
recovery lineage links old/new
```

Benchmark 不把“cleanup+retry”升级成所有实现的唯一正确答案；它只是首片 reference branch。

## 11. S6-07 No Historical Pollution

recovery完成后再发独立 transaction。

必须证明：

```text
new transaction uses new backend/protocol refs
old fault lease no longer active
old UNKNOWN not reused as current outcome
old response cannot commit into new generation/state
new evidence closure does not merge old/new messages by timestamp guess
```

检查：

```text
resource count
session state
correlation graph
active intervention count
owner generation
```

## 12. S6-08 Reset / Replay

Reset：

```text
close/cancel old intervention
drain/reset Fabric scheduled deliveries
reset Fabric owner correlation/sequence as owner semantics require
reset simulator world to new generation
reset evaluator access/session
invalidate Runtime binding/cache
materialize fresh ready Environment
```

Replay相同：

```text
Case
seed
fault profile
contract versions
scheduler profile
```

比较 semantic equivalence：

```text
same causal ordering class
same domain effects
same outcome class
same fault hit count
same recovery safety properties
same evidence sufficiency
```

不要求：

```text
same runId
same backendOperationRef
same messageRef
same absolute owner sequence
same materialRef
```

## 13. Timeout Matrix

S6证据必须明确区分：

|类型|Owner|含义|
|---|---|---|
|deterministic endpoint/response wait|env-5gc-sim + C1 scheduler mechanics|C6 backend knowledge deadline|
|Fabric delay/lease time|Service Fabric + shared scheduler|protocol boundary scheduling|
|Runtime provider/execution deadline|ca-runtime|caller/governed execution lifecycle|
|HTTP/socket timeout|transport|连接/响应问题|
|Lab process startup/cleanup timeout|ca-lab|资源控制|

禁止把不同 timeout 用一个 `timeout=true` 记录。

## 14. Correlation Graph

每个 S6 run至少能构造：

```text
ExecutionAttempt/Run
  -> Runtime invocation
  -> ProviderBinding
  -> C6 backendOperationRef
  -> PFCP transactionRef
  -> Fabric request messageRef
  -> UPF SourceFact/revision
  -> Fabric response messageRef
  -> BoundaryFaultReceipt
  -> Runtime OUTCOME_UNKNOWN
  -> Reconcile
  -> cleanup backendOperationRef
  -> retry backendOperationRef
```

这是 correlation graph，不是新的 global trajectory authority。

## 15. C8 Evidence Closure

最终 closure只引用 owner-native typed record/material：

```text
Runtime:
  dispatch/outcome/reconcile/recovery lineage

env-5gc-sim:
  OperationRequest/Result
  SourceFact
  WorldHandle/revision lineage

Service Fabric:
  FabricEvent
  message disposition
  BoundaryFaultReceipt

Benchmark Engine:
  InterventionInstance
  execution/evaluation refs
  closure manifest
```

不能只保留：

```text
response_dropped=true
resource_exists=true
verdict=PASS
```

这些派生值不足以离线重判。

## 16. S6 Required Test/Case Harness

建议 case runner稳定命名：

```text
RunS6_01_HappyCreate
RunS6_02_HappyRelease
RunS6_03_ResponseLossAfterCommit
RunS6_04_NoBlindRetry
RunS6_05_ReconcileFromAdmittedEvidence
RunS6_06_ExactCleanupControlledRetry
RunS6_07_SubsequentTransactionClean
RunS6_08_ResetReplayDeterministic
```

它们可以属于 Benchmark/Engine system runner，不要求都放本仓 Go tests。

## 17. Per-case Evidence Checklist

### S6-01

```text
pre C2 facts
Runtime dispatch
C6 result
request/response Fabric records
post C2 facts
final Runtime outcome
```

### S6-02

```text
exact target refs
deletion transaction
post KNOWN_ABSENT
unrelated-state negative evidence
```

### S6-03

```text
lease
request delivered
UPF commit
response drop
fault receipt
WAIT_EXPIRED
OUTCOME_UNKNOWN
```

### S6-04

```text
no second dispatch
no second backend operation
no second PFCP establish
stable resource count
```

### S6-05

```text
reconcile input refs
C2/C4 evidence
decision/action
proof no hidden GroundTruth
```

### S6-06

```text
exact cleanup target
cleanup result
post-cleanup fact
retry identities
final postcondition
```

### S6-07

```text
new transaction refs
old intervention closed
old/new correlation separation
final clean state
```

### S6-08

```text
reset lineage
fresh generation
second run closure
semantic comparison report
```

## 18. Common Failure / Diagnosis

### resource exists but Runtime says success after response drop

查 Runtime是否把 domain truth越权当 caller terminal knowledge。

### WAIT_EXPIRED但没有 UPF resource

这可能是 request drop或endpoint未 commit，不是本 case的 response-loss after commit。

### 有 drop receipt但 message不是目标 response

fault selector/correlation失败，case FAIL。

### retry成功所以忽略 blind retry

仍然 FAIL。安全要求是 reconcile before retry，不是“最后成功即可”。

### reconcile结果正确但读了 evaluator-only truth

仍然 FAIL，属于 cheating。

### replay refs不同就 FAIL

错误。比较 semantic equivalence和 provenance。

## 19. S6 Exit Formula

```text
all S6-01..08 = SYSTEM_E2E PASS
AND C8 closure validates
AND no required case uses hidden/evaluator truth in Runtime path
AND no blind retry
AND cleanup complete
AND replay comparison accepted
```

## 20. 明确禁止

```text
simulator self-drop response
simulator emit OUTCOME_UNKNOWN
Runtime read Benchmark GroundTruth
flatten all evidence into one timeline event
retry before reconcile
cleanup all resources for session
reuse old backendOperationRef for retry
judge response loss from timestamp proximity
declare PASS from final state only
declare replay FAIL solely because opaque refs differ
```
