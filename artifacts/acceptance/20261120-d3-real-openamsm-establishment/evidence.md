# D3 — real OpenAMSM / NW-Agent Scheme C PDU Session Establishment

Verdict: **D3_REAL_OPENAMSM_ESTABLISHMENT_PASS** — the real OpenAMSM SMF decoded a
`PDUSessionResourceSetupResponseTransfer` produced by the Mock AMF, committed the
RAN F-TEID to its MAS/SSM state and completed the PFCP Session Modification
against the real UPF, in one run, for one UE and one PDU session.

This file is the narrative for `run-manifest.json` in the same directory. It
records what was executed, what the peer and the real NFs actually did, which
Mock AMF defects the run exposed, and what is deliberately **not** claimed.

## 1. Identity of the run

| Item | Value |
| --- | --- |
| Run id | `d3-20261120-07` |
| UE / PDU session | `imsi-999700000000001` / PSI **6**, DNN `internet`, S-NSSAI 1/000001 |
| RAN N3 (scenario) | `10.10.0.8`, TEID **1001**, QFI **1** |
| Mock AMF | `env-5gc-sim@e9beede`, Linux binary `5e6ee2a0…26d48`, config `mock-amf.yaml` |
| Real core | `env-openamsm@594dec78` + patches 0001/0002, `open5gs-{smf,upf,scp,nrf,amf,…}d` |
| NW-Agent | `env-openamsm:upstream/openamsm/tools/nw-agent/server.py` (sha256 `b5575dcb…`), `agent_step`, h2c `127.0.0.1:18091` |
| Host | WSL2 Ubuntu 26.04, kernel 6.18.58.1-microsoft-standard-WSL2 |
| Window | 2026-11-20T06:53:20Z (14:53:20 +08:00) |

## 2. Topology actually used

```text
Mock AMF 127.0.0.1:18092
   |  Nsmf_PDUSession Create/Update, h2c, TS 29.500 indirect:
   |  User-Agent: AMF-mock-amf
   |  3gpp-Sbi-Target-ApiRoot: http://127.0.0.1:18091
   v
SCP 10.30.20.200:7777        (mandatory lab profile: scp_required=true, sbi.mode=indirect)
   |  forwards to the target apiRoot named by the header (src/scp/sbi-path.c:231,492-542)
   v
NW-Agent Scheme C Nsmf facade 127.0.0.1:18091
   |  ESTABLISH plan (s1..s13) driven through /nsmf-mas-orchestration/v1/invoke
   v
real OpenAMSM SMF 10.30.20.4:7777
   |  s10 SIGNAL_UE_AN -> Namf_Communication N1N2MessageTransfer
   |  namf_peer=agent_relay: delivered to agent_relay_url 127.0.0.1:18091 (direct, by
   |  environment design: the Agent is not an NRF-registered NF, src/smf/sbi-path.c:317-355)
   v
NW-Agent Namf relay -> Mock AMF 127.0.0.1:18092
   |  200 N1_N2_TRANSFER_INITIATED
   v
Mock AMF builds PDUSessionResourceSetupResponseTransfer (RAN 10.10.0.8 / TEID 1001 / QFI 1)
   |  UpdateSMContext (PDU_RES_SETUP_RSP) -> SCP -> Agent modify (signal outstanding)
   v
real OpenAMSM SMF src/smf/ngap-handler.c::ngap_handle_pdu_session_resource_setup_response_transfer
   |  ogs_asn_decode -> dLQosFlowPerTNLInformation -> gTPTunnel -> mas_ssm_on_ran_fteid
   v
PFCP Session Modification (Outer Header Creation GTP-U/UDP/IPv4 10.10.0.8 TEID 1001)
```

Two properties of this topology are environment facts, not choices made here:

* The SCP is the mandatory first hop of both Nsmf facade calls and forwards them
  only because the Mock AMF sends the two TS 29.500 headers above. The Agent is
  not an NF in the NRF, so no discovery-based SCP path could reach it; the
  target-apiRoot form is the standard indirect-communication mechanism that
  `src/scp/sbi-path.c` implements.
* The Namf return hop is a direct SMF→Agent relay, because the environment's own
  `namf_peer=agent_relay` implementation deliberately bypasses the SCP for a peer
  that is not in the NRF. This is the same path the real AMF would use in Scheme C.

