# Scheme C P3 — PFCP reconcile, restart recovery, targeted concurrency (2026-11-23)

Final convergence for `env-openamsm#21` (owner) and `env-5gc-sim#79` (Mock AMF /
acceptance), continuing `20261122-scheme-c-release-reliability/`.

**Build:** the same final build is used by every run below.

- owner `odango-chan/env-openamsm`, PR #21, branch `feat/owner-qos-delta`,
  base `c4f2fb2`; new patches `0020-upf-session-info`, `0021-pfcp-unknown-reconcile`
  (plus `0001`, `0006`–`0019`).
- **`build_patch_identity`: `93fcace589c40fc589bdcca947ab2a9108220dd96a05bf5e74379a7a88f9212b`**
- upstream import tree: `7dfe5a3db4d4bc920bfaa7b844b80336698f90f6c7086b060b93afa4c8556c8d`
  (`source.tree_sha256` is the *pristine import* digest; the patch identity above
  is the authoritative build identity — see `build-identity.json.note`).
- Mock AMF `5cc130259d23394b734429a9736052a53abea7be3a0961b1f5a3cfd658e6370e`.
- Build verdict `PASS` (`./bin/env-openamsm build`); install tree
  `.runtime/install`; unit binary built from the same staged source.
- No PR was merged, no tag or release created.

Topology (unchanged): Mock AMF (real N1/N2) → mandatory SCP `127.0.2.200:7777`
→ NW-Agent Scheme C facade `127.0.0.1:18091` → real SMF `127.0.2.4:7777` /
UPF `127.0.2.7:8805` / PCF / UDM / UDR on the isolated `ac` profile
(`127.0.2.0/24`, UPF subnet `10.47.0.0/16`). The shared 11-NF and D5 stacks were
not touched. SSM/PA/UPN/SC/SE/Agent responsibilities are unchanged.

## Gate table (all on the build above)

| Gate | Verdict | Evidence |
| --- | --- | --- |
| `UE_ESTABLISH_BASELINE` | **PASS** | every run: `mock-amf.stdout.txt` base `status=PASS` and real `/pdu-info` |
| `SCHEME_C_UE_MODIFY_POSITIVE` | **PASS** | `runs/relay-accept/run-manifest.json` |
| `SCHEME_C_RELAY_FAIL_CLOSED` | **PASS** | `runs/relay-accept`, `runs/relay-reject`, `runs/relay-hang` |
| `SCHEME_C_UE_RELEASE_POSITIVE` | **PASS** | `runs/normal/run-manifest.json` (build 001 → 004, PFCP 54/55, context removed) |
| `SCHEME_C_UE_RELEASE_ORDERING_AND_DUPLICATES` | **PASS** | `runs/negative/checks.json` |
| `SCHEME_C_RELEASE_FINALIZE_FAILURE_INJECTION` | **PASS** | `runs/finalize-failure/checks.json` |
| `SCHEME_C_PFCP_DELETION_TIMEOUT` | **PASS** | `runs/timeout/checks.json` |
| `CONCURRENT_ISOLATION_DIFFERENT_SUPI_SAME_PSI` | **PASS** | `runs/concurrent-a/checks.json` |
| `CONCURRENT_ISOLATION_SAME_SUPI_DIFFERENT_PSI` | **PASS** | `runs/concurrent-b/checks.json` |
| `AGENT_RESTART_AFTER_BUILD` | **PASS** (BLOCKED recovery by design) | `runs/restart-after_build/checks.json` |
| `AGENT_RESTART_BEFORE_CLEANUP` | **PASS** (fail closed) | `runs/restart-before_cleanup/checks.json` |
| `AGENT_RESTART_DURING_PFCP_DELETE` | **PASS** | `runs/restart-during_cleanup_pfcp/checks.json` |
| `AGENT_RESTART_BEFORE_SC_FINALIZE` | **PASS** | `runs/restart-before_sc_finalize/checks.json` |
| `PFCP_UNKNOWN_EXPLICIT_RECONCILE` | **PASS** | `runs/reconcile-deleted/checks.json` |
| `PFCP_UNKNOWN_RECONCILE_CONFIRMED_PRESENT` | **PASS** | `runs/reconcile-present/checks.json` |
| `AGENT_RESTART_EXPLICIT_RECOVERY` | **PASS** | `runs/reconcile-deleted/checks.json` (`agent_restarted=true`, recovery `COMPLETED`) |
| `CONCURRENT_RELEASE_VS_PFCP_TIMEOUT` | **PASS** | `runs/concurrent-release-timeout/checks.json` |
| `SCHEME_A_UE_MODIFY_NATIVE_E2E` | **PASS (reused P2)** | `../20261122-scheme-a-ue-modify-release/`; native OES path unaffected by 0020/0021 (only the reconcile predicate is added and is inert without a reconcile) |
| `SCHEME_A_UE_RELEASE_NATIVE_E2E` | **PASS (reused P2)** | same directory |
| `CA_AGENT_PROVIDER_SKILL_E2E` | **NOT_RUN** (out of scope) | — |
| `NETWORK_REQUESTED_RELEASE_SM_CONTEXT` | **BLOCKED** (`env-openamsm#10`, out of scope) | — |

