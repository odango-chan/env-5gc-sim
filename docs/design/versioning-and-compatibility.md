# Versioning and Compatibility

Status: Accepted  
Version: v0.1  
Date: 2026-09-18

## 1. 目的

本文定义 `env-5gc-sim` 的 machine contract、HTTP owner API、process config 与 adapter 的版本/兼容性规则。

它回答：

```text
apiVersion 什么时候变
contractVersion 什么时候变
schema $id / schemaDigest 表示什么
/v1/... HTTP path 表示什么
什么修改算 breaking
新增 optional field 是否兼容
新增 enum 是否兼容
旧 contract 何时可以删除
consumer 怎样做 admission/fail closed
```

本文不替代具体 schema；machine shape 仍以 `schemas/v1alpha1/**` 为准。

## 2. 四层版本身份必须分开

### 2.1 `apiVersion`

多数 owner data families 当前：

```text
connectionagent.io/v1alpha1
```

它表示 ConnectionAgent ecosystem 的 wire profile。

它不是：

```text
repository release version
Go module version
HTTP route version
individual semantic operation version
```

### 2.2 `contractVersion`

当前：

```text
v1
```

它表示一个 kind/family 的 semantic contract generation。

例如：

```text
FiveGCSimOperation + contractVersion=v1
FiveGCSimFactRead + contractVersion=v1
```

若同一 semantic family 出现不可兼容的语义重定义，应创建新的 contractVersion，而不是复用 `v1` 改含义。

### 2.3 Schema `$id` + profile digest

`$id` 标识 canonical schema document identity。

`schemaDigest` / `schema.lock` 标识**精确 machine shape + transitive local schema dependency profile**。

因此：

```text
same apiVersion
same contractVersion
different schemaDigest
```

是可能的。

consumer admission必须以实际支持的 schema/profile identity 为准，不能只看字符串 `v1` 就假定完全兼容。

Process configuration has an explicit breaking profile at
`FiveGCSimProcessConfig.v2`: v1 external scheduler/Fabric bindings and the
standalone JSON profile are no longer accepted by `serve` or `check-config`.
ProcessIdentity and ProcessHealth also use v2 to identify the local-topology
process and `scheduler`/`n4` readiness. C2/C6 payload families retain v1; the
optional `protocolTransactions` detail records only actual PFCP wire identity,
while existing `protocolTransactionRefs` retain their current correlation-ref
semantics. The C6 `pfcpResourceRef` field is a conditional exact-profile
addition: dispatched `PDU_SESSION_CREATE` results carry the owner-generated
cleanup handle even when C2 currently resolves the resource as absent. It does
not assert materialization and is not PFCP wire identity. Strict consumers must
admit the matching schema profile before consuming this result shape.

`FiveGCSimProcessConfig.v3` replaces the former single `process.listen` with
required, distinct `process.providerListen` and `process.controlListen` socket
addresses. This breaking operator profile change enforces the Provider/Control
listener boundary; v2 is not accepted by `serve` or `check-config`.

The v3 operator file is block-style YAML. The JSON Schema remains the canonical
field and value-shape contract; JSON-encoded files are not accepted. YAML aliases,
duplicate keys, multiple documents, unknown fields, and values outside the JSON
data model fail closed before listeners or UDP sockets are opened. The process
config digest is SHA-256 over canonical JSON of the validated v3 profile, so YAML
key order and formatting do not alter semantic identity.


### 2.4 HTTP route family

当前：

```text
/v1/world
/v1/facts/read
/v1/operations
/internal/v1/world/reset
```

这里的 `v1` 是 HTTP surface family，不等于 schema `apiVersion` 或 `contractVersion`。

HTTP path family只在 route/resource semantics发生不可兼容变化时升级。

## 3. Alpha 阶段的兼容原则

当前 `v1alpha1` 采用：

```text
strict consumer
exact schema validation
unknown field fail closed
unknown enum fail closed
unknown version fail closed
explicit admission
```

因此不能套用“JSON 多一个 optional field，旧 consumer 会忽略，所以兼容”的宽松规则。

