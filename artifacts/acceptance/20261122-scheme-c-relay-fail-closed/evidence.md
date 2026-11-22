# Scheme C Relay fail-closed — PASS (2026-11-22)

Gate: **`SCHEME_C_RELAY_FAIL_CLOSED` PASS**

Owner change: `env-openamsm#22`, PR #21, patch `0010-relay-fail-closed.patch`
(branch `feat/owner-qos-delta` @ `008a75f`, base `778a1e8` + patches
`0001,0006-0010`, build patch identity
`cf6ee0bd9ac896900d48c0bce2ec19966dc201b2471d82de28beef383e34cef0`).

Topology: Mock AMF (real N1 `0xC9`) → mandatory SCP → NW-Agent facade
(`agent_step`) → real OpenAMSM SMF/UPF. The SMF sends N1/N2 through the
configured Agent Relay; a deterministic Namf stub in front of the Mock AMF
injects the negative answers without touching the establishment transfer.

## Gate runs (isolated `ac` profile, 127.0.2.0/24)

| Run | Relay answer for the Modify transfer | Observed | Verdict |
| --- | --- | --- | --- |
| `accept/` | `200 N1_N2_TRANSFER_INITIATED` (real Mock AMF) | `await_namf` → `applied`; UE Modify scenario PASS; `/pdu-info` QFI 1/5QI 9, GBR 200/400 kbps, MBR 500/1000 kbps; PFCP 50/51 + 52/53 | **PASS** |
| `reject/` | `200 N1_MSG_NOT_TRANSFERRED` | `await_namf` → `n1n2_failed`, **no** `applied`; UE Modification Request fails with `502 E_SOUTHBOUND`; PFCP delta applied before the failure is retained (no rollback); `/pdu-info` still 200/400 & 500/1000 | **EXPECTED_FAILURE** |
| `hang/` | no answer; a late `200 N1_N2_TRANSFER_INITIATED` at 15 s | SBI client-wait timeout at 10.0 s → `n1n2_failed`, **no** `applied`; UE Modification Request fails with `502 E_SOUTHBOUND`; the late 200 does not resurrect the delta | **EXPECTED_FAILURE** |

The accept run's MAS trace orders `QOS_DELTA await_namf` before
`QOS_DELTA applied` (real Transfer ack, ~14 ms), which is exactly the new
fail-closed gate. Negative runs never contain an `applied` event.

## Evidence map

- `accept/`: `run-manifest.json`, `mock-amf.stdout.txt` (scenario PASS),
  `mas-trace.ndjson`, `smf-window.log`, `pfcp.pcap`/`pfcp-summary.txt`
  (PFCP 50/51 and three 52/53 exchanges), `upf-metrics-after.txt`.
- `reject/`, `hang/`: same set plus `stub-amf.log`; the mock scenario fails at
  `ue-modify-request` with the 502 detail, and the SMF window contains
  `QoS delta Namf transfer rejected` / `N1N2 transfer timeout; QoS delta fails closed`.
- `harness/`: `run_scheme_c.py` (orchestrator), `stub_amf.py` (Namf
  reject/hang injection), `mock-amf.sha256`.
- `build-identity.json`, `patch/0010-relay-fail-closed.patch` + `SHA256SUMS`.
- Unit coverage: `tests/smf-oes/smf-oes-catalog::qos-delta-test` PASS, including
  `test_qos_delta_namf_response_requires_handoff`,
  `test_qos_delta_namf_correlation_error_fails_closed`,
  `test_qos_delta_namf_reject_fails_closed`,
  `test_qos_delta_namf_accept_completes_once` (log: `harness/qos-delta-test.log`).
  The standard runtime build still excludes the `tests` subdir; the suite was
  built from the patched staged source with tests enabled and the abts list
  filtered to this suite (unrelated suites fail/segfault on this host).

## Not claimed

Scheme C UE Release (pure MAS), network-requested `ReleaseSMContext` cleanup,
CA Agent/provider/skill E2E and CI. `SCHEME_C_NW_AGENT_MODIFY_E2E` remains PASS
(evidence `../20261122-scheme-c-ue-modify/`); this directory only adds the
fail-closed convergence of its relay path.
