# OpenAMSM UE-requested release support — patch set

Source base: `odango-chan/env-openamsm@594dec78b95bff4fdc34deac8a3a9681fb41228f`
(existing patches `0001`/`0002` stay in place). These patches add the Scheme C
support needed for a UE-requested PDU Session Release; the env-5gc-sim evidence
run applied them to a disposable build and left the OpenAMSM source tree
uncommitted.

## Patch order and purpose

| Patch | File | Purpose |
| --- | --- | --- |
| 0003 | `src/smf/nsmf-handler.c` | `agent_step` guard treats the N1 Release Request (0xd1), Release Complete (0xd4) and N2 `PDU_RES_REL_RSP` as procedure completions instead of rejecting them as business MODIFY |
| 0004 | `src/smf/oes/runtime.c`, `tools/nw-agent/plans/release/pdu-rel-v4.{json,yaml}` | the release plan declares `start_inputs.trigger` (F5 validator) and the local OES seeds it from the intent's delete trigger (2 = UE_REQUESTED) |
| 0005 | `tools/nw-agent/server.py` | the Scheme C facade forwards UE-release `UpdateSMContext` calls to the SMF instead of starting a MODIFY plan |
| 0006 | `src/smf/sbi-path.c` | no AMF NF client in `agent_step`: skip the SM Context status notification with a warning instead of `ogs_assert(client)` aborting the SMF |
| 0007 | `src/smf/oes/runtime.c` | honour a plan step's `async_ok` flag so the release plan reaches its end (`r6` was parking forever) |
| 0008 | `src/smf/oes/runtime.c` | release the OES release instance before `SMF_SESS_CLEAR`; otherwise `smf_sess_clear()` skips with `reason=oes_owns_release` and the SM context leaks |

## Apply and build

```bash
cd env-openamsm
cp <this-dir>/000*.patch patches/openamsm/
./bin/env-openamsm build
```

The build stages `upstream/openamsm` into `build/openamsm-source`, applies
`patches/openamsm/*.patch` in lexical order, and installs the NFs. The SMF's
`mas.plan_library_dir` must point at the staged tree so it loads the patched
release plan, for example:

```yaml
  mas:
    plan_library_dir: /path/to/env-openamsm/build/openamsm-source/tools/nw-agent/plans
```

## NW-Agent

Patch 0005 targets `tools/nw-agent/server.py`, which is not compiled. Run the
Agent from a copy of that directory with the patch applied, e.g.:

```bash
cp -a upstream/openamsm/tools/nw-agent /tmp/nw-agent-run
patch -p3 -d /tmp/nw-agent-run < 0005-nw-agent-ue-requested-release.patch
cd /tmp/nw-agent-run && OPENAMSM_PLAN_PROVIDER=agent_step \
  OPENAMSM_SMF_SBI_BASE=http://10.30.20.4:7777 \
  OPENAMSM_AMF_BASE=http://127.0.0.1:18092 \
  OPENAMSM_ORCH_TOKEN=<token> OPENAMSM_QUERY_TOKEN=<token> \
  python -u server.py --host 127.0.0.1 --port 18091
```

(`-p3` strips `a/tools/nw-agent/` from the patch path.)

## Verification

The env-5gc-sim run `ue-rel-20261120-01` (this directory's `run-manifest.json`)
applied exactly this set and proved the full UE-requested release: N1 Release
Request → SMF N1 Release Command + N2 `PDU_RES_REL_CMD` → N1 Release Complete +
N2 `PDU_RES_REL_RSP` → PFCP Session Deletion 54/55 → UPF session removed → SM
context removed (`/pdu-info` empty, `[Removed] Number of SMF-Sessions is now 0`,
`pfcp_sessions_active 0`).

The SM Context status notification is skipped in this mode (patch 0006): the SMF
has no AMF NF client in `agent_step`, and the Agent relay does not implement the
notification. The Mock AMF's inbound notification receiver remains
component-tested (AMF-14).
