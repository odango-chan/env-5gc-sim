# P1-A reconciliation map

References: main activity implementation `858c8881d49e6b47d9d3c87ccf93a264355900b7`; local-topology-v1 `ba6144b619417ca7e059e0f5c48d5893ca6aea78`.

| Semantic behavior | Affected files/contracts | Topology conflict | Reconciliation decision |
|---|---|---|---|
| Exact `PDU_SESSION_ACTIVITY` with `5gc.pdu_session_activity` / `PduSessionActivityFact.v1`; active/video, inactive, exact-session `KNOWN_ABSENT` | `internal/world`, `fixture`, `fact`, C2 schemas and fixtures | Topology had no activity state/producer; C2 owner HTTP remained available | Port independent world map and exact C2 read; leave activity uninferred from session/QoS/UP state; preserve strict source-family/type and scope validation. |
| Per-SUPI/session independence, reset clearing and reseed | `internal/config`, `internal/app`, `internal/world`, process seed fixture | Process config was reshaped to `FiveGCSimProcessConfig.v2`; standalone config/runtime was removed | Add only profile-scoped `sessionActivities` to the existing v2 `seedParameters`; validate against seeded SUPIs/session ID and use canonical `serve` startup/reset seed path. |
| Activity terminal log with exact `pduSessionId` | `internal/httpapi` | Topology already had process/API logging and a distinct PFCP path | Extend the existing C2 terminal log only for this semantic; preserve existing operation/PFCP logging. |
| PDU deletion removes the activity attached to that exact session | `internal/smf/controller.go` | SMF/controller owns new UDP PFCP completion/correlation path | Add activity-map cleanup inside the existing successful deletion commit; no PFCP message, endpoint, timeout, or correlation changes. |
| Strict machine profile and negative fixtures | C2 schemas, fixtures, `schema.lock.json`, contract tests | Topology lock includes v2 process/identity/health schemas and excludes removed standalone schema | Merge activity C2 schema/fixtures into the topology profile and regenerate its lock; retain the topology schema set. |
| Historical path exclusions | CLI/config/runtime composition | Topology removed standalone profile and simulator-local Fabric callback/fallback | Keep those removals; no Fabric/Scheduler fallback or other-repository change. |

PFCP topology and Service Fabric behavior were held constant. The local loopback smoke uses an opaque UDP relay only as the test network path.
