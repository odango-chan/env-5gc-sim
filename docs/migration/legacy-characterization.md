# Legacy ca-sandbox Simulator Characterization

Status: Accepted migration inventory  
Version: v0.1  
Date: 2026-09-20  
Scope: S1 characterization for the first N4/PFCP vertical slice

## 1. Purpose

This document records the current `ca-sandbox/simulator` behavior that must be understood before migration. It is **migration evidence**, not a new contract and not permission to copy the legacy god object into `ca-5gc-sim`.

Source snapshot reviewed:

```text
odango-chan/ca-sandbox main
simulator/types.go
simulator/registration.go
simulator/simulation.go
simulator/observation.go
simulator/groundtruth.go
simulator/environment.go
surface/contract.go
```

Classification vocabulary:

```text
KEEP
CHANGE
MOVE_TO_FABRIC
MOVE_TO_SANDBOX
DROP
```

## 2. S1-01 behavior inventory

| Legacy area | Observed legacy behavior | Classification | Migration rule |
|---|---|---|---|
| Per-Environment isolation | one Environment/Run owns mutable maps, counters, pending state and fixtures | KEEP | preserve one materialized world/process isolation; do not copy the monolithic Run type |
| Registration seed | explicit registered and unregistered seeds exist | KEEP | preserve deterministic seed and explicit negative registration semantics |
| Registration storage | `registered map[string]bool` and `registrations map[string]*registrationState` coexist | CHANGE | one typed authoritative registration state in ca-5gc-sim; no duplicate mutable truth |
| Registration read | absent identity can return UNKNOWN while explicit unregistered state is separately represented | CHANGE | map to C2 FOUND / KNOWN_NEGATIVE / KNOWN_ABSENT / UNAVAILABLE explicitly |
| PDU Session | generic `pduSession` with string `State`, normally collapsed to `ACTIVE` | CHANGE | typed session lifecycle with CREATING / ESTABLISHED / RELEASING / FAILED_OR_RECOVERY and explicit partial effects |
| Session create/modify/release | mutation and generic `InvocationResult.Outcome` are coupled inside one Run | CHANGE | separate C6 acceptance, pre-state, backend dispatch, domain commit and returned knowledge |
| PFCP/resource | legacy session mutation does not expose an independent PFCP resource authority/commit model | CHANGE | explicit typed PFCP resource state and commit points owned by ca-5gc-sim |
| QoS | FiveQi/QoS is a field/shortcut on the legacy session and may be skipped via `StateMutation` | CHANGE | retain only typed business meaning in future QoS scope; never keep state-mutation shortcuts |
| Connectivity | session carries `Connectivity`, predicates inspect ACTIVE + PASS | CHANGE | keep semantic connectivity meaning when in scope, but expose through typed fact authority rather than god-object predicates |
| Generic business predicates | legacy simulator can directly compute PASS/FAIL/UNKNOWN | DROP | Runtime owns Predicate verdict; simulator only exposes owner facts |
| Environment lifecycle/composition | Sandbox EnvironmentManager creates/resets/closes Runs | MOVE_TO_SANDBOX | Sandbox remains Environment/composition owner; 5GC world state moves out |

## 3. S1-02 response-loss / unknown characterization

Current legacy path contains all of the following inside the simulator:

```text
FaultSpec.UnknownDisposition
FaultSpec.StateMutation
pendingMutation
Run.ReconcilePending / reconcile()
FaultEffectSummary.ResponseSuppressed
FaultReceipt
time.NewTimer / time.Now in fault behavior/evidence
```

Classification:

| Legacy behavior | Classification | Reason |
|---|---|---|
| explicit domain commit before caller knowledge is complete | KEEP as a semantic concept | required for response-loss reliability, but expressed by typed domain commit points |
| `UnknownDisposition` hidden truth | DROP | simulator must not own Runtime outcome ambiguity/reconcile truth |
| `pendingMutation` as simulator-owned OUTCOME_UNKNOWN state | DROP | Runtime owns Outcome/Reconcile; domain state remains independently observable |
| simulator `ReconcilePending` deciding committed/not-committed | DROP | reconcile decision belongs to Runtime using admitted C2/C4 evidence |
| `StateMutation` / `SKIP_QOS` mutation shortcut | DROP | replaces typed endpoint/domain behavior with test-only hidden control |
| `ResponseSuppressed` as simulator fault effect | MOVE_TO_FABRIC | response suppression/drop is protocol-boundary enforcement owned by Service Fabric |
| protocol fault receipt emitted by simulator | MOVE_TO_FABRIC | BoundaryFaultReceipt is Service Fabric owner evidence |
| endpoint reject/resource unavailable | KEEP in ca-5gc-sim | endpoint-local behavior is not a network drop |

Target response-loss split:

```text
ca-5gc-sim  -> domain commit
Service Fabric -> response DROP + BoundaryFaultReceipt
ca-runtime -> OUTCOME_UNKNOWN + reconcile
```

## 4. S1-03 legacy read semantics

Legacy read behavior does not provide one uniform fact-resolution model.

Observed examples:

```text
registration missing
  -> tool-level UNKNOWN

explicit unregistered registration
  -> known negative business state exists

session query missing
  -> tool-level UNKNOWN

pdu.session.snapshot missing
  -> special Observation path can return OBSERVED with exists=false

Observation source unavailable
  -> transport/source error path
```

