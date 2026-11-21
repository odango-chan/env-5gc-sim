# 2026-11-21 macOS/arm64 native acceptance — Mock AMF PR #76

Status: **`MOCK_AMF_MACOS_NATIVE_PASS`** for the Mock AMF component and the
Create/Update/SBI-Release lanes. The two real lifecycle verdicts remain split:
`NETWORK_REQUESTED_RELEASE_LIFECYCLE_PASS` is **BLOCKED** by
`env-openamsm#10`, and `UE_REQUESTED_RELEASE_LIFECYCLE_PASS` is **BLOCKED** by
`env-openamsm#12` in the unpatched baseline. The UE procedure itself passed on a
patched build and that distinction is preserved below.

This evidence was produced on the MacBook itself (Apple Silicon, macOS 27.2.1),
with no Docker, Linux VM or Rosetta. The Mock AMF binary is the same Go
implementation used on Linux/Windows; only the host wiring differs.

## 1. Provenance

| Item | Value |
| --- | --- |
| Mock AMF | `ca-5gc-sim` PR #76, branch `work/mock-amf-release-lifecycle-20261120`, HEAD `960cf65fa9a275d8c4dc889d5200f427feb82d5d` |
| Mock AMF binary | `sha256:2549993a63e162da84c403ac6dd154f5d063b90d5ce2fee160a7e4858a33b4e0` (Mach-O arm64) |
| Go | `go1.26.2 darwin/arm64` |
| Real core | `env-openamsm` PR #14 HEAD `778a1e84cf758cb5613beff9fa52519758b5a7b5` |
| Baseline SMF | `sha256:600d3c71e15e6314793cd045017c9578f28165feee542615655e0e7008d4bae8` (only `0001` applied) |
| UE-patched SMF | `sha256:5be40ea23de982d9b899e61818c67fad1e300c762a7d0d9c2a623c67933a5ccb` (six `env-openamsm#12` patches applied to the staged tree, then reinstalled) |
| Topology | Mock AMF → mandatory SCP (TS 29.500) → NW-Agent Scheme C → real SMF/MAS → real UPF/PFCP |

`environment.txt` records the full set, including every patch digest.

## 2. Owner-local gates (native macOS)

All commands ran locally; CI remains billing-blocked (`env-5gc-sim#73`), so no CI
PASS is claimed.

| Gate | Result |
| --- | --- |
| `GOWORK=off go build ./...` | PASS |
| `GOWORK=off go test -count=1 ./...` | PASS |
| `GOWORK=off go test -race -count=1 ./...` | PASS |
| `GOWORK=off go test -race -count=1 ./internal/...` | PASS |
| `GOWORK=off go vet ./...` | PASS |
| `gofmt -l cmd internal` | PASS (no output) |
| `scripts/contract_gate.py` | PASS |
| `scripts/package_boundary.py` | PASS |
| `scripts/embedded_contract_assets.py` | PASS |
| `git diff --check` | PASS |
| Focused `go test -v ./internal/mockamf ./internal/mockamf/n2transfer ./cmd/mock-amf` | PASS — 192 test/subtest entries, 86 top-level PASS, 0 FAIL |

One environment note: the contract gate is a Python gate and requires
`PyYAML`, `jsonschema` and `referencing`. A workspace-local venv supplied them;
this changes no repository code or test expectation.

## 3. Lane results

### 3.1 D3 establishment (baseline OpenAMSM) — PASS

Command:

```bash
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python <env-openamsm>/tests/e2e/d3/run_d3.py \
  --mock-amf <mock-amf-binary> --output <this-dir>/d3-establishment --run-id macos-pr76-d3-baseline-03
```

Result: `result=verdict=PASS`, exit 0.

- Create `201` + real SMF `Location` through SCP → Agent Scheme C;
- Namf `200 N1_N2_TRANSFER_INITIATED`, N1/N2 parts consumed;
- Update `204`; real SMF decoded the 13-byte N2 Setup Response and committed
  RAN `10.10.0.8`/TEID `1001`;
- PFCP `50/51` and `52/53` (Outer Header Creation `10.10.0.8:1001`), no `54/55`;
- independent `/pdu-info`: `pdu_state=active`, QFI 1/5QI 9;
- 8/8 MAS Context Query plus three fail-closed negatives.

Repeat run `d3-establishment-run1/` is also PASS, proving repeated execution on
the same host.

### 3.2 Network-requested release (baseline OpenAMSM) — BLOCKED `env-openamsm#10`

Command: same runner with `--release-phase network`.

Result: `result=verdict=BLOCKED`, harness exit 3,
`assessment=RELEASE_CONTEXT_RETAINED_ENV_OPENAMSM_10`.

| Check | Result |
| --- | --- |
| Mock AMF Create / Update / Release SBI | PASS (`Mock AMF` exit 0) |
| PFCP Session Deletion `54/55` | PASS |
| UPF session removed | PASS |
| Independent `/pdu-info` for 8 samples | `pdu_state=active`, `pfcp_sessions_active=1` every time |
| SMF Context cleanup | **FAIL** — the SMF retained the context |

This is the known OpenAMSM Scheme-C release-state defect, not a Mock AMF
protocol defect. The Mock AMF request was accepted (`200`), the whole RELEASE
plan ran, and N4/UPF resources were released; only the SMF context survived.
The peer's success criterion was not relaxed.

### 3.3 UE-requested release — patched build only

Command:

```bash
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python <this-dir>/harness/run_ue_release.py \
  --env-openamsm <env-openamsm> --mock-amf <mock-amf-binary> \
  --output <this-dir>/ue-release --run-id macos-pr76-ue-release-03
```

