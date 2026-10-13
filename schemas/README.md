# env-5gc-sim Machine Schemas

本目录只保存 `env-5gc-sim` owning 的 canonical machine schema。长期语义仍由对应 Accepted design 解释；schema 一旦存在，则字段/enum/wire shape 的 machine authority 高于 prose 示例。

S0 schema validation、transitive schema profile digest、canonical JSON、fixture manifest 与 cross-record invariant 的详细实现设计见 `docs/design/contract-gate.md`。

## Current profile

```text
wire apiVersion = connectionagent.io/v1alpha1
contractVersion = v1
semantic owner = env-5gc-sim
producer implementation = NOT IMPLEMENTED
consumer integration = NOT IMPLEMENTED
```

`v1alpha1` 是生态当前 wire API profile；`contractVersion: v1` 表示对应 contract semantic family。它不等于 integration VERIFIED。版本、兼容性、breaking-change 与 HTTP route version 规则统一见 `docs/design/versioning-and-compatibility.md`。

## Contract map

| C | Family | Canonical schema | Design authority |
|---|---|---|---|
| shared | common refs / subject / typed values | `v1alpha1/fivegc-sim-common.schema.yaml` | C2/C6 design shared definitions |
| C2 | `FiveGCSimWorld.v1` | `v1alpha1/fivegc-sim-world.schema.yaml` | `docs/design/observations.md` |
| C2 | `FiveGCSimFactRead.v1` request | `v1alpha1/fivegc-sim-fact-read-request.schema.yaml` | `docs/design/observations.md` |
| C2 | `FiveGCSimFactRead.v1` result | `v1alpha1/fivegc-sim-fact-read-result.schema.yaml` | `docs/design/observations.md` |
| C2 | `FiveGCSimFactRead.v1` acceptance error | `v1alpha1/fivegc-sim-fact-read-error.schema.yaml` | `docs/design/observations.md` |
| C2 | `FiveGCSimSourceFact.v1` | `v1alpha1/fivegc-sim-source-fact.schema.yaml` | `docs/design/observations.md` |
| C6 | `FiveGCSimOperation.v1` request | `v1alpha1/fivegc-sim-operation-request.schema.yaml` | `docs/design/capabilities.md` |
| C6 | `FiveGCSimOperation.v1` result | `v1alpha1/fivegc-sim-operation-result.schema.yaml` | `docs/design/capabilities.md` |
| C6 | `FiveGCSimOperation.v1` acceptance error | `v1alpha1/fivegc-sim-operation-error.schema.yaml` | `docs/design/capabilities.md` |
| process | `FiveGCSimProcessConfig.v3` | `v1alpha1/fivegc-sim-process-config.schema.yaml` | `docs/design/process-and-bindings.md` |
| process | `FiveGCSimProcessIdentity.v1` | `v1alpha1/fivegc-sim-process-identity.schema.yaml` | `docs/design/process-and-bindings.md` |
| process | `FiveGCSimProcessHealth.v1` | `v1alpha1/fivegc-sim-process-health.schema.yaml` | `docs/design/process-and-bindings.md` |
| process | `FiveGCSimWorldResetRequest.v1` | `v1alpha1/fivegc-sim-world-reset-request.schema.yaml` | `docs/design/process-and-bindings.md` |
| process | `FiveGCSimWorldResetResult.v1` | `v1alpha1/fivegc-sim-world-reset-result.schema.yaml` | `docs/design/process-and-bindings.md` |
| process | `FiveGCSimProcessError.v1` | `v1alpha1/fivegc-sim-process-error.schema.yaml` | `docs/design/process-and-bindings.md` |
| HTTP | Provider OpenAPI 3.1 | `v1alpha1/provider.openapi.yaml` | `docs/design/process-and-bindings.md` |
| HTTP | Control OpenAPI 3.1 | `v1alpha1/control.openapi.yaml` | `docs/design/process-and-bindings.md` |

## Process extension points

`FiveGCSimProcessConfig.v1.spec.world.seedParameters` 是**显式 profile-scoped extension point**：generic process schema只保证它是 JSON object，具体 key/value 必须由所选 `seedProfile` 的本地 validator fail closed 校验。它不是允许任意未知顶层配置字段的后门。

Process HTTP payload shape由上述 canonical schemas + Provider/Control OpenAPI共同锁定；OpenAPI 只负责各 listener route/status/body binding，不重新定义 C2/C6 schema。

## Cross-owner rule

本目录不得复制 C1/C3/C4/C5/C7/C8 的 machine authority。

```text
C1 scheduler material
C3/C4 Fabric envelope/event refs
C5 intervention refs
C7 Runtime invocation/provider mapping
C8 immutable evidence retention
```

在本 schema 中只以 opaque ref 或被消费的最小 typed boundary 出现。owner contract 后续若冻结更强 machine type，应通过显式 `$ref`/adapter 迁移，不在本仓重新发明同义 contract。

## Required cross-record invariants

JSON Schema 不能表达的关系必须由 owner contract tests 验证：

```text
FactReadResult.sourceFact
  -> same worldRef/worldGeneration/evaluatedWorldRevision
  -> same subject semantic
  -> same resolution

PfcpResourceFact
  -> resourceCount == len(resources)
  -> resourceRef unique and stable ordered

OperationResult
  -> endWorldRevision >= startWorldRevision inside same generation
  -> COMPLETED + NOT_DISPATCHED only for declared idempotent no-op
  -> cleanup ALREADY_ABSENT keeps revision unchanged
  -> sourceFactRefs never leak destination/private knowledge unavailable to provider semantic

ExplicitRef[]
  -> canonical order by (authority, type, ref)
  -> unique triples
```

## Change rule

修改 schema 前必须先确认是否改变对应 Accepted semantic/process contract。若改变 enum 含义、required field、idempotency、world fence、resolution 或 dispatch 语义，应先更新 canonical design/ADR，并按 breaking contract 处理；不能只改 YAML。

schema 存在不代表 producer/consumer 已实现。实际 readiness 只看 `docs/WORK.md`。

S0 完成前，`schema.lock.json`、fixture manifest、完整 Draft 2020-12 validation 和 cross-record invariant Gate 均不得写成 PASS。
