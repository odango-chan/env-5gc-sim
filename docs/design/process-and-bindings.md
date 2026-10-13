# ca-5gc-sim Process and Bindings Design

Status: Accepted  
Version: v0.4
Date: 2026-10-12
Scope: first N4/PFCP reference-simulation slice and local-topology-v1 UDP endpoints

## 1. 目的

本文定义 `ca-5gc-sim` 的 canonical `serve` 进程、配置、owner HTTP、local readiness、PFCP/UDP transport 和 owner 边界。P2/P2.5 是当前 local-topology-v1 process baseline。

```text
ca-5gc-sim       = simulated 5GC domain state/NF behavior + process-local world
ca-planning-mock = orchestration/acceptance consumer
ca-service-fabric= external transparent N4 mediation, Network Observation, network faults
```

本文不重新定义 Sandbox、Fabric、Runtime、Benchmark 或 Lab 的 owner contract。历史 C1 scheduler 和 C3 semantic callback process binding 不属于当前 `serve` path。

## 2. Canonical process model

```text
one canonical process profile: serve
one process = one WorldStore = one worldRef/current worldGeneration
one process-local deterministic scheduler
one set of SMF/UPF PFCP/UDP endpoints
```

P2.5 removed the separate standalone process profile. Reset is owner-local: it advances the world generation, reapplies the seed, rotates the derived scheduler identity, and rebinds local scheduler/N4 resources. It does not register/unregister Fabric endpoints or refresh an external C1 scheduler. `ca-5gc-sim` remains distinct from Environment/process lifecycle owners.

## 3. Owner 分工

```text
ca-5gc-sim       = simulated 5GC domain facts/NF behavior, one process-local world, PFCP endpoints
ca-planning-mock = pilot orchestration and acceptance consumer
ca-service-fabric= transparent network mediation, Network Observation, network-fault enforcement
ca-sandbox       = Environment/scheduler semantic contracts; not a `serve` startup dependency
ca-lab           = process/resource lifecycle
ca-runtime       = ProviderBinding, Outcome, Reconcile
```

保持事实边界：

```text
5GC Source Fact != Network Observation != Benchmark GroundTruth != Runtime Outcome
local process READY != Fabric delivery or fault qualification
```

## 4. Binary 与 composition

`cmd/ca-5gc-sim/main.go` 负责 composition；业务逻辑保留在 `internal/**`。Canonical startup：

```text
parse/validate FiveGCSimProcessConfig.v2
-> load schema lock/profile
-> construct one WorldStore and FactReader
-> construct deterministic process-local ProcessScheduler
-> construct SMF/UPF endpoints
-> bind real PFCP/UDP transport (SMF peer = UPF, pilot 10.30.20.7:8805)
-> construct OperationService and start owner HTTP API
-> publish local readiness after world, ownerHTTP, smfN4, upfN4, operationService are ready
-> serve -> drain/shutdown
```

No Sandbox scheduler binding, Fabric endpoint registration, or delivery callback is part of canonical startup.

## 5. CLI surface

```bash
ca-5gc-sim serve --config <file>
ca-5gc-sim check-config --config <file>
ca-5gc-sim contract-info
```

P2.5 consolidated process startup under canonical `serve`; earlier P1 records are historical and do not define the current CLI. `serve` is the foreground process.

## 6. Process configuration

### 6.1 配置来源

Canonical `serve` loads an explicit `--config FILE`; no cwd search, neighboring-repository scan, or implicit environment-variable composition.

### 6.2 Canonical v2 config

The canonical schema is `schemas/v1alpha1/fivegc-sim-process-config.schema.yaml`, kind `FiveGCSimProcessConfig`, contract version v2. Caller-supplied sections are only:

```text
process
  listen
world
  worldRef
  worldGeneration
  seedProfile
  seedParameters
n4
  smf.local
  smf.peer                 # UPF N4 address; pilot 10.30.20.7:8805
  upf.local
  responseTimeout
```

The internal scheduler identity is derived as `simulator-local:<worldGeneration>`; callers do not configure a Sandbox binding. There are no caller-facing `bindings.scheduler` or `bindings.fabric` sections. `seedParameters` is a profile-scoped extension validated fail-closed; it is not an escape hatch for unknown top-level fields.

