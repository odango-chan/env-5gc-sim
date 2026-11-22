# Scheme C UE Modify E2E — PASS (2026-11-22)

Gate: **`SCHEME_C_NW_AGENT_MODIFY_E2E` PASS**

Topology: Mock AMF (real N1 `0xC9`) → SCP → NW-Agent facade (`agent_step`) →
`SSM.SIGNAL_UE_AN(parse_n1)` → `UPN.MODIFY_UP_SESSION(qos_flows_delta)` → real
OpenAMSM SMF/UPF. Isolation profile `ac`, shared local/D5 stacks untouched.

| Item | Observed |
| --- | --- |
| UE N1 request | real `0xC9`, 33 bytes, QFI 1, GFBR 200/400 kbps, MFBR 500/1000 kbps |
| SMF command | N1 `0xCB`, 33 bytes, authorized 5QI 9 + exact bitrates |
| N2 | `PDU_RES_MOD_REQ` QFI 1 → `PDU_RES_MOD_RSP` 204 |
| PFCP | 50/51; 52/53 Update QER id 1: MBR UL 500 / DL 1000, GBR UL 200 / DL 400; additional 52/53 from the native N2 continuation |
| Independent `/pdu-info` | PSI 6 active, QFI 1/5QI 9, `gbr_ul=200000, gbr_dl=400000, mbr_ul=500000, mbr_dl=1000000` |
| UPF | session 1, qosflows 1 |
| Peer steps | all PASS including `await-modify-command` (no Complete before the real command) |

## Owner changes exercised
`0006` typed UPN QoS delta, `0007` SSM read-only N1 parse, `0008` NW-Agent
Scheme C modify orchestration (0xC9 → parse → UPN; 0xCC/N2 MOD_RSP forwarded as
native continuations), `0009` non-GBR bitrate-only parity with Scheme A.

## Known residuals
- `mas_ssm_n1n2_transfer` still reports success without checking the relay
  response; UPN can claim `n1n2_dispatched=1` even if the relay rejects. This
  run's relay accepted, but fail-closed hardening is still required.
- Scheme C UE Release, network-requested release and CA Agent gates remain
  NOT_RUN.
