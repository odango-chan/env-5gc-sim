# ca-5gc-sim Process and Bindings Design

Status: Accepted  
Version: v0.3
Date: 2026-10-12
Scope: first N4/PFCP reference-simulation slice and local-topology-v1 UDP endpoints

## 1. 目的

本文定义 `ca-5gc-sim` 从 S2 owner-local core 进入真实进程与跨仓集成时的**进程、配置、健康/就绪、C2/C6 transport 与 consumer-side binding 设计**。

它回答：

```text
ca-5gc-sim 进程怎么启动
一个进程承载多少 world
配置从哪里进入
何时算 alive，何时才算 ready
C2/C6 如何跨进程访问
reset 如何进入 owner-local WorldStore
Scheduler/Fabric binding 如何接入而不复制 owner machine contract
endpoint 如何注册/接收 delivery
HTTP/client disconnect 如何与 backend operation lifecycle 分离
graceful shutdown 怎么做
CA Lab / Sandbox / Runtime 分别看到什么
```

本文不重新定义：

```text
C1 Environment/scheduler machine contract       -> ca-sandbox
C3/C4 simulated acquisition/Network Observation -> ca-service-fabric
C5 intervention lease                            -> ca-benchmark-engine + ca-service-fabric
C7 ProviderBinding/Outcome/Reconcile             -> ca-runtime
C8 evidence closure                              -> evaluation owners
```

这些 owner contract 未 READY 时，本文只冻结 consumer-side seam 和 fail-closed 行为，不允许本仓补第二套 wire DTO。

## 2. 首片进程模型

首个 process profile 固定：

```text
one ca-5gc-sim process
  = one live materialized world
  = one WorldStore
  = one worldRef
  = one current worldGeneration
  = one scheduler binding
  = one set of SMF/UPF simulated endpoints
```

同一进程允许 Environment reset：

```text
same worldRef
new worldGeneration
revision -> 0
seed reapplied
bindings revalidated/reregistered
```

首片**不实现 multi-world server**。

这样做的原因：

1. Environment/Instance isolation 与 CA Lab ownership 一一对应；
2. reset/generation fence 不需要额外 world router；
3. endpoint registration 不需要复用多个 world/generation namespace；
4. 单个进程崩溃不影响其他 Environment；
5. 后续若真需要 multi-world，可以版本化新的 process profile，而不改变 C2/C6 domain contract。

`ca-5gc-sim` 仍然不是 Environment manager。Environment create/reuse/delete 由 Sandbox/Lab 负责。

## 3. Owner 分工

```text
CA Lab
  = process/resource materialization
  = PID/process identity/log ownership
  = start/stop/delete/reconcile of process resource

Sandbox
  = Environment identity/generation
  = deterministic scheduler semantic owner
  = Environment reset orchestration

ca-5gc-sim
  = one world
  = C2 fact authority
  = C6 backend operation authority
  = simulated NF endpoint behavior
  = owner-local reset primitive

Service Fabric
  = simulated endpoint registration/delivery boundary
  = Network Observation
  = network-fault enforcement

Runtime
  = ProviderBinding/read/ObservationSource
  = Runtime Outcome/Reconcile
```

保持：

```text
process alive != Environment READY
HTTP reachable != Runtime Provider admitted
world current != Runtime binding current
endpoint registered != Fabric proves message delivered
```

## 4. Binary 与 composition

进入 process/binding implementation 后创建：

```text
cmd/ca-5gc-sim/
  main.go
```

`cmd` 只负责 composition：

```text
parse config
-> validate config
-> load S0 schema lock/profile
-> construct world Store from seed
-> construct FactReader
-> construct Scheduler adapter
-> construct endpoint Registry + SMF/UPF
-> construct Fabric adapter
-> construct OperationService
-> start owner HTTP API
-> establish required external bindings
-> publish ready only after all gates pass
-> serve
-> drain/shutdown
```

业务逻辑不得进入 `cmd/`。

## 5. CLI surface

首片保持极小：

```bash
ca-5gc-sim serve --config <file>
ca-5gc-sim serve-standalone --config <file>
ca-5gc-sim check-config --config <file>
```

不提供：

```text
start background daemon
stop arbitrary pid
scan ports
auto-create Environment
auto-create Runtime binding
MCP server
interactive shell
```

