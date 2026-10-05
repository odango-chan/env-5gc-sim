# ca-5gc-sim 实施追溯索引

**Status: Accepted**

**Version: v1.2**

**Date: 2026-10-01**

本文件把 ca-5gc-sim WORK scope 连到 simulator canonical contract、production code/schema、focused tests、S*/C* acceptance 与稳定 evidence。状态仍只看 WORK。

## 1. 查证路径

```text
WORK -> TRACEABILITY -> design/schema -> production package
     -> focused test -> phase-acceptance case -> run-manifest/raw evidence
```

## 2. 维护规则

- 每个 WORK scope 必须有入口。
- IMPLEMENTED 必须给 production code/schema locator；PASS/VERIFIED 必须给 case/evidence locator。
- S3-S6 的跨仓结果必须链接真实 Sandbox/Fabric/Runtime/Engine/Lab evidence，mock 不算。
- evidence locator 必须是 repo-backed/stable store；本机绝对路径不能作为唯一 locator。
- design/code/test/case/evidence 变化时同 change set 更新本表。

## 3. Traceability matrix

| Scope | Canonical contract | Production implementation / machine asset | Focused tests | Acceptance | Stable evidence |
| --- | --- | --- | --- | --- | --- |
| Simulated UE identity anchors (#4 alignment) | [simulated-ue-identity-anchors.md](design/simulated-ue-identity-anchors.md) | C2 subjectRef-first anchors: [world](../internal/world/world.go), [fact reader](../internal/fact/reader.go), C2 schemas + [process reset](../internal/app/app.go); duplicate alias directory (`internal/identity`, `internal/identitymcp`) removed 2026-09-29 as provider-common-owned drift | [identity_anchor_test.go](../internal/world/identity_anchor_test.go), [reader_identity_anchor_test.go](../internal/fact/reader_identity_anchor_test.go) | #4 owner-local | owner-local PASS (see acceptance evidence `artifacts/acceptance/20260929-identity-anchor-owner-local/`); cross-repo Runtime/Lab/Benchmark adoption tracked in ca-provider-common#5, ca-runtime#98, ca-lab#4 |
| Deterministic multi-UE active-session seed profile | [process-and-bindings.md §6.2](design/process-and-bindings.md) | `internal/config.ValidateSeedParameters`; `internal/app.seedFrom`; profile-scoped `FiveGCSimProcessConfig.spec.world.seedParameters` extension | `internal/config/config_test.go`; `internal/app/process_test.go`; `internal/httpapi/server_test.go` | ca-5gc-sim#6 owner-local; ca-lab#10 consumer forwarding | OWNER_LOCAL_PASS; `artifacts/acceptance/20261001-multi-ue-session-seed/run-manifest.json`; Lab launch/readback NOT_RUN |
| Owner-native prerequisite read surface (#9) | [observations.md §3.12.1](design/observations.md) | semantics + shapes: [world](../internal/world/world.go) (`RegistrationState.ContextState/Consistency`, `PDUSessionState` QoS/UP), [fact reader](../internal/fact/reader.go) (`UE_REGISTRATION_CONTEXT`, `USER_PLANE_CONNECTIVITY`, extended `PDU_SESSION`), [smf](../internal/smf/controller.go) establishment UP/QoS install, [operation](../internal/operation/service.go) `fiveQi`; schemas `fivegc-sim-common/source-fact/fact-read-*` | [reader_owner_native_test.go](../internal/fact/reader_owner_native_test.go), [owner_native_read_test.go](../internal/httpapi/owner_native_read_test.go), [owner_native_qos_test.go](../internal/operation/owner_native_qos_test.go), [owner_native_roundtrip_test.go](../internal/contracttest/owner_native_roundtrip_test.go) | ca-5gc-sim#9 owner-local (ONR-01..09, ONR-L01) | OWNER_LOCAL_PASS; `artifacts/acceptance/20261001-owner-native-read/run-manifest.json`; Runtime/Lab normalization-binding NOT_RUN (consumer-owned); refs ca-5gc-sim#8, ca-sandbox#18, ca-benchmark-engine#38 |
| Owner-local 5GC transfer/VG/QoS resource owner surface (#12) | [capabilities.md](design/capabilities.md), [observations.md](design/observations.md), transfer schemas in [schemas/v1alpha1](../schemas/v1alpha1/) | [internal/operation/transfer.go](../internal/operation/transfer.go), [internal/world/world.go](../internal/world/world.go) (`EdgeCaches`/`VirtualGroups`, reset clearing), [internal/fact/reader.go](../internal/fact/reader.go) (`TRANSFER_PARTICIPANTS`/`VIRTUAL_GROUP`/`TRANSFER_QOS`), [internal/contract/types.go](../internal/contract/types.go) | [transfer_owner_test.go](../internal/operation/transfer_owner_test.go), [reader_transfer_test.go](../internal/fact/reader_transfer_test.go), [contract gate](../scripts/contract_gate.py) | ca-5gc-sim#12 owner-local (operations + facts + reset + reconcile-not-mutating + NOT_COMMITTED-only-when-proven) | owner-local gate PASS: `python3 scripts/contract_gate.py --write-lock` / `go test ./...` / `go test -race ./internal/...` / `go vet ./...`; cross-repo consumers ca-runtime#124 / ca-lab#15 NOT_RUN |
| M0 Documentation Governance | [DOCUMENTATION.md](DOCUMENTATION.md) | canonical docs / repository layout | docs/contract gate checks | M0 | current docs + WORK; no separate runtime evidence required |
| M1 Repository Boundary | [ca-5gc-sim-architecture.md](architecture/ca-5gc-sim-architecture.md) | [cmd/ca-5gc-sim](../cmd/ca-5gc-sim/), [internal/](../internal/) | [architecture_test.go](../internal/testkit/architecture_test.go) | M1 / S0 boundary checks | S0/owner-local evidence below |
| M2 5GC Domain Model first slice | [domain-model.md](architecture/domain-model.md) | [internal/world](../internal/world/), [internal/smf](../internal/smf/), [internal/upf](../internal/upf/), [internal/pfcp](../internal/pfcp/) | [world_store_s2_test.go](../internal/world/store_s2_test.go), endpoint/controller tests | S2 domain cases | [S2 owner-local](../artifacts/acceptance/20260920-s2-owner-local/run-manifest.json) |
| M3 Open5GS semantic alignment first slice | [open5gs-alignment.md](design/open5gs-alignment.md) | [internal/smf](../internal/smf/), [internal/upf](../internal/upf/), [internal/pfcp](../internal/pfcp/) | owner-local semantic tests | M3/S2/S6 relevant cases | S2 + S6 evidence |
| C2 World / Typed Fact-Read | [observations.md](design/observations.md) | [internal/fact](../internal/fact/), [fact-read schemas](../schemas/v1alpha1/) | [reader_s2_test.go](../internal/fact/reader_s2_test.go) | S2 C2 cases + S5/S6 consumers | [S2 owner-local](../artifacts/acceptance/20260920-s2-owner-local/run-manifest.json), [S6 verified fullchain](../artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json) |
| C6 Operation | [capabilities.md](design/capabilities.md) | [internal/operation](../internal/operation/), operation schemas; Runtime-controlled same-subject retry authorization in [service.go](../internal/operation/service.go) | [service_s2_test.go](../internal/operation/service_s2_test.go), [endpoint_s2_test.go](../internal/endpoint/endpoint_s2_test.go) | S2 C6 cases + S5/S6; G05 controlled retry requires prior `WAIT_EXPIRED`, Runtime marker, same SUPI and same `pduSessionId` | [S2 owner-local](../artifacts/acceptance/20260920-s2-owner-local/run-manifest.json), [fresh S4/S7 live owner-stack](https://github.com/odango-chan/ca-lab/blob/main/artifacts/acceptance/20260922-204451-s4-simulated-5gc-live/s7-01-02-formal-ownerstack-results.json) |
| C3 Service Fabric SIMULATED lane | [network-observation-and-service-fabric.md](design/network-observation-and-service-fabric.md), [cross-repo-integration.md](design/cross-repo-integration.md) | [http_fabric.go](../internal/binding/http_fabric.go), [fabric_contract.go](../internal/binding/fabric_contract.go) | [http_fabric_test.go](../internal/binding/http_fabric_test.go), [fabric_contract_test.go](../internal/binding/fabric_contract_test.go) | S3-01..11 | [S3 live F5](../artifacts/acceptance/20260921-s3-live-f5/run-manifest.json); current S4 also covers Service Fabric identity compatibility and delayed owner readiness |
| C1 Sandbox scheduler binding | [process-and-bindings.md](design/process-and-bindings.md), [cross-repo-integration.md](design/cross-repo-integration.md) | [http_scheduler.go](../internal/binding/http_scheduler.go), [scheduler port](../internal/scheduler/port.go) | [http_scheduler_test.go](../internal/binding/http_scheduler_test.go) | S3/S4 scheduler/fence cases | [S4 Lab composition](../artifacts/acceptance/20260921-s4-live-lab/run-manifest.json) |
| C7 Runtime integration / UNKNOWN-Reconcile | [reliability-e2e.md](design/reliability-e2e.md) | owner Runtime adapter = [ca-runtime TRACEABILITY](https://github.com/odango-chan/ca-runtime/blob/main/docs/TRACEABILITY.md) + simulator C2/C6 APIs | [Runtime fivegcsim tests](https://github.com/odango-chan/ca-runtime/tree/main/adapter/fivegcsim) | S5 + S6-03..06 | [S5 live Runtime](../artifacts/acceptance/20260921-s5-live-runtime/run-manifest.json), [S6 verified fullchain](../artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json) |
| S0 Contract Gate | [contract-gate.md](design/contract-gate.md) | [schemas/v1alpha1](../schemas/v1alpha1/), [contract_gate.py](../scripts/contract_gate.py), OpenAPI/schema lock | [internal/contracttest](../internal/contracttest/) | S0-01..05 | [S0 contract gate](../artifacts/acceptance/20260920-s0-contract-gate/run-manifest.json) |
| S1 Legacy Characterization | [sandbox-simulator-extraction.md](migration/sandbox-simulator-extraction.md) | characterization against legacy ca-sandbox source | [s1_characterization_test.go](https://github.com/odango-chan/ca-sandbox/blob/main/simulator/s1_characterization_test.go) | S1-01..05 | [S1 characterization](../artifacts/acceptance/20260921-s1-legacy-characterization/run-manifest.json) |
| S2 Owner-local Core | [owner-local-core.md](design/owner-local-core.md) | [internal/world](../internal/world/), [fact](../internal/fact/), [operation](../internal/operation/), [endpoint](../internal/endpoint/) | S2-specific `*_s2_test.go` files | S2-01..17 | [S2 owner-local](../artifacts/acceptance/20260920-s2-owner-local/run-manifest.json) |
| S3 Fabric Lane | [cross-repo-integration.md](design/cross-repo-integration.md) | binding/Fabric production adapters | binding tests + live cross-repo harness | S3-01..11 | [S3 live F5](../artifacts/acceptance/20260921-s3-live-f5/run-manifest.json) |
| S4 Sandbox/Lab Composition | [cross-repo-integration.md](design/cross-repo-integration.md) | owner Lab/Sandbox composition + simulator process | [CA Lab TRACEABILITY](https://github.com/odango-chan/ca-lab/blob/main/docs/TRACEABILITY.md) | S4-01..05 | [S4 live Lab](../artifacts/acceptance/20260921-s4-live-lab/run-manifest.json); current-head owner-stack evidence [ca-lab current9](https://github.com/odango-chan/ca-lab/blob/main/artifacts/acceptance/20260928-runtimehost-formal-ownerstack-current9/summary.json) |
| S5 Runtime Integration | [cross-repo-integration.md](design/cross-repo-integration.md), [reliability-e2e.md](design/reliability-e2e.md) | Runtime C2/C6/C4 adapters | Runtime live acceptance tests | S5-01..06 | [S5 live Runtime](../artifacts/acceptance/20260921-s5-live-runtime/run-manifest.json) |
| S6 Reliability E2E | [reliability-e2e.md](design/reliability-e2e.md), [top-level N4/PFCP slice](https://github.com/odango-chan/connectionagent/blob/main/docs/architecture/simulation-n4-pfcp-vertical-slice.md) | full production owner stack | live owner tests + fullchain harness | S6-01..08 SYSTEM_E2E | [S6 verified fullchain](../artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json) |
| S7 Legacy Removal | [legacy-removal.md](design/legacy-removal.md) | [s7-cutover.py](../scripts/s7-cutover.py), [hidden-consumer scan](../scripts/s7-hidden-consumer-scan.py), [removal runner](../scripts/s7-remove-engine-legacy-formal.py) | runner fail-closed checks | S7-01..05 | [current-head committed postremoval](../artifacts/acceptance/20260922-s7-current-head-final-postremoval-v7/run-manifest.json); all PASS, required count 0 |
| C8 Offline Typed Fact Retention | typed retention design + [top-level trajectory/offline baseline](https://github.com/odango-chan/connectionagent/blob/main/docs/architecture/trajectory-and-offline-evaluation.md) | [SourceFactMaterial](../internal/fact/), [PFCP runtime correlation](../internal/pfcp/message.go), [C3 envelope binding](../internal/binding/http_fabric.go), downstream owner = [Benchmark Engine TRACEABILITY](https://github.com/odango-chan/ca-benchmark-engine/blob/main/docs/TRACEABILITY.md) | C2 canonicalization/fence tests; [http_fabric_test.go](../internal/binding/http_fabric_test.go) runtimeInvocationRef assertion; materialRef-independent content identity in [gate_test.go](../internal/contracttest/gate_test.go); downstream typed-admission/offline-reload tests | independent C8 N4/PFCP qualification (outside S0～S7 62-case matrix) | VERIFIED / CROSS_REPO first slice; [Benchmark Engine current-head closure manifest](https://github.com/odango-chan/ca-benchmark-engine/blob/main/artifacts/acceptance/20260922-c8-current-head-runtime-closure/manifest.json); broader C8 domains are downstream/later scope |

## 4. 快速例子：S6-03

```text
WORK: S6 Reliability E2E = PASS
-> phase-acceptance S6-03
-> artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json
-> evidence list in that manifest
-> ca-service-fabric raw observation/drop receipt
-> pinned simulator/runtime/fabric/engine/lab commits
```

这就是本仓所有 IMPLEMENTED/PASS 项应达到的查证体验。

C8 使用独立 qualification，不追加到 S0～S7 的 62-case acceptance matrix。其 VERIFIED claim 只覆盖 N4/PFCP Runtime/System first slice；Agent parity、Secondary Reviewability 与更宽 multi-domain C8 不属于本仓当前 first-slice claim。
