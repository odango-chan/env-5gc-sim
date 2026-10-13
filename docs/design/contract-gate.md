# S0 Contract Gate Design

Status: Accepted  
Version: v0.1  
Date: 2026-09-18

## 1. 目的

本文定义 `env-5gc-sim` 首个实施阶段 **S0 Contract Gate** 的可执行设计。

S0 不实现 5GC simulator 业务行为。它只做一件事：

> 在任何 World/C2/C6 production code 出现之前，先把已经存在的 canonical schema、fixture、canonicalization、digest 和 JSON Schema 无法表达的跨记录不变量变成可重复、可失败、可审计的机器 Gate。

S0 回答“怎么实现 Gate”；行为通过标准仍以：

```text
docs/migration/phase-acceptance.md
  S0-01 .. S0-05
```

为唯一 authority。

实际 PASS/FAIL/BLOCKED 只记录到 `docs/WORK.md`，证据规则见 `docs/migration/acceptance-evidence.md`。

## 2. S0 的边界

### 2.1 S0 owns

S0 可以实现：

```text
Go module bootstrap
canonical schema loading
Draft 2020-12 validation
local $ref closure validation
fixture catalog / loader
strict JSON/YAML decoding for contract artifacts
schema profile digest
canonical JSON helper
C2 cross-record invariant checks
C6 cross-record invariant checks
positive/negative contract fixtures
fail-closed contract tests
repository contract-gate command through go test
```

### 2.2 S0 does not own

S0 不实现：

```text
WorldStore
world mutation/runtime revision progression
FactReader production service
OperationService production service
SMF/UPF endpoint
PFCP exchange
Sandbox scheduler adapter
Service Fabric adapter
Runtime Provider adapter
Benchmark intervention/evidence runtime
```

这些从 S2/S3 以后进入。

S0 也不重新定义 C1/C3/C4/C5/C7/C8。

## 3. Bootstrap 决策

### 3.1 S0 初始化 Go module

S0 是第一个需要可执行 contract tooling 的阶段，因此 **Go module 在 S0 初始化，而不是等待 S2**。

固定 module path：

```text
github.com/odango-chan/env-5gc-sim
```

仓库 profile：

```text
class            = application
root package     = false
public packages  = none
pkg/             = forbidden
```

创建 `go.mod` 的同一变更必须同步：

```text
connectionagent/configs/go-repository-layout.json
env-5gc-sim/AGENTS.md if profile changes
```

并执行中央 Gate：

```bash
python3 scripts/validate_go_layout.py --require-all
```

Go directive 跟随 ConnectionAgent 当前构建/CI 支持版本；本文不长期冻结具体 patch toolchain。

### 3.2 S0 不创建业务 binary

S0 不要求 `cmd/env-5gc-sim` 已经可运行。

允许：

```text
go.mod
internal/contractcodec/**
internal/contracttest/**
schemas/**
```

S2 开始 production simulator composition 后再创建：

```text
cmd/env-5gc-sim/
internal/world/
internal/fact/
internal/operation/
...
```

这样避免为了“有 binary”而在 S0 引入空服务或假 READY。

## 4. 目标目录

S0 完成后的最小结构建议：

```text
go.mod
go.sum

schemas/
└── v1alpha1/
    ├── *.schema.yaml
    ├── schema.lock.json              # generated / derived
    └── fixtures/
        ├── README.md
        ├── manifest.yaml             # test metadata, not public contract
        ├── *.json                    # valid canonical fixtures
        └── invalid/
            └── *.json                # intentionally invalid inputs

internal/
├── contractcodec/
│   ├── canonical.go
│   ├── schema.go
│   └── digest.go
└── contracttest/
    ├── fixtures.go
    ├── c2_invariants.go
    ├── c6_invariants.go
    ├── schema_test.go
    ├── fixture_test.go
    ├── c2_invariants_test.go
    ├── c6_invariants_test.go
    └── canonical_test.go
```

职责：

```text
contractcodec
  = pure private machine-contract helpers
  = later S2 code may reuse canonical/digest helpers
  != test orchestration
  != public Go API

contracttest
  = repository-owned Gate orchestration
  = fixture catalog + invariant assertions
  != runtime package
```

禁止为了 S0 创建顶层 public Go package。

## 5. 输入与输出

### 5.1 输入

S0 只消费本仓 owning artifact：