后台启动/进程归属属于 CA Lab adapter。`serve` 是前台长驻进程。

## 6. Process configuration

### 6.1 配置来源

首片只接受显式：

```text
--config FILE
```

不根据 cwd 搜索默认文件，不扫描邻仓配置，不用大量环境变量拼隐式配置。

敏感 credential 若未来需要，只通过 deployment-owned credential/config reference 注入；secret value 不进入普通 process config、health 或日志。

### 6.2 Local config 不是 C1/C3/C7

Process config 是本仓 deployment input，不是 Sandbox/Fabric/Runtime machine contract。

Canonical machine contract：

```text
schemas/v1alpha1/fivegc-sim-process-config.schema.yaml
kind = FiveGCSimProcessConfig
contractVersion = v1
```

当前 shape 摘要：

```text
process
  listen
  stateDir?                  # 仅 process-local metadata，如确有需要

world
  worldRef
  worldGeneration
  schedulerBindingRef
  seedProfile
  seedParameters

bindings.scheduler
  adapter
  bindingRef
  connectionRef

bindings.fabric
  adapter
  connectionRef

contracts
  apiProfile
  schemaLockDigest
```

其中：

```text
bindingRef / connectionRef
  = opaque deployment references
  = not duplicated C1/C3 schema

adapter
  = locally registered implementation id
  = not owner protocol identity
```

`seedParameters` 是显式 `seedProfile` 扩展对象；generic process schema不定义内部 key，具体参数由 seed profile validator fail closed 校验。它不是允许未知顶层配置字段的后门。

当前 owner seed profiles：

```text
first-slice-registered-ue-v1
  seedParameters = {supi: string}
  = 保持既有单 UE REGISTERED baseline，不自动创建 PDU Session

registered-active-pdu-sessions-v1
  seedParameters = {supis: [15-digit IMSI, ...]}
  = 2..64 个唯一 UE，每个 UE 有 REGISTERED fact 和 PDU Session 10
    (ESTABLISHED, DNN internet, S-NSSAI 1/000000, UP state ACTIVE)
```

第二个 profile 是确定性的模拟 5GC baseline。它由 Environment owner 配置；不会引入 Benchmark/Case/Trial 字段，也不代表真实网络注册。旧 profile 的行为不变。

C1/C3 owner machine contract READY 后，adapter消费 owner typed contract；本 config 不复制它们的字段。

### 6.3 Immutable-at-start

首片：

```text
parse once at startup
no hot reload
```

binding变化通过 reset/restart，不通过监听配置文件热更新。

## 7. Config validation

`check-config` 必须：

```text
strict parse
schema validate
worldRef/worldGeneration non-empty
schedulerBindingRef non-empty
seed profile known
listen address syntactically valid
adapter ids registered
locally-owned refs resolvable
S0 schema.lock current
```

它不得：

```text
start server
create world
register Fabric endpoint
call Runtime
mutate Sandbox Environment
```

外部 binding reachability 属 `serve` readiness，不属于无副作用 config validation。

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

返回 `FiveGCSimProcessIdentity.v1`（`fivegc-sim-process-identity.schema.yaml`），包括 process identity、current world fence 与 exact supported-contract advertisement；不返回 hidden domain state。

### 11.2 Health / readiness

```http
GET /healthz
```

规则：

```text
200 -> ready=true
503 -> alive but not ready / binding blocked / draining
```

Body 为 `FiveGCSimProcessHealth.v1`（`fivegc-sim-process-health.schema.yaml`）。不要返回“HTTP 200 + ready=false”。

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

它只调用本仓 WorldStore.Reset 和 binding refresh。

在 C1 machine contract未 READY前，不复制 Sandbox owner DTO。owner-local reset input只包含本仓实际需要的：

```text
expected current worldRef/generation
new worldGeneration
new schedulerBindingRef
seed profile + parameters
```

未来 Sandbox adapter负责把 C1 authoritative material映射进这些 inputs。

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

## 13. Readiness state machine

首片：

```text
BOOTING
BINDING
READY
DRAINING
STOPPED
FAILED
```

### 13.1 READY 条件

必须全部满足：

