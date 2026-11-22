# Scheme C UE Release (pure MAS) — PASS (2026-11-22)

Gates covered by this directory:

| Gate | Verdict | Basis |
| --- | --- | --- |
| `SCHEME_C_UE_RELEASE_NETWORK_EFFECT` | **PASS** | real N1 0xd1 → 0xd3/0xd4, N2 REL CMD/RSP, PFCP 54/55 with the established UPF SEID, UPF sessions 0 |
| `SCHEME_C_UE_RELEASE_CONTEXT_CLEANUP` | **PASS** | `/pdu-info` empty, `[Removed] Number of SMF-Sessions is now 0`, no unclaimed late callback, release only once |
| `SCHEME_C_UE_RELEASE_PURE_MAS_PARITY` | **PASS** | the release is Agent → formal MAS Operations; no `wf-certified-pdu-rel*` plan, no `OES.Start(Release)`, no native GSM forward |
| `SCHEME_C_RELAY_FAIL_CLOSED` | **PASS** (regression) | `regression-modify/` re-ran the relay accept E2E on the same build |

Owner: `odango-chan/env-openamsm`, branch `feat/owner-qos-delta` (PR #21),
commit `8afea2e` (parent `008a75f`), patches `0011-ue-release-pure-mas.patch`
+ `0012-nw-agent-scheme-c-release.patch`, build patch identity
`5bad4587f7595fbe71643e3409527c130018017380da48147586d8f05238d695`.
Consumer harness: `harness/run_scheme_c_release.py` (normal) and
`harness/run_scheme_c_release_negative.py` (ordering/duplicates).

## Topology

Mock AMF (real N1) → mandatory SCP `127.0.2.200:7777` (TS 29.500 indirect,
`3gpp-Sbi-Target-ApiRoot`) → NW-Agent Scheme C facade `127.0.0.1:18091` →
real OpenAMSM SMF `127.0.2.4:7777` / UPF `127.0.2.7:8805` / UDM / PCF.
Isolated `ac` profile (127.0.2.0/24); the shared 11-NF and D5 environments are
untouched.

## Normal run — real message sequence

Run `c-release-20261122-02` (`normal/`):

1. `21:19:24.385` NW-Agent → `SSM.SIGNAL_UE_AN parse_n1=1` (`2e0601d1`):
   `release_intent=ue_requested`, PSI 6, PTI 1.
2. NW-Agent → `SSM.SIGNAL_UE_AN release=1 mode=build trigger=2`:
   Owner builds `N1 2e0601d324` (Release Command 0xd3, PSI 6/PTI 1/cause 24)
   and N2 `PDU_RES_REL_CMD`; returns them to the Agent. No Namf transfer,
   no PFCP at this point.
3. NW-Agent answers the 0xd1 Update with multipart N1+N2 (HTTP 200); Mock AMF
   validates PSI/PTI and decodes 0xd3.
4. `21:19:24.401` `0xd4` → SSM `release_confirm=n1` → `release_ready=0`
   (204, no cleanup).
5. `21:19:24.418` N2 `PDU_RES_REL_RSP` → SSM `release_confirm=n2` →
   `release_ready=1`.
6. Cleanup via formal MAS Operations:
   `PA.DELETE_SM_POLICY` (PCF delete) →
   `UPN.DELETE_UP_SESSION(trigger=2)` → PFCP 54/55 (SEID `0x764`/`0x69e`) →
   `SE.EMIT_EVENTS(RELEASED)` →
   `SC.RELEASE_SM_CONTEXT(release=1, finalize=1, trigger=2)`
   (UDM UECM dereg, then Owner context removal).
7. `21:19:24.475` SMF: `Removed Session` and
   `[Removed] Number of SMF-Sessions is now 0`; Mesh read `/pdu-info` empty;
   `fivegs_upffunction_upf_sessionnbr 0`.

PFCP capture (`normal/pfcp-summary.tsv`): 50/51 establish, 52/53 the
establish-time tunnel sync, **54/55 deletion at t=0.156 s** using the UPF-SEID
allocated at establishment. No second deletion.

The Relay/Namf path is deliberately not used for this procedure: TS 29.502
carries the Release Command in the UpdateSMContext answer, so there is no
"Relay ACK" to mistake for the release terminal state. The terminal state is
the Owner's `release_ready` + SC finalize + PFCP/UPF/SMF reads above.

## Negative / ordering run (`negative/`)

One real session, then Updates injected through the SCP:

| Case | Result |
| --- | --- |
| `0xd4` before any command | HTTP 409 `RELEASE_NOT_PENDING`; no cleanup |
| `0xd1` first | HTTP 200 with Owner-built 0xd3 + N2 REL CMD |
| duplicate `0xd1` | HTTP 409; no second command and no PFCP delete |
| N2 `PDU_RES_REL_RSP` before `0xd4` | HTTP 204, `release_ready=0`, no cleanup |
| `0xd4` (pair complete) | HTTP 204, cleanup once, session removed |
| duplicate N2 `PDU_RES_REL_RSP` | HTTP 409; no duplicate cleanup |

PFCP capture contains exactly one 54/55 pair. `/pdu-info` is empty afterwards.
Neither run contains `OnSouthbound discard` or `southbound_timeout`, i.e. no
Release Frame or callback is left unclaimed after the terminal state.

## Regression

`regression-modify/`: Scheme C UE Modify relay-accept run on the same rebuilt
SMF/NW-Agent — scenario PASS, `await_namf` → `applied`, no fail-closed events.

## State authority

- **SSM**: original N1 validation, Release procedure generation, N1/N2
  command construction, per-generation N1/N2 completion.
- **UPN**: the authoritative N4 session (PFCP deletion, SEID).
- **PA**: the policy association (PCF delete completion).
- **SC**: SM context lifecycle, UDM UECM deregistration and final removal.
- **SE**: release event emission.
- **NW-Agent**: only the procedure cursor and the binding to the original
  `0xd1` transaction; it parses no NAS and builds no NGAP/PFCP.

## Not claimed / still open

- PFCP deletion timeout/failure injection and owner restart are **NOT_RUN**
  (the deletion itself is real and correlated).
- Concurrent UEs/sessions were not exercised in this run; transaction
  isolation is per `AssocEntry` + SMF session and duplicates were rejected.
- Network-requested `ReleaseSMContext` context cleanup (env-openamsm#10) is
  out of scope.
- CA Agent/provider/skill E2E and CI are not claimed.
- PRs remain OPEN; nothing merged, tagged or released.
