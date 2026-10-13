# Implementation Traceability

**Status: Accepted**  
**Date: 2026-09-22**

本文件只做“WORK scope → contract → production implementation → executable verification → acceptance → evidence”导航，不承担实时状态。实时状态以 `docs/WORK.md` 为准。

| Scope | Contract / design | Production implementation | Verification / tests | Acceptance | Latest durable evidence |
| --- | --- | --- | --- | --- | --- |
| C2 World / Typed Fact-Read | docs/design/observations.md; schemas/v1alpha1/fivegc-sim-fact-read-*.schema.yaml | internal/fact/; internal/world/; internal/httpapi/ | internal/fact/reader_s2_test.go; internal/world/store_s2_test.go; internal/httpapi/server_test.go | S2-*, S5-02, S5-05 | artifacts/acceptance/20260920-s2-owner-local/run-manifest.json; artifacts/acceptance/20260921-s5-live-runtime/run-manifest.json |
| C6 Operation | docs/design/capabilities.md; schemas/v1alpha1/fivegc-sim-operation-*.schema.yaml | internal/operation/; internal/smf/; internal/upf/ | internal/operation/service_s2_test.go; internal/endpoint/endpoint_s2_test.go | S2-*, S5-03, S6-01..07 | artifacts/acceptance/20260920-s2-owner-local/run-manifest.json; artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json |
| C3 Service Fabric SIMULATED lane | docs/design/network-observation-and-service-fabric.md; docs/design/cross-repo-integration.md | internal/binding/http_fabric.go; internal/binding/fabric_contract.go | internal/binding/http_fabric_test.go; internal/binding/fabric_contract_test.go | S3-01..11 | artifacts/acceptance/20260921-s3-live-f5/run-manifest.json |
| C1 Sandbox scheduler binding | docs/design/process-and-bindings.md; ca-sandbox scheduler contract | internal/binding/http_scheduler.go; internal/scheduler/ | internal/binding/http_scheduler_test.go | S3/S4 scheduler cases | artifacts/acceptance/20260921-s4-live-lab/run-manifest.json |
| C7 Runtime UNKNOWN/Reconcile | docs/design/reliability-e2e.md; connectionagent simulation slice | owner integration via ca-runtime adapter/fivegcsim | ca-runtime adapter/fivegcsim/*acceptance_test.go; reconcile_test.go | S5-01..06, S6-03..06 | artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json |
| S0 Contract Gate | docs/design/contract-gate.md | schemas/v1alpha1/; scripts/contract_gate.py | internal/contracttest/gate_test.go; fixture_manifest_test.go | S0-01..05 | artifacts/acceptance/20260920-s0-contract-gate/run-manifest.json |
| S1 Legacy Characterization | docs/migration/sandbox-simulator-extraction.md | scripts + legacy source characterization | scripts/s7-hidden-consumer-scan.py + recorded characterization | S1-01..05 | artifacts/acceptance/20260921-s1-legacy-characterization/run-manifest.json |
| S2 Owner-local Core | docs/design/owner-local-core.md | internal/world/; internal/fact/; internal/operation/; internal/endpoint/ | *_s2_test.go | S2-01..17 | artifacts/acceptance/20260920-s2-owner-local/run-manifest.json |
| S4 Sandbox/Lab Composition | docs/design/process-and-bindings.md; docs/design/cross-repo-integration.md | cmd/env-5gc-sim; internal/app/ + ca-lab composition | internal/app/process_test.go + ca-lab live runner | S4-01..05 | artifacts/acceptance/20260921-s4-live-lab/run-manifest.json |
| S5 Runtime Integration | docs/design/reliability-e2e.md | ca-runtime adapter/fivegcsim + servicefabricobservation | ca-runtime live_*acceptance_test.go | S5-01..06 | artifacts/acceptance/20260921-s5-live-runtime/run-manifest.json |
| S6 Reliability E2E | docs/design/reliability-e2e.md | full owner stack | scripts/testkit + owner live acceptance tests | S6-01..08 | artifacts/acceptance/20260921-s6-verified-fullchain/run-manifest.json |
| S7 Legacy Removal | docs/design/legacy-removal.md | scripts/s7-cutover.py; scripts/s7-remove-engine-legacy-formal.py; scripts/s7-hidden-consumer-scan.py | same runners + post-cutover S4..S6 | S7-01..05 | NOT_RUN |
| C8 Offline Typed Fact Retention | docs/design/network-observation-and-service-fabric.md + Engine typed closure design | pending owner-native immutable materialization path | owner record/evidenceclosure tests | C8 / typed closure gates | NOT_RUN |

## Maintenance rule

- `IMPLEMENTED` 必须有 production locator + executable verification locator。
- `PASS / VERIFIED` 还必须有 acceptance case/gate + durable evidence locator。
- Evidence locator 必须是 repo-relative artifact/manifest、CI/release artifact identity，或显式 `owner-repo:path`；不得使用 `/tmp`、`/home` 等本机绝对路径。
- 没有真实 evidence 时写 `NOT_RUN / BLOCKED`，不得用“代码存在/单测存在”冒充 acceptance PASS。
