# D1/D2/D3 acceptance evidence — Mock AMF

Date: 2026-11-19 (Asia/Shanghai)
Owner: `env-5gc-sim` (#66)
Consumer codec: `ca-client-tools` #18 / PR #19 (merged `0001c61e9bf752acc4b59147a387e708f61dbe14`)

## Environment

- Host: Windows 11, Go native toolchain.
- Real OpenAMSM: WSL2 Ubuntu-26.04, `env-openamsm@594dec78b95bff4fdc34deac8a3a9681fb41228f`,
  Open5GS 2.8.0 snapshot `c27e1761ae09957a474cc2b0208d227cde64aabf`.
- NW-Agent: `upstream/openamsm/tools/nw-agent/server.py` (h2c, `OPENAMSM_PLAN_PROVIDER=agent_step`),
  isolated port `18091`.
- Mock AMF: Windows-native `mock-amf.exe`, listener `127.0.0.1:18092`,
  `routing=openamsm_agent_step_override`.
- Existing NFs were reused; only the SMF configuration was temporarily changed
  for the D3 attempt (then restored) and SMF/UPF were restarted to clear PFCP
  state. No other NF was modified.

## Temporary D3 SMF configuration (restored afterwards)

```yaml
mas:
  plan_provider: agent_step
  mas_orchestration:
    allow_tokens:
      - ca-client-tools-lab-token
    enabled: true
    agent_relay_url: http://127.0.0.1:18091
    namf_peer: agent_relay
    sbi_public_base: http://10.30.20.4:7777
```

The original `smf.yaml` was backed up before the change and restored from that
backup after the run; the original `plan_provider: local` is present again.

## Outcomes

| Item | Result | Evidence |
| --- | --- | --- |
| D0 source/protocol pin | PASS (written baseline) | `docs/design/mock-amf-sbi-peer.md` §15.1 |
| D1 Mock AMF process/h2c/correlation/reset | PASS (owner-local component + process) | `go-test.txt`, `mock-amf-focused.txt`, `go-test-race-mockamf.txt` |
| D2 NAS codec | PASS (owner-local, merged cross-repo package) | `ca-client-tools-nas-focused.txt`, `ca-client-tools-go-test.txt` |
| D2 N2 Transfer codec | PASS (component, exact OpenAMSM APER golden vectors) | `mock-amf-focused.txt` (`TestEncodeSetupResponseTransferGoldenVectors`, `TestDecodeSetupRequestTransferGoldenVector`) |
| D3 real NW-Agent Scheme C | BLOCKED | `d3-nw-agent-create.json`, `d3-smf-pfcp-failure.txt` |
| D4 CA Agent parity | BLOCKED (not run) | `ca-agent-demo#220/#215/#216`, `ca-client-tools#18` original-N1 binding |

## Explicit non-claims

- `SBI_PROCEDURE_SMOKE_PASS` is **not** claimed: no real Namf N1N2 was received
  and no real SMF session/N2 F-TEID was verified.
- `FULL_INTERFACE_PARITY_PASS` is **not** claimed.
- Real user-plane traffic was not probed.

## Commands executed

Windows-native (`GOWORK=off`):

```powershell
go version
go mod tidy -diff
go test ./... -count=1
go vet ./...
go build -o mock-amf.exe ./cmd/mock-amf
go test ./internal/mockamf/... -count=1 -v
go test -race ./internal/mockamf/... -count=1
git diff --check
```

Cross-repo codec (`ca-client-tools`):

```powershell
go test ./... -count=1
go vet ./...
go test ./protocol/nas5gsm/ -count=1 -v
go build ./...
```

All listed owner-local commands completed successfully; see the raw logs in
this directory. The real-lab D3 run failed as recorded above.