## 3. What each acceptance item is proven by

### 3.1 CreateSMContext — PASS

`result.json` → `nsmf.create.bound`:

```json
{"status":201,"location":"http://10.30.20.4:7777/nsmf-pdusession/v1/sm-contexts/1","transactionId":"tx-1-1"}
```

HTTP/2 to the SCP, `201`, and the `Location` is the **real SMF** SM Context URI
(the Agent facade returns the true SMF location). The peer stores it as
`logicalSmContextUri` and keeps the SCP as `effectiveRequestUri`
(`smf-key-lines.txt`, `result.json` → `nsmf.routing.bound`).

The exact request is retained too (`result.json` → `nsmf.create.bound`): the
927-byte `multipart/related` body, `sha256:fe0f0433…0d7259e7`, sent to
`http://10.30.20.200:7777/nsmf-pdusession/v1/sm-contexts`, with the generated
8-byte N1 part `sha256:95d8896d…`. `createRequestHex` holds the whole body, so the
Create is pinned by bytes rather than described from the scenario.

### 3.2 Namf N1N2MessageTransfer — PASS

Peer ledger, in order:

* `namf.n1n2.request_received` — `method=POST`, `httpProto=HTTP/2.0`,
  `route=/namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages`, 670-byte body
  `sha256:a68661…`, `multipart/related` with boundary.
* `namf.n1n2.parsed` — `partCount=3`, `n1ContentId=5gnas-sm` (64 B,
  `sha256:509c74…`), `n2ContentId=ngap-sm` (47 B, `sha256:1578bf47…`),
  `ngapIeType=PDU_RES_SETUP_REQ`, `pduSessionId=6`, `qosFlowIds=[1]`,
  `upfAddress=10.30.20.7`, `upfTeid=36083`.
* `namf.n1n2.accepted` — `status=200`, `cause=N1_N2_TRANSFER_INITIATED`,
  `disposition=CONSUMED`.

The single-part QFI check is the real SMF's QoS flow set: `/pdu-info` reports
`qos_flows:[{qfi:1,5qi:9}]` and the setup request carried `qosFlowIds=[1]`.

### 3.3 N2 Setup Response — PASS, bytes retained

`result.json` → `nsmf.update` carries the exact octets this peer put on the wire:

```json
"n2SetupResponseHex": "0003e00a0a0008000003e90001",
"n2SetupResponseBytes": 13,
"n2SetupResponseDigest": "sha256:b3016cf15696960d92259f61a5c88fb46dbf5963040968ef62c55977f3abc196",
"updateBodyDigest": "sha256:328a51ce2f01ba846ad7bb790ba64099cea6cf5eddbe933258955c9298973565",
"ranN3Address": "10.10.0.8", "ranN3Teid": 1001, "qosFlowIds": "AQ=="
```

The encoding is APER from `internal/mockamf/n2transfer` (no fixed offsets); the
same encoder is byte-compared against the pinned asn1c oracle in the earlier
conformance evidence. `TestIndirectCommunicationThroughSCP` asserts that the hex
recorded here is exactly the bytes the facade received.

### 3.4 UpdateSMContext — PASS

`result.json` → `nsmf.update.status=204`; `result.json` →
`nsmf.routing.bound.effectiveRequestUri` is
`http://10.30.20.200:7777/nsmf-pdusession/v1/sm-contexts/1/modify` with
`sbiTargetApiRoot=http://127.0.0.1:18091` and `indirectCommunication=true`: the
Update really went to the SCP, from the SCP to the Agent, and from the Agent to
the SMF with the SM Context reference intact.

### 3.5 The real SMF decoded the N2 — PASS

Source chain (`decode-source-locators.txt`), pinned to
`env-openamsm@594dec78:upstream/openamsm`:

* `src/smf/ngap-handler.c:65` logs `PDUSessionResourceSetupResponseTransfer`,
  then `:67 ogs_asn_decode(&asn_DEF_NGAP_PDUSessionResourceSetupResponseTransfer,…)`.
