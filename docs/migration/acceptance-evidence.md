# ca-5gc-sim Acceptance Evidence 落盘与报告规范

Status: Accepted  
Version: v0.2
Date: 2026-10-09

## 1. 目的

[phase-acceptance.md](phase-acceptance.md) 定义“每个 case 必须证明什么”。本文定义**证据如何保存、如何证明 PASS、如何记录 BLOCKED，以及如何证明没有发生不允许的副作用**。

目标不是保留漂亮截图，而是让一次验收可以被第三方复查：

```text
implementation commit
-> caseId
-> exact owner/dependency identity
-> raw owner-native evidence
-> negative evidence
-> cleanup
-> PASS/FAIL/BLOCKED
```

## 2. 原则

- evidence append-only per acceptance run；
- raw evidence 优先，派生 summary 不能替代 owner-native record；
- PASS 必须达到 case 指定的最低 acceptance tier；
- BLOCKED/NOT_RUN/ENVIRONMENT_BLOCKED 不能算 PASS；
- response-loss/UNKNOWN case 必须同时保存 5GC domain 与 Fabric evidence；
- 大体积日志/PCAP 不长期塞进 Git history，可由 CI/stable artifact store 保存 locator/digest；
- 不保存 secret/token/credential 明文；
- case 只清理自己创建且允许清理的对象。

## 3. 推荐目录

运行时证据目录：

```text
artifacts/acceptance/<run-id>/
├── run-manifest.json
├── S6-03/
│   ├── manifest.json
│   ├── requests/
│   ├── responses/
│   ├── domain/
│   ├── fabric/
│   ├── runtime/
│   ├── logs/
│   ├── negative/
│   └── cleanup/
└── ...
```

仓库无需预建空目录。实现脚本在验收运行时创建。

## 4. Run Manifest

`run-manifest.json` 至少记录：

```json
{
  "schemaVersion": "ca-5gc-sim.acceptance-run/v1",
  "runId": "20260918-xxxxxx-first-slice",
  "simulatorCommit": "<sha>",
  "dependencyRefs": {
    "ca-sandbox": "<sha-or-artifact>",
    "env-fabric": "<sha-or-artifact>",
    "ca-runtime": "<sha-or-artifact>",
    "ca-benchmark-engine": "<sha-or-artifact>"
  },
  "contractRefs": {
    "C1": "<version/digest-or-null>",
    "C2": "FiveGCSimFactRead.v1",
    "C3": "<version/digest-or-null>",
    "C4": "<version/digest-or-null>",
    "C5": "<version/digest-or-null>",
    "C6": "FiveGCSimOperation.v1",
    "C7": "<version/digest-or-null>",
    "C8": "<version/digest-or-null>"
  },
  "cases": [
    {
      "caseId": "S6-03",
      "result": "PASS",
      "manifest": "S6-03/manifest.json"
    }
  ]
}
```

实际运行 commit/digest 写入 evidence，不长期硬编码进 canonical design。

## 5. Case Manifest

每个 `<caseId>/manifest.json` 至少包含：

```json
{
  "schemaVersion": "ca-5gc-sim.acceptance-case/v1",
  "caseId": "S6-03",
  "acceptanceTier": "SYSTEM_E2E",
  "result": "PASS",
  "simulatorCommit": "<sha>",
  "ownerRefs": [],
  "world": {
    "worldRef": "<ref>",
    "worldGeneration": "<generation>",
    "startRevision": "<revision>",
    "endRevision": "<revision>"
  },
  "operations": [],
  "evidence": [],
  "negativeEvidence": [],
  "cleanup": [],
  "notes": []
}
```

字段可扩展，但不能丢失 case/tier/result/commit/dependency/证据/cleanup。

## 6. Evidence Item

一条 evidence 推荐结构：

```json
{
  "kind": "SOURCE_FACT | FABRIC_EVENT | FAULT_RECEIPT | OPERATION_RESULT | RUNTIME_RECORD | LOG | FILE_ARTIFACT",
  "authority": "ca-5gc-sim | env-fabric | ca-runtime | ca-sandbox | ca-benchmark-engine",
  "recordFamily": "<family>",
  "recordType": "<type>",
  "schemaRef": "<schema/version/digest>",
  "stableRef": "<owner ref>",
  "locator": "<local/CI/artifact-store locator>",
  "digest": "sha256:...",
  "notes": ""
}
```

