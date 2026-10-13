> **HISTORICAL DESIGN: S7 removal phase completed.** Stable case semantics remain here for interpreting evidence; current status and implementation locators are in [`../WORK.md`](../WORK.md) and [`../TRACEABILITY.md`](../TRACEABILITY.md). The one-shot runner has been retired.

# S7 Legacy Removal Design

Status: Accepted  
Version: v0.2  
Date: 2026-09-21  
Scope: migrated N4/PFCP reference-simulation slice

## 1. 目的

本文把 S7 从“最后删旧代码”展开成可审计的迁移/删除施工图。

S7 不是简单删除文件，而是证明：

```text
new simulator path owns migrated 5GC state/behavior
Service Fabric owns protocol observation/fault
Sandbox no longer relays migrated 5GC facts
Runtime no longer consumes legacy simulator/relay
legacy compatibility is either removed or explicitly retained
no hidden fallback can silently reactivate old behavior
deleting legacy does not break S4-S6 acceptance
```

S7-01～05 仍是唯一行为验收编号。

## 2. Definition of Ready

开始 destructive removal 前必须：

```text
S1 inventory complete
S2 PASS
Process Preparation complete
S3 PASS for migrated scope
S4 PASS
S5 PASS
S6 PASS
replacement paths active
rollback/recovery plan understood
```

如果 S3～S6 仍 BLOCKED：

```text
only prepare removal inventory / deprecation / consumer switch plan
do not delete required legacy path
```

## 3. Removal Unit

删除单位不是“整个 legacy simulator package”，而是：

```text
legacy behavior / symbol
-> known consumers
-> replacement owner/path
-> replacement acceptance
-> disable fallback
-> remove
```

必须按 ownership迁移，不按旧 package边界整包搬/整包删。

## 4. S1 Inventory as Input

每个候选项必须有：

```text
legacy_source
observed_behavior
classification
target_owner
target_package_or_contract
acceptance_case
remaining_consumers
removal_gate
evidence
```

S7 只处理 classification：

```text
CHANGE
MOVE_TO_FABRIC
MOVE_TO_SANDBOX
DROP
```

KEEP项若仍需保留，必须明确 why/owner/scope，不能被“最后清理”误删。

## 5. Legacy Categories

至少检查：

### 5.1 Domain state / procedure

```text
registration/session/PFCP state
generic simulator world
state mutation helpers
```

target：

```text
env-5gc-sim typed world/state
```

### 5.2 Network fault shortcut

```text
ResponseSuppressed
UnknownDisposition
commit-and-suppress
network drop/delay/reorder in simulator fixture
```

target：

```text
ca-service-fabric + C5 intervention
```

### 5.3 Observation relay

```text
Sandbox 5GC Observation relay
Predicate helper pretending to own source fact
generic observation wrapper
```

target：

```text
C2 env-5gc-sim
C4 ca-service-fabric
Runtime ObservationSource
```

### 5.4 GroundTruth-named compatibility

```text
legacy groundtruth endpoint/file/name
```

需要区分：

```text
actual evaluator-only Source Fact access that still has a target role
vs
misnamed business truth/relay that should disappear
```

### 5.5 MCP/provider residue

```text
sandbox-mcp
legacy provider-listen
provider MCP consumer tied to old simulator
```

不得因为 transport方便而保留新 consumer。

## 6. Consumer Switch Order

固定顺序：

```text
1 prove replacement owner path
2 add new consumer
3 run dual-observation comparison where safe
4 switch authoritative consumer
5 disable legacy fallback
6 run acceptance
7 remove legacy producer/adapter
8 run acceptance again
9 remove stale config/docs/tests
```

“先删再修”禁止。

## 7. Dual-path Window

允许短期双路径只用于 migration verification：

```text
new path = authoritative candidate
legacy path = comparison-only
```

必须防止：

```text
both paths mutate domain
both paths execute operation
fallback silently chooses legacy
two observation authorities feed Runtime as peers
```

dual-read comparison若存在：

```text
legacy value may be logged/compared
but new owner record is the target authority
```

窗口必须有删除 deadline/gate，不变成长久兼容层。

## 8. Fallback Kill Rule

S7 最重要的 negative condition之一：

```text
new path failure
must not cause automatic legacy fallback
```

例如：

```text
C3 Fabric adapter unavailable
-> Environment not READY / operation blocked

NOT:
-> use old simulator direct-delivery path
```

Runtime Provider失败同理不能 fallback旧 Sandbox provider。

## 9. S7-01 Sandbox Composition Switch

目标：

```text
Sandbox Environment
-> Lab-managed env-5gc-sim process
-> real C1 scheduler binding
-> Service Fabric simulated lane
```

