# Simulated UE Identity Anchors

Status: Accepted
Version: v1.0
Date: 2026-09-29
Tracking: #4

## 1. Purpose

Freeze the stable simulated-domain identity anchors that `env-5gc-sim`
owns, and record why user-visible name/alias resolution lives in
`ca-provider-common` instead of this repository.

Issue #4 was originally created under the assumption that `env-5gc-sim`
should own a `name/alias -> IMSI` directory. That assumption is
superseded by the frozen Common Provider contract
(`ca-provider-common/docs/design/subject-identity-provider.md`,
`subject.identity.lookup@v1` + compatibility `ue.identity.lookup@v1`).
The duplicate directory briefly implemented here
(`internal/identity`, `internal/identitymcp`, removed 2026-09-29) was
implementation drift and has been deleted; Git history retains it.

## 2. Ownership: three identity layers

```text
A. User-visible identity
   Alice / Bob / phone-01 / device alias
   owner: ca-provider-common (subject.identity.lookup@v1)

B. Logical subject identity
   subjectRef (e.g. receiver-b / ue-a)
   owner: ca-provider-common mapping; env-5gc-sim carries it as
   opaque correlation on domain state, never mints it

C. 5GC domain execution identity
   SUPI / PDU Session ID / PFCP resource & session identity
   owner: env-5gc-sim (this repository)
```

Correct path:

```text
user-visible identity
        |
        v
ca-provider-common  (Alice -> subjectRef-A -> 5gc.supi-A)
        |
        +---> Runtime -> env-5gc-sim C2/C6 (SUPI-anchored domain behavior)
        +---> Runtime -> ca-provider-5gc  (real 5GC domain behavior)
```

`env-5gc-sim` never answers "who is Alice?". It answers, for a
caller-supplied SUPI-anchored subject:

```text
does this SUPI/session/resource exist in (worldRef, worldGeneration)?
what is its current domain state at worldRevision R?
```

## 3. Stable subject anchor

The stable anchor inside one materialized world generation is the **SUPI
string**, qualified by resource/session keys per object class:

| Domain object | subjectRef shape | Stable key |
|---|---|---|
| `UE_REGISTRATION` | `{kind: UE, supi}` | `supi` |
| `UE_REGISTRATION_CONTEXT` | `{kind: UE, supi}` | `supi` |
| `PDU_SESSION` | `{kind: PDU_SESSION, supi, pduSessionId}` | `(supi, pduSessionId)` |
| `USER_PLANE_CONNECTIVITY` | `{kind: PDU_SESSION, supi, pduSessionId}` | `(supi, pduSessionId)` |
| `PFCP_RESOURCE` | `{kind: PFCP_RESOURCE, supi, pduSessionId, pfcpResourceRef}` | `(supi, pduSessionId, pfcpResourceRef)` |

Machine shapes: `schemas/v1alpha1/fivegc-sim-common.schema.yaml`
(`ueSubjectRef`, `pduSessionSubjectRef`, `pfcpResourceSubjectRef`).
Production state: `internal/world/world.go`
(`RegistrationState`, `SessionKey`/`PDUSessionState`,
`PFCPResourceState`). Invariants are enforced by `ValidateState` and
covered by `internal/world/identity_anchor_test.go` and
`internal/fact/reader_identity_anchor_test.go`.

## 4. Canonical SUPI representation

First-slice rule:

```text
SUPI = opaque non-empty owner-local string (schema: minLength 1)
```

Joint Trial join rule (trusted setup MUST guarantee):

```text
env-5gc-sim seed supi
  == ca-provider-common identities["5gc.supi"]   (exactly 15 decimal digits)
  == ca-benchmarks ExecutionIdentityBinding IMSI for the same subjectRef
```

Rationale: the simulator schema stays permissive (Open5GS SUPI can be
IMSI- or NAI-based; broader vocabulary is future scope), while every
joint Trial seeds the world with the exact 15-digit form the Common
Provider carries. The anchor tests prove a 15-digit SUPI through
registration -> PDU session -> PFCP resource -> reset. No `imsi-`
prefixed display form is accepted on any machine wire.

## 5. Linkage (subjectRef-first, no heuristics)

