# Scheme C UE Release — TS 23.502 §4.3.4.2 conformance determination and same-build E2E (2026-11-23)

This evidence set supports the final protocol-conformance determination for the
Scheme C UE-requested PDU Session Release. It uses the **same final owner
build** as `../20261123-scheme-c-reconcile/`; there is **no owner source change**
in this round.

- Owner: `odango-chan/env-openamsm` PR #21, branch `feat/owner-qos-delta`,
  head `0ce6cf8`; patches `0001`, `0006`–`0021`.
- **`build_patch_identity`: `93fcace589c40fc589bdcca947ab2a9108220dd96a05bf5e74379a7a88f9212b`**
  (reproduced by `./bin/env-openamsm build` on the final head; build PASS).
- Upstream import `7dfe5a3db4d4bc920bfaa7b844b80336698f90f6c7086b060b93afa4c8556c8d`
  (the pristine digest; **not** the patched-build identity — key on
  `build_patch_identity`).
- Mock AMF `5cc130259d23394b734429a9736052a53abea7be3a0961b1f5a3cfd658e6370e`.
- Real `ac` stack: Mock AMF (real N1/N2) → mandatory SCP `127.0.2.200:7777` →
  NW-Agent Scheme C facade `127.0.0.1:18091` → real SMF `127.0.2.4:7777` /
  UPF `127.0.2.7:8805` / PCF / UDM / UDR on the isolated profile
  (`127.0.2.0/24`, UPF subnet `10.47.0.0/16`).
- No PR was merged, tagged or released at the time of this run.

## 1. Clause basis

Read from TS 23.502 V19.9.0 (2026-09), §4.3.4.1 and §4.3.4.2 (the same
clause/step reads recorded in `ca-skills#83` §2.3). The applicable sub-case is
the UE-requested release (step 1a), non-roaming/LBO, **UP connection active**,
**dynamic PCC applied**, one PDU Session.

Mandatory / conditional / concurrent / completion relations:

| ID | Relation | Class |
| --- | --- | --- |
| R1 | N4 Session Release Request/Response (2a/2b) per UPF, exactly once | mandatory occurrence |
| R2 | N1 PDU Session Release Command created for trigger 1a/1b/1d/1e | mandatory occurrence |
| R3 | N2 SM Resource Release request included **iff** the UP connection is activated ("shall" / "shall not") | mandatory conditional |
| R4 | N1 Release Complete (8–10) vs N2 Resource Release Ack (6–7): no ordering ("Steps 8-10 may happen before steps 6-7") | explicitly concurrent |
| R5 | Wait for the N1/N2 replies "as needed", then `Nsmf_PDUSession_SMContextStatusNotify` | completion gate |
| R6 | SM Policy Association Termination iff dynamic PCC | conditional occurrence |
| R7 | UDM SDM unsubscribe iff last PDU Session for (DNN, S-NSSAI) | conditional occurrence |
| R8 | `Nudm_UECM_Deregistration` | mandatory occurrence |
| R9 | All IP/UPF/access resources released; PCF and DN notified | completion |
| O1 | Figure/numbering places N4 (2) before the N1/N2 command (3) and PCF (12) after the replies (11); the step text states no relative-order "shall" | reference sequence |

## 2. Actual order on this build

`runs/normal/mas-trace.ndjson` (monotonic):

```
SSM parse 0xD1 -> SSM build N1 0xD3 + N2 PDU_RES_REL_CMD
N1 0xD4 / N2 PDU_RES_REL_RSP (either order)
both accepted -> PA.DELETE_SM_POLICY (npcf_smpolicy_delete)
              -> UPN.DELETE_UP_SESSION (real PFCP 54/55)
              -> SE.EMIT_EVENTS
              -> SC.RELEASE_SM_CONTEXT (UDM SDM unsub -> UDM UECM dereg -> clear)
```

`smf_status_notify_skipped=true` (no outbound AMF client in the Scheme C
topology).

## 3. Same-build real `ac` E2E

| Gate | Verdict | Evidence |
| --- | --- | --- |
| `SCHEME_C_UE_RELEASE_POSITIVE` | **PASS** | `runs/normal/run-manifest.json`; Mock AMF `status=PASS` all six steps; `/pdu-info` empty; UPF metric session 0; one real PFCP Session Deletion; SMF session removed |
| `SCHEME_C_UE_RELEASE_ORDERING_AND_DUPLICATES` | **PASS** | `runs/negative/checks.json`; early `0xD4` 409, duplicate `0xD1` 409, N2-first 204 without cleanup, duplicate N2 409, final clean release with one PFCP delete |
| `TS23502_4_3_4_2_CONFORMANCE_DETERMINATION` | **NO_MUST_FIX** | §1–§4 of this file; `ca-skills#83` §5.6 |

## 4. Determination

For the exercised configuration, **no mandatory relation R1–R9 is missing or
violated**; the explicit concurrency allowance R4 is honoured. The O1 sequencing
difference (signalling before N4; PCF before N4) is not backed by an explicit
relative-order "shall"; its observable consequences are disclosed (UP retained
until confirmation; a PCF failure can block the N4 release while failing closed;
no N1-not-transferred completion path). The conditional/topology gaps are
disclosed and not claimed:

1. inactive-UP branch (R3): N2 is built unconditionally;
2. step 11 status notification (R5): skipped without an AMF client;
3. last-session predicate (R7): gated on subscription state, not per-(DNN,S-NSSAI);
4. DN notification (R9): no DN entity in the `ac` topology;
5. failure ordering (O1): PCF termination precedes N4 release;
6. no N1-not-transferred completion path.

**No owner code change was made.** The converged build `93fcace…` is retained;
the PFCP `UNKNOWN` reconcile, exact transaction correlation, restart recovery,
finalize success gate and concurrency isolation are unchanged and were not
re-run here (they remain evidenced on the same build in
`../20261123-scheme-c-reconcile/`).

## 5. Reproduce

```
./bin/env-openamsm build                     # prints build patch identity 93fcace…
<venv>/bin/python \
  artifacts/acceptance/20261122-scheme-c-release-reliability/harness/run_scheme_c_release.py \
  --scenario  artifacts/acceptance/20261123-scheme-c-release-conformance/scenarios/release.yaml \
  --amf-profile artifacts/acceptance/20261123-scheme-c-release-conformance/amf-profile.json \
  --out artifacts/acceptance/20261123-scheme-c-release-conformance/runs/normal \
  --run-id conf-normal-01
<venv>/bin/python \
  artifacts/acceptance/20261122-scheme-c-release-reliability/harness/run_scheme_c_release_negative.py \
  --scenario  artifacts/acceptance/20261123-scheme-c-release-conformance/scenarios/negative-setup.yaml \
  --amf-profile artifacts/acceptance/20261123-scheme-c-release-conformance/amf-profile.json \
  --out artifacts/acceptance/20261123-scheme-c-release-conformance/runs/negative \
  --run-id conf-negative-01
```

`<venv>` is the owner acceptance venv that provides `h2` (the harness imports
`h2_client` from the owner build tree).
