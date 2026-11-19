# D4 CA Agent parity — blocker record

Date: 2026-11-19

## Observed repository state (not modified)

`ca-agent-demo`:

- Current branch: `feat/mas-e2e-g0-g5` (not `main`).
- Uncommitted work exists in:
  - `src/ca_agent_host/integrations/fivegc/nsmf_ingress.py`
  - `src/ca_agent_host/integrations/fivegc/composition.py`
  - `src/ca_agent_host/integrations/fivegc/service_components.py`
  - `src/ca_agent_host/resident/service.py`
  - `src/ca_agent_host/runtime/durable.py`
  - `src/ca_agent_host/runtime/engine.py`
  - `tests/integration/test_nsmf_http2.py`
  - untracked `src/ca_agent_host/integrations/fivegc/nsmf_completion.py`
  - untracked `tests/unit/test_nsmf_completion.py`
- Issue [#220](https://github.com/odango-chan/ca-agent-demo/issues/220) (native
  Nsmf CreateSMContext front door / 201 checkpoint) is **OPEN**.
- Parent issue [#215](https://github.com/odango-chan/ca-agent-demo/issues/215)
  and Runtime/Temporal issue
  [#216](https://github.com/odango-chan/ca-agent-demo/issues/216) are **OPEN**.
- `nsmf_ingress.py` contains an ingress model and `201`/`Location` recording,
  but the work is uncommitted on a feature branch and is not a merged,
  independently verified CA Agent delivery.

`ca-client-tools`:

- [Issue #18](https://github.com/odango-chan/ca-client-tools/issues/18)
  original-N1 Host Artifact Store / private Owner binding is **OPEN**.
- The merged scoped codec (PR #19, `0001c61`) decodes and encodes the supported
  projection, but it explicitly does not claim the original-N1 Owner handoff.

## Why D4 is blocked

1. No merged native Host SBI ingress with verified non-terminal `201/Location`
   and post-201 same-Run continuation.
2. No merged, verified original-N1 Owner binding; the scalar-only OpenAMSM MAS
   `/invoke` path cannot carry the exact original N1 bytes and their closure.
3. Typed Provider / Owner Receipt / Runtime continuation gates tracked by
   #215/#216 are not complete.
4. The real OpenAMSM D3 environment already fails before Namf N1N2 due to the
   PFCP type-55 issue, so the same environment cannot be used for D4 parity
   until that is fixed.

## Required owners / closures

| Blocker | Owner | Required closure |
| --- | --- | --- |
| Native h2c Nsmf Create + 201/Location + post-201 continuation | `ca-agent-demo` | Merge #220 with independent live acceptance |
| Durable Runtime Wait / Temporal same-Run continuation | `ca-agent-demo` | #215/#216 acceptance |
| Exact original N1 preservation to Owner | `ca-client-tools` + OpenAMSM/Host integration | #18 private Owner binding |
| Real OpenAMSM N4 establishment | `env-openamsm` | Fix the PFCP type-55 initial-state failure |

D4 remains `BLOCKED`; no `FULL_INTERFACE_PARITY_PASS` is claimed.