Current seed profiles:

```text
first-slice-registered-ue-v1 = single registered UE baseline; no automatic PDU Session
registered-active-pdu-sessions-v1 = 2..64 unique UEs with deterministic active PDU Session 10
```

For `registered-active-pdu-sessions-v1`, optional `sessionActivities` seeds an
independent activity record for an exact seeded `{supi, pduSessionId}`. Each
entry is `{supi, pduSessionId, active, serviceClass?}`; `active=true` requires
`serviceClass`, duplicate or unseeded identities fail config validation, and
the session ID must match the profile's seeded session. Omitting an activity
does not infer one from session state; reading that exact existing session
returns `KNOWN_ABSENT`. Reset applies the same profile validation and seed path.

These are simulated 5GC baselines, not real network registration or Benchmark/Trial state.

### 6.3 Immutable-at-start

Configuration is read once at startup; there is no hot reload.

## 7. Config validation

`check-config` performs strict JSON/schema/config validation: valid process and IPv4 N4 addresses, non-empty world identity, valid seed profile/parameters, positive response timeout, and current schema lock. It does not start a server, create a world, register Fabric endpoints, call Runtime, or mutate Sandbox Environment.

Canonical `serve` has no external C1/C3 startup binding readiness. UDP peer reachability is not part of static config validation or local process READY.

## 8. Listen 与端口

首片默认 loopback。

非 loopback listen 必须显式配置并由 deployment policy允许。

如果配置端口已占用：

```text
startup fails
reason = LISTEN_IN_USE
no fallback port
no kill of unrelated process
```

进程不自己扫描“可用端口”。

若 Lab 分配动态端口，应由 Lab materialization 机制给出最终 listen address。

## 9. Process identity

每次启动生成：

```text
processInstanceRef
```

它只表示本次 OS process incarnation。

identity 至少包含：

```text
service = ca-5gc-sim
processInstanceRef
pid?                         # local diagnostic only
processStartedAt?            # diagnostic only
configDigest
worldRef
worldGeneration
supported C2/C6 contract identities
```

`pid/processStartedAt` 不参与 5GC domain identity、fact digest、scheduler ordering 或 replay equality。

## 10. Transport choice

首片 owner API：

```text
HTTP
JSON body
canonical C2/C6/process schemas as payload authority
route/status/body binding = schemas/v1alpha1/fivegc-sim.openapi.yaml
```

OpenAPI 3.1 只绑定 route/status/body；各 JSON Schema 仍是 payload machine authority。

HTTP/1.1 或 HTTP/2 都可承载；HTTP版本不是 semantic contract。

首片不恢复 Provider MCP。

原因：

1. C2/C6 已有 canonical JSON Schema；
2. Runtime ProviderContract transport-neutral；
3. Sandbox/Fabric 各有自己的 owner surface；
4. HTTP方便 Lab/Runtime adapter做身份、超时、typed evidence测试。

## 11. Owner HTTP API

### 11.1 Identity

```http
GET /identity
```

返回 `FiveGCSimProcessIdentity.v2`（`fivegc-sim-process-identity.schema.yaml`），包括 process identity、`local-topology-v1` profile、current world fence 与 exact supported-contract advertisement；不返回 hidden domain state。

### 11.2 Health / readiness

```http
GET /healthz
```

规则：

```text
200 -> ready=true
503 -> alive but not ready / local process resource blocked / draining
```

Body 为 `FiveGCSimProcessHealth.v2`（`fivegc-sim-process-health.schema.yaml`），readiness 只报告 owner HTTP、world、operation service 与两个本地 N4 sockets。不要返回“HTTP 200 + ready=false”。

### 11.3 WorldHandle

```http
GET /v1/world
```

成功 body：

```text
FiveGCSimWorld.v1
```

它是 C2 owner record，不是 Environment status。

### 11.4 Fact read

```http
POST /v1/facts/read
Content-Type: application/json
```

request：

```text
FiveGCSimFactReadRequest.v1
```

accepted result：

```text
FiveGCSimFactReadResult.v1
```

acceptance failure：

```text
FiveGCSimFactReadAcceptanceError.v1
```

### 11.5 Operation

```http
POST /v1/operations
Content-Type: application/json
```

request：

```text
FiveGCSimOperationRequest.v1
```