```text
schemas/v1alpha1/fivegc-sim-common.schema.yaml
schemas/v1alpha1/fivegc-sim-world.schema.yaml
schemas/v1alpha1/fivegc-sim-source-fact.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-request.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-result.schema.yaml
schemas/v1alpha1/fivegc-sim-fact-read-error.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-request.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-result.schema.yaml
schemas/v1alpha1/fivegc-sim-operation-error.schema.yaml
schemas/v1alpha1/fivegc-sim-process-config.schema.yaml
schemas/v1alpha1/fivegc-sim-process-identity.schema.yaml
schemas/v1alpha1/fivegc-sim-process-health.schema.yaml
schemas/v1alpha1/fivegc-sim-world-reset-request.schema.yaml
schemas/v1alpha1/fivegc-sim-world-reset-result.schema.yaml
schemas/v1alpha1/fivegc-sim-process-error.schema.yaml

schemas/v1alpha1/provider.openapi.yaml
schemas/v1alpha1/control.openapi.yaml
schemas/v1alpha1/fixtures/**
```

以及语义 authority：

```text
docs/design/observations.md
docs/design/capabilities.md
docs/design/process-and-bindings.md
docs/design/versioning-and-compatibility.md
schemas/README.md
```

### 5.2 输出

S0 产生：

```text
1. 可执行 Draft 2020-12 schema gate
2. 完整 positive/negative fixture corpus
3. schema.lock.json
4. deterministic canonicalization + digest helpers
5. C2/C6 cross-record invariant tests
6. structural validation for process schemas and OpenAPI refs
7. one-command repository contract gate
8. S0-01..05 evidence
```

S0 不产生 runtime SourceFact、OperationResult 或真实 world。Process schema/OpenAPI 在 S0 只做 structural/ref/digest Gate；其 route/status/behavior fixture tests 在 Process Preparation 实现。

## 6. Schema loading 与严格解析

### 6.1 Schema parser

Canonical schema 使用 YAML 保存，但 Gate 不能用“宽松 YAML 解析”掩盖 contract 错误。

必须：

```text
reject duplicate mapping keys
reject malformed YAML
resolve YAML scalar into deterministic JSON-compatible value
preserve integer exactness
reject unsupported non-JSON value
```

canonical schema 中禁止使用会让 machine shape 难以审计的 YAML merge/alias shortcut；如果未来确有必要，引入前先更新本文。

### 6.2 Fixture parser

Fixture 是 JSON，必须严格：

```text
reject duplicate object keys
reject trailing non-whitespace bytes
reject NaN / Infinity
preserve integer exactness
reject malformed UTF-8
```

不能使用“最后一个 duplicate key 赢”的宽松行为。

### 6.3 additionalProperties

当前 canonical schema 大量使用：

```yaml
additionalProperties: false
```

S0 必须有 negative fixture 证明 unknown field 真正失败。

不能在 Go decoder 里先静默丢掉 unknown field，再把被删过的对象送给 schema validator。

正确顺序：

```text
raw bytes
-> strict parse preserving all fields
-> schema validation
-> optional typed decode
```

## 7. Draft 2020-12 Schema Gate

### 7.1 Required behavior

S0 schema engine 必须实际支持本仓用到的 Draft 2020-12 行为，包括：

```text
$schema
$id
$ref
$defs
oneOf
allOf
if / then
const
enum
required
additionalProperties
properties: false
pattern
minimum / maximum
uniqueItems
minItems
```

选择具体 Go library 是 implementation detail，但在合入前必须由 tests 证明这些能力，而不是因为依赖名叫 jsonschema 就假定支持。

### 7.2 Local $ref closure

S0 v1alpha1 允许 canonical contract 的本地相对 `$ref`：

```text
fivegc-sim-common.schema.yaml#/$defs/...
fivegc-sim-source-fact.schema.yaml
```

Gate 必须：

```text
resolve relative path from referring schema
ensure target stays under schemas/v1alpha1
ensure target exists
ensure referenced fragment resolves
detect cyclic loader recursion safely
```

禁止 canonical contract 通过任意网络 URL 动态抓 schema dependency。

`$schema: https://json-schema.org/draft/2020-12/schema` 是 meta-schema identity，不表示 Gate 每次运行需要联网。

### 7.4 OpenAPI 3.1 Gate

`schemas/v1alpha1/provider.openapi.yaml` 和 `control.openapi.yaml` 不按 JSON Schema root 处理。

S0 必须单独验证：