如果证据是 owner-native typed record，应尽量保留原始 bytes/content digest，而不是只保存人工摘要。

## 7. PASS / FAIL / BLOCKED

### PASS

必须同时满足：

```text
达到最低 acceptanceTier
required 子场景全部执行
required owner-native evidence 齐全
required negative evidence 齐全
cleanup 完成或按 case 规则明确处理
无未解释 contract/version drift
```

### FAIL

至少保存：

- 实际输入；
- 失败断言；
- 原始错误/owner record；
- 当时 world/generation/revision；
- 是否产生副作用；
- cleanup/残留状态。

### BLOCKED

用于：

```text
required owner machine contract missing
required owner API/capability not implemented
required cross-repo binding absent
```

必须记录 blocker owner、缺失 contract/capability 和受影响 case。

不能写：

```text
BLOCKED but conceptually correct
-> PASS
```

### ENVIRONMENT_BLOCKED

仅用于：

- 所需进程/端口/平台资源不可用；
- CI/host 缺失；
- 外部依赖无法启动。

它和 contract BLOCKED 分开记录。

## 8. Negative Evidence

以下场景必须主动证明“没有发生”：

- stale generation 请求没有 domain mutation；
- invalid pre-state 没有 endpoint dispatch；
- response-loss 后没有 blind retry；
- duplicate create 没有第二 PFCP resource；
- cleanup 没删除 unrelated state；
-普通 surface 没泄漏 evaluator-only Source Fact；
- Sandbox 没 relay protocol fault；
- simulator 没发布第二套 Network Observation；
- reset 后旧 generation work 没继续执行；
- S7 删除 legacy 后没有 fallback 偷跑旧路径。

可用 negative evidence：

```text
dispatch counter / owner query = 0
before/after typed fact diff
stable resource count
owner event absence within deterministic closed interval
explicit forbidden-action result
consumer/import search
```

不能只写“日志里没看到”。

## 9. Response-loss 最小证据集

S6-03 至少保留：

```text
C6 OperationRequest
backendOperationRef
PFCP request correlation
Fabric request delivered event/disposition
UPF PFCP resource SourceFact + commit revision
PFCP response candidate correlation
Fabric response DROP event
BoundaryFaultReceipt
C6 WAIT_EXPIRED OperationResult
Runtime OUTCOME_UNKNOWN record
world/generation/revision lineage
```

## 16. Issue #21 console observability evidence (historical profile)

> This section records the closed standalone-profile evidence format. The `serve-standalone` command has been retired. For current process acceptance use REL-05 in [phase-acceptance.md](phase-acceptance.md) and `scripts/process_smoke.py`.


Issue #21 is an owner-local console/logging acceptance, separate from the S0-S7
cross-repository lifecycle cases. Its run directory must preserve:

```text
standalone-config.json       exact standalone process input
standalone-smoke.py          reproducible loopback process/HTTP harness
http-smoke.json              health, world, operation, C2 readback and release responses
console.log                  captured process stdout/stderr
run-manifest.json            commit, commands, A1-A13 results and evidence locators
```

The retained historical smoke ran the built `serve-standalone` process and proved health, world
read, successful PDU create, C2 readback, and successful release. Its console
rows show simulator-local dispatch evidence; they never stand in for a Service
Fabric Network Observation.

这些记录必须来自各自 owner。不得合成一个 `responseLoss=true` JSON 代替。

## 10. Reconcile 最小证据集

S6-05/S6-06 至少保留：

```text
pre-reconcile UNKNOWN
C2 fact reads used by reconcile
C4/Fabric evidence used by reconcile
Runtime reconcile decision/action
exact cleanup target ref when used
new backendOperationRef / PFCP transaction for recovery
post-recovery C2 facts
final Runtime outcome
```

如果某份 evidence 是 evaluator-only，必须标明 access boundary，不能把它混入 Runtime 可见输入。

## 11. Deterministic Replay 证据

S6-08 不要求 owner-local ref/sequence 字面相同。

必须比较：