accepted backend result：

```text
FiveGCSimOperationResult.v1
```

acceptance failure：

```text
FiveGCSimOperationAcceptanceError.v1
```

### 11.6 Host-only reset

```http
POST /internal/v1/world/reset
```

这是 deployment/control surface，不是 Runtime Capability，不进入 Agent Toolset。

request/response machine contract：

```text
FiveGCSimWorldResetRequest.v1
FiveGCSimWorldResetResult.v1
```

It resets the local WorldStore and rebuilds the process-local scheduler identity and PFCP/UDP bindings. It does not register/unregister Fabric or refresh an external C1 scheduler.

### 11.7 禁止 generic admin

首片不提供：

```text
GET /debug/world/all
POST /fault
POST /inject
POST /reconcile
POST /retry
POST /ensure
POST /runtime-outcome
```

## 12. HTTP status mapping

Transport status 与 C2/C6 semantic result分开。

### 12.1 Accepted semantic

HTTP 200：

```text
FiveGCSimWorld
FactReadResult:
  FOUND
  KNOWN_ABSENT
  KNOWN_NEGATIVE
  UNAVAILABLE
  INVALID_QUERY

OperationResult:
  COMPLETED
  REJECTED
  WAIT_EXPIRED
  INVALID_PRESTATE
```

例如：

```text
C6 INVALID_PRESTATE
  = valid accepted backend result
  = HTTP 200
```

### 12.2 Acceptance errors

固定：

```text
400
  MALFORMED_REQUEST
  UNSUPPORTED_CONTRACT_VERSION
  UNSUPPORTED_FACT_SEMANTIC
  UNSUPPORTED_OPERATION
  INVALID_PARAMETER

404
  WORLD_NOT_FOUND

409
  WORLD_GENERATION_MISMATCH
  EXPECTED_REVISION_MISMATCH
```

Body始终是 canonical acceptance-error schema。

### 12.3 Process-local errors

至少：

```text
SERVICE_NOT_READY
SERVICE_DRAINING
RESET_BUSY
BINDING_UNAVAILABLE
CONFIGURATION_INVALID
```

`FiveGCSimProcessError.v1` 是 canonical process/control error body，当前 codes 包括 `MALFORMED_REQUEST / CONFIGURATION_INVALID / LISTEN_IN_USE / SERVICE_NOT_READY / SERVICE_DRAINING / BINDING_UNAVAILABLE / RESET_BUSY / WORLD_REF_MISMATCH / WORLD_GENERATION_MISMATCH / INTERNAL_ERROR`。

process错误不能伪装成 SourceFact `UNAVAILABLE` 或 C6 `WAIT_EXPIRED`。

## 13. Canonical local readiness

Canonical `serve` phases are `BOOTING`, `BINDING`, `READY`, `DRAINING`, `STOPPED`, and `FAILED`. READY requires valid config/schema and initialized local world, owner HTTP API, process scheduler, operation service, and both PFCP/UDP endpoints. Health reports `world`, `ownerHTTP`, `smfN4`, `upfN4`, and `operationService`.

READY reports local process readiness only. It does not prove UDP peer reachability, a PFCP packet crossed Service Fabric, Network Observation was produced, or a fault profile was qualified. Fabric mediation is external and is not registered by `serve`.

Canonical `serve` uses `ProcessScheduler` and real PFCP/UDP; there is no fallback to `TestScheduler` or `ImmediateLocalFabric`. A missing PFCP response expires at the configured bounded deadline as `WAIT_EXPIRED`; no wall-clock sleep is used as scheduler authority.

## 14. Health response

The canonical `FiveGCSimProcessHealth.v2` response reports local readiness only:

```json
{
  "phase": "READY",
  "ready": true,
  "readiness": {
    "world": true,
    "ownerHTTP": true,
    "smfN4": true,
    "upfN4": true,
    "operationService": true
  }
}
```

The schema also carries process/world identity and config digest. READY is not Fabric delivery, Network Observation, or fault evidence.

## 15. Process-local scheduler (canonical)

`serve` creates a deterministic `ProcessScheduler` for its one world. Its identity derives as `simulator-local:<worldGeneration>`; callers do not configure a Sandbox scheduler. Reset rotates the generation and derived identity, then rebinds the local scheduler. No wall-clock timer/sleep substitutes for scheduler semantics.