```text
openapi == 3.1.0
YAML strict parse / duplicate-key rejection
all local $ref targets exist
all external schema refs stay under schemas/v1alpha1
operationId unique
documented routes unique
request/response body refs point to canonical owner schemas
C2/C6 payload shape is referenced, not redefined inline
no arbitrary network-fetched schema dependency
```

Provider canonical routes：

```text
GET  /v1/world
POST /v1/facts/read
POST /v1/operations
```

Control canonical routes：

```text
GET  /management/v1/identity
GET  /management/v1/healthz
GET  /management/v1/readyz
POST /management/v1/drain
GET  /management/v1/operations/{operationId}
POST /internal/v1/world/reset
```

OpenAPI 只拥有 route/status/body binding；payload field/enum shape 仍由对应 JSON Schema owning。

### 7.3 ID uniqueness

所有 canonical root schema：

```text
must have unique $id
must have expected api profile
must not silently shadow another local schema
```

同一个 `$id` 对应不同内容直接 Gate FAIL。

## 8. Schema Profile Digest

### 8.1 为什么不是 raw-file SHA

`schemaDigest` 是 machine identity，不能因为：

```text
YAML indentation
comment
line ending
map key presentation order
```

变化就改变。

同时，一个 root schema 的语义依赖 `fivegc-sim-common.schema.yaml` 等被引用 schema，因此不能只 hash root 文件本身。

### 8.2 算法：`ca-schema-profile-sha256/v1`

对一个 root schema：

1. strict parse root；
2. 递归收集所有 repository-local `$ref` target root schema；
3. 每个 schema document 转成 canonical JSON；
4. 对每个 document 计算 `sha256(canonical-json)`；
5. 以 schema `$id` 作为 key，按 `$id` 升序排序；
6. 构造 profile manifest：
   ```text
   <schema-id>\n<document-digest>\n
   ```
7. 对完整 manifest 计算 SHA-256；
8. wire value 表达为：
   ```text
   sha256:<64 lowercase hex>
   ```

因此：

```text
referenced common schema semantic shape changes
-> dependent root schemaDigest changes
```

### 8.3 schema.lock.json

S0 生成并提交：

```text
schemas/v1alpha1/schema.lock.json
```

它是**派生 lock artifact，不是第二 authority**。

至少包含：

```json
{
  "algorithm": "ca-schema-profile-sha256/v1",
  "profile": "connectionagent.io/v1alpha1",
  "roots": [
    {
      "id": "...",
      "path": "...",
      "digest": "sha256:..."
    }
  ]
}
```

规则：

```text
schema/algorithm change
-> regenerate lock
-> Gate verifies clean regeneration
```

手工编辑 lock 不能作为修改 schemaDigest 的办法。

## 9. Canonical JSON

### 9.1 基本编码

`contractcodec` 提供 deterministic canonical JSON：

```text
UTF-8
object keys lexicographically sorted
no insignificant whitespace
JSON string escaping deterministic
integer decimal form canonical
true / false / null standard JSON spelling
```

当前 v1alpha1 contract 不使用 floating-point business value；未来若引入 float，必须先版本化定义 canonical number rule。

### 9.2 Array 不是一律排序

数组只有在 contract 语义明确为 set/map-like collection 时才排序。

当前冻结：

```text
ExplicitRef[]
  sort by (authority, type, ref)
  reject duplicate triple

PfcpResourceFact.resources[]
  sort by pfcpResourceRef
  reject duplicate pfcpResourceRef

sourceFactRefs[]
  treat as ref set
  lexicographic order
  reject duplicate

protocolTransactionRefs[]
  preserve modeled transaction order
  do NOT blindly sort
```

普通业务数组默认保留语义顺序。

### 9.3 Producer canonical form

S0 Gate 不只在 digest 前偷偷排序。

对 contract 明确要求 stable order 的 collection：

```text
canonical fixture should already be emitted in canonical order
producer later must emit canonical order
digest helper normalizes defensively
```

这样 human review 与 wire artifact 本身也是稳定的。

## 10. SourceFact `schemaDigest` 与 `contentDigest`

### 10.1 schemaDigest

`FiveGCSimSourceFact.spec.schemaDigest`：

```text
= schemaRef 指向 root schema 的 ca-schema-profile-sha256/v1 digest
```

首片 SourceFact 使用：

```text
schemaRef
  -> FiveGCSimSourceFact.v1 canonical root schema identity

schemaDigest
  -> that root + local transitive schema dependency profile digest
```

正向 SourceFact fixture 必须从 `schema.lock.json` 取得真实 digest；禁止填假的 64 位字符串只为了过 pattern。