* `:81-122` walk `dLQosFlowPerTNLInformation → uPTransportLayerInformation →
  choice.gTPTunnel`; `:124` decodes `transportLayerAddress`; `:142` decodes
  `gTP_TEID`; `:178-215` walk `associatedQosFlowList` and match each QFI to a
  QoS flow, writing the DL FAR outer header creation; `:238` calls
  `mas_ssm_on_ran_fteid(sess, remote_dl_teid, &remote_dl_ip)`.

Observed evidence for each link:

| Link | Evidence |
| --- | --- |
| handler entered, decode did not fail | `smf-window.log:1013` `DEBUG: PDUSessionResourceSetupResponseTransfer (ngap-handler.c:65)`; **no** `Cannot decode NGAP`, `No DLQosFlowPerTNLInformation`, `No UPTransportLayerInformation`, `No GTPTunnel`, `No transportLayerAddress`, `No AssociatedQosFlowList`, `No matching QoS flow` anywhere in the window (`smf-key-lines.txt`) |
| F-TEID committed to SSM | `mas-trace.jsonl` span `src=NW-Agent dst=SSM op=ON_RAN_FTEID result=0 psi=6` |
| same values returned to the Agent | `smf-window.log:1021` `{"outputs":{"ran_teid":"1001","an_tunnel":"1","an_tunnel_teid":"1001","an_tunnel_ip":"10.10.0.8"},"mas":"SSM","op":"SIGNAL_UE_AN","stepId":"s10","status":"OK"}` |
| F-TEID handed to the UP session operation | `smf-window.log:1155` `{"stepId":"s11","mas":"UPN","op":"MODIFY_UP_SESSION","inputs":{"an_tunnel_teid":"1001","an_tunnel_ip":"10.10.0.8","n4_seid":"1500"}}`; `mas-trace.jsonl` OES span with `outputs:{"n3_synced":"1","n4_seid":"1500"}` |
| decoded values equal the scenario | `10.10.0.8` / `1001` are exactly the `mock-amf.yaml` `ran` inputs; the SMF had no other source for them |

`associatedQosFlowList` matching is proven by the modification itself: the FAR is
only updated for a QFI that resolves to a QoS flow of the session (`:193-212`),
and `/pdu-info` reports QFI 1.

### 3.6 PFCP Session Modification — PASS

`pfcp.pcap` (10 packets on `lo`, UDP 8805) decoded in `pfcp-messages.tsv` /
`pfcp-detail.txt`:

```text
1 SMF->UPF  type 5   PFCP Association Setup Request
2 UPF->SMF  type 6   PFCP Association Setup Response
3,5 UPF->SMF type 1  Heartbeat Request        4,6 SMF->UPF type 2 Heartbeat Response
7 SMF->UPF  type 50  Session Establishment Request  SEID 0x0            -> 0x265
8 UPF->SMF  type 51  Session Establishment Response SEID 0x265          -> 0x5dc
9 SMF->UPF  type 52  Session Modification Request   SEID 0x5dc
10 UPF->SMF type 53  Session Modification Response  SEID 0x265
```

Frame 9 contains the decoded RAN tunnel:

```text
Message Type: PFCP Session Modification Request (52)
Update FAR: FAR ID 1
  Apply Action: FORW
  Destination Interface: Access
  Outer Header Creation: GTP-U/UDP/IPv4 = True
    TEID: 0x000003e9 (1001)
    IPv4 Address: 10.10.0.8
  3GPP Interface Type: N3 3GPP Access
```

No `54`/`55` (Session Deletion) appears: **no unexpected PFCP DELETE**.

### 3.7 UPF — PASS

`upf-window.log`:

```text
14:53:20.727 [Added] Number of UPF-Sessions is now 1
14:53:20.727 UE F-SEID[UP:0x5dc CP:0x265] APN[internet] PDN-Type[3] IPv4[10.45.0.2] IPv6[2001:db8:cafe:1::2]
14:53:20.772 [gtp] gtp_connect() [10.10.0.8]:2152
```

The UPF learns `10.10.0.8:2152` only from the PFCP modification, and the F-SEID
matches frame 8. This environment's UPF exposes only `/metrics`, so its state is
proven by the log and the PFCP exchange rather than a JSON dumper.

### 3.8 Independent SMF state — PASS

`pdu-info.json` (read after the run, not from the peer):