Earlier C1 HTTP scheduler adapter text is **HISTORICAL / SUPERSEDED FOR LOCAL-TOPOLOGY-V1 CANONICAL PROCESS** and is not a `serve` readiness dependency.

## 16. PFCP/UDP and Service Fabric boundary

Canonical `serve` uses real PFCP/UDP. The configured SMF peer is the UPF N4 address (`10.30.20.7:8805` in the pilot topology). Protocol/execution correlation remains in the simulator's local pending table; PFCP wire bytes carry protocol-native fields. A missing response expires at the bounded deadline without retry or local fallback.

Service Fabric owns transparent network mediation, Network Observation, and fault enforcement. There is no Fabric endpoint registration or delivery callback in canonical startup, reset, health, or shutdown. P3 qualification remains `NOT_RUN` under `ca-service-fabric#11`.

### 16.1 Historical C3 semantic callback lane

**HISTORICAL / SUPERSEDED FOR LOCAL-TOPOLOGY-V1 CANONICAL PROCESS.** The earlier C3 callback lane used endpoint registration and semantic delivery into the simulator registry. It is not current transport, readiness, reset, or Fabric architecture for this pilot.

## 17. Runtime C2 binding expectation

目标：

```text
Runtime read-only Capability / ObservationSource
-> C7 admitted binding
-> ca-5gc-sim HTTP adapter
-> POST /v1/facts/read
```

Runtime adapter必须保留：

```text
worldRef
worldGeneration
evaluatedWorldRevision
sourceAuthority
factRef
schemaRef/schemaDigest
contentDigest when present
```

Agent-facing `ca-mcp` 不直接发现本 HTTP API。

## 18. Runtime C6 binding expectation

目标：

```text
Runtime Capability
-> ProviderBinding
-> ca-5gc-sim Provider adapter
-> POST /v1/operations
-> C6 OperationResult
-> ProviderKnowledge
-> Runtime Outcome/Reconcile
```

保持：

```text
HTTP success != C6 COMPLETED
C6 WAIT_EXPIRED != HTTP timeout
C6 WAIT_EXPIRED != Runtime OUTCOME_UNKNOWN by itself
HTTP client disconnect != backend NOT_COMMITTED
```

## 19. HTTP lifecycle vs backend operation

### 19.1 C2 read

read只读，可以随 request context取消。

### 19.2 Mutation before dispatch

如果 caller取消发生在：

```text
acceptance / pre-state
before backend protocol dispatch barrier
```

可以停止且不产生 backend dispatch。

### 19.3 Mutation after dispatch

一旦 operation越过 authoritative backend dispatch barrier：

```text
client disconnect
HTTP response write failure
Runtime transport timeout
```

都不能自动：

```text
rollback domain state
cancel already delivered PFCP request
mark NOT_DISPATCHED
retry
```

backend procedure继续按 scheduler/endpoint规则推进。

这与 Runtime R1 的 transport-lifecycle原则一致。

## 20. Response write failure

如果 C6 OperationResult已经形成，但 HTTP写回失败：

```text
historical OperationResult remains immutable
world remains as actually committed
transport failure does not alter C6 result
```

Runtime/C7如何恢复 transport ambiguity由 Runtime owner决定。

首片不提前增加 `GET /operations/{ref}` 之类 recovery query；如果未来 C7确有需要，再版本化设计。

## 21. Reset orchestration

Environment lifecycle remains with its owner. The simulator reset route performs owner-local work: reject when accepted operations are active; mark local process not ready; reset WorldStore with a new generation and seed; rotate/rebind the process-local scheduler identity; rebind local PFCP/UDP sockets; then publish READY after all five health components are ready. It does not refresh external C1 or register/unregister Fabric endpoints. Old-generation work fails closed; reset failure leaves the process not ready.

### 21.1 Reset precondition

Active accepted operations must be zero; otherwise return `409 RESET_BUSY`.

### 21.2 Local reset sequence

```text
phase -> BINDING / ready=false
-> WorldStore.Reset(newGeneration, derivedLocalSchedulerIdentity, seed)
-> rebind process-local scheduler and PFCP/UDP sockets
-> verify local components
-> phase -> READY
```