当前 schema普遍：

```yaml
additionalProperties: false
```

所以：

> 对已存在 object 增加 optional property，也可能导致旧 consumer 拒绝新 producer 的 payload。

在当前 profile 中，这属于需要显式 compatibility handling 的 machine-shape change。

## 4. Change classification

### 4.1 NON_WIRE

不改变 machine identity：

```text
Markdown prose
comment
YAML formatting
schema key presentation order
human-only summary wording where semantic identity excludes it
test refactor with same vectors
```

要求：

```text
schema profile digest unchanged
contract behavior unchanged
```

### 4.2 EXACT_PROFILE_CHANGE

machine schema发生变化，但 semantic family仍可保持 contractVersion：

```text
add optional field
tighten/loosen description-neutral pattern when semantics unchanged
add a new route-specific process diagnostic field
change local referenced common schema
```

由于 strict consumer，这类变更：

```text
must change schema profile digest
must update schema.lock
must update fixtures/tests
must update advertised supported contract identity
must not be silently accepted by old consumer
```

producer/consumer只有在共同支持该 exact/new profile时才可 admission。

### 4.3 CONTRACT_BREAKING

需要新 `contractVersion` 或新 kind/family：

```text
change existing field meaning
change resolution/result semantic meaning
change dispatch/idempotency semantics
change world generation/revision meaning
change required identity/fence semantics
remove field
rename field
change field type
reuse enum value with different meaning
change subject identity meaning
change digest/canonicalization semantics for existing contract generation
```

例如：

```text
FiveGCSimOperation contractVersion v1
-> v2
```

旧 v1可以在迁移窗口继续并存，但不能原地改义。

### 4.4 API_PROFILE_BREAKING

当多个 family 的 ecosystem profile需要统一升级，或 alpha profile正式进入新稳定级别时，升级：

```text
connectionagent.io/v1alpha1
-> connectionagent.io/v1beta1
-> connectionagent.io/v1
```

这不是每次单 schema变化都要做。

## 5. Enum rule

当前 fail closed。

### 新 enum value

对旧 strict consumer：

```text
unknown enum -> reject
```

因此新增 enum value不是“自动向后兼容”。

要求：

```text
schema/profile digest changes
producer must advertise new profile
consumer must explicitly admit support
old consumer must not map to nearest/default/UNKNOWN unless schema explicitly defines that value
```

### 重命名 enum

breaking。

不得通过 string alias偷偷兼容。

如果迁移需要 alias，必须：

```text
explicit migration adapter
bounded compatibility window
tests
removal gate
```

## 6. Required field rule

### 新 required field

breaking machine shape。

通常：

```text
new contractVersion
or new apiVersion/profile when ecosystem-wide
```

### optional -> required

breaking。

### required -> optional

即使 producer更宽松，也会改变语义保证；必须先评审 semantic impact，不能默认 non-breaking。

## 7. Object field rule

### add optional field

在当前 strict profile：

```text
EXACT_PROFILE_CHANGE
```

旧 consumer可能拒绝，必须通过 profile negotiation/admission处理。

### remove / rename / type change

```text
CONTRACT_BREAKING
```

## 8. HTTP compatibility

### 新增独立 route

若不改变已有 route行为：

```text
transport-additive
```

不要求立即从 `/v1` 升到 `/v2`。

但 deployment/readiness只有在需要该 route 的 consumer明确支持时才可使用。

### 修改已有 request/response shape

由引用的 canonical schema版本规则决定。

### 修改 route semantics

例如：

```text
POST /v1/operations
从同步返回 C6 knowledge
改成仅返回 async task handle
```

属于 HTTP family breaking，需要新 route family，例如 `/v2/...`，不能只换 schemaDigest。

## 9. Process config compatibility

`FiveGCSimProcessConfig.v1` 是 deployment input。

原则：

```text
strict parse
unknown field fail closed
no silent default for identity/binding fields
```

新增 optional config field同样会改变 exact schema profile。

部署 adapter必须：

