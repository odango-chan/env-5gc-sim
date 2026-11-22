# Scheme C UE Modify/Release — final correctness convergence (2026-11-22)

Pre-merge reliability convergence for `env-openamsm#21` (owner) and
`env-5gc-sim#79` (Mock AMF / acceptance). Everything below was executed on the
**same final build**. No PR was merged, no tag or release was created.

| Gate | Verdict | Evidence |
| --- | --- | --- |
| `SCHEME_C_UE_MODIFY_POSITIVE` | **PASS** | `runs/relay-accept/` (real Modify, GBR 200/400, MBR 500/1000, PFCP 52/53) |
| `SCHEME_C_RELAY_FAIL_CLOSED` | **PASS** | `runs/relay-accept`, `runs/relay-reject`, `runs/relay-hang` |
| `SCHEME_C_UE_RELEASE_POSITIVE` | **PASS** | `runs/normal/` (0xd1→0xd3, N2 REL CMD/RSP, PFCP 54/55, context removed) |
| `SCHEME_C_UE_RELEASE_ORDERING_AND_DUPLICATES` | **PASS** | `runs/negative/` (early 0xd4, duplicate 0xd1, N2-first, duplicate N2) |
| `SCHEME_C_PFCP_DELETION_TIMEOUT` | **PASS** | `runs/timeout/` (UPF killed, 502/UNKNOWN, context retained, retry 409) |
| `SCHEME_C_RELEASE_FINALIZE_FAILURE_INJECTION` | **PASS** | `runs/finalize-failure/` (real UDM UECM failure at `r-sc`) |
| `CONCURRENT_ISOLATION_DIFFERENT_SUPI_SAME_PSI` | **PASS** | `runs/concurrent-a/` (SUPI 001 release ∥ SUPI 020 modify, PSI 6) |
| `CONCURRENT_ISOLATION_SAME_SUPI_DIFFERENT_PSI` | **PASS** | `runs/concurrent-b/` (PSI 6 release ∥ PSI 7 modify, SUPI 001) |
| `AGENT_RESTART_AFTER_BUILD` | **PASS** | `runs/restart-after_build/` |
| `AGENT_RESTART_BEFORE_CLEANUP` | **PASS** | `runs/restart-before_cleanup/` |
| `AGENT_RESTART_DURING_PFCP_DELETE` | **PASS** | `runs/restart-during_cleanup_pfcp/` |
| `AGENT_RESTART_BEFORE_SC_FINALIZE` | **PASS** | `runs/restart-before_sc_finalize/` |
| `CONCURRENT_RELEASE_VS_PFCP_TIMEOUT` | **NOT_RUN** | single-UPF lab: the fault kills every session (limitation) |
| `PFCP_UNKNOWN_EXPLICIT_RECONCILE` | **BLOCKED** | explicit state/observation exist; no reconcile operation |
| `AGENT_RESTART_EXPLICIT_RECONCILE` | **BLOCKED** | fail-closed only; no resume/reconcile surface |
| `NETWORK_REQUESTED_RELEASE_SM_CONTEXT` | **BLOCKED** | `env-openamsm#10`, outside this goal |
| `CA_AGENT_PROVIDER_SKILL_E2E` | **NOT_RUN** | outside this goal |

`Accepted != implemented != PASS != VERIFIED`: each PASS above is tied to the
run directory and its `checks.json` / `run-manifest.json` + pcap + MAS trace.

## Build identity

- owner `odango-chan/env-openamsm`, PR #21, branch `feat/owner-qos-delta`,
  base commit `efb5d17`; new owner patches `0015`–`0019` (see `patches/`).
- `source.tree_sha256`: `7dfe5a3db4d4bc920bfaa7b844b80336698f90f6c7086b060b93afa4c8556c8d`
- **`build_patch_identity`: `d17699bf3fe8198076bafb8c1c491b85b8e7e8dd00176e0912465fd93207502e`**
  (patches `0001`, `0006`–`0019`), `./bin/env-openamsm build` → PASS,
  install tree `.runtime/install`.
- Mock AMF (`env-5gc-sim#79`): sha256 in `mock-amf.sha256`; adds true
  `parallel` scenario groups (goroutines + WaitGroup, race-tested).

Patch chain was re-applied from the pinned upstream tree and byte-compared to
the built source (`CHAIN_MATCHES_TREE`), so the identity above is the actual
code under test.

## Topology (unchanged MAS architecture)

Mock AMF (real N1/N2) → mandatory SCP `127.0.2.200:7777`
(`3gpp-Sbi-Target-ApiRoot`) → NW-Agent Scheme C facade `127.0.0.1:18091` →
real OpenAMSM SMF `127.0.2.4:7777` / UPF `127.0.2.7:8805` / UDM / PCF / UDR.
Isolated `ac` profile (`127.0.2.0/24`). SSM keeps N1/N2 and signalling,
PA policy, UPN PFCP/UPF, SC session lifecycle, SE events, Agent orchestration.
No native GSM/OES release path was reintroduced and no Host-side 5GC logic was
added.

