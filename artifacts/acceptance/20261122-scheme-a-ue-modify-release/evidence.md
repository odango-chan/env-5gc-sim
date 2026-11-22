# Scheme A UE Modify / Release — real OpenAMSM (2026-11-22)

Status: **`SCHEME_A_UE_MODIFY_NATIVE_E2E` PASS**, **`SCHEME_A_UE_RELEASE_NATIVE_E2E` PASS**.
Real OpenAMSM SMF/UPF/MAS, mandatory SCP, Mock AMF only as the AMF/RAN/UE protocol peer.
Both runs use the same final Mock AMF binary and the same isolated `ac` stack build
(`patch identity c42d245c…`); the stack was restarted between Modify and Release so the
Release `/pdu-info` assertion is unambiguous.

## Topology

```
Mock AMF (UE/RAN) --N1/N2 over Nsmf--> SCP 127.0.2.200 --target 127.0.2.4--> OpenAMSM SMF
                                                                             |  N4 PFCP
                                                                             v
                                                                          UPF 127.0.2.7
NW-Agent plan service 127.0.0.1:18093 (plan_provider=agent, fallback_on_error=false)
```

The shared 11-NF (`127.0.0.x`) and D5 (`127.0.1.x`) stacks were not touched. The `ac`
stack uses `127.0.2.0/24`, UPF subnet `10.47.0.0/16` and MongoDB database `open5gs_ac`.

## 1. UE Modify (`a-modify/`)

| Assertion | Observed |
| --- | --- |
| UE N1 PDU Session Modification Request | `0xc9`, 33 bytes, sha256 `21c9f0f9…581f6b` |
| Requested content | QFI 1, GFBR UL/DL 200/400 kbps, MFBR UL/DL 500/1000 kbps |
| SMF N1 Modification Command | `0xcb`, 33 bytes, sha256 `aa64cc70…3ea142`, PSI 6 / PTI 1 / QFI 1 |
| Authorized values | 5QI 9, GFBR 200/400 kbps, MFBR 500/1000 kbps (exact) |
| N2 Modify Request | `PDU_RES_MOD_REQ`, 30 bytes, shasum `6d8ba6ab…d74ba2e8`, QFI 1 |
| UE/N2 completion | Modification Complete `204`, N2 Modify Response `204` |
| PFCP | 50/51 establishment, three 52/53 exchanges; frame 11 `Update QER` id 1 with **MBR UL 500 / DL 1000**, **GBR UL 200 / DL 400**, Cause accepted in frame 12 |
| Independent SMF read | `/pdu-info` PSI 6 `pdu_state=active`, QFI 1 / 5QI 9, gNB `10.10.0.8:1001`, UPF `127.0.2.7` |
| Independent UPF read | `fivegs_upffunction_upf_sessionnbr 1`, `upf_qosflows{dnn="internet"} 1` |

Evidence: `result.json`, `pfcp.pcap`, `pfcp-messages.tsv`, `pfcp-qer.tsv`,
`smf-pdu-info-after.json`, `upf-metrics-after.txt`, `smf-window.log`, `upf-window.log`.

## 2. UE Release (`a-release/`)

| Assertion | Observed |
| --- | --- |
| UE N1 Release Request / Complete | `0xd1` → SMF `0xd3` Release Command; `0xd4` complete; N2 `PDU_RES_REL_CMD`/`PDU_RES_REL_RSP`; statuses 200/204 |
| PFCP | 50/51, 52/53 (setup response), exactly one **54/55** deletion pair |
| SMF context | `/pdu-info` **empty**; `[Removed] Number of SMF-Sessions is now 0`; no duplicate cleanup |
| UPF | `fivegs_upffunction_upf_sessionnbr 0`, `upf_qosflows{dnn="internet"} 0` |

Evidence: `result.json`, `pfcp.pcap`, `pfcp-messages.tsv`, `smf-pdu-info-after.json`,
`upf-metrics-after.txt`, `smf-window.log`, `upf-window.log`.

## 3. Native fixes required for the A gates

Unmodified `env-openamsm` main could establish and modify a session but could not complete
the UE-requested release: the release plan had no `start_inputs.trigger`, OES did not seed
the delete trigger, the release plan's `async_ok` step parked forever, `smf_oes_finish_release`
called `SMF_SESS_CLEAR` while OES still owned the session, and a UE release Update could start
a Modify workflow. The acceptance build applies four minimal native patches
(`openamsm-patches/`, patch identity `c42d245c…`):

1. `0002` skip a business Modify plan for N1 release request/complete and N2 `PDU_RES_REL_RSP`;
2. `0003` declare the release plan's `trigger` start input and seed it from the release intent;
3. `0004` honour `async_ok` so a parked optional step cannot hold the release workflow;
4. `0005` release the OES instance before `SMF_SESS_CLEAR`.

The Scheme C-only NW-Agent forwarding patch from `env-openamsm#12` is **not** part of this
build; Scheme C release remains open and separately tracked.

## 4. Not claimed

Scheme C NW-Agent modify/release parity, pure MAS release orchestration, network-requested
`ReleaseSMContext` cleanup (`env-openamsm#10`), CA Agent E2E, and CI (CI unavailable).
The SMF's post-release SmContextStatusNotification got HTTP 500 after the context was already
removed; no duplicate cleanup occurred.