Result: `result=verdict=PASS`, exit 0, on the tree with the six
`env-openamsm#12` patches applied to `build/openamsm-source` and reinstalled.

| Check | Result |
| --- | --- |
| Scenario steps (`ue-release-request`, `ue-release-n2-response`, `ue-release-complete`) | PASS |
| Peer `releaseMode=ue_requested`, release command `200`, N1 complete `204`, N2 response `204` | PASS |
| SMF `PDUSessionResourceReleaseCommandTransfer` | PASS |
| PFCP `50/51`, `52/53`, `54/55` in one capture | PASS |
| UPF session removed | PASS |
| `[Removed] Number of SMF-Sessions is now 0` | PASS |
| Independent `/pdu-info` absent + `pfcp_sessions_active 0` | PASS |

**Boundary:** `env-openamsm#12` is OPEN and none of the six patches are in
`env-openamsm` main. The unpatched baseline therefore remains
**BLOCKED / NOT_PROVEN** for `UE_REQUESTED_RELEASE_LIFECYCLE_PASS`; this run is
recorded as `PASS_PATCHED_BUILD_ONLY` and must not be cited as proof that main
supports the procedure. `ue-release-attempt-02/` is a retained failed attempt:
the harness matched a stale SMF log line before the stack was ready and the
Create returned `500`; the harness now waits from a recorded log offset and the
retry passed. The failed attempt is fail-closed evidence, not a product defect.

## 4. Result matrix

| Token | Status | Basis |
| --- | --- | --- |
| `MOCK_AMF_COMPONENT_PASS` | PASS | component + h2c tests, race |
| `MOCK_AMF_PROCESS_PASS` | PASS | spawned `mock-amf` process tests |
| `MOCK_AMF_CREATE_PASS` | PASS | D3 Create 201 + real Location |
| `MOCK_AMF_UPDATE_PASS` | PASS | D3 Update 204 + real PFCP modification |
| `MOCK_AMF_RELEASE_SBI_PASS` | PASS | network release 200, request/response retained |
| `MOCK_AMF_UE_RELEASE_PASS` | PASS | UE-release peer procedure |
| `MOCK_AMF_MACOS_NATIVE_PASS` | PASS | native build/gates + all lanes |
| `REAL_PFCP_DELETION_PASS` | PASS | 54/55 both releases |
| `REAL_UPF_CLEANUP_PASS` | PASS | UPF session 0 |
| `REAL_OPENAMSM_RELEASE_PASS` | FAIL | SM Context retained (`env-openamsm#10`) |
| `REAL_OPENAMSM_UE_RELEASE_PASS` | PASS_PATCHED_BUILD_ONLY | requires `env-openamsm#12` |
| `NETWORK_REQUESTED_RELEASE_LIFECYCLE_PASS` | BLOCKED | `env-openamsm#10` |
| `UE_REQUESTED_RELEASE_LIFECYCLE_PASS` | BLOCKED | `env-openamsm#12` unmerged |
| `CREATE_UPDATE_RELEASE_LIFECYCLE_PASS` | FAIL | `env-openamsm#10` |
| `MOCK_AMF_V1_LIFECYCLE_ACCEPTED` | NOT_CLAIMED | external release state not clean |

## 5. Not run / external blockers

- **Linux / WSL2:** `NOT_RUN` in this round; no Linux host was used. The macOS
  PASS is not substituted for a Linux result. The same Go code and commands are
  the regression entry point.
- **GitHub Actions:** `NOT_RUN / ENVIRONMENT_BLOCKED` — the owner's billing
  failure (`env-5gc-sim#73`) prevents jobs from starting.
- **Network-requested SMF cleanup:** `env-openamsm#10` (owner: OpenAMSM).
- **UE-requested unpatched support:** `env-openamsm#12` (owner: OpenAMSM).
- **CA Agent D4 parity:** `BLOCKED` (`ca-agent-demo#220/#215/#216`,
  `ca-client-tools#18`); outside this acceptance.
- **AMF-04 delayed reply, AMF-11 response loss, AMF-12 specific modify
  condition:** `NOT_RUN`; unchanged by this round and not claimed.

## 6. Standard repeat commands

```bash
# Build and owner gates
cd <ca-5gc-sim>
GOWORK=off go build ./...
GOWORK=off go test -count=1 ./...
GOWORK=off go test -race -count=1 ./...
GOWORK=off go vet ./...
GOWORK=off go build -o /tmp/mock-amf ./cmd/mock-amf

# D3 establishment (native macOS; needs root for utun/lo0 aliases)
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python <env-openamsm>/tests/e2e/d3/run_d3.py \
  --mock-amf /tmp/mock-amf --output <new-evidence-dir>

# Network-requested release (expected BLOCKED while env-openamsm#10 is open)
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python <env-openamsm>/tests/e2e/d3/run_d3.py \
  --mock-amf /tmp/mock-amf --release-phase network --output <new-evidence-dir>

# UE-requested release (patched build only; see environment.txt)
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python <this-dir>/harness/run_ue_release.py \
  --env-openamsm <env-openamsm> --mock-amf /tmp/mock-amf --output <new-evidence-dir>
```

The env-openamsm runner resolves the rendered profile/addresses itself; the
platform wiring is the same one accepted by PR #14. The UE harness requires the
tree to have the six patches applied and records that fact in its manifest.

## 7. Merge recommendation

Merge `env-5gc-sim#76` as the Mock AMF component: its own protocol, state
machine, process and both release paths are complete and pass on macOS as well
as the previously recorded Linux/WSL2 run. Do **not** mark the real
network-requested lifecycle complete while `env-openamsm#10` is open, and do not
treat the patched UE run as proof of unpatched `env-openamsm`. Keep the PR OPEN,
non-Draft; no self-merge, tag or release.