## P2.1 — RELEASE finalize must be success-only (patch `0015`, supersedes `0014`)

Finding: `0014` used `status != OK && error_code != OK`, so a mixed pair
(`STATUS_ERROR` + `SMF_MAS_OK`, or `STATUS_OK` + an error code) still cleared
the SMF context. The two fields are written by different layers and must both
be the success value.

Implementation:

- `smf_mas_response_is_success()` / `smf_mas_response_error()` — the only
  success predicate; an inconsistent pair maps to `E_MAS`, never HTTP 200.
- `smf_mas_release_finalize_allowed()` — finalize needs a success response.
- `mas_upnode_release_finalize_allowed()` — additionally requires that no PFCP
  deletion is in flight/unknown (see P2.2). This is the decisive guard against
  “signalling success hides an unconfirmed user-plane deletion”.
- `mas_orchestration_try_complete()` uses the AND semantics for the response
  branch, the finalize decision and the direct-invoke tail; it logs
  `release finalize fails closed [status.. error..]` and keeps the session.
- Ordering: response bytes are sent → MAS Frame destroyed → `SMF_SESS_CLEAR`
  last; `smf_mas_frame_destroy()` only deactivates/clears the frame, the bundle
  stays valid until the session is freed, so there is no use-after-free.

Unit evidence (`unit-tests/c-unit-suites.log`): `release-finalize-test` covers
both-success, status-fail/error-ok, status-ok/error-fail, both-fail, WAIT,
internal E_PENDING, finalize-not-requested, UDM-UECM-failure and duplicate
finalize, and NULL. `pfcp-del-state-test` adds the PFCP-gate matrix.
`qos-delta-test` adds the transaction-correlation matrix. Result: **PASS**.

Real injection (`runs/finalize-failure/`, `checks.json`):

- the UDM process is killed after N1 Release Complete and before the completing
  N2 Release Response; the real cleanup chain runs
  `r-pa → r-upn → r-se → r-sc`.
- MAS trace shows `RELEASE_SM_CONTEXT → DEREGISTER_UECM` for the exact step
  `r-sc`, `nf_kind=UDM_UECM`, result `8` (`E_MAS`) — the failure is the real
  UDM UECM deregistration.
- Owner response: `502 / E_SOUTHBOUND`, `failedStep=r-sc`. The Agent classifies
  a failed destructive tail as **OUTCOME_UNKNOWN** (`504`,
  `completedSteps=[r-pa,r-upn,r-se]`): it cannot distinguish a definite SC
  rejection from a possibly-applied mutation, so it never reports success.
- `/pdu-info` still lists SUPI 001 / PSI 6, no
  `Number of SMF-Sessions is now 0`; the retry is `409 OUTCOME_UNKNOWN`; after
  UDM recovery nothing is auto-replayed. Exactly one PFCP deletion sequence
  (54/55 seq 5) — no repeated user-plane mutation.

## P2.2 — PFCP deletion outcome (patch `0017`)

Audit findings and fixes (all in the built tree):

1. **`pfcp_del_complete()` cleared the guard on a rejection** → a later
   `DELETE_UP_SESSION` could send a second deletion. Now
   `mas_upnode_pfcp_del_complete(sess, accepted)` records
   `ACCEPTED`/`REJECTED`; only `ACCEPTED`/`REJECTED` leave the in-flight block.
2. **Unknown vs rejected was indistinguishable** (one bool + a log line). New
   explicit `pfcp_del_state` = `NONE|IN_FLIGHT|ACCEPTED|REJECTED|UNKNOWN`;
   a timeout becomes `UNKNOWN` and is never retried as a normal operation.
3. **A late/stray deletion response could clear the session** through the
   legacy GSM paths. `pfcp-sm` now refuses `ogs_fsm_dispatch` and both GSM
   teardown entries refuse to clear while a deletion is pending.
4. **`RELEASE_SM_CONTEXT(finalize=1)` could clear during an unknown PFCP
   deletion** — now blocked by `mas_upnode_release_finalize_allowed()`.
5. **A duplicate `DELETE_UP_SESSION` destroyed the first Frame** before
   checking the guard, orphaning its Orch waiter. The guard now runs first and
   keeps the original Frame.
6. **UPF restoration re-established unresolved sessions.** `pfcp_restoration`
   skips sessions whose deletion is in flight/unknown.
7. **Observability:** `UPN QueryContext` exposes
   `pfcpDeleteState` (`NONE|IN_FLIGHT|ACCEPTED|REJECTED|UNKNOWN`) and
   `pfcpDeleteOutstanding`; the timeout with an attached stream still fails the
   parked Frame (no permanent hang).