## 22. Graceful shutdown

On SIGTERM/SIGINT, `serve` marks itself `DRAINING`, makes local readiness false, stops admitting new operations and resets, then closes owner HTTP and PFCP/UDP sockets after bounded shutdown work. The canonical process has no Fabric unregister action. Shutdown wall-clock limits govern process control only and do not change C6 results.

## 23. Persistence

首片：

```text
world state = in-memory
operation journal = in-memory
```

不宣称 crash-recoverable continuation。

进程意外退出：

```text
current world process lost
Environment must not remain READY
```

恢复必须由 Environment owner建立新的有效 process/generation策略。

同一 `worldRef` 不能让新进程冒充旧 generation仍存活。

C8 evidence retention与 live process persistence分开。

## 24. Logging

日志是诊断，不是事实 authority。

建议每条关键日志带：

```text
processInstanceRef
worldRef
worldGeneration
backendOperationRef when known
protocolTransactionRef when known
```

日志不能替代：

```text
C2 SourceFact
C4 Network Observation
Runtime Outcome
Benchmark Verdict
```

不得输出 credential/secret。

## 25. Local process failure behavior

If a required local component is not ready, health reports not-ready and new mutations fail closed with `SERVICE_NOT_READY`. Canonical `serve` has no external scheduler/Fabric readiness gate and no fallback to `TestScheduler` / `ImmediateLocalFabric`.

An unavailable/dropped PFCP response follows the configured deadline and returns `WAIT_EXPIRED`; it does not silently succeed, retry, or bypass UDP. Fabric availability and transparent mediation are qualified by its owner under P3 and are not inferred from simulator health.

## 26. Endpoint reference behavior

Endpoint-local fixture可以在启动/reset配置：

```text
ACCEPT
REJECT(reasonCode)
RESPONSE_AFTER(logical endpoint delay)
RESOURCE_UNAVAILABLE(reasonCode)
```

禁止：

```text
DROP_RESPONSE
SUPPRESS_RESPONSE
REORDER_NETWORK
NETWORK_DELAY
UNKNOWN_DISPOSITION
```

## 27. No Provider-side identity MCP in this repository

ca-5gc-sim **不暴露 Agent-facing MCP**，也不恢复 Sandbox legacy
Provider MCP，且**不拥有**用户可见身份解析 MCP。

2026-09-28 曾为 first-slice 增加独立 Provider-side identity MCP
（`/provider/mcp/identity` + `/internal/mcp/identity-control`），但该
ownership 假设已被 Issue #4 修正：alias 解析 authority 唯一属于
`tool-common`（canonical `subject.identity.lookup@v1`）。本仓的
重复实现（`internal/identity`、`internal/identitymcp`、对应设计文档）
已于 2026-09-29 删除，Git 历史保留记录。

sim 侧身份锚点 authority：

```text
docs/design/simulated-ue-identity-anchors.md
```

必须保持：

```text
alias resolution != simulator domain read
mappingRevision authority = tool-common only
sim world generation authority = ca-5gc-sim only
```

Agent 仍只经过：

```text
Agent -> ca-mcp -> RuntimeHost -> admitted Capability -> ProviderBinding
  -> tool-common (identity) -> ca-5gc-sim (SUPI-anchored domain)
```

## 28. Trust surfaces

首片默认受控本地/test Environment，即使暂不做 TLS/OAuth，也要保持 logical separation：

```text
Runtime-facing owner API
  /v1/world
  /v1/facts/read
  /v1/operations

deployment diagnostics
  /identity
  /healthz

host-only control
  /internal/v1/world/reset

PFCP/UDP network mediation
  transparent external Service Fabric path; P3 qualification tracked by ca-service-fabric#11
```

Host-only control不进入普通 Runtime Provider surface。

## 29. Historical pre-P2.5 package proposal

The following package map describes the earlier integrated-binding implementation proposal; it is not the current canonical source map. Current production locators are in `docs/TRACEABILITY.md`.

进入本阶段后新增：

```text
cmd/ca-5gc-sim/
  main.go

internal/app/
  app.go
  lifecycle.go
  readiness.go

internal/config/
  config.go
  load.go
  validate.go
  digest.go

internal/httpapi/
  server.go
  identity.go
  health.go
  world.go
  fact.go
  operation.go
  reset.go
  errors.go

internal/binding/
  scheduler_adapter.go
  fabric_adapter.go
  status.go
```

