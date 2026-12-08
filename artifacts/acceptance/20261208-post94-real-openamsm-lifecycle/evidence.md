# Stage M1 post-#94 real OpenAMSM lifecycle — Create → QoS Modify → Release

Run `m1-post94-20261208-01`, recorded 2026-12-08T02:31Z on WSL2 (Ubuntu 26.04,
Linux 6.18.58.1-microsoft-standard-WSL2 x86_64).

**Verdict: `M1_POST94_CREATE_QOS_MODIFY_RELEASE_PASS`.**

This is the first real-OpenAMSM lifecycle re-verification performed **after**
env-5gc-sim PR #94 merged the unified Free5GC-backed lifecycle Codec into the
Mock AMF. It supersedes nothing: the pre-#94 D3/D5 evidence remains historical,
and the network-requested `ReleaseSMContext` path remains `NOT_RUN`
(`env-openamsm#10`).

It is **not** a Host E2E result. No CA-Agent-Next Skill / Compiler / Runtime /
Host / Provider path participates here; this is the Stage M1 protocol-level
acceptance owned by `env-5gc-sim#66` / `#92`.

## 1. Topology

```text
Mock AMF (env-5gc-sim fb8aa523, unified Codec)
  │ Namf/Nsmf over h2c, 3gpp-Sbi-Target-ApiRoot routing
  ▼
SCP 10.30.20.200:7777                        (mandatory first hop, TS 29.500)
  ▼
NW-Agent Scheme C facade 127.0.0.1:18091     (staged patched source)
  ▼
real OpenAMSM SMF 10.30.20.4:7777
  │ PFCP 10.30.20.7:8805
  ▼
real OpenAMSM UPF (+ UDM / UDR / PCF / NRF / AUSF / NSSF / BSF)
```

- No UERANSIM, no real AMF: the real `open5gs-amfd` is **stopped** before the
  scenario runs and is verified absent from the process table, so the Mock AMF
  is the only AMF-side SBI peer.
- One nine-NF real stack is started with the repository `local` profile; the
  Mock AMF listens on `127.0.0.1:18092`.
- One SUPI / PSI / generation is used across all three procedures:
  `imsi-999700000000001` / PSI 6 / `peerLocalGeneration=1`, `transactionId
  tx-1-1`.

## 2. What exactly is under test

