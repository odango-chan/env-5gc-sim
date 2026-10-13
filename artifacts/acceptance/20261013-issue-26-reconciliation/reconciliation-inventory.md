# Issue #26 current-main reconciliation inventory

Status: inventory complete; implementation NOT_STARTED; acceptance NOT_RUN.

## Evidence refs

- Canonical base: `env-5gc-sim` `main` at `553274bd97afc5749e8acce2ba568696686c4488` (#34 rename is already on main).
- Implementation reference only: `migration/local-topology-v1` at `423ab9791a80c5285ab18abb5b545812822f0d18`.
- Parent topology: `env-5gc-sim#25`; transparent PFCP proxy and Network Observation owner: `ca-service-fabric#11`.
- Rule: migration branch is not merge authority. The current-main Drain/Managed Node and owner activity work stay intact.

## Current main → target mapping

| Area | Current main evidence | Migration reference | Target decision |
| --- | --- | --- | --- |
| CLI / process | `cmd/env-5gc-sim/main.go`: `serve` uses external C1/C3 adapters; `serve-standalone` creates in-process local Scheduler/Fabric. | `serve` is one caller-configured process; standalone command removed. | Keep `serve`, `check-config`, `contract-info`; remove `serve-standalone` and its production composition. `serve` composes process-local deterministic scheduling, SMF/UPF UDP endpoints, and owner HTTP. |
| Operator config | `internal/config/config.go` is `FiveGCSimProcessConfig.v1` with external scheduler/Fabric identities; `internal/config/standalone.go` is a second JSON config. | `FiveGCSimProcessConfig.v2` has `process`, `world`, `n4`; N4 contains SMF local/peer, UPF local, and bounded response timeout. | Adopt one v2 process config for #26. Human YAML conversion remains #32; do not implement YAML or keep dual operator formats in this phase. |
| Scheduler | Integrated `serve` uses catalog-selected external scheduler; standalone uses `StandaloneLocalScheduler`. `internal/scheduler/local.go` provides deterministic local mechanics. | `internal/binding/process_scheduler.go` fences a process-local scheduler by world generation. | Adopt process-local scheduler as production composition. Keep deterministic logical scheduling; no `time.Sleep` scheduler or external Sandbox boot dependency. Preserve any test-only adapters. |
| Fabric / transport | `internal/binding/standalone_local_fabric.go` directly resolves endpoint handlers; integrated path sends semantic envelopes through C3 callbacks. | `internal/binding/pfcp_udp.go` sends protocol PFCP bytes from SMF socket to configured UPF peer and receives them at UPF socket. | Remove production in-process delivery fallback. PFCP business traffic is UDP. Fabric interception is a network/topology responsibility and is not replaced by a callback or configured as the SMF peer. P3 qualification remains owned by `ca-service-fabric#11`. |
| PFCP wire | `internal/pfcp/message.go` is an internal semantic message carrying transaction refs, Runtime refs, world fence, SUPI/session and resource refs; no PFCP byte codec is present on current main. | `internal/pfcp/wire.go` uses `github.com/free5gc/pfcp` for PFCP header/IE parsing and the four supported session message types. | Keep simulator/Runtime metadata in local transaction context. Serialize only protocol-native PFCP fields. Support request/response types 50/51/54/55. Verify package baseline and accepted message shapes in tests. |
| SMF / UPF | `internal/smf/controller.go` sends semantic messages through `endpoint.FabricPort`; `internal/upf/endpoint.go` handles them directly. | UDP binding bridges decoded PFCP to owner-local semantic handlers. | Keep SMF and UPF state transitions owner-local; replace only the production transport seam. Reject malformed/unsupported PFCP without mutating world state. |
| Correlation / ordering | Current internal `TransactionRef` is forwarded as part of the semantic envelope; no UDP correlation table exists. | UDP transport reserves sequence/SEID and indexes pending work by protocol-native response tuple. | Adopt local correlation using sequence, response type, SEID, and configured peer endpoint. No arrival-order matching, private CA IE, or cross-transaction completion. |
| Timeout / late response | Operation service uses scheduler wait; `WAIT_EXPIRED` and `operation.Journal` track returned-but-pending work for Drain. | UDP response deadline is bounded; expired work is retained/quarantined for late-response diagnostics and cannot complete another transaction. | Preserve current `WAIT_EXPIRED` result/journal contract; add transport deadline and stale/late response handling. No automatic retry, success, or local bypass. |
| World activity | Current main already owns `PDU_SESSION_ACTIVITY`, active/video seed data, exact C2 reads, reset behavior, and fixtures. | Migration branch has an activity reconciliation commit after its P2.5 process changes. | Keep current-main implementation as authority; reconcile any needed constructor/seed changes manually without reverting or duplicating the existing fact. |
| Managed Node / Drain | `internal/app/app.go` and `internal/httpapi/server.go` implement identity/health/readiness and fenced idempotent Drain; tests cover `WAIT_EXPIRED` work staying RUNNING until terminal. | Migration process rewrite changes startup and reset composition. | Preserve current-main drain API, request fencing, admission, operation replay, and backend journal safe point. Ensure UDP terminal callbacks remain possible during Drain. |
| Reset | Current main resets generation and rebinds external scheduler/Fabric; process-local standalone path has local bindings. | Process v2 derives scheduler binding from world generation and rebuilds local endpoints. | Reset must rotate world generation and process-local scheduler fence while keeping UDP sockets/configured endpoints valid; old-generation callbacks fail closed. Do not reset or fabricate completion to satisfy Drain. |
| Logging / protocol evidence | Current logging formats internal PFCP semantic messages and callback lifecycle. | UDP path logs supported wire message kind, sequence, SEID, peer, and terminal/timeout outcomes; operation results expose protocol transaction metadata. | Preserve useful owner logs and immutable historical operation results. New protocol evidence must be explicit and must not claim Fabric Network Observation. |
| Schemas / fixtures | v1 process and standalone schemas, OpenAPI, lock, fixtures. | v2 process config, identity/health versions, standalone schema removal, protocol transaction fields and fixtures. | Follow versioning rules: classify breaking config/process profile changes, update schema/OpenAPI/lock/fixtures and consumers together. Do not rename domain kind/fact names. |
| Tests / acceptance | Current main tests cover owner-local deterministic dispatch, PDU activity, Drain, but not real PFCP UDP. | Migration branch has PFCP codec/UDP tests, reorder, timeout, process smoke, and retained P2 evidence. | Port and re-run focused codecs/transports, all Go tests, race, vet, contract gate, then fresh loopback process/relay smoke. Retained migration evidence is reference only, not current-main PASS. |

## Explicit preserve/remove decisions

Preserve current-main:

- `PDU_SESSION_ACTIVITY` active/inactive/video semantics, C2 schema/fixtures, seed validation and reset restoration.
- Managed Node Base and Drain behavior, especially the authoritative backend pending-work safe point after `WAIT_EXPIRED`.
- Current owner domain state and C2/C6 semantics except the independently reviewed protocol transaction evidence extension required for PFCP wire identity.

Remove from production composition after replacement gates pass:

- `serve-standalone`, `FiveGCSimStandaloneConfig`, standalone schema/examples/runtime loader.
- `StandaloneLocalFabric` and `StandaloneLocalScheduler` production bindings.
- External C1 scheduler and C3 callback registration as startup requirements for canonical `serve`.

Do not claim in #26:

- Fabric P3 pass-through, Network Observation, fault/drop/delay/reorder qualification (owned by `ca-service-fabric#11`).
- Semantic-address host smoke when required host IPs are unavailable.
- #30 final-process Drain qualification, #31 surface isolation, #32 YAML convergence, or #33 release readiness.