```text
same case identity
same seed
same fault profile
same relevant contract versions
same semantic ordering
same domain effects
same outcome class
same evidence closure sufficiency
```

允许不同：

```text
runId
backendOperationRef
messageRef
Fabric owner sequence absolute value
materialRef
```

但必须能通过 lineage/correlation 证明两次运行语义等价。

## 12. Cleanup

Case manifest 必须列出本 case 创建的可清理对象：

```text
world/environment refs
endpoint registrations
active leases
pending scheduled work
temporary files
test-only processes
```

禁止：

- 扫描后停止未知进程；
- 删除其他 Environment 的 world/resource；
- cleanup 失败却静默标 PASS；
- 复用污染环境冒充 clean precondition。

## 13. Secret / Redaction

不得进入证据：

```text
LLM/API keys
OAuth token
password
private credential payload
unredacted secret environment variables
```

credentialRef 可以记录，credential value 不可以。

## 14. WORK.md 记录格式

每轮至少写：

```text
Date:
Simulator commit:
Dependency refs:
Cases:
  S2-01 COMPONENT PASS <locator>
  S3-03 CROSS_REPO BLOCKED <reason>
  S6-03 SYSTEM_E2E NOT_RUN
Cleanup:
Notes:
```

WORK 记录结论和 locator；raw evidence 不复制进 WORK。

## 15. 自动化建议

首批建议提供：

```text
scripts/acceptance/new-run
scripts/acceptance/new-case
scripts/acceptance/validate-manifest
scripts/acceptance/finalize-run
```

优先实现 `validate-manifest`，至少检查：

- caseId 属于 phase-acceptance；
- result/tier 合法；
- PASS 时 evidence/cleanup 非空；
- REQUIRED negative evidence 已登记；
- BLOCKED 时 blocker 非空；
- manifest 不含常见 secret key；
- recorded contract refs 与运行依赖存在。

工具只帮助记录/校验证据，不自行把领域行为判成 PASS，除非对应 case 已有明确 executable assertions。

## 17. Mock AMF codec facade migration (Phase C1) evidence

Phase C1 replaces the Mock AMF's handwritten NGAP APER codec and duplicated
5GSM codec with `ca-client-tools/protocol/codec`. It is an owner-local
qualification of a consumer migration plus one explicitly bounded residual; the
real-NF gate stays separate.

Run directory: `artifacts/acceptance/20261124-mock-amf-codec-phase-c1/`.

```text
environment.txt          commit, Go version, pinned codec module version, upstream pins, no replace
run-manifest.json        schema mock-amf-codec-phase-c1/v1: codec identity, gates, residuals
gate-exit-codes.txt      every gate's exit code
gate-logs/go-test.log    go test ./... -count=1
gate-logs/go-vet.log     go vet ./...
gate-logs/go-build-cgo0.log
gate-logs/go-test-race-internal.log
gate-logs/mockamf-verbose-tests.log
gate-logs/mockamf-process-verbose-tests.log
gate-logs/gofmt.log      gofmt -l over LF-normalized cmd/** and internal/**
gate-logs/go-mod-tidy-diff.log
git-diff-check.txt
codec-capabilities.json  codec.Capabilities() snapshot (7/38 N2 roots qualified)
mock-amf.sha256          CGO-disabled mock-amf binary identity
evidence.md              verdict, vectors, replaced entry points, P0/P1
```

Rules specific to this case:

- The codec dependency must be an immutable module version of a code commit.
  A branch, a floating version or a local `replace` is not acceptable evidence.
- Golden vectors keep their independent provenance (asn1c APER oracle, live D5
  SMF capture, CA evidence IDs). A facade-only round trip is not an
  independent vector.
- `reencodeVerified` and `qualified` are recorded separately; a PASS must state
  which inputs were outside the CA evidence scope.
- `ext=1`, duplicate/unknown protocol IE and truncation need explicit negative
  evidence, not just "no failure observed".
- The 0xC1 ePCO residual must name its owner issues and the exact branch that
  still uses the scoped codec.
- `C1-CODEC-REAL-E2E` stays `NOT_RUN` unless a real OpenAMSM + mandatory-SCP
  Create/Modify/Release run is captured; mock and vector results never satisfy
  it.