### 10.2 contentDigest

`contentDigest` 表示一份 owner-native SourceFact material 的 canonical content。

算法名：

```text
ca-source-fact-content-sha256/v1
```

digest input：

```text
完整 FiveGCSimSourceFact document
minus spec.materialRef
minus spec.contentDigest
then normalize set-like fields
then canonical JSON
then SHA-256
```

保留在 digest 中：

```text
sourceAuthority
factRef
schemaRef/schemaDigest
recordFamily/recordType
worldRef/worldGeneration/worldRevision
subjectRef
resolution
accessClass
typed value
correlationRefs
```

原因：

- `materialRef` 是存储 locator，不应改变内容 identity；
- `contentDigest` 不能自引用；
- `factRef` 与 world fence 属 source record identity，不能从 owner-native material 中抹掉。

### 10.3 Human-readable text

当前 SourceFact schema没有 `summary`，但 FactReadResult/OperationResult/Error 有 `summary`。

用于 fixture semantic equality 的 helper 必须把：

```text
summary
future explicitly-declared human-only reasonText
```

视为 non-semantic presentation field。

这不意味着 producer 可以在 `summary` 泄漏未授权 truth。特别是 `WAIT_EXPIRED` summary 仍不得声称资源“肯定 committed/not committed”。

S0 只确保 human text 不参与 machine equality/digest；knowledge-boundary correctness 在 C6 component/system case继续验证。

## 11. Fixture Catalog

### 11.1 manifest.yaml

S0 新增：

```text
schemas/v1alpha1/fixtures/manifest.yaml
```

它是 repository test metadata，不是 public wire contract。

每项至少：

```yaml
id: c2-pfcp-current-request
file: c2-pfcp-current.request.json
schema: ../fivegc-sim-fact-read-request.schema.yaml
expect: VALID
cases: [S0-02]
```

`expect`：

```text
VALID
INVALID_SCHEMA
INVALID_INVARIANT
```

其中：

- `INVALID_SCHEMA`：单文件 schema validation 必须失败；
- `INVALID_INVARIANT`：各文件可能 schema-valid，但组合/语义不变量 Gate 必须失败。

### 11.2 已有 valid fixtures

保留现有 7 个 fixture，不因 S0 重命名历史文件：

```text
c2-pfcp-current.request.json
c2-historical-unavailable.result.json
c2-stale-generation.error.json
c6-create.request.json
c6-response-loss.result.json
c6-cleanup-already-absent.result.json
c6-stale-generation.error.json
```

### 11.3 S0 必补 valid fixtures

至少补齐：

```text
C2 registration FOUND + SourceFactMaterial
C2 PDU_SESSION KNOWN_ABSENT + SourceFactMaterial
C2 PFCP_RESOURCE FOUND resourceCount=1
C2 PFCP_RESOURCE FOUND resourceCount>1
C2 ordinary/evaluator-only access pair

C6 normal create COMPLETED + DISPATCHED
C6 endpoint REJECTED + DISPATCHED
C6 INVALID_PRESTATE + NOT_DISPATCHED
C6 cleanup existing resource + DISPATCHED
C6 expected revision mismatch acceptance error
```

fixture 中 `schemaDigest` 必须来自 lock。

### 11.4 S0 必补 invalid schema fixtures

至少：

```text
unknown apiVersion
unknown kind
unknown contractVersion
unknown factSemantic
unknown operationSemantic
unknown resultCode
unknown resolution
unknown extra field
missing required field
duplicate JSON object key
CURRENT read with revision
AT_REVISION without revision
malformed SubjectRef
worldRevision with leading zero
invalid S-NSSAI sd
duplicate unique ref
UNAVAILABLE with sourceFact
FOUND without sourceFact
DISPATCHED without protocolTransactionRefs
NOT_DISPATCHED with protocolTransactionRefs
INVALID_PRESTATE + DISPATCHED
REJECTED + NOT_DISPATCHED
```

### 11.5 S0 必补 invalid invariant fixtures

JSON Schema 无法完全表达的 negative case 至少包括：

```text
C2 result/sourceFact worldRef mismatch
C2 result/sourceFact generation mismatch
C2 evaluatedWorldRevision/sourceFact worldRevision mismatch
C2 result/sourceFact subject mismatch
C2 result/sourceFact resolution mismatch
PFCP resourceCount != len(resources)
PFCP resources not stable ordered
duplicate pfcpResourceRef
correlationRefs not canonical ordered
SourceFact schemaDigest mismatch with schema.lock
SourceFact contentDigest mismatch

C6 endWorldRevision < startWorldRevision
C6 ALREADY_ABSENT changes revision
C6 sourceFactRefs duplicate/noncanonical
C6 COMPLETED+NOT_DISPATCHED with unsupported semantic/reason
```

