# Mock AMF real release acceptance — Create / Update / Release against the real OpenAMSM SMF

Verdict: **MOCK_AMF_RELEASE_SBI_PASS__REAL_SMF_RELEASE_STATE_BLOCKED**

The Mock AMF completed one real SBI lifecycle through the mandatory SCP against the real
OpenAMSM SMF: Create `201` + Location, Namf `200 N1_N2_TRANSFER_INITIATED`, Update `204` with
the real SMF committing RAN F-TEID `10.10.0.8`/TEID `1001`, an independent read proving the
session `active`, and finally a real `Nsmf_PDUSession_ReleaseSMContext` that the SMF accepted
(`200`) and executed: PFCP Session Deletion `54`/`55` for the exact establishment SEIDs, the
UPF removing the session, PCF policy termination and UDM UECM deregistration.

**However**, the real SMF did **not** release its SM Context: `/pdu-info` still reports
`pdu_state=active` in all 60 one-second samples after the Release and the SMF
`pfcp_sessions_active` gauge stays `1`. This is an OpenAMSM Scheme-C (`agent_step`) release-state
defect, tracked as [env-openamsm#10](https://github.com/odango-chan/env-openamsm/issues/10).
The Mock AMF V1 lifecycle freeze (`MOCK_AMF_V1_LIFECYCLE_ACCEPTED`) is therefore **not claimed**.

This file is the narrative for `run-manifest.json`; the machine-readable evidence is in
`summary.json`, `sbi-trace.json`, `pfcp-trace.json`, `smf-state.json`, `upf-state.json` and
`gate-results.json`.

## 1. Identity of the run

| Item | Value |
| --- | --- |
| Run id | `rel-20261120-01` |
| UE / PDU session | `imsi-999700000000001` / PSI **6**, DNN `internet`, S-NSSAI 1/000001 |
| RAN N3 (scenario) | `10.10.0.8`, TEID **1001**, QFI **1** |
| Mock AMF | `env-5gc-sim@8825187 + this change`, Linux binary `767fcb36…fb39b1`, config `mock-amf.yaml` |
| Real core | `env-openamsm@594dec78` + patches 0001/0002, `open5gs-{smf,upf,scp,pcf,udm,nrf,…}d` |
| NW-Agent | `env-openamsm:upstream/openamsm/tools/nw-agent/server.py` sha256 `b5575dcb…`, `agent_step`, h2c `127.0.0.1:18091` |
| Release plan | `pdu-rel-v4.yaml` sha256 `2cfbbf27…` |
| Host | WSL2 Ubuntu 26.04, kernel 6.18.58.1-microsoft-standard-WSL2 |
| Window | 2026-11-20T08:00:47Z … 2026-11-20T08:01:50Z |

`environment.txt` records every version, binary hash and source hash actually used.

## 2. Topology actually used

```text
Mock AMF 127.0.0.1:18092
   |  Nsmf Create/Update/Release, h2c, TS 29.500 indirect:
   |  User-Agent: AMF-mock-amf
   |  3gpp-Sbi-Target-ApiRoot: http://127.0.0.1:18091
   v
SCP 10.30.20.200:7777          (mandatory first hop, scp_required=true, sbi.mode=indirect)
   v
NW-Agent Scheme C Nsmf facade 127.0.0.1:18091
   |  ESTABLISH / RELEASE plans driven through /nsmf-mas-orchestration/v1/invoke
   v
real OpenAMSM SMF 10.30.20.4:7777
   |  Namf return hop via the Agent relay (namf_peer=agent_relay)
   v
Mock AMF
```

As in D3, the SCP is the first hop of every Nsmf call and forwards only because the peer sends
the two TS 29.500 headers; the Agent is deliberately not an NRF-registered NF, so the
target-apiRoot form is the standard indirect-communication mechanism of `src/scp/sbi-path.c`.

## 3. What was executed, in order

One `mock-amf-linux` process, one scenario, five steps:

```text
create  ->  await-n1n2  ->  update-setup-response  ->  await-control  ->  release
```

`await-control` is a new explicit test-control barrier (documented in design §18.1). The peer
parks after Update `204`; the runner reads independent SMF state and the N4 capture, then posts
`/mock-amf/v1/continue`. The peer ledger proves the ordering:

```text
nsmf.update (204)  <  scenario.await_control  <  scenario.continued  <  nsmf.release
```

So the Release was sent only **after** a read that proved the session was established and
`active`, exactly as the acceptance requires. The barrier is an explicit event, not a sleep.

Observed timings (UTC):

| Step | Time |
| --- | --- |
| Create `201` bound | 08:00:47.911 |
| PFCP Session Establishment Request/Response (frames 8/9) | 08:00:47.899 / .900 |
| Namf N1N2 accepted `200` | 08:00:47.9x |
| PFCP Session Modification Request/Response (frames 10/11) | 08:00:47.943 |
| independent `/pdu-info` read: `pdu_state=active` | 08:00:48 |
| `POST /mock-amf/v1/continue` | 08:00:48 |
| Release `200` at the peer | 08:00:48.45 |
| PFCP Session Deletion Request/Response (frames 12/13) | 08:00:48.457 / .458 |
| UPF `[Removed] Number of UPF-sessions is now 0` | 08:00:48.458 |
| 60 post-release `/pdu-info` samples (still `active`) | 08:00:48 … 08:01:49 |

## 4. Acceptance evidence

### 4.1 MOCK_AMF_CREATE_PASS — PASS

`result.json` step 0, `sbi-trace.json` Create transaction: `201`, Location
`http://10.30.20.4:7777/nsmf-pdusession/v1/sm-contexts/1` (the **real SMF** URI), addressed to
the SCP `http://10.30.20.200:7777/nsmf-pdusession/v1/sm-contexts`. The exact 928-byte
`multipart/related` body is retained (`createRequestHex`,
`sha256:ccdc58db…`), with the generated 8-byte N1 part (`sha256:95d8896d…`).

### 4.2 MOCK_AMF_UPDATE_PASS — PASS

`result.json` step 2, `sbi-trace.json` Update transaction: `204` from
`…/sm-contexts/1/modify` through the SCP; the multipart body carries the APER N2 setup response
`0003e00a0a0008000003e90001` (13 B, `sha256:b3016cf1…`). Independent SMF state at the barrier
(`smf-state-before-release.json`):

```json
{"supi":"imsi-999700000000001",
 "pdu":[{"psi":6,"dnn":"internet","ipv4":"10.45.0.2",
         "qos_flows":[{"qfi":1,"5qi":9}],
         "n3":{"gnb":{"teid":1001,"addr":"[10.10.0.8]:2152"},
               "upf":{"teid":42798,"addr":"[10.30.20.7]:2152","pdr_id":2}},
         "pdu_state":"active"}],
 "ue_activity":"active"}
```

The PFCP Session Modification (frames 10/11) is the real N4 proof that the SMF consumed the
N2 setup response; the RAN TEID/address in the SMF state equals the scenario values.

### 4.3 MOCK_AMF_RELEASE_SBI_PASS — PASS

`result.json` step 4, `sbi-trace.json` Release transaction:

| Property | Value |
| --- | --- |
| Method / URI | `POST http://10.30.20.200:7777/nsmf-pdusession/v1/sm-contexts/1/release` |
| Indirect communication | yes — SCP first hop, `3gpp-Sbi-Target-ApiRoot http://127.0.0.1:18091` |
| Content-Type | `application/json` |
| Body | `{}` (2 B, `sha256:44136fa3…`) |
| Response | `200`, body `{"smContextRef": "1"}` (21 B) |

The request body was reviewed against the pinned TS 29.502 `ReleaseSmContext` contract
(`release` path, `requestBody.required: false`, `SmContextReleaseData` has no required member)
and the actual OpenAMSM implementation: the empty object is a complete, valid representation.
The body is deliberately not used to invent a release cause; the Agent facade's release path
does not interpret it, and the SMF's direct release path is not used in this mode.

### 4.4 REAL_PFCP_DELETION_PASS — PASS

`pfcp-trace.json`, `pfcp.pcap`, `pfcp-frames.tsv`:

```text
frame 8  SMF->UPF  type 50  Session Establishment Request  SMF F-SEID 0x6f0
frame 9  UPF->SMF  type 51  Session Establishment Response UPF F-SEID 0x37b
frame 10 SMF->UPF  type 52  Session Modification Request
frame 11 UPF->SMF  type 53  Session Modification Response
frame 12 SMF->UPF  type 54  Session Deletion Request   SEID 0x37b (UPF-assigned)
frame 13 UPF->SMF  type 55  Session Deletion Response  SEID 0x6f0 (SMF-assigned)
```

The deletion pair correlates with the establishment pair on the same session (no other session
existed in this run), and the deletion happens after the Release, never before it. There is no
second session in the capture, so no other session's deletion can be mistaken for this result.

### 4.5 REAL_UPF_CLEANUP_PASS — PASS

`upf-state.json`, `upf-window.log`, `upf-metrics-after-release.txt`:

```text
08:00:47.899 [Added] Number of UPF-Sessions is now 1
08:00:47.936 UE F-SEID[UP:0x37b CP:0x6f0]
08:00:47.943 gtp_connect() [10.10.0.8]:2152
08:00:48.458 [Removed] Number of UPF-sessions is now 0
fivegs_upffunction_upf_sessionnbr 0
```

The UPF F-SEID matches PFCP frame 9; the N3 endpoint matches the scenario RAN; the session count
returns to 0 and no other UE/session exists in this run.

### 4.6 REAL_OPENAMSM_RELEASE_PASS — **FAIL** (external owner)

What the SMF did release (real evidence):

- the RELEASE plan ran to completion: `r1` DELETE_CHARGING `OK`, `r2` UPN DELETE_UP_SESSION
  `{"released":"1"}`, `r3` SSM SIGNAL_UE_AN `OK` (trigger 6 = AMF release, no N1N2 to the UE),
  `r4` PA DELETE_SM_POLICY `{"terminated":"1"}`, `r5` SC RELEASE_SM_CONTEXT
  `{"lifecycle":"RELEASING","user_plane_ready":"0"}`, `r6` SE EMIT_EVENTS `{"last_event":"1"}`
  (`smf-release-steps.txt`, `mas-trace.jsonl`);
- PFCP Session Deletion `54`/`55` (above);
- UPF session removal (above);
- PCF `npcf-smpolicycontrol` delete and UDM UECM deregistration (SMF log in `smf-window.log`).

What it did **not** release:

```text
smf-state.json            pduStateAfterRelease = active, sessionStillListedAfterRelease = true,
                          pollSamples = 60 (08:00:48Z … 08:01:49Z)
smf-metrics-after-release pfcp_sessions_active 1
smf-window.log            no "[Removed] Number of SMF-Sessions" line
```

So the independent SMF query contradicts the Release that the SMF itself acknowledged. The
source chain explains it (`env-openamsm@594dec78`):

- `src/smf/gsm-sm.c:1545-1565` (`SMF_EVT_N4_MESSAGE` in `smf_gsm_state_operational`): the PFCP
  deletion response takes the `SMF_CATALOG_OP_DELETE_UP_SESSION` branch, completes the MAS
  invoke and `break`s **without** `OGS_FSM_TRAN(s, smf_gsm_state_session_will_release)`.
- `src/smf/mas/sc/session_context.c:562-641` (`commit_release_advance`): sets
  `SMF_SC_STATE_RELEASING` and finishes in `mas_session_context_ack_amf_release()`, which only
  answers the release stream / sets `release_http_done`; nothing calls `smf_oes_finish_release()`
  or `SMF_SESS_CLEAR`.
- The vanilla Nsmf release flow (`smf_nsmf_handle_release_sm_context`) is unavailable in
  `agent_step` (deliberate `403 AGENT_STEP_NSMF_REJECTED`, `src/smf/nsmf-handler.c:1370`).

Classification (explicit, not merged):

| Possible cause | Verdict |
| --- | --- |
| Mock AMF request not per protocol | **No** — method/URI/media type/body/status all conform; the Agent executed the plan |
| OpenAMSM Release implementation defect/limitation | **Yes** — the plan path never transitions the 5GSM FSM / clears the session |
| Environment or PFCP transport problem | **No** — PFCP 54/55 and UPF removal succeeded |
| Real resource cleanup not proven | **Proven for N4/UPF and PCF/UDM; NOT proven for the SMF SM Context** |

Tracked as [env-openamsm#10](https://github.com/odango-chan/env-openamsm/issues/10). No
OpenAMSM source, config or runtime state was patched, and no resource was deleted by hand.

#### 4.6.1 Control — the peer's request and lifetime are not the cause

Three independent checks rule out "the Mock AMF did something wrong":

1. **The request is accepted and fully executed.** The Agent plan ran `r1..r6` with `status: OK`
   and returned `200 {"smContextRef": "1"}`. A malformed or mis-addressed request would fail at
   the SBI/plan layer (`4xx`, `PLAN_REJECTED`, compensation), which did not happen.
2. **The request body cannot influence the SMF.** The Agent's `/release` branch does not use the
   body at all: it selects the fixed RELEASE plan and sets `entry.start_inputs = {"trigger": "6"}`
   (`tools/nw-agent/server.py`, release branch of `_handle_nsmf_facade`). The SMF never receives
   the Nsmf body in this mode, so `{}` vs any other JSON cannot change the MAS op sequence.
3. **The peer's lifetime is not the cause.** A control run
   (`attempts/attempt-8-hold-after-release/`) repeats the identical scenario and keeps the Mock
   AMF alive for 25 s **after** the Release (`expect-no-n1n2`). In that window:
   - the peer received **no** callback (`expect-no-n1n2` PASS, no post-release `namf.*` event);
   - the SMF window contains no request to `127.0.0.1:18092` at all;
   - the SMF still reported `pdu_state=active` in every sample, ~85 s after the Release.

The source chain also shows why no AMF action could reach the clear path in this mode: on the
UECM-deregistration completion, `smf_uecm_oes_release_handoff()` (`src/smf/smf-sm.c:44-70`) sees
the agent `RELEASE_SM_CONTEXT` frame, answers the MAS waiter via `smf_mas_on_southbound()` and
returns `true`; the callers (`smf-sm.c:1270,1280,1328,1370`) then `break` before
`smf_sess_clear_if_may(sess)`. The only other clear hook, `smf_oes_finish_release()`
(`src/smf/oes/runtime.c:1120`, called at `runtime.c:1348` when a local OES workflow completes),
needs an OES release instance, which `agent_step` deliberately does not create (the SMF's own
comment at `smf-sm.c:44-56` says the Orch release "parks a Frame without an OES release workflow
instance").

Falsifiers checked and **not** observed: a 4xx/5xx on the Release, a failed/compensated plan, a
missing PFCP deletion, a missing UPF removal, or a failed SMF→AMF callback.

### 4.7 CREATE_UPDATE_RELEASE_LIFECYCLE_PASS — **FAIL**

The protocol lifecycle is complete and the user-plane resources are cleaned, but the
control-plane SM Context is not released. Per the acceptance rules this item cannot be `PASS`,
so `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` is not claimed.

## 5. Mock AMF changes this round

1. **Release hardening** (`internal/mockamf/runner.go`, `session.go`, `config.go`, `peer.go`):
   - a released `(SUPI, PSI)` is terminal: a duplicate `release` step fails closed with
     `ErrConflict` and never sends a second Release to the SMF;
   - the ledger now retains the exact Release URI, content type, request bytes/digest and the
     SMF response bytes/digest, so the artifact pins the wire exchange instead of describing it;
   - a non-2xx Release records `nsmf.release.rejected` (status + problem cause) and leaves the
     session usable for a deliberate retry; a transport failure/timeout records
     `nsmf.release.failed` and never marks the session released.
2. **Explicit `await-control` barrier** (`internal/mockamf/{session,peer,runner,config}.go`):
   a scenario step that blocks until `POST /mock-amf/v1/continue`. It is the test-controlled
   mechanism that makes the "independent state read happens before the Release" requirement
   deterministic; a stray `continue` when no barrier is armed is rejected with `409`.
3. **Tests**: `internal/mockamf/release_test.go` covers the release wire shape (200 and 204
   success forms), duplicate fail-closed, 500/retry, timeout-not-released, and the barrier
   (explicit continue, stray continue, timeout). `scp_test.go` now also forwards the Release
   through the SCP and asserts path/content type/body/User-Agent. `cmd/mock-amf/process_test.go`
   runs the real process through the full release lifecycle with the barrier.

These are protocol-conformance and reliability fixes; no new AMF/NAS/NGAP capability was added.

## 6. External observations (not patched here)

1. **Startup PFCP-association race** — a Create within ~2 s of stack start fails with
   `No UPFs are PFCP associated that are suited to RR` because the UPF completes the PFCP
   association ~2.5 s after its listeners appear. The runner now waits for the real
   `PFCP associated [10.30.20.4]` line (`n4-association.txt`) before starting the scenario; the
   association exchange is inside the capture (frames 1-7). Environment behaviour, not a product
   defect.
2. **`[OES] plan library … failed to load` at every SMF start** — pre-existing, tracked as
   env-openamsm#9.
3. **`CREATE_CHARGING` / `DELETE_CHARGING` `E_NOT_IMPL` stub** — documented environment
   simplification; the release plan marks it optional and continues.

## 7. Reproduction

```bash
# 1. WSL at env-openamsm 594dec78 (+ patches 0001/0002), baseline profile
# 2. build the Linux peer from this repository (Windows checkout works):
cd /mnt/c/Users/z00587616/Documents/ConnectionAgent/ca-5gc-sim
GOWORK=off GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -o /home/z00587616/release-run/bin/mock-amf-linux ./cmd/mock-amf

# 3. run the whole operator procedure (baseline restore, Scheme C patch, stack,
#    PFCP capture, NW-Agent, scenario with barrier, independent reads, restore):
MOCK_AMF_BIN=/home/z00587616/release-run/bin/mock-amf-linux \
OPENAMSM_ORCH_TOKEN=<lab-orch-token> \
  bash artifacts/acceptance/20261120-mock-amf-release-lifecycle/run-lifecycle.sh \
  /home/z00587616/release-run/attempt-N
```

`run-lifecycle.sh` never modifies OpenAMSM source and never deletes resources; it only patches
the rendered `smf.yaml` `mas:` block (Scheme C + trace) and restores the baseline afterwards.
The lab orchestration token is redacted in every packaged artifact.

## 8. Non-claims

- No `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` freeze (blocked by env-openamsm#10).
- No D4 CA Agent parity / `FULL_INTERFACE_PARITY_PASS`; D4 remains gated by
  `ca-agent-demo#220/#215/#216` and the original-N1 Owner binding (`ca-client-tools#18`).
- No real gNB/UE, NAS security, NGAP/SCTP or user-plane probe; the Mock AMF is an SBI peer.
- No CI PASS; GitHub Actions remains billing-blocked (#73). `LOCAL_ACCEPTANCE_PASS` covers only
  the gates listed in `gate-results.json`.

## 9. Artifact index

| File | Content |
| --- | --- |
| `run-manifest.json` | identity, topology, acceptance matrix, blocker, non-claims |
| `summary.json` | compact PASS/FAIL matrix and freeze decision |
| `sbi-trace.json` | Create/Namf/Update/Release transactions, SCP routing, full peer ledger |
| `pfcp-trace.json` | PFCP 50/51/52/53/54/55 correlation, SEIDs, frame times, verdict |
| `smf-state.json` | independent `/pdu-info` before/after, 60-sample timeline, metrics |
| `upf-state.json` | UPF metrics and session log window |
| `gate-results.json` + `gate-logs/` | every quality gate and its raw log |
| `mock-amf.yaml`, `mock-amf.log`, `result.json`, `mock-amf-stdout.log` | peer config, operator log, scenario result ledger, raw stdout (READY line + result) |
| `run.log`, `run-lifecycle.sh`, `patch-smf-*.py` | the exact operator procedure |
| `pfcp.pcap`, `pfcp-messages.tsv`, `pfcp-frames.tsv`, `pfcp-detail.txt` | N4 capture and decodes |
| `smf-window.log`, `smf-release-steps.txt`, `smf-metrics-after-release.txt` | real SMF window and release plan trace |
| `upf-window.log`, `upf-session-steps.txt`, `upf-metrics-*.txt` | real UPF window and metrics |
| `mas-trace.jsonl`, `nw-agent.log` | SMF MAS trace and NW-Agent log |
| `smf-config-used.yaml`, `smf-config.diff`, `environment.txt` | exact config and identity of the run |
| `attempts/attempt-8-hold-after-release/` | control run: peer held 25 s after the Release; no SMF callback, no clear — attribution evidence |
| `smf-window.log` | full SMF window of the acceptance run |
