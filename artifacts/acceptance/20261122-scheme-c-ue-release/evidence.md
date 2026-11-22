# Scheme C UE Release (pure MAS) — PASS (2026-11-22)

| Gate | Verdict | Basis |
| --- | --- | --- |
| `SCHEME_C_UE_RELEASE_NETWORK_EFFECT` | **PASS** | real N1 0xd1 → 0xd3/0xd4, N2 REL CMD/RSP, PFCP 54/55 with the established UPF SEID, UPF sessions 0 |
| `SCHEME_C_UE_RELEASE_CONTEXT_CLEANUP` | **PASS** | `/pdu-info` empty, `[Removed] Number of SMF-Sessions is now 0`, no unclaimed late callback, release exactly once |
| `SCHEME_C_UE_RELEASE_PURE_MAS_PARITY` | **PASS** | Agent → formal MAS Operations; no `wf-certified-pdu-rel*`, no `OES.Start(Release)`, no native GSM forward |
| `SCHEME_C_RELAY_FAIL_CLOSED` | **PASS** (regression) | `regression-modify/` relay accept E2E on the same final build |

Owner: `odango-chan/env-openamsm`, branch `feat/owner-qos-delta` (PR #21),
head `9731475` (parents `8afea2e` → `008a75f`), patches
`0011-ue-release-pure-mas.patch`, `0012-nw-agent-scheme-c-release.patch`,
`0013-ue-release-pfcp-timeout.patch`. Build patch identity
`98f3e6fc1c1d2773044383eabfe893666089e9b05cf9220bff1270b2f181e095`
(upstream tree `7dfe5a3d…`, patches `0001,0006-0013`), `./bin/env-openamsm
build` PASS. `./tests/run_unit_tests.sh` → 107 tests OK (`unit-tests.log`).

## Topology

Mock AMF (real N1) → mandatory SCP `127.0.2.200:7777` (TS 29.500 indirect,
`3gpp-Sbi-Target-ApiRoot`) → NW-Agent Scheme C facade `127.0.0.1:18091` →
real OpenAMSM SMF `127.0.2.4:7777` / UPF `127.0.2.7:8805` / UDM / PCF.
Isolated `ac` profile (127.0.2.0/24); shared 11-NF and D5 environments are
untouched.

## Normal run — real message sequence (`normal/`)

Run `c-release-20261122-03`:

1. `21:35:54.262` NW-Agent → `SSM.SIGNAL_UE_AN parse_n1=1` (`2e0601d1`):
   `release_intent=ue_requested`, PSI 6, PTI 1, cause 0.
2. NW-Agent → `SSM.SIGNAL_UE_AN release=1 mode=build trigger=2`: Owner builds
   `N1 2e0601d324` (Release Command 0xd3, PSI 6/PTI 1/cause 24) and N2
   `PDU_RES_REL_CMD`; binds release generation 1 + Agent txn
   `txn-…:rel:1`. No Namf transfer and no PFCP at this point.
3. NW-Agent answers the 0xd1 Update with the Owner-built multipart N1/N2
   (HTTP 200); Mock AMF validates PSI/PTI and decodes 0xd3
   (`nsmf.ue_release.command` at 21:35:54.264).
4. `21:35:54.279` `0xd4` → SSM `release_confirm=n1` → `release_ready=0`
   (204, no cleanup).
5. `21:35:54.295` N2 `PDU_RES_REL_RSP` → `release_confirm=n2` →
   `release_ready=1`.
6. Cleanup through formal MAS Operations:
   `PA.DELETE_SM_POLICY` (PCF delete) → `UPN.DELETE_UP_SESSION(trigger=2)` →
   PFCP 54/55 → `SE.EMIT_EVENTS(RELEASED)` →
   `SC.RELEASE_SM_CONTEXT(release=1, finalize=1, trigger=2)`
   (UDM UECM dereg, then Owner context removal).
7. `21:35:54.354` SMF: `Removed Session` +
   `[Removed] Number of SMF-Sessions is now 0`; independent `/pdu-info` empty;
   `fivegs_upffunction_upf_sessionnbr 0`.

PFCP (`normal/pfcp-summary.tsv`): 50/51 establish, 52/53 establish-time tunnel
sync, **54/55 deletion at t=0.155 s** with the UPF SEID allocated at
establishment (`0x105`/`0x14`). No second deletion.

The release command is carried in the UpdateSMContext answer (TS 29.502), so
no Relay/Namf ACK is treated as terminal evidence. The terminal state is the
Owner's `release_ready` + SC finalize + the PFCP/UPF/SMF reads above.

## Negative / ordering run (`negative/`)

One real session, Updates injected through the SCP:

| Case | Result |
| --- | --- |
| `0xd4` before any command | 409 `RELEASE_NOT_PENDING`; no cleanup |
| `0xd1` first | 200 with Owner-built 0xd3 + N2 REL CMD |
| duplicate `0xd1` | 409; no second command, no second PFCP delete |
| N2 `PDU_RES_REL_RSP` before `0xd4` | 204, `release_ready=0`, no cleanup |
| `0xd4` (pair complete) | 204, cleanup once, session removed |
| duplicate N2 `PDU_RES_REL_RSP` | 409; no duplicate cleanup |

`negative/pfcp-summary.tsv`: exactly one 54/55 pair.

## PFCP deletion timeout run (`timeout/`)

One real session, then the real UPF process is killed after establishment and
the release is driven through the SCP:

- `0xd1` build → 200; N2 RSP → 204 (`release_ready=0`).
- `0xd4` (pair complete) → cleanup starts; `PA.DELETE_SM_POLICY` succeeds;
  `UPN.DELETE_UP_SESSION` sends PFCP 54 three times with no response
  (`timeout/pfcp-summary.tsv` frames 5/6/7), then
  `No PFCP session deletion response[2]`.
- The completion request returns **502** with `failedStep=r-upn` — never
  204/success.
- `PFCP deletion unresolved; retain SM context`; pre-teardown snapshot
  (`smf-window-before-stop.log`) has no session removal and `/pdu-info` still
  shows the session; a retry confirmation returns 409 (no unresolved Mutation
  replay).

## Regression

`regression-modify/`: Scheme C UE Modify relay-accept on the same final build —
scenario PASS, `await_namf` → `applied`, no fail-closed events.

## State authority

- **SSM**: original N1 validation, release procedure generation, N1/N2 command
  construction, per-generation N1/N2 completion.
- **UPN**: authoritative N4 session (PFCP deletion, SEID, unresolved-deletion
  guard).
- **PA**: policy association (PCF delete completion).
- **SC**: SM context lifecycle, UDM UECM deregistration and final removal.
- **SE**: release event emission.
- **NW-Agent**: procedure cursor and binding to the original `0xd1` transaction
  only; no NAS/NGAP/PFCP construction.

## Not claimed / still open

- Concurrent UEs/sessions in one run are **NOT_RUN**; isolation is per
  `AssocEntry` + SMF session and duplicate mutations are rejected.
- Network-requested `ReleaseSMContext` context cleanup (env-openamsm#10) is out
  of scope.
- CA Agent/provider/skill E2E and CI are not claimed.
- PRs remain OPEN; nothing merged, tagged or released.