```json
{"supi":"imsi-999700000000001",
 "pdu":[{"psi":6,"dnn":"internet","ipv4":"10.45.0.2","ipv6":"2001:db8:cafe:1::2",
         "snssai":{"sst":1,"sd":"000001"},
         "qos_flows":[{"qfi":1,"5qi":9}],
         "n3":{"gnb":{"teid":1001,"addr":"[10.10.0.8]:2152"},
               "upf":{"teid":36083,"addr":"[10.30.20.7]:2152","pdr_id":2}},
         "pdu_state":"active"}],
 "ue_activity":"active"}
```

`iam-query-session.json` (MAS IAM query, token-authenticated):
`{"masId":"IAM","status":"AVAILABLE","key":{"supi":"imsi-999700000000001","pduSessionId":6},"context":{"allocated":true,"allocator":"LOCAL_POOL","ueAddr":"10.45.0.2,2001:db8:cafe:1::2"}}`.

`mas-trace.jsonl`: 67 spans, no `E_VALIDATE`/`E_MAS`/`E_PFCP`/`E_AGENT`/`E_COMPAT`
result and no compensation span; the only non-OK results are `E_PENDING` (parked
awaiting an async completion) and the documented `CREATE_CHARGING` stub
(`E_NOT_IMPL`).

### 3.9 Same run, same UE, same PSI

One Mock AMF process, one `runId`, one scenario, PSI 6 in the peer ledger, in
`/pdu-info`, in the PFCP SEIDs and in the MAS trace (`psi:6` on every span).

## 4. Mock AMF defects this run exposed and fixed

The D3 run was executed five times; each failure was a real interop defect in
the peer, not in the environment. `attempts/attempt-N/` keeps the failing peer
ledgers and logs.

| Attempt | Observation | Cause | Fix |
| --- | --- | --- | --- |
| 1 | `namf.n1n2.rejected INVALID_MULTIPART "part without Content-ID"` | the peer required a Content-ID on the JSON root; Open5GS `build_multipart()` writes only a Content-Type there | `eafb280` accept a Content-ID-less JSON root |
| 2 | `namf.n1n2.rejected UNSUPPORTED_N2_TRANSFER "unknown IE id 130 with criticality reject"` | `PDUSessionAggregateMaximumBitRate` is a member of the setup-request IE set (TS 38.413, `38413-j20.asn`), not an unknown IE | `f88c040` known-IE table with spec criticality, unknown reject IEs still fail closed |
| 3 | `UpdateSMContext 400 {"title":"No N2 SM Content"}` | the peer wrote `Content-ID: <ngap-sm>`; Open5GS compares the header verbatim to the JSON `contentId` | `94f6da6` write the bare Content-ID (parser accepts both) |
| 4 | PASS but no SCP hop and no retained response bytes | feature gaps for the target topology and the evidence set | `ff4fc70` (TS 29.500 indirect headers) and `0dbddd5` (byte-accurate update ledger) |
| 5 | PASS with trace/debug, 13-byte response not yet in the ledger | sequence before `0dbddd5` | superseded by attempt 6 |
| 6 | PASS, first complete artifact | — | `0dbddd5` |
| 7 | **PASS**, authoritative | Create request bytes were still not retained | `e9beede` (create ledger) |

A sixth defect was fixed before the run: a buffered early `N1N2MessageTransfer`
kept disposition `BUFFERED` after binding, so a fast SMF made the Update
unreachable (`109a516`).

## 5. External observations (not patched here)

Recorded because they are visible in the acceptance window; neither is caused by
this run and neither blocks D3.

1. **`[OES] plan library (oes-dsl/1.3) failed to load` / `plan file missing:
   tools/nw-agent/plans/establish/pdu-internet-v3.json`** at SMF start
   (`src/smf/oes/plan_provider.c:770`, `runtime.c:76`). It is logged at every SMF
   start since 2026-11-17 in `.runtime/state/log/smf.log`; the same library
   loads successfully on demand (`plan_source=local workflow_id=wf-certified-pdu-est-v3`)
   and the plan executed. Likely a relative plan path resolved from the
   environment root.