## P3.1 — PFCP `UNKNOWN` explicit reconcile (`env-openamsm#23`)

New operation: `POST /nsmf-upn-context/v1/reconcile` (Owner-only, query token +
`operator`/`reason`/`reconcileId`). It is **not** a second DELETE:

- binds SUPI, PSI, session generation, original `masStepId`/`masCorrId`/epoch,
  `n4Seid` and the target UPF node id (`ipv4:127.0.2.7`), all captured before the
  Session Deletion was sent;
- accepts `UPF_OBSERVATION` (raw read-only `GET /session-info?page=0&page_size=20`
  from the real UPF, SHA-256 checked by the Owner, ≤300 s old, **complete page
  only**: `pager.next`/`truncated` or a short `pager.count` is
  `400 INCOMPLETE_OBSERVATION`, never "absent") or an explicit
  `OPERATOR_ASSERTED` decision; the two are never conflated;
- outcomes: `CONFIRMED_DELETED` (releases the finalize gate only),
  `CONFIRMED_PRESENT` (keeps every block), `UNRESOLVED` (keeps every block);
- never sends PFCP, never removes a context, never authorizes a retry:
  `mas_upnode_pfcp_del_blocks_retry()` still sees `UNKNOWN`;
- duplicate identical reconcile is a stable replay; a different terminal outcome
  is `409 RECONCILE_CONFLICT`; wrong SUPI/PSI/generation/step/corr/epoch/SEID/UPF
  is `409 BINDING_MISMATCH`; stale observation/digest mismatch is `400`; missing
  operator is `400`; a cross-PSI request is `404`.
- a late/duplicate PFCP deletion response after reconcile is not claimable and
  cannot clear the context (`pfcp-sm.c` guard); UPF restoration skips it.

Real E2E (one session, response dropped for exactly `imsi-999700000000001:6`):

`runs/reconcile-deleted/checks.json`

| Check | Observed |
| --- | --- |
| release cleanup | `504 / UNKNOWN`, `failedStep=r-upn`, `completedSteps=[r-pa]` |
| Owner UPN | `pfcpDeleteState=UNKNOWN`, generation 1, `r-upn`, `txn-…:r-upn`, epoch 1, SEID, `ipv4:127.0.2.7` |
| real UPF observation | target SEID absent (`targetPresentAtUpf=false`) |
| reconcile | `200 CONFIRMED_DELETED`, `finalizeUnblocked=true`, `autoDelete=false`, state still `UNKNOWN` |
| duplicate reconcile | `200`, same `CONFIRMED_DELETED` (no new mutation) |
| wrong generation / SEID | `409 BINDING_MISMATCH` |
| cross-PSI | `404 SESSION_NOT_FOUND` |
| stale observation / bad digest / no operator | `400` |
| PFCP pcap | exactly **1** distinct Session Deletion transaction |
| Agent restart before recovery | yes (new process, no assoc) |
| explicit recovery | `200 COMPLETED` (`r-sc` only), Owner session gone |

`runs/reconcile-present/checks.json` (real session still present at the UPF:
the deletion was sent to a deliberately wrong SEID and its answer was lost):

- `CONFIRMED_PRESENT`, `finalizeUnblocked=false`, `autoDelete=false`;
- recovery refused `409 PFCP_UNRESOLVED`; context retained; exactly 1 PFCP
  Session Deletion transaction.

## P3.2 — NW-Agent restart recovery (`env-openamsm#24`)

- still no second business-state authority: Owner QueryContext is the truth; the
  Agent keeps only bounded transaction association, cursor and tombstones;