## 12. C2 Cross-record Invariants

S0 C2 invariant checker至少实现：

### 12.1 Result ↔ SourceFact fence

当 `FactReadResult.spec.sourceFact` 存在：

```text
result.worldRef
  == sourceFact.spec.worldRef

result.worldGeneration
  == sourceFact.spec.worldGeneration

result.evaluatedWorldRevision
  == sourceFact.spec.worldRevision
```

### 12.2 Subject

```text
result.subjectRef == sourceFact.spec.subjectRef
```

比较使用 canonical typed equality，不使用 JSON 文本字符串比较。

### 12.3 Resolution

```text
FOUND / KNOWN_ABSENT / KNOWN_NEGATIVE
  -> sourceFact exists
  -> sourceFact.resolution == result.resolution

UNAVAILABLE / INVALID_QUERY
  -> sourceFact absent
```

### 12.4 factSemantic ↔ record type

```text
UE_REGISTRATION
  -> 5gc.registration / RegistrationFact.v1

UE_REGISTRATION_CONTEXT
  -> 5gc.registration_context / RegistrationContextFact.v1

PDU_SESSION
  -> 5gc.pdu_session / PduSessionFact.v1

USER_PLANE_CONNECTIVITY
  -> 5gc.user_plane_connectivity / UserPlaneConnectivityFact.v1

PFCP_RESOURCE
  -> 5gc.pfcp_resource / PfcpResourceFact.v1
```

### 12.5 PFCP resource

当 resolution=FOUND 且 recordType=PfcpResourceFact.v1：

```text
resourceCount == len(resources)
resourceCount >= 1
resources unique by pfcpResourceRef
resources canonical ordered by pfcpResourceRef
```

duplicate resource **作为业务异常** 指的是多个不同 resourceRef 同时存在，不是同一 resourceRef 在数组里重复。

### 12.6 Schema/content digest

```text
schemaRef known
schemaDigest matches schema.lock
contentDigest when present matches canonical content
```

## 13. C6 Cross-record Invariants

### 13.1 Revision

同 generation 的 OperationResult：

```text
parse(startWorldRevision) <= parse(endWorldRevision)
```

revision 是无符号十进制逻辑值，不按字符串字典序比较。

### 13.2 Dispatch/result

除 schema 自身规则外，Gate 显式锁定：

```text
INVALID_PRESTATE
  -> NOT_DISPATCHED

REJECTED
  -> DISPATCHED

WAIT_EXPIRED
  -> DISPATCHED

DISPATCHED
  -> protocolTransactionRefs non-empty

NOT_DISPATCHED
  -> protocolTransactionRefs absent
```

### 13.3 Idempotent no-op

首片唯一允许：

```text
operationSemantic = PFCP_RESOURCE_CLEANUP
resultCode = COMPLETED
backendEffectDispatch = NOT_DISPATCHED
reasonCode = ALREADY_ABSENT
startWorldRevision == endWorldRevision
```

其他 `COMPLETED + NOT_DISPATCHED` 均 Gate FAIL。

### 13.4 WAIT_EXPIRED knowledge boundary

Machine shape 必须没有：

```text
committed
notCommitted
shouldRetry
retrySafe
finalOutcome
```

等 generic oracle/retry field。

因为 canonical schema `additionalProperties:false`，这些 typed leak 应被 schema Gate 拒绝。

Canonical WAIT_EXPIRED fixture 的 summary 只能描述：

```text
terminal response knowledge not obtained before deterministic deadline
```

不能宣称 side effect 的最终 truth。

### 13.5 Refs

```text
callerCorrelationRefs
  -> canonical ExplicitRef order + unique

sourceFactRefs
  -> lexicographic canonical order + unique

protocolTransactionRefs
  -> unique
  -> preserve modeled order
```

## 14. Fail-closed 规则

S0 Gate 的默认行为：

```text
unknown version        -> fail
unknown enum           -> fail
unknown required profile -> fail
unresolved $ref        -> fail
unknown field          -> fail
invalid digest         -> fail
invariant mismatch     -> fail
fixture not in manifest -> fail
manifest points to missing file -> fail
unexpected extra fixture -> fail unless explicitly classified
```

不能：