```text
process config valid
S0 schema/profile lock loaded
WorldStore materialized
C2 FactReader installed
C6 OperationService installed
Scheduler adapter established and identity verified
Fabric adapter established
SMF/UPF endpoints registered through Fabric owner contract
generation mapping consistent
schedulerBindingRef consistent
no reset in progress
no drain in progress
```

所以：

```text
WorldStore exists != READY
```

### 13.2 Owner contract BLOCKED

若部署要求真实 C1/C3，而 adapter/wire contract不存在：

```text
must not report READY
```

允许 fail startup 或保持 healthz=503/BINDING_UNAVAILABLE，由 Lab materializer策略决定。

绝不自动 fallback到 TestScheduler/ImmediateLocalFabric。

## 14. Health response

Health是 process projection，不是业务事实。

示意：

```json
{
  "service": "ca-5gc-sim",
  "processInstanceRef": "...",
  "phase": "READY",
  "ready": true,
  "configDigest": "sha256:...",
  "worldRef": "...",
  "worldGeneration": "...",
  "bindings": {
    "scheduler": {"status": "READY"},
    "fabric": {"status": "READY"}
  }
}
```

非 READY可以有 safe `reasonCode`，但不能泄漏 credential、evaluator-only state、完整 world。

Fabric binding READY只表示 registration/binding可用，不证明任何 protocol message delivery。

## 15. Scheduler binding

S2 的：

```text
internal/scheduler.Port
TestScheduler
```

保持不变。

Process integration实现：

```text
C1SchedulerAdapter
```

C1 owner machine contract 已由 `ca-sandbox` 发布，production consumer 已实现为真实 HTTP adapter。consumer 不复制 owner schema；运行时必须先完成以下验证：

```text
configured schedulerBindingRef
== adapter verified binding identity

current generation is admitted

scheduler profile supported

logical wait/schedule operations available
```

如果 scheduler失效：

```text
ready=false
new deterministic mutation blocked before dispatch where possible
no wall-clock fallback
```

禁止 `time.Sleep/time.After` 成为替代 scheduler authority。

## 16. Fabric binding

S2 的：

```text
internal/endpoint.FabricPort
ImmediateLocalFabric
```

保持 private。

Process integration实现：

```text
C3FabricAdapter
```

真实 adapter必须消费 Service Fabric owner contract。

### 16.1 Registration

READY前注册：

```text
SMF endpoint
UPF endpoint
```

最终 registration 由 C3 machine contract绑定：

```text
Environment/world generation mapping
schedulerBindingRef
endpoint identity
supported interface/protocol
delivery callback binding
```

具体 wire字段由 C3 owner决定。

### 16.2 Delivery

```text
C3 delivery
-> C3FabricAdapter
-> internal endpoint.Registry
-> typed pfcp.Message
-> SMF/UPF handler
```

adapter只做：

```text
owner contract validation
identity/generation/scheduler fence validation
typed semantic translation
```

不得：

```text
decide PFCP business success
advance worldRevision itself
emit Runtime Outcome
create second FabricEvent
```

### 16.3 Reset

reset后旧 registration必须失效。

即使旧 callback晚到：

```text
old generation
-> endpoint/world commit rejected
```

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

Environment owner高层顺序：

```text
stop workload
-> stop new Runtime dispatch
-> reset/unregister Fabric simulated bindings
-> reset ca-5gc-sim world
-> establish new scheduler binding
-> register new Fabric endpoints
-> invalidate old Runtime bindings/cache
-> publish new Environment READY
```

ca-5gc-sim reset route只负责本仓动作。

### 21.1 Reset precondition

首片：

```text
active accepted operations == 0
```

否则：

```text
409 RESET_BUSY
```

generation fence仍是最后安全防线。

### 21.2 Internal reset

```text
phase -> BINDING / ready=false
-> invalidate old endpoint bindings where possible
-> WorldStore.Reset(newGeneration, newSchedulerBindingRef, seed)
-> rebuild endpoint generation context
-> verify scheduler adapter
-> register Fabric endpoints
-> phase -> READY
```

失败：

```text
ready=false
explicit reasonCode
no partial READY
```

## 22. Graceful shutdown

触发：

```text
SIGTERM / SIGINT
Lab-owned process stop
```

流程：