必须证明：

```text
new migrated scope no longer calls legacy simulator god object
Environment contract remains usable
reset goes through new owner boundaries
```

建议 negative evidence：

```text
legacy function invocation counter = 0
legacy process/listener absent or disabled
new world/fabric refs present
```

## 10. S7-02 Runtime Consumer Switch

Runtime目标：

```text
mutation -> C7 ProviderBinding -> env-5gc-sim C6
domain read -> C2
network observation -> C4
```

删除/停止：

```text
legacy Sandbox 5GC Observation relay consumer
legacy simulator direct Provider
legacy MCP dependency for migrated path
```

必须保留：

```text
Runtime dispatch/Outcome/Reconcile authority
```

不能把 migration变成 Runtime直接读 simulator internal state。

## 11. S7-03 Hidden Consumer Search

搜索不是只 grep一个字符串。

至少覆盖：

```text
Go imports
symbol refs
config keys
CLI flags
default ports
HTTP paths
test fixtures
CI scripts
docker/compose manifests
docs/examples
generated config
feature flags
fallback branches
environment variables
service discovery names
```

关键词至少：

```text
UnknownDisposition
StateMutation
ResponseSuppressed
responseSuppressed
pendingMutation
sandbox-mcp
provider-listen
ObservePredicates
GroundTruth
groundtruth
legacy simulator package paths
old :8787 / legacy provider endpoints where relevant
```

结果必须人工分类：

```text
REMOVE
RETAIN_COMPAT
FALSE_POSITIVE
BLOCKED
```

不是 grep为空才算合格；保留项必须有理由和 owner。

## 12. S7-04 Remove and Re-run

删除后必须重跑：

```text
S4-01..05
S5-01..06
S6-01..08
```

以及各 owner repository基础 Gate。

原因：

```text
migration acceptance before deletion
!= proof that hidden fallback is gone
```

只有删除后仍通过，才能证明新路径独立成立。

## 13. S7-05 Cleanup Ownership

迁移/验收创建的对象按 owner清理：

```text
Lab -> managed process/resource
Sandbox -> Environment/control
Service Fabric -> endpoint registration/lane/lease-owned resources as defined
Benchmark Engine -> InterventionInstance
env-5gc-sim -> live world process state via process teardown/reset
Runtime -> bound invocation/run state according to owner lifecycle
```

禁止：

```text
scan all processes and kill by name
delete all sessions/resources globally
clean another Environment's registrations
drop evidence needed for acceptance
```

## 14. Compatibility Registry

S7 若必须暂时保留 compatibility，集中记录：

```text
compatId
legacy surface
owner
reason
remaining consumer
replacement
expiration/removal gate
default enabled?
acceptance impact
```

原则：

```text
default disabled where possible
no new consumer
no hidden fallback
observable when used
```

不能散落在代码注释里。

## 15. Config / Flag Cleanup

每个删除的 legacy surface同步处理：

```text
CLI flag
env var
config field
default port
discovery entry
README
example
test fixture
CI job
deployment manifest
```

如果 parser为兼容仍接受旧字段：

```text
must mark deprecated
must not reactivate old architecture
must have removal gate
```

## 16. Test Cleanup

旧测试分三类：

```text
migrate
  -> 测的行为仍有效，改测新 owner

delete
  -> 测的是明确废弃 shortcut

retain-characterization
  -> 为证明 legacy删除/兼容行为保留短期测试
```

不能因为旧测试难改就保留旧 production代码。

## 17. Data / Evidence Preservation

删除 live legacy path不等于删除历史证据。

需要保留：

```text
historical acceptance artifacts
old commit refs
migration inventory
before/after consumer search
compatibility decisions
```

但旧 mutable runtime state文件如果不再属于任何 owner，应有明确清理规则，不作为新 source authority继续读取。

## 18. Build and Dependency Cleanup

最终：

```text
go.mod/go.sum no unused legacy dependency
no package import cycle introduced by adapter move
no dead build tag keeps old path silently enabled
no default compose service starts old provider
```

中央 Go layout/仓库规范继续 PASS。

## 19. Rollback Philosophy

S7 不是通过长期自动 fallback提供 rollback。

若删除变更出现问题：

```text
rollback = source/deployment version rollback under operator/release control
```

而不是：

```text
runtime detects new path error
-> silently call legacy implementation
```

后者会破坏 evidence和authority。

## 20. Required S7 Tests

建议：

