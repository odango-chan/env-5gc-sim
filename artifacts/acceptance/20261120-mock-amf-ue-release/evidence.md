# Mock AMF — real UE-requested PDU Session Release (TS 23.502 §4.3.4.2)

Verdict: **UE_REQUESTED_RELEASE_LIFECYCLE_PASS**

One Mock AMF run (`ue-rel-20261120-01`) drove the UE-initiated release through the
mandatory SCP → NW-Agent Scheme C → real `env-openamsm@594dec78` SMF and the real
SMF completed it: it sent the N1 Release Command and the N2 PDU Session Resource
Release Command, accepted the UE Release Complete and the RAN N2 Release
Response, deleted the PFCP session (54/55), removed the UPF session, and **removed
the SM context** (`/pdu-info` empty, `[Removed] Number of SMF-Sessions is now 0`,
`pfcp_sessions_active 0`).

This is the second release procedure next to the network-requested
`Nsmf_PDUSession_ReleaseSMContext` (see the sibling evidence directory
`20261120-mock-amf-release-lifecycle/`). The two must not be conflated: the
network-requested path is AMF-initiated and trigger 6; this one is UE-initiated,
uses `UpdateSMContext`, and is trigger 2.

## 1. Identity

| Item | Value |
| --- | --- |
| Run id | `ue-rel-20261120-01` |
| UE / PSI | `imsi-999700000000001` / 6, DNN `internet`, S-NSSAI 1/000001 |
| RAN N3 | `10.10.0.8` / TEID `1001` / QFI 1 |
| Mock AMF | `env-5gc-sim@8825187 + UE-release change`, binary `63abb9a4…` |
| NAS codec | `ca-client-tools@d4a88b0` (5GSM Release codec) |
| Real core | `env-openamsm@594dec78` + patches 0001/0002/0003–0008 |
| Agent | `tools/nw-agent/server.py` sha `b5575dcb…`, patched run copy `f2b03d99…` |
| Window | 2026-11-20T09:23:22Z … 09:23:25Z |

`environment.txt` records every binary/source hash and patch hash.

## 2. Procedure actually executed

```text
UE (mock)  --N1 PDU Session Release Request (5GSM 0xd1)-->  AMF (mock)
   UpdateSMContext  multipart: n1SmMsg=5gnas-sm
        -> SCP 10.30.20.200:7777 -> NW-Agent facade (patched) -> SMF 10.30.20.4:7777
SMF: 5GSM FSM trigger=2 (UE_REQUESTED), local release plan
     wf-certified-pdu-rel-v4 (plan_source=local)
SMF --200 Update answer--> N1 PDU Session Release Command (0xd3)
                            + N2 PDU_RES_REL_CMD (APER)
UE/RAN (mock)
   UpdateSMContext  n2SmInfoType=PDU_RES_REL_RSP + N2 Release Response (0x00)
   UpdateSMContext  n1SmMsg = 5GSM Release Complete (0xd4)
SMF: n1_released && n2_released -> SSM release complete -> r4 PCF delete,
     r5 SC release (UDM UECM dereg), r6 events -> finish_release -> SM context removed
```

The order of the N1 Complete and the N2 Response is independent; this run sent
the N2 response first, then the N1 complete. The peer refuses the wrong order or
a duplicate completion, and refuses a network Release while a UE release is in
progress.

## 3. Acceptance evidence

### 3.1 MOCK_AMF_UE_RELEASE_PASS

Peer ledger (`result.json`, `sbi-trace.json`):

| Action | Wire | Result |
| --- | --- | --- |
| `ue-release-request` | `POST …/sm-contexts/1/modify`, multipart, N1 `2e0601d1` | `200` with N1 `2e0601d3…` and N2 `PDU_RES_REL_CMD` (1 byte) |
| `ue-release-n2-response` | same URI, `n2SmInfoType=PDU_RES_REL_RSP`, N2 `00` | `204` |
| `ue-release-complete` | same URI, N1 `2e0601d4` | `204` |