```text
phase -> DRAINING
ready=false
stop admitting new C2/C6 work except identity/health
stop admitting reset
unregister Fabric endpoints when possible
cancel not-yet-dispatched local work
allow already-dispatched work only to bounded safe shutdown point
close HTTP listener
release process-local resources
exit
```

shutdown timeout是 process-control wall clock，可以使用真实时间；它不能改写 domain/C6 knowledge。

强制结束时不得伪造 COMPLETED/FAILED。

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

## 25. Binding failure behavior

### Scheduler失联

```text
ready=false
new deterministic mutation blocked
no wall-clock fallback
```

### Fabric失联

```text
ready=false for integrated mutation service
new C6 mutation blocked before dispatch as SERVICE_NOT_READY
```

C2 current fact read可以继续物理提供，因为 domain facts仍属于 simulator。

但：

```text
healthz remains 503
```

Runtime是否在整体 not-ready时允许特定 read，由 C7 admission policy决定；本服务不把“能读”冒充“集成 READY”。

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
`ca-provider-common`（canonical `subject.identity.lookup@v1`）。本仓的
重复实现（`internal/identity`、`internal/identitymcp`、对应设计文档）
已于 2026-09-29 删除，Git 历史保留记录。

sim 侧身份锚点 authority：

```text
docs/design/simulated-ue-identity-anchors.md
```

必须保持：

```text
alias resolution != simulator domain read
mappingRevision authority = ca-provider-common only
sim world generation authority = ca-5gc-sim only
```

Agent 仍只经过：

```text
Agent -> ca-mcp -> RuntimeHost -> admitted Capability -> ProviderBinding
  -> ca-provider-common (identity) -> ca-5gc-sim (SUPI-anchored domain)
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

Fabric delivery
  owner adapter callback surface; exact route waits C3
```

Host-only control不进入普通 Runtime Provider surface。

## 29. Implementation packages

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

## 30. Required process tests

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

当前已实现：

```text
C3 production HTTP adapter
endpoint registration + callback translation
binding readiness state
Environment/generation/scheduler fence check
same-attempt ACK replay
```

C4 Network Observation consumer/runtime integration仍 OPEN；C3 live cross-process evidence仍需 S3 真实 composition。

### S4

现在可实现：

```text
host-only reset primitive
one-process-one-world lifecycle
ready=false during reset
old-generation fail-closed
```

真实 C1 production consumer 已接入；Sandbox owner + simulator + Service Fabric 的 live composition 仍需 S4/S3 acceptance evidence。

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
scheduler binding ref/status
Fabric registration refs when owner contract exists
C2/C6 request/response canonical material
reset before/after identity
shutdown/cleanup result
```

日志不能替代 owner-native typed records。

## 35. Common failures

### 端口开了就标 READY

错误。查：

```text
healthz
scheduler binding
Fabric registration
generation match
```

### production fallback到 TestScheduler

错误。TestScheduler只属于 S2 component composition。

### Fabric不可用就切 LocalFabric

错误。会把 S3故障伪装成 READY。

### client timeout后 cancel backend

错误。先判断是否已越过 dispatch barrier。

### reset直接替换 map

错误。必须经过 WorldStore.Reset + generation fence + binding refresh。

### Runtime调用 internal reset

错误。reset是 host control，不是 Runtime business Provider API。

## 36. Definition of Done — owner process

本阶段实现完成至少要求：

```text
cmd/ca-5gc-sim exists
strict process config exists and validates `FiveGCSimProcessConfig.v1`
OpenAPI/JSON Schema contract tests pass
check-config works
one-process-one-world enforced
identity/health/world/C2/C6/reset HTTP surfaces implemented
typed HTTP error mapping contract-tested
readiness state machine implemented
graceful drain implemented
transport cancellation separated from dispatched backend lifecycle
Scheduler/Fabric adapters have explicit readiness seams
no TestScheduler/LocalFabric production fallback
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

C1 scheduler machine binding          OWNER CONTRACT PRESENT / PRODUCTION CONSUMER IMPLEMENTED / fresh full-repo rerun pending
C3 endpoint registration/delivery     OWNER CONTRACT PRESENT / PRODUCTION CONSUMER IMPLEMENTED / fresh full-repo rerun pending
C4 Network Observation                OWNER CONTRACT PRESENT / consumer integration OPEN
C7 Runtime concrete binding           PARTIAL / OPEN