```text
subjectRef {UE supi}
  -> registration           (map key = supi; identity mismatch rejected)

subjectRef {PDU_SESSION supi, pduSessionId}
  -> PDU session            (map key = (supi, pduSessionId))
  -> PFCP resources         (world.ResourcesFor filters by
                             (supi, pduSessionId), sorted by
                             pfcpResourceRef; never map iteration order)
```

Rules:

- One subject MAY own many PDU sessions; each is distinguished by
  `pduSessionId`. Never assume one-UE-one-session.
- One PDU session MAY own many PFCP resources; `PFCP_RESOURCE FOUND`
  carries `resourceCount >= 1` plus the full sorted `resources[]`.
  Duplicates are surfaced, never silently merged to the first entry.
- PFCP transaction/resource -> PDU session -> SUPI is mechanical via
  stored `(SUPI, PDUSessionID, PFCPResourceRef)` fields
  (`internal/binding/fabric_contract.go`, `internal/pfcp`,
  `internal/smf`, `internal/upf`).
- Forbidden: first matching UE, latest UE, nearest timestamp, map
  iteration order, payload-similarity inference. `correlationRefs`
  are pass-through only.

## 6. World generation / provenance / reset

```text
(worldRef, worldGeneration) = one live world fence (equality only)
worldRevision               = monotonic uint inside one generation
```

- Same `(worldRef, worldGeneration)`: the SUPI anchor is stable;
  revisions advance only on committed domain mutations; reads never
  advance the revision.
- `Reset` requires matching `ExpectedWorldRef` + `ExpectedWorldGeneration`,
  rebuilds state from the trusted seed, and moves to
  `NewWorldGeneration` with revision 0. Old-generation material is
  stale and rejected (`WORLD_GENERATION_MISMATCH`); it is never
  silently rebound.
- SERIAL_ONLY baseline: no concurrent Trial isolation. Between serial
  Trials the trusted setup re-seeds the sim world AND re-provisions /
  resets the Common Provider mapping; each side clears the other's
  residue independently:
  - sim reset clears registrations, sessions, PFCP resources;
  - provider reset clears alias entries (provider-owned).
- `env-5gc-sim` owns `sim world generation / sim state revision`, never
  `identity mapping revision`. There is exactly one mapping-revision
  authority: `ca-provider-common`.

## 7. Fail-closed answers (Issue #4 audit questions)

1. Stable identity within one Environment generation: the SUPI string
   (plus session/resource keys above).
2. After reset: nothing is kept. All registrations, sessions and PFCP
   resources are replaced by the new seed; the generation fence changes
   and revision restarts at 0.
3. Rematerialization proof: old `factRef`/`SourceFactMaterial` carries
   the old `(worldRef, worldGeneration, worldRevision)`; any read or
   operation presenting a stale generation fails closed instead of
   reading current state.
4. `subjectRef <-> SUPI` provisioning: trusted Environment setup seeds
   BOTH sides from frozen Trial inputs (provider mapping + sim seed
   supi). Neither side derives the binding from the other at runtime.
5. PDU/PFCP traceability: stored key fields, see section 5.
6. Ambiguity: C2 has no silent choice. Unknown SUPI/session/resource ->
   authoritative `KNOWN_ABSENT` (still a `SourceFactMaterial`, no fake
   value object). Stale generation -> request error
   `WORLD_GENERATION_MISMATCH`. Unsupported semantic / bad parameters ->
   `UNSUPPORTED_*` / `INVALID_QUERY` / `MALFORMED_REQUEST`, never
   promoted to fact material. Multi-resource multiplicity ->
   `FOUND` with explicit count, never first-pick.

## 8. C2 expression (subjectRef-first; additive semantics)