The answer parsing checks the N1 Release Command's PSI/PTI against the scenario
and rejects a mismatched command (a dedicated negative test covers a wrong PSI).
The NAS bytes are pinned by the ca-client-tools codec tests
(`2e0601d1`, `2e0601d4`) and by the command decoder.

### 3.2 REAL_OPENAMSM_UE_RELEASE_PASS

SMF window / MAS trace:

- `[OES] plan_source=local workflow_id=wf-certified-pdu-rel-v4` — the local plan
  ran with the UE trigger.
- `r1` DELETE_CHARGING, `r2` UPN DELETE_UP_SESSION, `r3` SSM SIGNAL_UE_AN,
  `r4` PA DELETE_SM_POLICY, `r5` SC RELEASE_SM_CONTEXT, `r6` SE EMIT_EVENTS.
- `Removed Session: UE IMSI:[imsi-999700000000001] …`
- `[Removed] Number of SMF-Sessions is now 0` and `[Removed] Number of SMF-UEs is now 0`.
- `pfcp_sessions_active 0`; `/pdu-info` → `{"items":[]}`.
- One warning: `no AMF client for SM Context status notification; skipped`
  (patch 0006; see §5).

### 3.3 REAL_PFCP_DELETION_PASS

`pfcp-trace.json` / `pfcp.pcap` (frames 12/13):

```text
12 SMF->UPF type 54 Session Deletion Request  SEID 0xbe2 (UPF-assigned)
13 UPF->SMF type 55 Session Deletion Response SEID 0xe40 (SMF-assigned)
```

The SEIDs match the establishment pair (frames 8/9: SMF `0xe40`, UPF `0xbe2`); the
deletion follows the establishment and there is no other session in the capture.

### 3.4 REAL_UPF_CLEANUP_PASS

`upf-state.json`: `[Added] Number of UPF-Sessions is now 1` at establishment,
`[Removed] Number of UPF-sessions is now 0` after the release;
`fivegs_upffunction_upf_sessionnbr 0`.

### 3.5 Pre-release independent state

The `await-control` barrier read `/pdu-info` after Update `204` and before the
release: `pdu_state=active`, `n3.gnb teid 1001 @ 10.10.0.8:2152`. The peer ledger
orders `nsmf.update < scenario.await_control < scenario.continued <
nsmf.ue_release.command`.

## 4. Mock AMF / codec changes

- `internal/mockamf/ue_release.go`: the three scenario actions above; parsing and
  validation of the SMF's Update answer (N1 Release Command PSI/PTI, N2
  `PDU_RES_REL_CMD` part); ledger events `nsmf.ue_release.{command,complete,n2_response}`.
- `internal/mockamf/session.go`: `RELEASE_COMMAND_RECEIVED`, `N1_RELEASE_COMPLETE_SENT`,
  `N2_RELEASE_SENT` states; `ReleaseMode=ue_requested`; command/complete/N2 status
  and digests on the session projection.
- `internal/mockamf/n2transfer/release.go`: `EncodeReleaseResponseTransfer` — the
  empty `PDUSessionResourceReleaseResponseTransfer` is the APER preamble octet
  `0x00` (TS 38.413; the SMF does not decode the payload for `PDU_RES_REL_RSP`).
- `ca-client-tools/protocol/nas5gsm/release.go`: Release Request/Complete encoders
  and Release Command decoder, with the message types pinned to
  `lib/nas/5gs/message.h` (209/211/212) and negative tests.
- Tests: `ue_release_test.go` covers the happy path, order independence, requires
  established, duplicate completion, command correlation, and network-release
  refusal; the N2 encoder has a golden test.

## 5. OpenAMSM patch set (delivered as patches, source not committed)

The real run exposed four Scheme-C gaps in the environment; each is a patch file
in `openamsm-patches/` with a README:

| Patch | Gap observed | Fix |
| --- | --- | --- |
| 0003 | `agent_step` rejected the UE-release `UpdateSMContext` as business MODIFY (403) | allow N1 0xd1/0xd4 and N2 `PDU_RES_REL_RSP` through the procedure-completion path |
| 0004 | the release plan declared `from_start: trigger` with empty `start_inputs` (F5) and the local OES had no trigger | declare `start_inputs.trigger`; seed it from the intent's delete trigger |
| 0005 | the NW-Agent facade ran the MODIFY plan for these updates | forward UE-release `UpdateSMContext` to the SMF |
| 0006 | the SMF aborted (`Assertion client failed`) in `smf_sbi_send_sm_context_status_notify` (no AMF client in Scheme C) | skip the notification with a warning |
| 0007 | the release plan parked forever on the `async_ok` r6 step, so `finish_release` was never reached | honour `async_ok` |
| 0008 | `finish_release` called `SMF_SESS_CLEAR` while the OES still owned the release; the clear was skipped (`reason=oes_owns_release`) | release the OES instance first, then clear |

The patches were applied to a disposable `build/openamsm-source`; the OpenAMSM
source tree was not committed. `environment.txt` records the exact patch hashes
and rebuilt binary hashes. Delivery: `env-openamsm#12` adds the six patch files
and the README (tracked by `env-openamsm#11`); the 5GSM codec is
`ca-client-tools#22`; this repository's change is PR #76.

## 6. Environment observations

- `env-openamsm stop` can report "no managed processes" while this environment's
  NFs still hold `10.30.20.7:8805`; the runner now stops this environment's NFs
  before starting a fresh stack (attempt 1 failed on the stale UPF).
- `[6] OES.Start adapt failed` after establishment remains the pre-existing
  `env-openamsm#9`.
- Outbound SM Context status notification is not delivered in Scheme C (no AMF
  client); the inbound receiver remains component-tested (AMF-14).

## 7. Reproduction

Use `run-ue-release.sh` in this directory with the six patches applied to a
disposable OpenAMSM build and the Agent run copy from patch 0005; set the SMF
`mas.plan_library_dir` to the staged `build/openamsm-source/tools/nw-agent/plans`
(the runner does this). The script stops this environment's NFs, applies the
Scheme C config/trace patch, starts the stack, captures N4, runs the Mock AMF
scenario with the barrier, polls `/pdu-info`, and restores the baseline stack.

## 8. Non-claims

No real gNB/UE, NAS security, NGAP/SCTP or user-plane probe; the peer models the
AMF plus the narrow UE/RAN release responses. No outbound status notification.
No CI PASS (`#73`); local gates only. The network-requested `ReleaseSMContext`
SMF-state limitation (`env-openamsm#10`) is unchanged by this run.

## 9. Artifact index

| File | Content |
| --- | --- |
| `run-manifest.json`, `summary.json` | identity, acceptance matrix, patch set, non-claims |
| `sbi-trace.json` | every SBI transaction, SCP routing, full peer ledger |
| `pfcp-trace.json`, `pfcp.pcap`, `pfcp-messages.tsv`, `pfcp-frames.tsv`, `pfcp-detail.txt` | N4 capture and correlation |
| `smf-state.json`, `smf-state-before-release.json`, `smf-state-after-release.json`, `smf-state-timeline.tsv` | independent SMF state |
| `upf-state.json`, `upf-window.log`, `upf-metrics-*.txt` | independent UPF state |
| `smf-window.log`, `smf-release-steps.txt`, `smf-metrics-after-release.txt` | real SMF release window |
| `mas-trace.jsonl`, `nw-agent.log` | MAS plan trace and Agent log |
| `mock-amf.yaml`, `result.json`, `mock-amf-stdout.log`, `mock-amf.log` | peer config, ledger, stdout |
| `run-ue-release.sh`, `run.log`, `patch-smf-*.py` | operator procedure |
| `openamsm-patches/` | the six OpenAMSM patches and the apply/run README |
| `environment.txt` | exact versions, binary and patch hashes |
| `gate-results.json`, `gate-logs/` | local quality gates |