- completed/terminal assocs are moved to a bounded tombstone FIFO (512) after
  `ASSOC_TTL_SEC` (600 s); live assocs have a 24 h idle cap; **`release_phase ==
  UNKNOWN` is never swept**; `ASSOC_MAX_ACTIVE` (4096) refuses rather than
  silently dropping an unresolved assoc; PSI reuse over a live assoc is refused;
- a restarted Agent answers release-shaped requests `409 OUTCOME_UNKNOWN`; a
  completed release is answered `409 RELEASE_COMPLETED` from the tombstone;
  `/admin/statez` exposes bounded indexes, per-assoc phase/generation and the
  last tombstones;
- explicit operator recovery `POST /nnwagent-admin/v1/release-recovery`
  (`operator`, `reason`, `confirm=RECOVER`, generation + txn):
  - resumes **only** `r-sc` when the Owner proves N1+N2 complete, generation/txn
    match and PFCP is `ACCEPTED` or `CONFIRMED_DELETED`;
  - refuses with `NEEDS_OWNER_RECONCILE`, `PFCP_UNRESOLVED`,
    `CLEANUP_STATE_AMBIGUOUS`, `PRE_CONFIRMATION_INCOMPLETE`,
    `GENERATION_MISMATCH`, etc.;
  - `after_build`/`before_cleanup` remain **BLOCKED**: the original N1/N2 command
    bytes are lost and are never rebuilt.

The four restart gates above are PASS with the same build. `reconcile-deleted`
proves an Agent restart followed by a safe `COMPLETED` recovery from Owner state.

## P3.3 — last concurrent negative

`runs/concurrent-release-timeout/checks.json`:

- Mock AMF runs the two UEs through `parallel` groups (create, N1/N2, release
  request, N2 response, release complete); the releases are concurrent, not
  sequential;
- SMF test seam `OPENAMSM_TEST_PFCP_DROP_DEL_RESP` drops **only**
  `imsi-999700000000020:6`'s Session Deletion answer; the real PFCP exchange
  still happens;
- Session A completes and clears; Session B enters `UNKNOWN` and retains its own
  context/SEID/generation; A's success does not clear B; B's timeout does not
  block A's finalize;
- exactly **2** distinct PFCP Session Deletion transactions in the pcap;
- B is then reconciled (`CONFIRMED_DELETED`, real UPF observation) and recovered
  explicitly; both sessions are gone at the end.

For `CONFIRMED_PRESENT`, the UPF-side present case uses
`OPENAMSM_TEST_PFCP_DEL_SEID_OVERRIDE` (wrong SEID → `Session Context Not Found`,
answer lost), so the real target session remains and the real observation reports
it present. Both seams are inert unless the exact env var is set and are
documented as lab fault injection, not as mock successes.

## Unit tests

- C focused suites on the final staged source:
  `release-finalize-test`, `pfcp-del-state-test`, `qos-delta-test`, and the new
  `pfcp-reconcile-test` → **PASS** (`unit-tests/c-unit-suites.log`). The rest of
  the legacy suite is not claimed: `pa-sc-err-test`/`release-facade-test` are
  pre-existing red and the runner segfaults there.
- Python: `Ran 107 tests … OK` (`unit-tests/python-unit-tests.log`).

## Known limitations (reported, not masked)

- `after_build` is inherently unrecoverable (command bytes only in the lost HTTP
  response); it stays BLOCKED and is not counted as PASS.
- `before_cleanup` / partial-cleanup states cannot be distinguished without a
  durable step ledger; replaying `r-pa`/`r-upn`/`r-se` is refused.
- `CONFIRMED_PRESENT` and `UNRESOLVED` keep the context; a new destructive
  deletion needs its own explicit authorization and transaction (not added).
- `UPF_OBSERVATION` is attached by the authenticated operator channel and
  digest-bound; the Owner does not itself fetch the UPF endpoint. This is
  recorded as the supported path, distinct from `OPERATOR_ASSERTED`.
- Agent assoc state remains memory-only; Owner idempotency cache is
  process-local.
- Scheme A gates are reused from the P2 evidence set (native OES path); they were
  not re-run on this build. Not claimed as a fresh run.
- Network-requested ReleaseSMContext and CA Agent E2E are out of scope.

## PR state

PRs #21/#79 remain OPEN. Nothing merged, tagged or released.
