# Mock AMF SBI Test Peer — Design

Status: Proposed  
Version: v0.3  
Date: 2026-11-19  
Owner: `env-5gc-sim`  
Tracking: [#66](https://github.com/odango-chan/env-5gc-sim/issues/66)

## 1. Purpose and status

This document defines a reusable AMF-side **SBI test peer** for 5GC PDU Session lifecycle integration tests. Its first consumers are the existing OpenAMSM NW-Agent (baseline) and the CA Agent Host (replacement candidate), both driving the **same real OpenAMSM SMF/MAS**. The peer lives in `env-5gc-sim` to share deterministic network-simulation engineering, fixtures, and maintenance ownership; it must not become a second SMF, orchestration engine, Runtime, or E2E Harness.

This is a **design proposal**, not a published OpenAPI or implemented feature. As of this proposal, the first slice is **NOT_IMPLEMENTED / NOT_RUN**. The existing `env-5gc-sim` deterministic reference world, C2/C6, PFCP/UDP process and its previously verified N4 slice are unchanged.

### 1.1 Verified starting point

The imported OpenAMSM snapshot contains:

- `tools/nw-agent/server.py`: HTTP/2 h2c Plan/Replan, Nsmf facade, Namf relay and IAM query proxy;
- `tools/nw-agent/orch_engine.py`: in-memory association, cursor, ledger, stepwise MAS Catalog Invoke, early Create 201/Location and asynchronous continuation after SIGNAL;
- `tools/nw-agent/openapi/Nnwagent_Relay.md`: the Namf relay forwards `N1N2MessageTransfer` to the **real AMF**, not to a mock;
- `tools/nw-agent/openapi/Nsmf_MasOrchestration.yaml`: SMF-side `/invoke` and `/sm-context-update-sync`, which are **not** Mock AMF APIs;
- `tools/test-console`: run/trace UI and agent mode control, not a canonical AMF simulator.

The OpenAMSM local acceptance on 2026-11-17 proved live UE registration, a PDU Session, AMF/SMF list reads and eight MAS Context Query calls. **It did not certify the new Mock AMF or full NW-Agent `agent_step` / CA Agent parity E2E.**

Source: `odango-chan/env-openamsm`, `upstream/openamsm/tools/nw-agent/` and `docs/acceptance-20261117.md`.

## 2. Goals and non-goals

### 2.1 First-slice goals (P0)

1. Implement an independent HTTP/2 AMF **peer** that can act as the AMF counterpart of a real SMF via standard 3GPP SBI messages, without requiring a real gNB/UE for the selected scenarios.
2. Drive Nsmf_PDUSession Create, Update and Release; receive Namf_Communication N1N2MessageTransfer and react according to a deterministic scenario.
3. Preserve the real SMF/MAS as the authority for SM Context and MAS domain state. Validate terminal state with independently read real SMF/MAS observations.
4. Correlate multiple UE and PDU Sessions exactly; support bounded out-of-order, duplicate, delayed and failed callback behavior without accidental cross-session delivery.
5. Allow the same scenario semantics and frozen reference vectors to run against (a) NW-Agent scheme C and (b) CA Agent Host as separate targets, producing comparable request/response and state evidence. Runtime-generated NAS and per-session N2 Transfer must match the scenario inputs.
6. Keep the peer independently runnable and deployable; its executable and scenario assets must not depend on NW-Agent, Agent Host, or OpenAMSM private in-process code.

### 2.2 Explicit non-goals

- Implementing AMF NAS security, full 5G MM registration, NGAP/SCTP, RAN/user-plane traffic or a complete 3GPP AMF.
- Replacing the real SMF, MAS, UDM/PCF/UPF or simulating their authoritative results.
- Creating another CA-SL Procedure engine, MAS execution engine, Agent-facing MCP, Runtime Outcome, Predicate evaluator, or Benchmark verdict source.
- Replacing `env-fabric` for protocol-boundary loss, delay or network Observation.
- Changing `env-5gc-sim` existing `serve` profile, WorldStore, C2/C6 JSON API, machine contracts or verified PFCP lifecycle in the design phase.
- Silently adapting private HTTP/1.1 payloads into 3GPP SBI or claiming protocol parity when target Host does not accept standard SBI.

## 3. Process topology and ownership

### 3.1 Real OpenAMSM E2E topology

```text
Scenario Runner / Test Console / external E2E Harness
       |
       +---- selects scenario, target, fixtures and assertions
       |
       v
Mock AMF (independent SBI peer; this repository)
       |  Nsmf_PDUSession over HTTP/2
       v
+------------------------------+     +------------------------------+
| target A: NW-Agent Scheme C  | OR  | target B: CA Agent Host      |
| Nsmf facade -> MAS invoke    |     | SBI ingress -> Skill Runtime |
+------------------------------+     +------------------------------+
                     \                 /
                      \               /
                       v             v
                     REAL OpenAMSM SMF / MAS
                            |
                  Namf_Communication N1N2
                            |
                            v
                       Mock AMF
                            |
                   scenario-triggered Nsmf Update
                            |
                            v
                     REAL OpenAMSM SMF

Assertion reader -> real OpenAMSM MAS Query / authorized NF read
Evidence collector -> wire events + peer event ledger + real SMF facts
```

The two targets are **alternatives**, not simultaneously authoritative proxies for one session. NW-Agent may internally relay Namf back to Mock AMF, but its own Nsmf facade and MAS operations are target-specific. An Agent Host target is eligible only once it provides compatible SBI ingress and outbound Namf connectivity. Inbound transport format must not be faked to bypass that gate.

### 3.1.1 Location routing and the actual OpenAMSM AMF override

**Critical implementation discovery.** The Create response `Location` contains the SM Context resource URI. Subsequent Update/Release ordinarily use that resource URI; it need not name the same host as the initial Nsmf Create target. The NW-Agent `Nnwagent_NsmfFacade.yaml` deliberately returns a **real SMF Location**. OpenAMSM's actual modified AMF implementation (`upstream/openamsm/src/amf/sbi-path.c`) nevertheless rewrites **all** Nsmf Create/Update/Release requests to NW-Agent in `agent_step` mode, replacing the URI apiRoot while retaining the path and SM Context reference. Direct business Update/Release to SMF can be **rejected** by `src/smf/nsmf-handler.c` in that mode.

The Mock AMF must support **explicit test-side routing profiles**, not silently assume one of them:

| Routing profile | Create and later operations | Use |
| --- | --- | --- |
| `location_follow` | Create to configured Nsmf apiRoot; later operations to the exact Create `Location` resource URI | General standard-style AMF behavior, may bypass Agent |
| `openamsm_agent_step_override` | Create and all later Nsmf operations to Agent apiRoot; preserve the SM Context resource path/ref on Update/Release | Actual OpenAMSM Scheme C AMF behavior, required for NW-Agent parity |
| `agent_owned_location` | Host returns an Agent-owned resource URI that subsequent operations follow | CA Agent option only after its full SBI lifecycle is verified |

Always retain and assert both `logicalSmContextUri` (the actual Create `Location`) and `effectiveRequestUri` (the destination actually called). The routing profile belongs to the **scenario runner**, never to a proprietary field in a 3GPP request body. A generic, unmodified Location-follow AMF test that reaches the SMF and receives a `403 AGENT_STEP_NSMF_REJECTED` is an explicit routing-compatibility result, **not** an unexplained Mock AMF malfunction.

### 3.2 Authority matrix

| Subject | Authority / responsibility | Explicit prohibition |
| --- | --- | --- |
| `env-5gc-sim` existing reference process | Simulated world, `worldRevision`, C2/C6 source facts, simulated NF behavior | No change to existing world or contracts for this test peer |
| New Mock AMF peer | AMF-side **test** UE/access association, SBI endpoint behavior, deterministic scenario event ledger | Must not answer as authoritative real SMF/UPF/MAS |
| Real OpenAMSM SMF / MAS | SM Context, PDU Session and MAS business state | Peer must not mutate private SMF State or invent success |
| NW-Agent / CA Agent Host | Their own execution and orchestration behavior | Peer must not choose or execute their MAS Operations |
| Test runner / Harness | Scenario deployment, orchestration, case result and assertions | Peer must not publish E2E PASS or Benchmark verdict |
| `env-fabric` | Actual network/protocol boundary mediation and Network Observation, when used | Peer must not fabricate Fabric events or loss receipts |
| `ca-runtime` / Evidence owners | Runtime Outcome, Predicate, admitted Observation/Evidence | Peer trace alone cannot certify business success |
| `tool-common` | Human alias / subjectRef mapping where relevant | Peer must not mint a parallel alias directory |

**State split:** the Mock AMF peer keeps only its own test-side AMF UE/session association and event queue. A real SMF's Session Context is always remote. In the existing deterministic `env-5gc-sim serve` process, all authoritative *simulated* domain facts remain in the one WorldStore; the new test peer is a **separate executable with no WorldStore/C2/C6 authority**. This is an independent test-peer role, not a new multi-world server profile.

## 4. Deployment and package boundary

Proposed implementation layout (not yet present):

```text
cmd/mock-amf/                  # independent process composition
internal/mockamf/
  sbi/                         # h2 server, h2 client, transport errors
  protocol/                    # contract-backed Nsmf / Namf adapters
  correlation/                 # SUPI / PSI / smContextRef transaction map
  scenario/                    # deterministic event scripts and clocks
  ledger/                      # peer events; no Runtime/Evidence authority
  fixtures/                    # reference vectors/oracles, not universal runtime payloads
tests/mock-amf/                # component / process / live E2E checks
docs/design/mock-amf-sbi-peer.md
```

Executable name `mock-amf` is provisional; it must not reuse `env-5gc-sim serve` startup or management listeners. No public Go `pkg/` or SDK is required.

Configuration responsibilities:

- Peer: bind address, local test identity, allowed peer origins, AMF callback apiRoot, Nsmf target apiRoot, scenario fixture, request limits and run epoch.
- Runner/Lab: start/stop the process, allocate ports, supply credentials, configure target and reset isolation.
- Target/NF: own its real service configuration and secrets; never write them into fixtures.
- Transport: local **h2c prior-knowledge** for the OpenAMSM test profile; optional TLS/HTTP2 only after a separately verified interoperability profile. HTTP/1.1 fallback is not implicit.

Keep management/ready endpoints in the test peer separate from SBI paths. A local operator interface for scenario loading and event inspection is allowed only as a test-control surface; do not expose it as an Agent Tool.

## 5. SBI interfaces and contract sources

The 3GPP/OpenAMSM **wire contract is authoritative**. This design lists logical operations and observed path families, not a competing OpenAPI. Exact body, enum, headers, ProblemDetails, response codes and binary content types must be resolved from the target OpenAMSM-compatible TS 29.502 / 29.518 OpenAPI and real fixture captures **before implementation**.

| Direction | Service and operation | Observed / expected path family | First slice |
| --- | --- | --- | --- |
| Mock AMF -> target | Nsmf_PDUSession CreateSMContext | `POST /nsmf-pdusession/v1/sm-contexts` | Required |
| Mock AMF -> target | Nsmf_PDUSession UpdateSMContext | `POST /nsmf-pdusession/v1/sm-contexts/{smContextRef}/modify` | Required |
| Mock AMF -> target | Nsmf_PDUSession ReleaseSMContext | `POST /nsmf-pdusession/v1/sm-contexts/{smContextRef}/release` | Required |
| target/SMF -> Mock AMF | Namf_Communication N1N2MessageTransfer | `/namf-comm/v1/ue-contexts/{ueContextId}/n1-n2-messages` | Required |
| Mock AMF -> SMF callback | N1N2 transfer failure notification | Callback URI from actual request/config; no hard-coded invented route | Required for failure scenario |
| Mock AMF -> target | Retrieve/other SM Context operations | Target OpenAPI dependent | Deferred |
| Other | UE registration, N1 NAS and NGAP emulation | Full AMF/RAN protocol stack | Out of scope |

Nsmf request/response must preserve 3GPP content shape. Where N1/N2 is binary, retain the original bytes and `multipart/related` `Content-Id` references. Do **not** replace binary SBI bodies with a proprietary JSON Base64 envelope. Preserve original wire request ID and HTTP status and do not normalize an error into success.

The Namf service's actual configured apiRoot is supplied explicitly. NW-Agent's existing `namf-comm` relay may be pointed at it; this peer **does not require** source-code modifications to the real OpenAMSM AMF or SMF.

### 5.1 Protocol generation ownership: NAS in Client Tools, N2 Transfer in Mock AMF

A **golden binary is a regression vector, not the universal test request**. Tests freeze semantic inputs, the supported protocol revision, codec revision, expected normalized semantics and reference vectors; they generate the actual bytes from the current scenario/transaction.

| Content | Production path | Mock AMF test path | Owner |
| --- | --- | --- | --- |
| N1 5GSM NAS | Host retains the **exact original N1 bytes** from the inbound SBI multipart, uses a typed decoder when needed, and passes original bytes to the authoritative OpenAMSM handling boundary | Generate the N1 5GSM request from constrained scenario data (PSI, PTI, PDU Session Type, SSC Mode, supported optional IEs such as ePCO), encode afresh and verify decode round-trip | Reusable 5GSM codec in `ca-client-tools`; Host owns original-byte artifact lifecycle |
| N2 NGAP SM Transfer | Host/Client Tools validate SBI multipart references and forward N2 bytes **opaqely**; real OpenAMSM AMF/SMF parses and handles the network-side semantics | For successful establishment, build the narrow **PDU Session Resource Setup Response Transfer** with current RAN address, GTP-TEID and applicable QoS Flow IDs; encode APER with a verified fixture/template builder | `env-5gc-sim` Mock AMF test peer, not production `ca-client-tools` |
| SBI HTTP/2 JSON + binary/multipart | Current `ca-client-tools` trusted transport/Payload Engine and Host artifact channel | Construct the actual Nsmf/Namf wire message with correct root refs, Content-IDs and fresh N1/N2 part bytes | Existing transport/payload authorities; no second body contract |

**N1 scope:** The first-slice codec is for **5GSM session management**, not a complete 5GMM NAS registration/security stack. `supi`, `dnn` and `sNssai` in the Nsmf Create JSON are not automatically re-encoded as mandatory fields of the 5GSM PDU Session Establishment Request. Follow the exact TS 24.501 IE conditions and the pinned OpenAMSM 5GSM handler. Invalid or unsupported optional IEs must fail closed. For reproducibility a test may fix input parameters, PTI and any deterministic seed, without hardcoding a universal N1 byte array.

**Existing dependency:** [ca-client-tools#18](https://github.com/odango-chan/ca-client-tools/issues/18) already tracks scoped N1 5GSM **decode**, preservation of the original N1 artifact and private Owner ingestion. Deterministic **encode** for simulator-created requests is a proposed extension to that protocol scope, not a claim that a codec or callable has shipped. Mock AMF cannot import `ca-client-tools/internal/*`; implementation must expose and qualify a narrow versioned protocol-only client/API if reuse is required. Encoding is **not** automatically an Agent-callable Tool or a Production mutation capability.

**N2 scope:** Do **not** introduce a complete NGAP codec or NGAP/SCTP stack into `ca-client-tools` for this use case. The production Host needs Content-ID/media/length/digest validation, **not** deep N2 parsing to perform the AMF–SMF SBI handoff. For the positive simulator test, a single frozen APER binary is valid only when every relevant RAN address, TEID, QFI and transfer IE is identical. Multi-UE, multi-session or changed transport addresses require binding those values into an ASN.1 structure and re-encoding; never patch arbitrary APER byte offsets or claim dynamic coverage from one hardcoded sample.

OpenAMSM includes reference builders at `upstream/openamsm/tests/common/ngap-build.c::testngap_build_pdu_session_resource_setup_response_trasfer` and the consuming parser at `src/smf/ngap-handler.c::ngap_handle_pdu_session_resource_setup_response_transfer`. Use the pinned source/fixtures as differential acceptance oracles. It is acceptable to implement only this **N2 Transfer** IE and not any complete outer NGAP message; the SBI payload has an N2 SM Transfer, not an NGAP/SCTP network connection.

**Future decision:** Add production NGAP decode to `ca-client-tools` only if a concrete Host routing/admission decision needs an N2 IE, and only with an explicit 3GPP contract, owned API and tests. No such production requirement is established for the P0 Mock AMF scenario.

### 5.2 Contract-accurate Create and valid N2 response

The real OpenAMSM `src/amf/nsmf-build.c::amf_nsmf_pdusession_build_create_sm_context` populates `supi`, `pduSessionId`, `dnn`, `sNssai`, `servingNfId`, `guami`, `servingNetwork`, `anType`, `ratType`, NR `ueLocation`, `smContextStatusUri` and `n1SmMsg` with the original binary N1 `5gnas-sm` multipart reference, subject to conditions. **These are fields seen in the actual builder, not a claim that all are unconditionally mandatory under every 3GPP version.** A minimal JSON that passes a lenient facade is not enough; a real OpenAMSM SMF must accept the same validated multipart fixture.

OpenAMSM's `src/smf/mas/ssm/ssm_ran.c` keeps `SIGNAL_UE_AN` pending until it sees an actual **RAN F-TEID**. Namf N1N2MessageTransfer HTTP 200/201 by itself does **not** prove setup completion. P0 must supply valid binary **NGAP PDU Session Resource Setup Response Transfer** via multipart UpdateSMContext with `n2SmInfoType=PDU_RES_SETUP_RSP`, matching `n2SmInfo` Content-Id, an explicit RAN transport address and nonzero GTP-TEID. Use a narrow NGAP N2 Transfer ASN.1 APER encoder/template builder, with frozen golden binaries only as compatibility oracles (or for a strictly identical single-session fixture). Evidence must show the real SMF consumed it and advanced its SSM/MAS step; traffic/UP reachability remains `NOT_RUN` without an actual user-plane probe.

**Two distinct Locations:** Nsmf Create `Location` is the SM Context resource URI. A Namf N1N2 transfer's own response may yield a separate N1N2 resource URI used as `n1n2MsgDataUri` for failure-notification correlation. These are never interchangeable. A Namf 202/paging condition is not the same success path as a CM-CONNECTED 200/201 response.

**Two distinct callbacks:** the AMF includes `smContextStatusUri` in Create and must expose the corresponding **SM Context status notification** receiver if the SMF issues one. A failed N1N2 transfer is notified **outbound from Mock AMF** to the NF consumer's `n1n2FailureTxfNotifURI`, if provided in the original Namf request and applicable to the scenario. Preserve their individual callback shapes, conditions and status codes. OpenAMSM SSM may ACK a FailureNotification while keeping the frame pending; successful callback delivery does not prove a session release.

## 6. Session correlation and local state

### 6.1 Identities

The peer uses **per-run, per-session** correlation. Minimum key:

```text
runEpoch
  + SUPI (target wire representation)
  + pduSessionId
  + smContextRef (after Create Location is bound)
  + original request / callback correlation reference where available
```

- Before Create returns Location, maintain a provisional correlation for `(runEpoch, SUPI, pduSessionId, createRequestId)`. Do not use the "latest UE" or "last session" heuristic.
- Bind `smContextRef` from the actual Create response Location/contract, never fabricate a successful SMF ref.
- For repeated SUPI+PSI procedures, retain transaction-instance identity so a prior run's callback cannot satisfy the next run.
- Multiple PDU Sessions per UE and concurrent UEs are permitted. A missing/ambiguous key is a recorded rejected event, not an implicit first match.
- The real OpenAMSM SBI commonly carries `imsi-...` SUPI whereas the existing `env-5gc-sim` C2 owner state uses unprefixed SUPI anchors. No shared heuristic conversion: scenario fixture must declare the target wire identity explicitly; any future bridge is a separately tested boundary mapping and never a rewrite of owner contract.

### 6.2 Local state model

The peer models local protocol progress only:

```text
PRESEEDED_ACCESS
  -> CREATE_SENT
  -> SM_CONTEXT_BOUND
  -> N1N2_RECEIVED
  -> UPDATE_SENT
  -> UPDATE_ACKNOWLEDGED
  -> RELEASE_SENT -> RELEASE_ACKNOWLEDGED
       \-> ERROR / ABORTED
```

`PRESEEDED_ACCESS` means a trusted fixture says the UE is registered and in the required CM/access condition. It is **not** an additional Skill business precondition checked after a Create request has already arrived from AMF. Registration and NAS security are not simulated in P0.

A Namf request may arrive before the Create response is processed, because the current NW-Agent can return 201/Location and continue SIGNAL asynchronously. The peer must support a **bounded** unmatched-callback buffer, attach it only on exact correlation, and reject on expiry or ambiguity. It must not block an HTTP/2 stream indefinitely waiting for the downstream update.

### 6.3 Event isolation and reset

Each scenario run has an opaque `runEpoch`, but **this is local metadata and does not appear on ordinary SBI messages**. Reset must clear associations, rotate/drain the externally reachable listener or callback apiRoot/port as appropriate, and reject any callback without an exact unambiguous on-wire transaction match. Two indistinguishable old/new wire requests cannot be separated by an internal epoch check alone: reject/quarantine instead of silently consuming the wrong one. Keep bounded tombstones and do not recycle an old `smContextRef` into a new run while prior traffic can still arrive.

- One HTTP/2 connection may carry concurrent streams. The connection or stream ID alone is not the 5GC session key.
- Event/association queues have finite capacity and deterministic ordering.
- Duplicates remain visible as separate received events. Deduplication is allowed only on a contract-backed semantic request identity; never on timestamp proximity or similar body content.
- Cancel/timeout **and successful consumption** both establish completed-event fencing; a replay from an earlier wait/callback cannot satisfy the next scenario step.
- No autonomous silent retries after an ambiguous update or loss of response. Reconcile from real SMF state or let the runner decide a safe action.

## 7. Scenario and timing model

The first slice uses explicit scenario actions and deterministic triggers. Application-level behavior options include accepting N1N2, deliberately rejecting it, returning an error, withholding a response, invoking the standard failure callback and generating a subsequent UpdateSMContext with contract-correct N2 information.

Network packet loss/delay/reorder is **not** implemented by pretending the peer owns Fabric. Where byte-accurate transport faults are required, run through the owner Network Fault/Fabric path and retain its receipts. A peer-side "defer application response" is labelled **application behavior**, not a Fabric drop.

The runner controls scenario advancement through explicit events, virtual/declarative ticks or an injected deterministic clock; wall-clock sleeps cannot be used as the authority for test order. HTTP transport timeouts remain bounded implementation mechanics, distinct from domain event deadlines.

### 7.1 Illustrative scenario fixture (not a frozen schema)

```yaml
scenario: pdu-establish-success
transport: h2c
target: nsmf-pdusession
routing: openamsm_agent_step_override  # alternative: location_follow
ue:
  supi: "imsi-999700000000001"  # explicit OpenAMSM wire form
  pduSessionId: 1
  dnn: internet
  sNssai:
    sst: 1
    sd: "000001"
nas5gsm:
  message: PduSessionEstablishmentRequest
  pti: 1
  pduSessionType: IPV4
  sscMode: 1
  epco: []                     # optional IEs for this test
ngapN2:
  setupResponseTransfer:
    ranAddress: 127.0.0.8
    ranTeid: 1001
    qosFlowIds: [1]            # bind to the actual N2 setup request
access:
  registration: preseeded
  cm: connected
steps:
  - send: CreateSMContext
  - expect: N1N2MessageTransfer
  - respond: accept
  - send: UpdateSMContext  # N2 binary PDU_RES_SETUP_RSP + test RAN F-TEID
  - assert: real-smf-session-established
```

This YAML is explanatory, **not** a released public scenario machine contract. An implementation must define and version its own test-control schema. `nas5gsm` inputs are encoded into N1 by a pinned 5GSM codec; `ngapN2` values are encoded into a narrow N2 Transfer by the Mock AMF test peer. The actual protocol body/IE constraints must be checked against the pinned OpenAMSM and 3GPP contracts. An OpenAMSM reference binary remains a regression vector, not the only permissible runtime bytes. `assert` is evaluated by the owning runner using real SMF/MAS reads, not by trusting the Mock AMF's local state.

## 8. Required end-to-end interactions

### 8.1 Establish success

1. Runner provisions real OpenAMSM SMF/MAS/UPF and required NFs, plus Mock AMF on a run-isolated callback endpoint, then selects exactly one target and an explicit Nsmf routing profile.
2. Trusted setup supplies a registered/CM-CONNECTED AMF-side UE fixture plus the real backend subscription. Mock AMF **dynamically encodes N1 5GSM** from the scenario, checks the decoded semantics, and sends OpenAMSM-validated multipart CreateSMContext containing the generated bytes; not a static global NAS sample or empty JSON envelope.
3. Record the Create status and **full Location**; bind the SM Context reference and resolve the effective Update/Release destination according to the selected routing profile.
4. Target/real SMF sends standard Namf N1N2MessageTransfer to the configured Mock AMF apiRoot.
5. Peer validates N1/N2 multipart and correlation, sends a valid Namf response, builds a **session-bound NGAP N2 Setup Response Transfer** using the scenario's RAN address/TEID and negotiated flow(s), then sends multipart UpdateSMContext with `n2SmInfoType=PDU_RES_SETUP_RSP` and matching Content-ID to the selected effective destination.
6. Verify that real SMF parses the N2 information, binds the RAN F-TEID and resumes the waiting SSM/MAS operation. Namf 2xx alone is not proof.
7. Independent real SMF QueryContext and NF/N4 reads confirm the terminal session state. `AVAILABLE` alone is not establishment proof; without an actual data-plane probe, UE traffic reachability is **NOT_RUN**.

Expected evidence includes Create/Location, effective Update destination, Namf request/response, byte-exact N2 response and parsed RAN F-TEID, Update response, MAS operation trace, real session read, and exact request/callback correlation references.

### 8.2 Release and modify

**Routing gate:** Release and business Modify must use the scenario's selected effective destination. With ordinary `location_follow`, an SMF `Location` may bypass NW-Agent; in `agent_step` mode the real SMF deliberately rejects some direct business Update/Release. With `openamsm_agent_step_override`, the correct parity path is to rewrite apiRoot to NW-Agent, as the actual OpenAMSM AMF does. Record either outcome explicitly and do not count a direct-to-SMF completion Update as successful Agent business orchestration.

Release must call the actual Nsmf Release operation and independently verify authoritative SMF cleanup (including the expected lifecycle and absence/retention semantics). Modify must be driven by a specific contract-correct update condition; a generic empty Update is insufficient to certify a modify path. Neither path may be marked PASS solely because the Mock AMF replied with HTTP 2xx.

### 8.3 Negative and concurrency scenarios

| Case ID | Scenario | Required assertion |
| --- | --- | --- |
| AMF-01 | Establish success | Valid N1/N2 binary and RAN F-TEID; exact Create/Namf/Update sequence; real SMF terminal state |
| AMF-02 | Release success | Correct Release and independent cleanup state |
| AMF-03 | N1N2 reject / FailureNotify | Correct callback semantics; target/SMF failure handling; no false success |
| AMF-04 | Application-level delayed reply | Bounded wait/cancel and eventual event handling, no invented network fault receipt |
| AMF-05 | Duplicate N1N2 or Update | Duplicate recorded; no cross-step consumption or silent extra side effect |
| AMF-06 | Two UEs / two sessions | No SUPI/PSI/SM Context mix-up under concurrent HTTP/2 streams |
| AMF-07 | Same UE sequential transactions | Old callback cannot satisfy a new transaction; indistinguishable wire traffic rejected |
| AMF-08 | Reset during outstanding callback | Rotated external callback endpoint and exact wire fence isolate old traffic; new run unchanged |
| AMF-09 | Invalid identity/ref/multipart | Fail closed with protocol-correct error, no dispatch to unrelated session |
| AMF-10 | NW-Agent vs CA Agent parity | Same fixture and real SMF; semantic comparison plus explicit differing effects |
| AMF-11 | Transport response lost after side effect | Outcome ambiguity retained; no blind retry; real SMF reconciliation |
| AMF-12 | Modify with specific update | Correct Update contract and real modified state |

**P0:** AMF-01, 02 (lab routing override), 03, 05, 06, 07, 08, 09, 13, 14, with semantic-input NAS encode/decode round-trip and narrow NGAP N2 Transfer encode plus real SMF decode verification. AMF-10 is blocked until CA Agent Host has verified HTTP/2 SBI ingress.  
**P1:** AMF-04, 11, 12 and expanded failure variants; AMF-10 end-to-end parity after CA Agent readiness.

These are **proposed case IDs** local to this design, not additions to the old S0–S7 canonical matrix and not evidence that any case has run.

### 8.4 Additional mandatory review scenarios

| Case ID | Scenario | Required assertion |
| --- | --- | --- |
| AMF-13 | Nsmf `Location` follow versus OpenAMSM Scheme C override | Both logical resource URI and effective network destination recorded; mismatched profile fails explicitly |
| AMF-14 | SM Context status callback | Real callback to the AMF-provided `smContextStatusUri` is received and correlated; no fabricated notification |

AMF-13, AMF-14 and binary N2 setup-response encode/decode are **P0** acceptance gates, along with the existing P0 cases. All case IDs remain **proposed / NOT_RUN**.

## 9. Test harness, evidence and comparison

Each run must retain:

- Exact source identity (repo/commit/tag), **routing profile**, scenario and N2 binary fixture digests, configured target, OpenAMSM build identity, runtime start/end, peer run epoch and actual callback endpoint identity.
- HTTP/2 method, path, status, stream-local transport identity, **Create Location / logicalSmContextUri / effectiveRequestUri**, relevant content-type/Content-Id, N2 binary/RAN F-TEID, sanitized fixture digest and trace timestamps/order.
- Exact `SUPI`, `pduSessionId`, `smContextRef`, request/callback correlation, per-event disposition and peer-ledger sequence.
- The target's MAS invocation/evidence trace where available, plus real SMF/MAS state queries with their authoritative status/keys.
- Explicit account of application-script behavior versus Fabric-owner network fault receipts if a Fabric lane was used.
- An independent assertion report showing PASS/FAIL/BLOCKED for each criterion and missing evidence, not a success bit emitted by Mock AMF.

The runner compares **semantic** results rather than demanding byte-identical internal workflows. NW-Agent currently uses `oes-dsl/1.3` with a step cursor; CA Agent uses CA-SL Procedure/Runtime. **Run baseline and candidate separately against the same pinned OpenAMSM build, with full cleanup and reseed between runs**, not as simultaneous controllers of one session. Report routing-profile and outbound effects separately; external SBI and authoritative SMF outcomes must be independently observed.

Comparison must distinguish: transport accepted; Nsmf request accepted; MAS Operation committed; terminal SMF state observed; Runtime Outcome/Evidence (if applicable); and actual user-plane connectivity. These are not interchangeable.

## 10. Boundaries, security and failure policy

- Bind on loopback by default. External bind requires explicit operator configuration and authenticated transport or isolated lab network.
- No production subscriber data or credentials in fixtures or logs. Redact headers/tokens, sensitive body sections and any subscriber identifiers in published evidence.
- No privileged introspection of SMF private State, no writing to real SMF memory, no bypassing OpenAMSM's query/invoke access control.
- Reject unexpected origin, unknown operation/path, oversized multipart, inconsistent Content-Id, unsupported method, ambiguous correlation and unallowlisted callback destination; permit only explicit lab NF callback hosts to prevent callback-driven SSRF.
- Network disconnect/timeout never implies backend `NOT_COMMITTED` and never authorizes automatic retry.
- Bounded queues and clean process shutdown are mandatory. Any outstanding run is reported incomplete on abrupt restart; no imaginary durable recovery.
- Do not introduce new test-only source patches into real OpenAMSM for this peer. Existing documented `agent_step` configuration and its AMF-side URI rewrite are permitted in the isolated lab, but must be recorded in run evidence.

## 11. Implementation sequence and gates

| Stage | Deliverable | Gate |
| --- | --- | --- |
| D0 | Accept design; pin OpenAMSM source, TS 24.501/29.502/29.518/38.413 relevant contracts and reference vectors, Nsmf routing and callback behavior | Confirm semantic NAS generator inputs, N2 Transfer builder scope and production/pass-through ownership |
| D1 | Isolated HTTP/2 peer, identity/correlation, scenario engine | Real h2c client/server integration, deterministic unit tests, malformed payload rejection |
| D2 | Nsmf Create/Update/Release, dynamic 5GSM N1 from Client Tools codec, narrow N2 transfer from Mock AMF, callbacks and correlation isolation | AMF-01/02/03/05/06/07/08/09/13/14 component + process PASS; reference-vector/differential codec checks |
| D3 | Live real OpenAMSM against NW-Agent | Use recorded `openamsm_agent_step_override`, binary N2 F-TEID and true SMF readback; no unsupported E2E claim |
| D4 | Live real OpenAMSM against CA Agent Host | First confirm Host's HTTP/2 SBI compatibility; same fixture/evidence comparison, AMF-10 |
| D5 | Extended scenarios, optional Fabric-mediated fault, recovery diagnostics | AMF-04/11/12 and explicit owner Network Observation where applicable |

Do not merge D1/D2 into the old `serve` process or change canonical C2/C6 schemas to satisfy D3/D4. Implement new peer-only machine contracts after D0 approval; publish/version the scenario control schema only when a concrete consumer requires it.

### 11.1 Review questions before D1

**P0 additions from formal review:** Pin OpenAMSM `src/amf/sbi-path.c` `agent_step` URI rewrite and both routing profiles; pin `src/amf/nsmf-build.c` full Create multipart and `smContextStatusUri`; validate dynamically generated NAS against pinned OpenAMSM reference vectors, and a narrow NGAP N2 PDU Session Resource Setup Response Transfer builder against the actual OpenAMSM parser; distinguish Namf N1N2 transfer Location from Nsmf Create Location. These are required before claiming a real Establish PASS. Confirm CA Agent Host's HTTP/2 SBI ingress and its Location/Modify/Release semantics independently; unverified readiness is `BLOCKED`.

1. Which pinned TS 29.502 / TS 29.518 OpenAPI version and OpenAMSM build/fixture set is used for the first run? (Must verify the target; no protocol version chosen by prose alone.)
2. What exact callback URI and N1/N2 success/failure payload combinations does the OpenAMSM build emit? Verify by recording the existing real AMF interchange; do not infer only from a façade spec.
3. Does CA Agent Host expose the 3GPP SBI Nsmf endpoint in HTTP/2 now? If not, mark D4 `BLOCKED` until it does. An HTTP/1-to-2 compatibility proxy does not meet parity.
4. Who owns the actual runner and Lab composition for D3/D4? Mock AMF must remain runnable without either target.
5. Does `env-fabric` support the desired SBI test topology? If not, keep first-slice application-level failure cases distinct and defer transport fault qualification.

## 12. Decision record (Proposed)

**Choose:** One repository, separate SBI test-peer process; dynamically encode scenario-driven NAS 5GSM using the scoped Client Tools codec, retain fixed vectors as regression oracles, and build only the N2 Transfer needed for testing inside Mock AMF. The production Host/Client Tools route N2 opaquely. Keep contract-backed 3GPP Nsmf/Namf messages, explicit routing profiles, run isolation and authoritative real SMF readback.

**Reject:**

- Adding Mock AMF inside OpenAMSM's NW-Agent (consumer coupling).
- Having Mock AMF directly mutate real SMF state or fabricate QueryContext results (false E2E).
- Adding an alternative WorldStore or C2/C6 source-fact API for the real-peer mode (duplicate authority).
- Treating a Namf forwarding relay as a functional Mock AMF (no UE/access response behavior).
- Implementing fault receipts inside the peer or claiming network drop from an application timeout.
- Falling back to HTTP/1.1 or test-only custom JSON in lieu of real SBI.
- Treating Namf HTTP 2xx as proof of the RAN F-TEID or successful SMF session establishment.
- Treating a local `runEpoch` as a wire-visible epoch, or silently rewiring Nsmf `Location` without an explicit test profile.

## 13. References

- [OpenAMSM AMF Scheme C Nsmf route rewriting](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/src/amf/sbi-path.c)
- [OpenAMSM AMF Create/Update/Release and callback builder](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/src/amf/nsmf-build.c)
- [OpenAMSM MAS SSM N1/N2 RAN F-TEID handling](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/src/smf/mas/ssm/ssm_ran.c)
- [OpenAMSM direct Nsmf business Update/Release guard](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/src/smf/nsmf-handler.c)

- [env-5gc-sim architecture](../architecture/env-5gc-sim-architecture.md)
- [One Process One World](../decisions/ADR-0004-one-process-one-world.md)
- [HTTP/JSON owner API](../decisions/ADR-0005-http-json-owner-api.md)
- [Open5GS semantic alignment](open5gs-alignment.md)
- [Process and bindings](process-and-bindings.md)
- [Network Observation / Fabric boundary](network-observation-and-service-fabric.md)
- [OpenAMSM NW-Agent README](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/tools/nw-agent/README.md)
- [NW-Agent orchestration engine](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/tools/nw-agent/orch_engine.py)
- [Namf relay note](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/tools/nw-agent/openapi/Nnwagent_Relay.md)
- [Nsmf façade proposal implemented in NW-Agent](https://github.com/odango-chan/env-openamsm/blob/main/upstream/openamsm/tools/nw-agent/openapi/Nnwagent_NsmfFacade.yaml)
- [Real OpenAMSM acceptance evidence](https://github.com/odango-chan/env-openamsm/blob/main/docs/acceptance-20261117.md)