Real timeout (`runs/timeout/`): UPF killed; 3 PFCP retransmissions of the same
sequence, no response; the completion request fails (502/UNKNOWN), the SMF
context is retained, a retry is 409 and does not re-send the deletion.

**Gap:** there is no explicit reconcile operation to resolve `UNKNOWN` after
UPF recovery. The state is explicit and observable, retries are refused, and
restoration is skipped, but an operator cannot mark the outcome resolved
without restarting the process. Reported as BLOCKED, not PASS.

## P2.3 — exact relay/transaction correlation (patch `0016`)

- A parked QoS delta is now bound to **all** of: the original MAS Invocation
  (Frame `epoch` + `corr_id`), the **SBI transaction id** of the exact
  `N1N2MessageTransfer`, the expected `param_state`, and the session. The xact
  id is captured by `smf_namf_comm_send_n1_n2_message_transfer(..., &xact_id)`,
  stored in SSM, bound by `mas_upnode_qos_delta_await_namf()`, and consumed once
  from `sess->mas_namf_xact_id` in the response path.
- A response for a different SBI transaction is ignored (`E_WAIT`, the delta
  keeps waiting); a matching transaction with a wrong generation/frame or
  wrong `param_state` fails closed. The client-wait timer only fails the delta
  when it owns the exact transaction.
- `agent_relay` explicitly selected with an **empty or invalid URL** now fails
  closed (`ogs_sbi_xact_remove`, no NRF discovery), and a failed direct send
  does the same.
- `apply_transfer_side_effects()` runs **after** ownership/claim is decided,
  so a foreign/late response can no longer stash a stream or trigger a
  retransfer for this procedure. Late/duplicate responses return before any
  side effect.

Unit evidence: `qos-delta-test` — handoff required, frame+xact required,
foreign xact ignored, generation mismatch fails closed, reject fails closed,
accept completes once, duplicate response/timer ignored, unrelated timeout
ignored, owner timeout fails once. **PASS**.

Real E2E: `relay-accept` (applied + QoS 200/400/500/1000), `relay-reject`
(`N1_MSG_NOT_TRANSFERRED` → 502, no success), `relay-hang` (SBI timeout →
`N1N2 transfer timeout; QoS delta fails closed`, 502, PFCP delta kept as
designed). **PASS**.

## P2.4 — concurrent UE/session isolation (Mock AMF `parallel`)

The Mock AMF gains a real concurrent step group (`action: parallel`, goroutines
+ WaitGroup + derived context, fail-fast join, deterministic sub-step result
order). The two runs use overlapping Create/await/Update phases and then
**simultaneously** run UE Release on one session and UE Modify on the other.

- `runs/concurrent-a`: SUPI `…001`/PSI 6 released while SUPI `…020`/PSI 6
  modified. Mock: 6 parallel groups, all PASS. Final `/pdu-info` has only the
  surviving session; UPF sessions 1; exactly one PFCP delete (54/55) and one
  PFCP modify (52/53); trace has one release cleanup and the modify, no
  `OnSouthbound discard`, no `nf mismatch`, no correlation mismatch.
- `runs/concurrent-b`: same SUPI `…001`, PSI 6 released while PSI 7 modified.
  Same isolation result; the survivor is PSI 7.

Duplicate N1/N2 completions are covered by `runs/negative/` (sequential
duplicate 0xd1 / early 0xd4 / duplicate N2 RSP → 409, single cleanup).

**NOT_RUN:** one normal release while another session hits a PFCP deletion
timeout in the *same* run. The lab fault removes the single UPF process, which
affects every session; a per-session PFCP drop needs a fault proxy that this
environment does not have. The timeout path itself is PASS separately.

## P2.5 — Agent restart interruption

Test seam (documented in `orch_engine.py`): `OPENAMSM_AGENT_TEST_KILL_AT` makes
the Agent exit at an exact release point; it is empty in normal operation.
Four real kill/restart runs on the final build:

| Point | Kill happens | After restart |
| --- | --- | --- |
| `after_build` | N1/N2 command built, HTTP answer not delivered | retry 0xd1 → 409 `OUTCOME_UNKNOWN`, no command built, no PFCP |
| `before_cleanup` | both confirmations accepted, destruction not started | retry N2 → 409 `OUTCOME_UNKNOWN`, no PFCP, context retained |
| `during_cleanup_pfcp` | PFCP delete accepted, SE/SC not done | retry → 409, one PFCP delete seq, UPF 0, context retained |
| `before_sc_finalize` | before `SC.RELEASE_SM_CONTEXT` | retry → 409, one PFCP delete seq, UPF 0, context retained |