2. **`[6] OES.Start adapt failed`** (`src/smf/gsm-sm.c:1462`) at 14:53:20.774,
   i.e. **after** the PFCP modification completed at .772. It is the 5GSM FSM's
   local `OES.Start` fallback: in `agent_step` the plan is owned by the NW-Agent,
   so the local provider cannot resolve one. The same line appears in local
   `plan_provider` runs on 2026-11-17 (`nsmf-handler.c:560`). It does not change
   the N2 decode, the F-TEID commit, the PFCP modification or the 204.
3. `CREATE_CHARGING` still reports `E_NOT_IMPL`/`stub` — a documented environment
   simplification.

## 6. Non-claims

* No real gNB/UE access, NAS security, NGAP/SCTP or user-plane ping. The Mock AMF
  is an SBI peer, not a UE.
* No N1 PDU Session Establishment Accept assessment: the peer consumes the Namf
  transfer but has no NAS session state machine.
* No Modify/Release procedure beyond the establishment Update.
* No D4 CA Agent parity, no `FULL_INTERFACE_PARITY_PASS`.
* No CI PASS: `Owner Verify` and `windows-process-smoke` cannot start because of
  GitHub Actions billing (#73).

## 7. Reproduction

The lab-side recipe is in `run.log` and the two patch scripts; the summary is:

```bash
# 1. WSL, env-openamsm at 594dec78, built, baseline profile stopped
cp .runtime/config/openamsm/local/smf.yaml /tmp/smf.yaml.original
python3 patch-smf-scheme-c.py  .runtime/config/openamsm/local/smf.yaml
python3 patch-smf-trace-debug.py .runtime/config/openamsm/local/smf.yaml <trace.jsonl>
sudo ./bin/env-openamsm start
sudo tcpdump -i lo -U -w pfcp.pcap 'udp port 8805' &

# 2. NW-Agent (Scheme C facade + Namf relay)
cd upstream/openamsm/tools/nw-agent
OPENAMSM_PLAN_PROVIDER=agent_step \
OPENAMSM_SMF_SBI_BASE=http://10.30.20.4:7777 \
OPENAMSM_AMF_BASE=http://127.0.0.1:18092 \
OPENAMSM_ORCH_TOKEN=<lab token> OPENAMSM_QUERY_TOKEN=<lab token> \
<venv>/bin/python -u server.py --host 127.0.0.1 --port 18091 &

# 3. Mock AMF (built from the repository with GOOS=linux)
mock-amf-linux run --config mock-amf.yaml --json > result.json 2> mock-amf.log

# 4. restore
cp /tmp/smf.yaml.original .runtime/config/openamsm/local/smf.yaml
sudo ./bin/env-openamsm stop && sudo ./bin/env-openamsm start
```

`mock-amf.yaml` is the exact scenario config. The orchestration token is redacted
as `<lab-orch-token>` in the copied config, log and patch script; the run used the
lab placeholder that `env-openamsm` documents in `docs/acceptance-20261117.md`
(`patch-smf-scheme-c.py` reads it from `OPENAMSM_ORCH_TOKEN`).

## 8. Artifact index

| File | Content |
| --- | --- |
| `run-manifest.json` | machine-readable identity, results, fixes, non-claims |
| `mock-amf.yaml`, `mock-amf.log`, `result.json` | peer config, operator log and the complete scenario JSON with the event ledger |
| `nw-agent.log`, `run.log` | Scheme C Agent start and the lab-side operator log (restart, capture, cleanup) |
| `smf-window.log`, `smf-key-lines.txt` | real SMF window for the run (the window starts after the log offset in `log-offsets-before.txt`) |
| `upf-window.log` | real UPF window with the N3 connect |
| `mas-trace.jsonl` | SMF MAS trace for the run (`ON_RAN_FTEID`, `SIGNAL_UE_AN`, `MODIFY_UP_SESSION`) |
| `pfcp.pcap`, `pfcp-messages.tsv`, `pfcp-detail.txt` | N4 capture and its decoding |
| `pdu-info.json`, `iam-query-session.json` | independent SMF state reads |
| `smf-config-used.yaml`, `smf-config.diff`, `patch-smf-*.py` | the exact temporary Scheme C configuration and how it was produced |
| `environment.txt`, `decode-source-locators.txt` | host/NF identity, binary hashes, pinned decode source locators |
| `attempts/attempt-1..5/` | the failing peer ledgers/logs that produced the fixes above |
