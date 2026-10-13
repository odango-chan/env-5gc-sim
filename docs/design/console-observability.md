# Console Observability

Status: Accepted
Version: v0.1
Date: 2026-10-09

## 1. Purpose and boundary

This design defines the stable human-readable console event format for `serve`
and `serve-standalone`. It does not change C2/C6 semantics, process ownership,
SUPI identity, or the Service Fabric Network Observation contract.

```text
SUPI remains the authoritative UE identity.
Display aliases are optional metadata resolved only for presentation.
Simulator PFCP rows describe actual message dispatch by the local NF endpoint;
they are not Service Fabric delivery receipts or Network Observations.
Owner-state operations do not imply NAS, N11, N2, N3, or N4 traffic.
```

## 2. Line format

Every event is one line with fields in this order:

```text
HH:mm:ss.SSS subject layer direction event-or-message compact-key=value...
```

The subject immediately follows the timestamp. The first version uses `API`,
`OP`, `N4`, and `SIM` layers. Directions are `<-`, `->`, `!`, and `✓`.

Subjects render an explicit resolver alias when one is available; otherwise
they render SUPI. A multi-UE subject preserves the explicit participant order
from the operation request. Transfer/group subjects use their explicit owner
reference. System lifecycle events use `SYSTEM`. No alias is inferred from a
seed or array position.

## 3. Event policy

INFO records semantic `POST /v1/operations` ingress and terminal result,
`POST /internal/v1/world/reset`, actual PFCP endpoint dispatch, important
binding/process lifecycle changes, and operation rejects. Read-only identity,
health, world, and fact-read requests are DEBUG-only.

Operation rows include only selected request values (`pdu`, `dnn`, `sst`,
`sd`, `5qi`, `transfer`, and `group`), terminal `result`, `reason`, and the
world revision transition. Full request/result objects and extended
correlation refs are not emitted at INFO. PFCP rows retain UE subject,
transaction ref, session id, PFCP resource ref, direction/route, and response
acceptance/reason where present.

One logical PFCP message is logged once at the endpoint's send call. A request
uses `->`; its response uses `<-`. Receive handlers do not log a second copy.
The row records that the simulator submitted the message to its configured
fabric; it does not claim that Service Fabric delivered or observed it.

An operation implemented only as owner-state mutation emits an `OP` row with
`execution=OWNER_STATE`. It must not imply protocol traffic that the simulator
does not implement.

## 4. Levels and process startup

`--log-level info` is the default; `--log-level debug` enables read-call
diagnostics. Both process profiles use the same formatter. Integrated binding
retry emits its first unavailable transition once, stays quiet while retrying,
and emits one READY row when bindings establish. Standalone emits READY after
its local scheduler and fabric are ready. Neither process profile falls back
to the other.

## 5. Implementation and evidence

The formatter/event model is in `internal/observability`. HTTP semantic
ingress/terminal events are emitted by `internal/httpapi`; owner-state
operation events by `internal/operation`; PFCP send rows by the SMF/UPF
message-dispatch seams; process rows by `cmd/env-5gc-sim` and reset handling by
`internal/app`.