```text
know supported config schema/profile
render exact admitted config
not pass arbitrary future fields to older binary
```

process config不是 cross-owner C1/C3/C7 contract。

## 10. Supported contract advertisement

`/identity` 应发布 safe contract support信息，至少表达：

```text
apiVersion/profile
family/kind
contractVersion
schema identity/digest or equivalent exact support ref
```

consumer不得仅依赖：

```text
binary version string
repository commit
HTTP route exists
```

来推断 machine compatibility。

## 11. Admission

推荐判断：

```text
consumer required family/version/profile
∩ producer advertised family/version/profile
∩ deployment policy
= admitted exact contract
```

不匹配：

```text
fail before authoritative mutation dispatch
```

不能：

```text
try request and hope decoder works
drop unknown fields
coerce enum
fallback legacy path
```

## 12. Schema digest change rule

`schema.lock` 由 S0算法派生。

任何 canonical schema变化：

```text
regenerate lock
review changed dependent root digests
update fixtures
run contract gate
```

如果 referenced common schema变化：

```text
all transitive dependent root profile digests may change
```

这是预期行为。

## 13. Canonicalization algorithm version

当前：

```text
ca-schema-profile-sha256/v1
ca-source-fact-content-sha256/v1
```

算法本身若改变且会改变既有同一内容的 digest：

```text
must create a new algorithm id
```

例如：

```text
ca-schema-profile-sha256/v2
```

不能在 `/v1` 算法名下静默换算法。

## 14. Deprecation

旧 contract进入 deprecated前必须：

```text
replacement exists
consumer inventory known
migration path documented
new writes/dispatch can be stopped
read compatibility policy explicit
removal acceptance defined
```

Deprecated不等于立即删除。

## 15. Removal

删除旧 contract/surface前：

```text
no REQUIRED consumer
no automatic fallback
migration acceptance PASS
hidden-consumer search clean
compat registry updated
```

S7规则见 `legacy-removal.md`。

## 16. Repository release vs contract version

未来 repository/tag，例如：

```text
env-5gc-sim v0.x / v1.x
```

是软件发布版本。

它可以同时实现多个 machine contract generation。

因此：

```text
software version
!= apiVersion
!= contractVersion
!= schemaDigest
```

release notes必须列出支持的 machine contract/profile变化。

## 17. Open5GS alignment version

Open5GS baseline commit变化：

```text
does not automatically change C2/C6 contract
```

先做 semantic parity review。

只有 ConnectionAgent semantic contract本身变化时才修改本仓 contract版本。

## 18. Compatibility matrix example

|Change|schema digest|contractVersion|apiVersion|HTTP path|
|---|---:|---:|---:|---:|
|修改 Markdown 说明|same|same|same|same|
|新增 optional health diagnostic field|change|usually same|same|same|
|新增 enum value|change|usually same family but requires exact-profile admission|same|same|
|改变 `WAIT_EXPIRED` 含义|change|**bump**|usually same|same/new route only if transport semantics changes|
|删除 C6 required identity field|change|**bump**|maybe|same/new depending transport|
|新增独立 diagnostic route|maybe new schema|same|same|same `/v1` family|
|把 operation API改成 async task protocol|change|likely bump|maybe|**new /v2 family**|

## 19. Change workflow

```text
identify semantic impact
-> classify NON_WIRE / EXACT_PROFILE_CHANGE / CONTRACT_BREAKING / API_PROFILE_BREAKING
-> update design/ADR if semantic
-> update canonical schema
-> regenerate schema.lock
-> update fixtures/golden vectors
-> update identity support advertisement
-> update consumer compatibility tests
-> update WORK / release notes
```

## 20. 不变量

```text
unknown means fail closed, not guess
same contractVersion does not imply same exact schema profile
schemaDigest pins exact transitive machine shape
optional field addition is not automatically compatible under strict schemas
enum addition requires explicit consumer support
semantic meaning is never changed in place
HTTP route version is not schema apiVersion
software release version is not contractVersion
legacy fallback is not a compatibility mechanism
```