```text
TestS7_01_SandboxUsesOnlyNewSimulationPath
TestS7_02_RuntimeUsesC2C4C6Paths
TestS7_03_NoRequiredHiddenLegacyConsumer
TestS7_04_NewPathPassesWithLegacyRemoved
TestS7_05_CleanupTouchesOnlyOwnedResources
```

真正 S7-01/02/04/05 为 CROSS_REPO；S7-03 是 CONTRACT/search Gate。

## 21. Evidence

每次 removal run至少：

```text
before commit refs
after commit refs
S1 inventory snapshot
consumer switch list
compat registry
pre-delete S4-S6 result
legacy disable proof
deletion diff
post-delete S4-S6 result
hidden-consumer search raw output
cleanup manifest
```

## 22. Common Failure / Diagnosis

### 删除后测试仍过，但 legacy binary还在 compose默认启动

仍未完成，deployment residue。

### 新 Provider失败时旧 Provider接管

hidden fallback，FAIL。

### Sandbox不再调用旧 simulator，但还转发旧 5GC Observation

S7-02/03未完成。

### grep有 GroundTruth 就全部删除

错误。先区分 evaluator-only compatibility与错误 ownership。

### 为了回滚保留长期双写

错误。会产生双 authority。

## 23. Exit Formula

```text
S7-01 PASS
S7-02 PASS
S7-03 PASS
S7-04 PASS
S7-05 PASS

AND migrated scope has no REQUIRED legacy consumer
AND no automatic legacy fallback
AND retained compatibility is explicit/owned/gated
AND post-delete S4-S6 still PASS
AND cleanup/evidence complete
```

## 24. 完成后的目标状态

```text
env-5gc-sim
  owns simulated 5GC domain state / facts / NF behavior

ca-service-fabric
  owns simulated protocol boundary / Network Observation / fault

ca-sandbox
  owns Environment/scheduler/control

ca-lab
  owns materialized process/resources

ca-runtime
  owns ProviderBinding / Outcome / Reconcile

legacy ca-sandbox 5GC simulator shortcuts
  absent from migrated live path
```


## 16. Current executable S7 cutover

The migrated formal consumer is now split so the owner-stack path can survive deletion of the legacy Runtime/Sandbox path.

### 16.1 Benchmark Engine removal unit

The current Engine deletion unit is intentionally narrow:

```text
production legacy:
  server/v2alpha1/runtime_sandbox_formal.go
  server/v2alpha1/formal_judgment.go

legacy-only characterization tests:
  server/v2alpha1/runtime_sandbox_integration_test.go
  server/v2alpha1/formal_judgment_test.go
```

The following are **not** part of that deletion unit:

```text
formal_case_common.go
  canonical/published case identity + neutral check helpers

formal_ownerstack*.go
  env-5gc-sim C2/C6 + Fabric C4/C5 + Runtime owner-stack execution/judgment

formal_case_common_test.go
formal_ownerstack*_test.go
  replacement-path unit/live coverage
```

This split matters because deleting the legacy unit must not delete case identity, verdict shape, or owner-stack coverage.

### 16.2 Historical execution sequence

The one-shot S7 runners were retired after the migration completed. Their final committed results remain in [`20260922-s7-current-head-final-postremoval-v7`](../../artifacts/acceptance/20260922-s7-current-head-final-postremoval-v7/run-manifest.json). S7 case identities and expected outcomes remain normative for interpreting that evidence; current implementation locators are indexed in [`TRACEABILITY.md`](../TRACEABILITY.md). The former runner source names are retained in archived manifests only and are not executable instructions.

### 16.3 Hidden-consumer classification

The retired hidden-consumer scan classified source/config/script matches in the preserved S7 evidence; it is not a current tool.

It distinguishes:

```text
REQUIRED_CONSUMER
  product/runtime/config consumer that blocks S7

LEGACY_OWNER_SOURCE
  ca-sandbox legacy producer/characterization source; not itself proof of a live consumer

RETAIN_TEST_OR_CHARACTERIZATION
  non-production regression/characterization reference

RETAIN_EVALUATOR_GROUNDTRUTH
  Benchmark evaluator GroundTruth semantics outside the migrated simulator consumer

RETAIN_COMMENT / RETAIN_NONPRODUCTION
  explanatory/history-only references
```

S7 does not require deleting Benchmark GroundTruth as a domain concept. It requires eliminating the migrated simulator GroundTruth/Observation shortcut as a product consumer/fallback.

### 16.4 PASS discipline

Code presence alone does not promote S7.

```text
precutover runner PASS
  -> may promote S7-01/S7-02 after evidence review

legacy deletion + postremoval runner PASS
  -> may promote S7-03/S7-04/S7-05 after evidence review

no local execution
  -> remain NOT_RUN
```