Every point: the Agent only answers `OUTCOME_UNKNOWN` (never 200/204, never a
rebuilt N1/N2 command), exactly one `release_command_built` in the trace (no
replay), the Owner keeps the SM context, and the observable facts are
consistent: `SSM.releaseInProgress/releaseCommandBuilt/releaseGeneration…
releaseN1Complete/releaseN2Complete`, `UPN.pfcpDeleteState`,
`SC.lifecycle/releaseCommitPhase`.

New owner observability (patch `0018`): `SSM` exposes the release
generation/phase/completion flags; `PA` exposes `pcfDeleteOutstanding`; `SC`
exposes `releaseCommitPhase`. Together with the P2.2 UPN fields this is the
“observation-only” half of recovery.

New Agent fail-closed semantics (patch `0019`):

- a release-shaped request with a lost in-memory assoc returns
  `409 OUTCOME_UNKNOWN` (`retryable: false`, reconcile hint) instead of a
  misleading 404;
- an interrupted cleanup that ends in 5xx/timeout sets
  `release_phase=UNKNOWN` and returns `504 {outcome: UNKNOWN, completedSteps}`;
  it is never converted into a retryable failure;
- ledger rows are written as `UNKNOWN` before each destructive step, so an
  in-process interruption is visible;
- an `UNKNOWN` phase rejects 0xd1/0xd4/N2 retries permanently.

**Remaining limitations (reported, not hidden):**

- No durable Agent transaction store: the association is memory-only. After a
  restart the Agent cannot resume; it fails closed.
- No explicit reconciler: `(c)`/`(d)`-style interruptions and PFCP `UNKNOWN`
  need an operator action that does not yet exist. The Owner state is readable
  (M2) but there is no supported “finish only SC” or “assert UPF lost”
  operation.
- `after_build` is inherently unrecoverable: the N1/N2 command bytes left the
  Owner only in the lost HTTP response, and the Owner's
  `release_in_progress/command_built` is sticky. A retry is refused; the
  session stays until an explicit operator/native reconcile.
- The Agent never terminates a completed assoc (unbounded memory growth) and
  the Owner idempotency cache is process-local; both are pre-existing and out
  of this goal's safety scope, listed for follow-up.

## Regression (same final build)

| Run | Result |
| --- | --- |
| `runs/normal` | PASS — real N1 0xd1, 0xd3/0xd4, N2 REL CMD/RSP, PFCP 54/55, context removed, `/pdu-info` empty |
| `runs/negative` | PASS — ordering and duplicate negatives, one PFCP delete |
| `runs/timeout` | PASS — UPF killed, no false success, retained context, retry 409 |
| `runs/relay-accept` | PASS — Modify applied, no fail-closed event |
| `runs/relay-reject` | PASS — reject → 502, no applied |
| `runs/relay-hang` | PASS — SBI timeout → 502, delta parked/failed closed |
| Unit (Python) | `unit-tests/python-unit-tests.log`: **107 tests OK** |
| Unit (owner C abts) | `unit-tests/c-unit-suites.log`: `release-finalize-test`, `pfcp-del-state-test`, `qos-delta-test` **PASS**; `release-facade-test` has pre-existing unrelated failures/crash (baseline-confirmed), not claimed |

## Not claimed

- No merge, tag or release; PR #21 and #79 stay open.
- Network-requested `ReleaseSMContext` and its context leftover
  (`env-openamsm#10`) are out of scope.
- CA Agent / provider / skill E2E is NOT_RUN.
- The `ac` fixture was extended with SUPI `…020` (copied full subscription) and
  the `ac` PCF allowlist; shared 11-NF and D5 environments were untouched.
- Absolute paths inside individual `checks.json` files are harness scratch
  paths; the stable locators are the repo-relative files in this directory.

## Reproduction

```bash
# owner build (all patches auto-applied)
cd env-openamsm-qdelta && ./bin/env-openamsm build

# C unit suites (tests target is enabled only for the unit build)
./build/openamsm/tests/smf-oes/smf-oes-catalog release-finalize-test
./build/openamsm/tests/smf-oes/smf-oes-catalog pfcp-del-state-test
./build/openamsm/tests/smf-oes/smf-oes-catalog qos-delta-test

# E2E (isolated ac; ~40 s each)
python3 harness/run_scheme_c_release.py --scenario <scenario-c-release.yaml> ...
python3 harness/run_scheme_c_release_negative.py ...
python3 harness/run_scheme_c_release_pfcp_timeout.py --scenario scenario-c-release-setup.yaml ...
python3 harness/run_scheme_c_release_finalize_failure.py --scenario scenario-c-release-setup.yaml ...
python3 harness/run_agent_restart.py --point <after_build|before_cleanup|during_cleanup_pfcp|before_sc_finalize> ...
python3 harness/run_concurrent_isolation.py --scenario scenario-c-concurrent-*.yaml ...
python3 harness/relay/run_scheme_c.py --mode <accept|reject|hang> ...
```