| `factSemantic` | subject | `FOUND` value | absence |
|---|---|---|---|
| `UE_REGISTRATION` | `{UE, supi}` | RM state summary | unknown UE -> `KNOWN_ABSENT` |
| `UE_REGISTRATION_CONTEXT` | `{UE, supi}` | contextState + consistency | unknown UE -> `KNOWN_ABSENT` |
| `PDU_SESSION` | `{PDU_SESSION, supi, pduSessionId}` | SM lifecycle + DNN/S-NSSAI/UP summary + derived established/QoS view | no session -> `KNOWN_ABSENT` |
| `USER_PLANE_CONNECTIVITY` | `{PDU_SESSION, supi, pduSessionId}` | derived availability | no session -> `KNOWN_ABSENT` |
| `PFCP_RESOURCE` | `{PDU_SESSION, supi, pduSessionId}` | `resourceCount >= 1` + sorted `resourceRef[]` | no resource -> `KNOWN_ABSENT` |

C2 v1 (`FiveGCSimWorld.v1`, `FiveGCSimFactRead.v1`,
`FiveGCSimSourceFact.v1`) already expresses every anchor above, so no
new public API was added for #4. The owner-native Skill prerequisite
read extension (`UE_REGISTRATION_CONTEXT`, `USER_PLANE_CONNECTIVITY`,
extended `PDU_SESSION`) also reuses the same subjectRef-first anchors and
adds no second identity scheme. The former alias directory was a
parallel contract and is deleted, not extended.

## 9. Why no alias directory here (recorded divergence)

| Aspect | ca-provider-common (owner) | removed sim directory (drift) |
|---|---|---|
| Matching | trim + exact case-sensitive | lowercasing normalize (lossy) |
| Vocabulary | `5gc.supi` required, `5gc.imsi` optional-equal, unknown ns rejected | bare `imsi` string, no namespaces |
| Revision | content-coupled transitions + CAS fence | revision-d differs only; same-content churn allowed |
| Provenance | `mappingRevision + sha256 configDigest + entryCount` on every result | revision only |
| Ambiguity | candidates sorted by `(canonicalName, subjectRef)`, 2..16 enforced | sorted by subjectRef only, unbounded |
| Transport | dual-listener split (provider vs control) | single mux mounting both routes |
| Capability | canonical `subject.identity.lookup@v1` + compat projection | second `lookup_ue_identity` authority |

Two alias authorities cannot coexist; the simulator side lost.

## 10. Cross-repo wiring

```text
trusted setup (Lab / Benchmark Engine materializer)
  +--> ca-provider-common control : SeedOrReplace / Reset (full mapping)
  +--> env-5gc-sim seed            : supi + worldGeneration (domain state)

Agent "send to Alice"
  -> ca-mcp -> RuntimeHost admitted capability
  -> ca-provider-common provider : subjectRef-A + 5gc.supi-A + revision
  -> env-5gc-sim C2/C6            : SUPI-A registration/session/PFCP
```

Runtime binding: `ca-runtime#98` (binds the Common Provider, not the
simulator). Lab lifecycle: `ca-lab#4`. Benchmark bindings:
`ca-benchmarks#27`. Cross-repo acceptance: `ca-provider-common#5`.
No new env-5gc-sim surface is required by any of them.

## 11. Non-goals restated

No `name -> IMSI` directory, no fuzzy matching, no Benchmark
`expectedImsi`/verdict in production state, no Runtime
ProviderBinding, no Lab orchestration, no real-5GC integration, no
concurrent Trial isolation, no new transport/auth framework.

## 12. Ten questions (doc self-check)

1. Alice -> IMSI: `ca-provider-common`.
2. subjectRef: `ca-provider-common` mints; `env-5gc-sim` carries as
   opaque correlation.
3. `env-5gc-sim` owns: SUPI/session/resource-anchored simulated 5GC
   domain state.
4. IMSI/SUPI binds a simulated UE by trusted seed equality with the
   provider's `5gc.supi` (15 digits).
5. PDU session traces to subject via `(supi, pduSessionId)` key.
6. PFCP resource traces via `(supi, pduSessionId, pfcpResourceRef)`
   plus `ResourcesFor` session filtering.
7. After reset: all prior registrations, sessions, PFCP resources and
   old-generation materials are gone/stale.
8. Mapping revision (provider content fence) vs sim world generation
   (world incarnation fence): different owners, never copied.
9. Alignment: joint trusted seeding, then each side serves its own
   reads; Runtime joins them per Trial.
10. No generic alias directory here because it would duplicate the
    Common Provider authority with weaker semantics (section 9).
