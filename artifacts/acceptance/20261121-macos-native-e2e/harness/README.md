# UE-requested release harness (macOS native)

This directory is acceptance-only. It drives the already-built OpenAMSM stack,
starts the patched Scheme-C NW-Agent, runs the Mock AMF UE-release scenario and
records independent SMF/UPF/N4 evidence. It never patches runtime state by hand
and never turns a failed read into a PASS.

## Why a separate harness

`env-openamsm/tests/e2e/d3/run_d3.py` supports establishment and
network-requested release. The UE-requested procedure needs:

- N1 `PDU Session Release Request` / `Release Complete` and N2
  `PDU_RES_REL_RSP` forwarded by the Agent (`env-openamsm#12` patch `0005`);
- the local OES release plan to seed `start_inputs.trigger` (`0004`);
- `async_ok` and release-before-clear ordering (`0007`, `0008`);
- the `agent_step` update guard and the no-AMF-client status guard (`0003`,
  `0006`).

Those patches are **not in `env-openamsm` 778a1e8/main**. This harness exists
only to exercise the Mock AMF side against a patched build. Its result is
`PASS_PATCHED_BUILD_ONLY`; it is not evidence that the unpatched baseline
supports the procedure.

## Patched build (local, not committed)

Starting from an `env-openamsm` checkout at PR #14 HEAD `778a1e8`:

```bash
cd <env-openamsm>
# The upstream plan files are CRLF; -l lets GNU/BSD patch ignore the
# line-ending difference.
for p in 0003 0004 0005 0006 0007 0008; do
  patch -p1 -l -d build/openamsm-source \
    < <ca-5gc-sim>/artifacts/acceptance/20261120-mock-amf-ue-release/openamsm-patches/$p-*.patch
done
ninja -C build/openamsm -j8
ninja -C build/openamsm install
shasum -a 256 .runtime/install/bin/open5gs-smfd
```

Expected patched SMF:
`5be40ea23de982d9b899e61818c67fad1e300c762a7d0d9c2a623c67933a5ccb`.
To restore the baseline, restore the staged source files and rebuild; the
baseline SMF is
`600d3c71e15e6314793cd045017c9578f28165feee542615655e0e7008d4bae8`.

Patch digests are recorded in `../environment.txt`. The six patch files and
their apply instructions are also documented in
`../../20261120-mock-amf-ue-release/openamsm-patches/README.md`.

## Run

```bash
sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
  <env-openamsm>/.runtime/venv/bin/python run_ue_release.py \
  --env-openamsm <env-openamsm> \
  --mock-amf <mock-amf binary> \
  --output <new empty directory> \
  --run-id <id>
```

The harness:

1. stops the stack, renders the `local` profile, applies the Scheme C patch and
   points `plan_library_dir` at the patched staged plans;
2. starts the stack and waits for the **new** `PFCP associated` line (recorded
   log offset) plus the SMF/SCP SBI listeners;
3. starts the patched NW-Agent from `build/openamsm-source/tools/nw-agent`;
4. starts `tcpdump -U` **before** the stack so association and session traffic
   are in one capture;
5. runs `mock-amf run` with
   `create → await-n1n2 → update-setup-response → ue-release-request →
   ue-release-n2-response → ue-release-complete`;
6. polls independent `/pdu-info` and `pfcp_sessions_active` until the session is
   absent and the PFCP session count is 0, or fails after 45 s;
7. decodes the capture with `tshark` and writes `run-manifest.json` with every
   check, including PFCP `50/51`, `52/53`, `54/55`, UPF cleanup and the
   `[Removed] Number of SMF-Sessions is now 0` line.

A failed run keeps its partial evidence. `../ue-release-attempt-02/` is such a
run: the first harness version accepted a stale log line, sent Create before the
SMF was ready and got `500`; the offset-based wait was the fix, and the retry
passed. That attempt is retained so the fail-closed behavior is auditable.