依赖方向：

```text
cmd -> app

app
  -> config
  -> world/fact/operation/endpoints
  -> binding
  -> httpapi

httpapi
  -> contract + owner-local services

binding
  -> internal scheduler/Fabric ports
  -> owner adapters only

world/fact/operation/smf/upf
  must not depend on httpapi/app/config
```

## 30. Historical pre-P2.5 process test proposal

The following integrated-binding test names are retained as historical planning context, not as the current P2.5 `serve` gate. Current cases/evidence are in `docs/TRACEABILITY.md` and `docs/WORK.md`.

```text
TestProcess_InvalidConfigFailsBeforeListen
TestProcess_PortInUseDoesNotFallback
TestProcess_IdentityMatchesCurrentWorldFence
TestProcess_HealthIs503BeforeBindingsReady
TestProcess_HealthIs200OnlyAfterRequiredBindings
TestProcess_C2HTTPRoundTripUsesCanonicalSchema
TestProcess_C6HTTPRoundTripUsesCanonicalSchema
TestProcess_InvalidPrestateIsHTTP200C6Result
TestProcess_AcceptanceErrorUsesTypedBodyAndStatus
TestProcess_ClientDisconnectAfterDispatchDoesNotCancelBackend
TestProcess_ResetBusyRejectsActiveOperation
TestProcess_ResetChangesGenerationAndReregistersBindings
TestProcess_OldDeliveryAfterResetCannotMutateWorld
TestProcess_FabricLossDropsReadinessWithoutFallback
TestProcess_GracefulDrainRejectsNewOperations
```

这些可以使用 adapter test doubles做本仓 component test，但不能据此标 S3/S4/S5 CROSS_REPO PASS。

## 31. S3/S4/S5 preparation

### S3

Earlier integrated composition used a C3 HTTP adapter, endpoint registration, callback translation, and binding readiness. That process callback lane is **HISTORICAL / SUPERSEDED FOR LOCAL-TOPOLOGY-V1 CANONICAL PROCESS**. Transparent Service Fabric N4 mediation and Network Observation for this pilot remain P3 owner work; historical adapter tests are not P3 evidence.

### S4

现在可实现：

```text
host-only reset primitive
one-process-one-world lifecycle
ready=false during reset
old-generation fail-closed
```

Historical integrated composition included a C1 consumer. It is not a `serve` dependency; live Sandbox/Lab compositions are separate acceptance scope.

### S5

现在可实现：

```text
stable HTTP C2/C6 owner API
typed status/error behavior
```

Runtime C7 ProviderBinding/adapter仍由 Runtime owner闭合。

## 32. CA Lab expectation

Lab adapter把 simulator当普通 managed process：

```text
Ensure
  -> write resolved process config
  -> spawn ca-5gc-sim serve --config ...
  -> verify /identity
  -> poll /healthz
  -> publish only deployment-approved endpoint relation

Observe
  -> verify process identity
  -> read /healthz
  -> do not infer READY from PID/port

Stop/Delete
  -> controlled signal + ownership check
  -> never kill unrelated process
```

具体 ProviderDescriptor/Instance contract仍属于 CA Lab。

## 33. Runtime expectation

Runtime adapter拿到 admitted/frozen endpoint后：

```text
C7 binding
-> owner HTTP request
-> typed C2/C6 decode
-> preserve source/provenance
-> map ProviderKnowledge
```

Runtime不得：

```text
scan localhost
parse Lab human CLI output
spawn simulator
choose arbitrary Environment
fallback to legacy Sandbox simulator
```

## 34. Evidence

后续 process/S3/S4/S5验收至少保留：

```text
process config digest
processInstanceRef
identity response
health response
worldRef/generation
process-local scheduler identity/status
local SMF/UPF N4 bind status; transparent Fabric evidence is retained by its owner
C2/C6 request/response canonical material
reset before/after identity
shutdown/cleanup result
```

日志不能替代 owner-native typed records。

## 35. Common failures

### 端口开了就标 READY

当前 `serve` READY is defined by `world`, `ownerHTTP`, `smfN4`, `upfN4`, and `operationService`; it does not assert Fabric mediation.