Therefore the legacy implementation conflates or inconsistently represents:

```text
known absence
known negative
source unavailable
generic tool UNKNOWN
```

Migration rule:

```text
C2 KNOWN_ABSENT   != KNOWN_NEGATIVE
C2 KNOWN_NEGATIVE != UNAVAILABLE
C2 UNAVAILABLE    != Runtime UNKNOWN
```

No legacy bool/string status becomes the new C2 authority by direct renaming.

## 5. S1-04 reset / references / naming

### Reset

Legacy reset clears/rebuilds:

```text
registered / registrations
sessions
pending
faults
invocation counters
derived workload state
```

This is useful characterization and the reset-cleanup intent is KEEP.

However legacy reset does **not** provide the cross-component generation fence required by the new reference simulation. It cannot prove that a delayed simulator callback, Fabric message, Runtime binding, or scheduled work from the old generation is stale.

Migration:

```text
reset cleanup semantics        KEEP
Environment lifecycle owner    MOVE_TO_SANDBOX
world generation fence         CHANGE -> explicit C1/C2/C3/C6 binding
old-generation callback safety CHANGE -> owner commit/binding fence
```

### Observation naming

Legacy `simulator/observation.go` still exposes mixed 5GC domain observations under Sandbox source identity.

Migration:

```text
5GC domain fact -> ca-5gc-sim C2
network fact    -> ca-service-fabric C4
Sandbox fact    -> ca-sandbox only when Sandbox owns the fact
```

### GroundTruth naming

Legacy `GroundTruthSnapshot` is an evaluator-only projection of actual simulator state and pending hidden disposition. It is **not** the new Benchmark GroundTruth authority.

Migration:

```text
Benchmark GroundTruth          -> ca-benchmarks authored gold expectation
actual 5GC Source Fact         -> ca-5gc-sim
actual Network Source Fact     -> ca-service-fabric
legacy GroundTruthSnapshot name -> compatibility residue / removal target
```

The new Runtime execution path must never read evaluator-only hidden pending disposition.

## 6. S1-05 hidden-consumer inventory

Private GitHub code-search returned incomplete indexes and is not accepted as negative evidence. The inventory below is therefore based on explicit module dependencies and direct file inspection.

### Confirmed live/compiled consumers

#### ca-benchmark-engine

`go.mod` directly depends on:

```text
github.com/odango-chan/ca-sandbox
```

Confirmed direct imports/usages:

```text
server/v2alpha1/runtime_sandbox_formal.go
  imports ca-sandbox/simulator
  creates EnvironmentManager
  configures FaultSpec.UnknownDisposition
  reads legacy FaultReceipts
  reads GroundTruthSnapshot
  uses simulator as Provider/Reconciler/Predicate source

server/v2alpha1/runtime_sandbox_integration_test.go
  imports ca-sandbox/simulator
  uses legacy EnvironmentManager/FaultSpec/receipts

server/v2alpha1/runtime_sandbox_remote_test.go
  imports ca-sandbox/simulator
  imports legacy ca-sandbox/mcp
  binds legacy Sandbox Observation HTTP surface
```

S7 implication: these consumers must be switched or intentionally retired before deleting the legacy 5GC simulator/MCP/relay path.

### ca-sandbox self-consumers / compatibility surfaces

```text
surface/contract.go
  exports simulator.Observation
  exports simulator.FaultReceipt
  exports simulator.GroundTruthSnapshot

simulator/*
  owns mixed legacy 5GC state, observation and hidden unknown/reconcile path

internal/legacymcp/*
  compatibility residue, not target architecture
```

### Repositories with no direct ca-sandbox Go module dependency in current main go.mod

Reviewed:

```text
connectionagent
ca-runtime
ca-lab
ca-mcp
ca-service-fabric
```

This is only module-level negative evidence, not a claim that every configuration/document string is absent.

## 7. Removal gates derived from this inventory

Before S7 deletes the migrated legacy path, all of the following must be true:

```text
ca-benchmark-engine no longer requires ca-sandbox/simulator for migrated 5GC cases
remote benchmark tests no longer require legacy ca-sandbox/mcp
5GC Observation consumers use C2/C4 owner paths
evaluator uses typed owner Source Facts / C8 closure, not legacy GroundTruthSnapshot
UnknownDisposition / StateMutation / ResponseSuppressed shortcuts have no REQUIRED consumer
Sandbox surface no longer exports migrated 5GC Observation/GroundTruth compatibility as required path
hidden-consumer search is rerun against a complete local multi-repo checkout
```

## 8. Acceptance status

```text
S1-01 COMPONENT  PASS — simulator/s1_characterization_test.go
                   TestS1_01_RegistrationSessionQoSConnectivity (ca-sandbox@a8ef646)
S1-02 COMPONENT  PASS — TestS1_02_ResponseLossShortcuts
S1-03 COMPONENT  PASS — TestS1_03_ReadSemanticsDifferences
S1-04 COMPONENT  PASS — TestS1_04_ResetReferencesNaming
S1-05 CONTRACT   PASS — explicit dependency/path inventory recorded
```

S1 is VERIFIED as of 2026-09-21 (execution record: WORK §36, manifest
`artifacts/acceptance/20260921-s1-legacy-characterization/run-manifest.json`).
The tests record legacy behavior for migration decisions; they do not promote
legacy behavior to a new contract.