```text
warn and continue
map unknown enum to UNKNOWN
drop unknown field
guess nearest operation/fact name
autofix fixture before validation
```

S0 是 contract Gate，不是 migration leniency layer。

## 15. Fixture 与 schema 的变更流程

变更顺序：

```text
semantic change?
  -> update observations.md / capabilities.md / ADR if needed

wire shape change?
  -> update canonical schema

then
  -> regenerate schema.lock
  -> update positive/negative fixtures
  -> update manifest
  -> run S0 gate
  -> review digest diff
```

如果只是 human `summary` 文案变化：

```text
schema/profile digest unchanged
semantic equality unchanged
fixture raw bytes may change
```

如果 common referenced type发生 machine shape 变化：

```text
dependent schema profile digest changes
```

即使 root schema 文件本身没有改。

## 16. One-command Gate

S0 完成后本仓必须至少支持：

```bash
go test ./internal/contractcodec ./internal/contracttest
go test ./...
go vet ./...
```

推荐在 `internal/contracttest` 中提供一个总 Gate test，使 `go test ./...` 自动覆盖：

```text
schema lock freshness
all manifest fixtures classified
schema validation
negative schema cases
C2 invariants
C6 invariants
canonicalization/digest vectors
```

不要求为了 S0 新增长期 shell wrapper。若 CI 后续需要统一入口，可以增加薄脚本，但脚本只编排上述 Gate，不复制业务判断。

## 17. Golden vectors

为避免以后 Go 实现重构改变 digest，S0 至少固定以下 golden vector：

```text
schema profile digest vector
ExplicitRef unordered -> canonical ordered vector
PFCP resources unordered -> canonical ordered vector
SourceFact contentDigest vector
summary changed -> semantic equality unchanged vector
worldRevision numeric compare: "9" < "10"
```

Golden expected value必须由已评审算法产生并提交；测试不能“运行时计算 expected 再和自己比较”。

## 18. S0 Case Mapping

本文实现设计映射到唯一验收编号：

|S0 case|设计实现|
|---|---|
|S0-01|§6～8：strict parse、Draft 2020-12、$ref closure、schema lock|
|S0-02|§11、§14：positive/negative fixture manifest 与 fail-closed|
|S0-03|§10、§12：C2 SourceFact/canonical/digest/cross-record invariant|
|S0-04|§13：C6 revision/dispatch/idempotent no-op/WAIT_EXPIRED invariant|
|S0-05|§8～10、§17：canonicalization、digest、human text non-semantic golden vectors|

本文不能改变 S0-01～05 的通过定义；如发现验收定义本身需要改变，修改 `phase-acceptance.md` 并明确 review，而不是在测试代码里偷偷放宽。

## 19. S0 Definition of Done

S0 完成必须同时满足：

```text
go.mod initialized
central Go layout profile updated and validation PASS
all canonical `schemas/v1alpha1/*.schema.yaml` load/validate
all JSON Schema local refs resolve offline
OpenAPI 3.1 structural/local-ref Gate PASS
schema.lock generated and freshness checked
all existing fixtures classified
all required positive fixtures present
all required invalid schema fixtures present
all required invalid invariant fixtures present
canonical/digest golden vectors present
S0-01 PASS
S0-02 PASS
S0-03 PASS
S0-04 PASS
S0-05 PASS
go test ./... PASS
go vet ./... PASS
acceptance evidence complete
WORK updated
```

只有 S0 完成后，S2 才允许开始 World/C2/C6 production implementation。

S1 legacy characterization 可与 S0 并行，因为它不依赖 S0 production code。

## 20. 明确禁止

S0 期间禁止：

```text
用假的 schemaDigest 填 fixture
只检查 JSON 能 parse 就宣称 schema PASS
validator 不支持 2020-12 仍继续使用
忽略 unresolved $ref
fixture 未登记但测试自动跳过
unknown enum 映射成默认值
自动删除 unknown field 后再 validate
把 summary/reasonText 纳入 machine semantic equality
把所有 array 无脑 sort
把 protocolTransactionRefs 当 set 改序
引入 World/SMF/UPF 业务实现来“帮助测试”
为 C1/C3/C4/C5/C7/C8 发明本仓 schema
```

S0 的成功标准不是“测试框架搭好了”，而是 **本仓 canonical machine schemas 已被严格、可复现、fail-closed 的 Gate 锁住；其中 C2/C6 还完成 cross-record semantic invariant Gate，Process surface完成 structural/profile Gate**。