### 将 TestScheduler 或 LocalFabric 用作 production fallback

错误。canonical `serve` uses process-local deterministic `ProcessScheduler` and real PFCP/UDP; it has no fallback.

### client timeout后 cancel backend

错误。先判断是否已越过 dispatch barrier。

### reset直接替换 map

错误。必须经过 `WorldStore.Reset` 与 generation fence，重建本地 scheduler/N4 bindings；不执行 Fabric register/unregister。

### Runtime调用 internal reset

错误。reset是 host control，不是 Runtime business Provider API。

## 36. Definition of Done — owner process

本阶段实现完成至少要求：

```text
cmd/ca-5gc-sim exists
strict process config exists and validates `FiveGCSimProcessConfig.v2`
OpenAPI/JSON Schema contract tests pass
check-config works
one-process-one-world enforced
identity/health/world/C2/C6/reset HTTP surfaces implemented
typed HTTP error mapping contract-tested
readiness state machine implemented
graceful drain implemented
transport cancellation separated from dispatched backend lifecycle
process-local scheduler and N4 transport readiness are explicit
no TestScheduler production fallback
process tests PASS
go test ./... PASS
go vet ./... PASS
go test -race ./internal/... PASS on supported host
```

但：

```text
owner-process ready
!= S3 PASS
!= S4 PASS
!= S5 PASS
```

这些仍需要 owner machine contracts和真实 cross-repo evidence。

## 37. 当前状态

截至本文冻结：

```text
S2 owner-local executable design      READY
process/binding human design          READY
C2/C6/process HTTP machine contract   CANONICAL SCHEMA + OPENAPI PRESENT

C1 external scheduler binding          SUPERSEDED for canonical `serve`; process-local `ProcessScheduler` is current
C3 semantic callback startup binding  SUPERSEDED for canonical `serve`; transparent Service Fabric mediation is P3
C4 Network Observation                OWNER CONTRACT PRESENT / consumer integration OPEN
C7 Runtime concrete binding           PARTIAL / OPEN

process machine artifacts             PRESENT
process implementation                P2 PFCP/UDP PASS; P2.5 canonical process cleanup PASS
cross-repo integration                not claimed by local process readiness
```

## 38. Canonical local-topology-v1 process

`serve` is the only production process startup. It loads `FiveGCSimProcessConfig.v2`, creates one WorldStore and one process-local deterministic scheduler, binds owner HTTP and real SMF/UPF PFCP-over-UDP sockets, then reports local readiness. The SMF peer is the configured UPF (`10.30.20.7:8805` in the pilot topology). No Sandbox scheduler binding, Fabric startup registration, or delivery callback is required.

The process schema has caller sections `process`, `world`, and `n4`; strict loading rejects unknown fields and invalid addresses/timeouts. Scheduler identity is derived as `simulator-local:<worldGeneration>`. PFCP sequence, response message type, and SEID are checked against local pending correlation; private operation/world/subject/resource context never enters the wire. Timeout is bounded and returns `WAIT_EXPIRED` without retry/fallback.

For a successfully emitted real PFCP request, C6 `FiveGCSimOperationResult.spec.protocolTransactions` now maps each `protocolTransactionRef` to the protocol, message kind/direction, PFCP sequence number, and actual UDP source/destination `IP:port`. The mapping is recorded from the bound socket and configured peer after `WriteToUDP` succeeds, and remains available when the C6 result is `WAIT_EXPIRED`. It does not add simulator metadata to PFCP bytes. This is an additive exact-profile change to the v1 result schema; the updated schema lock identifies the new profile.

Health reports only `world`, `ownerHTTP`, `smfN4`, `upfN4`, and `operationService`. READY does not claim UDP peer reachability, Fabric mediation, Network Observation, or fault qualification. Reset rotates the world generation and derived scheduler identity and rebinds local scheduler/N4 resources only. Canonical semantic 10.x P2 transparent Fabric mediation is qualified with real PFCP create/delete, interception counters, and disabled-interception proof; the current-head evidence is retained by `ca-service-fabric#11`. The WSL route audit and current owner-backed P3 requalification are recorded in `ca-planning-mock#40`; F01 remains PASS and F02 remains gated on its own fresh request-loss acceptance.