process machine artifacts             PRESENT
process implementation                IMPLEMENTED LOCAL / fresh full-repo rerun pending
cross-repo integration                NOT READY / live composition pending
```

## 38. Explicit standalone process profile

`serve` and `serve-standalone` are distinct first-class process profiles:

```text
serve
  = integrated reference-simulation profile
  = requires the external C1 scheduler and C3 Service Fabric
  = retains the strict external-binding readiness and retry behavior
  = never falls back to local adapters

serve-standalone
  = independent deterministic simulator profile
  = production local logical scheduler + independent SMF/UPF PFCP-over-UDP endpoints
  = same WorldStore, FactReader, OperationService, endpoint registry, and HTTP API
  = no Sandbox, Service Fabric, Lab, or Runtime dependency
```

The canonical input is `FiveGCSimStandaloneConfig.v2` in
`fivegc-sim-standalone-config.schema.yaml`. Version 2 adds required N4 socket
addresses and a positive response timeout; this is a contract bump because
version 1 could select an in-process N4 transport. `process.listen` and N4
addresses must be explicit IP literals (N4 currently requires IPv4). The
loader strictly decodes the input, reuses `ValidateSeedParameters`, and
materializes the internal process config consumed by `app.New`.

Internal identities are deterministic:

```text
schedulerBindingRef = standalone-local-scheduler:<worldGeneration>
environmentRef     = standalone-local-environment:<worldRef>
consumerRef         = ca-5gc-sim/serve-standalone
scheduler connectionRef = inproc://standalone-local-scheduler
N4 transport             = pfcp-udp
```

For v2, the transport identity is `pfcp-udp` and the `n4` block configures
SMF local, SMF peer, UPF local, and `responseTimeout`. The peer is always the
UPF N4 address. The simulator does not configure a Fabric endpoint. P2 sends
standard PFCP Session Establishment and Session Deletion messages over the two
bound UDP sockets; only the free5gc PFCP library's protocol-native message
structures are encoded. CA operation refs, world fences, SUPI, PDU session id,
and local PFCP resource refs remain in the SMF pending table. Sequence, message
type, and response SEID must match before a response can complete a transaction.
An external path is not part of process readiness; a missing response expires
at the configured bounded deadline and does not trigger a retry or fallback.

The codec dependency is [`github.com/free5gc/pfcp`](https://github.com/free5gc/pfcp)
v1.1.2. `internal/pfcp/dependency_spike_test.go` qualifies all four supported
session messages, sequence/SEID, Cause, and minimum establishment IEs before
the endpoint adapter uses the library. The adapter maps local semantic messages
to typed protocol structures; it never serializes the simulator structs.

Health exposes `bindings.n4=READY` and `bindings.fabric=UNAVAILABLE` for this
profile. `READY` means the owner API/domain and both N4 sockets are ready, not
that a UDP peer or transparent Fabric path is reachable.

The production local scheduler advances integer logical time only and orders
work by due logical time then insertion sequence. `StandaloneLocalFabric` is
`COMPONENT_TEST_ONLY`; it resolves the endpoint registry synchronously and is
not wired into `serve-standalone`. Neither P2 transport implements fault
injection or creates Network Observation. Reset rotates the world generation
and scheduler binding using the deterministic identity above, then rebinds
the local scheduler and both PFCP sockets before returning READY.

Both profiles expose the same `/identity`, `/healthz`, `/v1/world`,
`/v1/facts/read`, `/v1/operations`, and host-only
`/internal/v1/world/reset` routes. `/identity.spec.processProfile` declares
`integrated-reference-simulation` or `standalone-deterministic-simulator`.
Standalone cannot qualify Service Fabric delivery, Network Observation,
fault, response-loss, or integrated reliability paths.

`serve-standalone` is an explicit product capability. It is not a test fallback
and does not change `serve` readiness or qualification semantics.

所以新人现在可以实现：

```text
process shell
config
HTTP C2/C6
identity/health
readiness state machine
adapter seams
host reset primitive
component tests
```

但到 C1/C3/C4/C7 wire adapter边界必须停下来，等待 owner contract，不得自行补协议。
