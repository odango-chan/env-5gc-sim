# C2/C6 v1alpha1 Contract Fixtures

这些 fixture 用于锁定首个 N4/PFCP slice 的 machine contract 行为。它们不是 Benchmark Case，也不是第二份设计 authority。

## Present

```text
c2-pfcp-current.request.json
c2-historical-unavailable.result.json
c2-stale-generation.error.json
c6-create.request.json
c6-response-loss.result.json
c6-cleanup-already-absent.result.json
c6-stale-generation.error.json
```

当前覆盖：

```text
C2 CURRENT query shape
C2 UNAVAILABLE != KNOWN_ABSENT
C2 stale generation fail-closed
C6 create typed input
C6 WAIT_EXPIRED + backendEffectDispatch=DISPATCHED
C6 explicit idempotent no-op
C6 stale generation acceptance error
```

## Required next fixtures

以下在 schema digest/materialization helper 落地后补齐，不能用假的 `schemaDigest` 代替：

```text
C2 registration FOUND + SourceFactMaterial
C2 PDU_SESSION KNOWN_ABSENT + SourceFactMaterial
C2 PFCP_RESOURCE FOUND resourceCount=1
C2 PFCP_RESOURCE FOUND resourceCount>1 duplicate detection
C2 ordinary/evaluator-only access negative pair
C6 normal create COMPLETED
C6 endpoint REJECTED
C6 INVALID_PRESTATE with no backend protocol dispatch
C6 cleanup existing resource with PFCP deletion transaction
C6 expected revision mismatch acceptance error
```

## Cross-record assertions

Schema validation之外，owner contract tests 必须检查：

```text
FactReadResult.sourceFact world/subject/resolution matches result envelope
PfcpResourceFact.resourceCount == len(resources)
PfcpResourceFact.resources ordered by stable resource ref
COMPLETED + NOT_DISPATCHED only means declared idempotent no-op
ALREADY_ABSENT => startWorldRevision == endWorldRevision
WAIT_EXPIRED does not expose generic committed/notCommitted truth
backendEffectDispatch != Runtime authoritative Provider dispatch
same Runtime requestId may correlate multiple distinct backendOperationRef values
```

fixture 中的人类 `summary` 不参与 semantic equality/digest。