| Item | Pinned value |
| --- | --- |
| Mock AMF repository | `odango-chan/env-5gc-sim` |
| Mock AMF commit | `fb8aa523167df51deaa2980d8d0feadf1bfc2e62` (post-PR #94) |
| Mock AMF tree | `308fa51cd4f5ddf0f99653aac1f3653502bb4e7c` |
| Mock AMF binary sha256 | `7fda27b666e3be0bb51b564394f5fb33b92b34a4ce032e9239be153229d8bfb5` |
| Shared Codec dependency | `ca-client-tools v1.3.1-0.20261204031450-5ba1f490b236` |
| OpenAMSM upstream tree | `7dfe5a3db4d4bc920bfaa7b844b80336698f90f6c7086b060b93afa4c8556c8d` |
| OpenAMSM build patch identity | `93fcace589c40fc589bdcca947ab2a9108220dd96a05bf5e74379a7a88f9212b` |
| OpenAMSM patches | `0001`, `0006`–`0021` (the accepted 2026-11-23 Scheme C release identity) |
| SMF binary sha256 | `c5cd757b10061ef663c11a519173c2ff4b37c695c98c409023268dc4985d7393` |
| UPF binary sha256 | `4e24682515156b31b04ecfb24b8b851667909da6e301daae08d22a2ef9b2ae3f` |

The Mock AMF binary was built from a clean clone checked out at the pinned
commit (not from the working tree), with `GOWORK=off go build -trimpath`; the
embedded build info in `mock-amf.buildinfo.txt` records
`vcs.revision=fb8aa523167df51deaa2980d8d0feadf1bfc2e62` and the
`ca-client-tools … 5ba1f490b236` dependency.

**Why patch 0021 for the primary run:** at run time the current `env-openamsm`
main chain was blocked by the release regression recorded in `regression-0022/`
and §7. The primary run therefore exercised the Mock AMF change (the variable
under test) against the last *accepted, fully green* Scheme C release build
identity. Later the same day the main-line regression was fixed by
`env-openamsm` PR #39 (patch `0025`) and re-verified with the identical scenario:
see §7.3 and `main-chain-0025/`.

## 3. Step results

| # | Procedure | Result | Evidence |
| --- | --- | --- | --- |
| 0 | N11 Create (Initial Request + N1 5GSM Establishment Request) | **PASS** — SMF `201`, `Location: http://10.30.20.4:7777/nsmf-pdusession/v1/sm-contexts/1` | `mock-amf-result.json` `nsmf.create.bound` (`createRequestBytes 934`, digest `sha256:cf4d5239…`), `mock-amf.log` |
| 1 | Namf N1N2MessageTransfer (PDU_RES_SETUP_REQ) | **PASS** — `200`, `N1_N2_TRANSFER_INITIATED`, consumed | `namf.n1n2.request_received/parsed/accepted`; N2 digest `sha256:e3797111…`, UPF F-TEID `22696` |
| 2 | UpdateSMContext with PDU_RES_SETUP_RSP (N2) | **PASS** — `204`; RAN F-TEID bound (`10.10.0.8`/`1001`) | `nsmf.update` (`n2SetupResponseHex 0003e00a0a0008000003e90001`) |
| 3 | PFCP Session Establishment | **PASS** — `50`/`51`, SEID `0x2cb`/`0x221`; UPF `[Added] Number of UPF-Sessions is now 1`; `UE F-SEID[UP:0x221 CP:0x2cb]` | `pfcp-messages.tsv`, `pfcp-lifecycle-extract.txt`, `upf-key-lines.txt` |
| 4 | UE 5GSM PDU Session Modification Request (0xC9) | **PASS** — real N1 `33 B` (`sha256:21c9f0f9…`), requested QFI 1 / 5QI 9 / GFBR 200 & 400 kbit / MFBR 500 & 1000 kbit | `scenario.yaml`, `nsmf.ue_modify.request_sent` |
| 5 | SMF 5GSM Modification Command (0xCB) + N2 PDU_RES_MOD_REQ | **PASS** — N1 `33 B` (`sha256:ac7a0aeb…`), N2 `30 B` (`sha256:6d8ba6ab…`), `200` | `nsmf.ue_modify.command`, `namf.n1n2.parsed` |
| 6 | PFCP Session Modification (QER 1) | **PASS** — `52`/`53` ×3, `Update QER 1`: `UL MBR 500 / DL MBR 1000`, `UL GBR 200 / DL GBR 400` | `pfcp-lifecycle-extract.txt` |
| 7 | N1 Modify Complete (0xCC) + N2 Modify Response | **PASS** — both `204` | `nsmf.ue_modify.complete`, `nsmf.ue_modify.n2_response` |
| 8 | Independent state read at the explicit barrier | **PASS** — `/pdu-info` `pdu_state=active`, `qfi 1`, `5qi 9`, `gbr_ul 200000`, `gbr_dl 400000`, `mbr_ul 500000`, `mbr_dl 1000000` | `smf-pdu-info-at-barrier.json`, `upf-metrics-at-barrier.txt` (`upf_sessionnbr 1`) |
| 9 | UE 5GSM PDU Session Release Request (0xD1) | **PASS** — SMF builds N1 `0xD3` + N2 `PDU_RES_REL_CMD`, `200` | `nsmf.ue_release.command` |
| 10 | N1 Release Complete (0xD4) + N2 Resource Release Response | **PASS** — both `204` | `nsmf.ue_release.complete`, `nsmf.ue_release.n2_response` |
| 11 | PFCP Session Deletion | **PASS** — `54`/`55`, same SEIDs | `pfcp-messages.tsv` |
| 12 | Resource release | **PASS** — UPF `[Removed] Number of UPF-sessions is now 0` (`upf_sessionnbr 0`); SMF `[Removed] Number of SMF-Sessions is now 0`; `/pdu-info` `items: []`, `count: 0` | `upf-metrics-after-release.txt`, `smf-key-lines.txt`, `smf-pdu-info-after-release.json` |

All 11 scenario steps report `PASS` in the peer ledger
(`mock-amf-result.json` → `steps`), and the peer exits `0`
(`run-outcome.txt` in the raw run directory; `run.log` records
`mock_amf_exit=0 released=1`).

## 4. The three "not just HTTP 200" proofs

1. **Modify took effect in the user plane.** `/pdu-info` is an independent SMF
   read, not the HTTP answer: at the barrier it reports the exact authorized
   bitrates (bps) and 5QI/QFI. The PFCP capture independently shows the same
   values in `Update QER 1` of two Session Modification Request/Response pairs.
2. **Release released the resources.** After the release the SMF reports zero
   PDU sessions, the UPF session metric drops `1 → 0`, the SMF logs
   `[Removed] Number of SMF-Sessions is now 0`, and the N4 capture contains
   Session Deletion request/response `54/55`.
3. **Same session throughout.** The peer ledger has a single session object
   `imsi-999700000000001/6`, `peerLocalGeneration=1`, `transactionId tx-1-1`,
   `state=RELEASED`, `createStatus=201`, `updateStatus=204`,
   `modifyCompleteStatus=204`, `n2ModifyResponseStatus=204`,
   `releaseCommandStatus=200`, `n1ReleaseCompleteStatus=204`,
   `n2ReleaseResponseStatus=204`.

## 5. Unified Codec qualification observed in the wire evidence

Every SMF-originated N1/N2 message decoded by the post-#94 Mock AMF reports
`qualified: true`, `reencodeVerified: true`, `status: SUCCESS` with
`RAW_BYTES_PRESERVED` (Establishment Command, Modification Command, Release
Command, `PDUSessionResourceReleaseCommandTransfer`).

One honest limitation is recorded in the ledger: the **UE-originated** 5GSM
Modification Request (0xC9) is built by the Mock AMF's scenario encoder and is
marked `projectionOnly: true`, `status: NOT_QUALIFIED`,
`NAS_MESSAGE_OUT_OF_EVIDENCE_SET` (raw bytes preserved). The shared Codec's
5GSM evidence set is decode-oriented for the Owner direction and does not yet
contain a 0xC9 encode vector. This does not affect the acceptance (the SMF
accepted the request and the resulting PFCP/QER state matches), but it is a
Codec follow-up item for the `mock-amf-lifecycle-codec-migration` design.

## 6. Not claimed

- Network-requested `ReleaseSMContext` cleanup — `NOT_RUN` (`env-openamsm#10`).
- A lifecycle on the current `env-openamsm` main patch chain without the PR #39
  fix — that combination is `BLOCKED` (see §7); with patch `0025` the main chain
  is re-verified PASS in §7.3 / `main-chain-0025/`, but `env-openamsm` PR #39 is
  Draft and not released.
- Host → Provider → Owner execution, CA-SL Skill, Compiler artifact, Stage M2,
  Stage U / UERANSIM.
- CI — GitHub Actions is billing-blocked (`env-5gc-sim#73`); this run is
  `LOCAL_ACCEPTANCE_PASS` only.
- Any upstream OpenAMSM or UERANSIM source modification. `upstream/openamsm`
  tree stayed at `7dfe5a3d…` before and after the build.

## 7. `env-openamsm` main-line regression (patch 0022 / `pti`) — found, fixed, re-verified

The run first executed the full scenario against the then-current patch chain
(`0001`, `0006`–`0023`, `env-openamsm` main). Create and QoS Modify passed, the
UE release request was rejected:

```text
step 8 (ue-release-request): UpdateSMContext ue-release-request returned 400:
  E_VALIDATE: Catalog Invoke failed
```

SMF-side proof is kept in `regression-0022/smf-release-validate.txt` and the
normalized peer ledger in `regression-0022/blocked-run-result.json`:

```text
POST /nsmf-mas-orchestration/v1/invoke
{"sessionRef":"…","stepId":"r1-build","mas":"SSM","op":"SIGNAL_UE_AN",
 "inputs":{"release":"1","mode":"build","trigger":"2","release_txn":"…"}}
→ 400 {"title":"MasOrchestration failed","detail":"Catalog Invoke failed","cause":"E_VALIDATE"}
```

### 7.1 Root cause

Patch `0022-ssm-parse-release-readonly.patch` (commit
`adb0f53 fix(ssm): make the release parse read-only and bind PTI in Build`)
made `ssm_release_build_command()` require an explicit `pti` input:

```c
pti_s = smf_mas_kvmap_get(&req->inputs, "pti");
if (!pti_s || !pti_s[0])
    return SMF_MAS_E_VALIDATE;
```

The Scheme C NW-Agent release orchestration (patch `0012`, then
`orch_engine.py::run_c_release_request`) still sent only
`{"release","mode","trigger","release_txn"}` to `r1-build`: it carried the parsed
PSI but never forwarded the parsed PTI. Before 0022 the parse wrote PTI to the
session itself; 0022 deliberately removed that side effect without updating the
orchestrator projection.

### 7.2 Fix (env-openamsm PR #39, patch `0025`)

`0025-nw-agent-release-pti.patch` projects the parsed `pti` into the build inputs
(`{"release","mode","build","trigger","release_txn","pti"}`), so Build remains
the only step that binds PTI to the session. The patch is applied to the
disposable staged source by the existing patch chain; `upstream/openamsm` is not
modified.

### 7.3 Re-verification on the main chain — `M1_POST94_MAINCHAIN_CREATE_QOS_MODIFY_RELEASE_PASS`

Rebuilt identity: `env-openamsm` main `989e064c` + patches
`0001`, `0006`–`0024` + `0025`;
build patch identity `14b21436be10575f98423247450f0fa0774509500d96da94a49fdb2bc3173c6e`
over upstream tree `7dfe5a3d…`; SMF `96048717…`, UPF `d66d6fb2…`.

The identical Mock AMF scenario then completed all three procedures with the same
independent proofs — full artifact set in `main-chain-0025/`:

| Procedure | Result | Proof |
| --- | --- | --- |
| Create | PASS | SMF `201`; PFCP 50/51; `/pdu-info` active |
| QoS Modify | PASS | PFCP 52/53 `Update QER 1` GBR 200/400, MBR 500/1000 kbit; `/pdu-info` `gbr_ul 200000, gbr_dl 400000, mbr_ul 500000, mbr_dl 1000000`, QFI 1 / 5QI 9 |
| Release (UE-requested) | PASS | PFCP 54/55; UPF `1→0`; `[Removed] Number of SMF-Sessions is now 0`; `/pdu-info` empty |

The blocked run is retained in `regression-0022/` as the defect record. The
network-requested `ReleaseSMContext` path remains `NOT_RUN`
(`env-openamsm#10`), and `env-openamsm` PR #39 is Draft (not merged/released).

## 8. Reproduction

1. Build OpenAMSM at the pinned identity (`CFLAGS=-Wno-error=logical-op` is
   required because the patched 0010/0011 sources trip GCC 15 `-Werror=logical-op`):

   ```bash
   cd <env-openamsm-root>
   CFLAGS=-Wno-error=logical-op ./bin/env-openamsm build
   ENV_OPENAMSM_QUERY_TOKEN=change-me ./bin/env-openamsm configure --profile local
   ```

2. Render Scheme C into `smf.yaml` (`plan_provider: agent_step`,
   `mas_orchestration.agent_relay_url: http://127.0.0.1:18091`,
   `namf_peer: agent_relay`, `sbi_public_base: http://10.30.20.4:7777`) and add
   the MAS trace; the exact transformations are the two `patch-smf-*.py` tools
   referenced by the accepted 2026-11-20 evidence.

3. `sudo ./bin/env-openamsm start --profile local`, then stop the real AMF
   (`kill` the pid recorded in `.runtime/state/run/amf.json`) so the Mock AMF is
   the only AMF-side peer.

4. Start the Scheme C NW-Agent from the **staged patched** source
   (`build/openamsm-source/tools/nw-agent/`) with
   `OPENAMSM_PLAN_PROVIDER=agent_step`,
   `OPENAMSM_SMF_SBI_BASE=http://10.30.20.4:7777`,
   `OPENAMSM_AMF_BASE=http://127.0.0.1:18092`.

5. Build the pinned Mock AMF and run it with `scenario.yaml`; at the barrier
   read `/pdu-info` and the UPF metrics, then `POST /mock-amf/v1/continue`.

`run-m1.sh` is the exact driver used (paths/`ENVROOT` are parameterized at the
top of the file). Raw text captures, both pcaps, the MAS trace and the peer
ledger are in this directory; `SHA256SUMS` pins every file and `summary.json`
holds the machine-readable gate table with per-artifact digests.

## 9. Artifact index

| File | Content |
| --- | --- |
| `summary.json` | gate table, observed values, build/binary identities, per-artifact sha256 |
| `run-manifest.json` | run id, under-test pins, reproduction commands |
| `environment.txt` | host/toolchain/build identity/binary hashes, Mock AMF build info |
| `mock-amf-result.json` | normalized Mock AMF peer ledger (Nsmf/Namf events + N1/N2 digests, session object) |
| `mas-trace.jsonl` | SMF MAS span trace for the whole run |
| `pfcp.pcap`, `pfcp-messages.tsv`, `pfcp-lifecycle-extract.txt` | raw N4 capture, message index, decoded QER/GBR/MBR proof |
| `sbi.pcap` | raw SBI HTTP/2 capture (SCP → NW-Agent → SMF, Namf to Mock AMF) |
| `smf-pdu-info-at-barrier.json`, `smf-pdu-info-after-release.json`, `smf-pdu-info-timeline.tsv` | independent SMF session state before/after release |
| `upf-metrics-at-barrier.txt`, `upf-metrics-after-release.txt` | independent UPF session counters |
| `smf-key-lines.txt`, `upf-key-lines.txt`, `smf-window.txt`, `upf-window.txt` | windowed real-NF logs |
| `scenario.yaml`, `run-m1.sh`, `run.log`, `mock-amf.log` | exact scenario, driver and run log |
| `regression-0022/` | blocked main-line run: ledger, Mock AMF log, SMF E_VALIDATE window, paused `/pdu-info` |
| `main-chain-0025/` | re-verification on `env-openamsm` main + patch 0025: summary, identities, ledger, PFCP extract, `/pdu-info`, UPF metrics, logs, pcaps, scenario and driver |
| `SHA256SUMS` | digests of all of the above |
