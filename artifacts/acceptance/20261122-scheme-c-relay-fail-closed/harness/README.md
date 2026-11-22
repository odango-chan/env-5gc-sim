# Scheme C relay fail-closed harness

Prerequisites: the isolated `ac` profile is configured on this worktree, the
`ac` stack is stopped, and ports 18091/18094/18096 are free.

```
python3 -u run_scheme_c.py --mode accept \
  --scenario scenario-c-modify.yaml --amf-profile amf-profile.json \
  --out runs/accept --run-id p0-accept
python3 -u run_scheme_c.py --mode reject ...   # 200 + N1_MSG_NOT_TRANSFERRED
python3 -u run_scheme_c.py --mode hang ...     # 10 s timeout, late 200 at 15 s
```

`run_scheme_c.py` starts the real stack (`sudo -n ./bin/env-openamsm start
--profile ac` with `OPENAMSM_PLAN_LIBRARY_DIR`), the NW-Agent facade/relay,
the Mock AMF, a PFCP capture, registers the Mock AMF NF profile in the NRF and
stops everything afterwards. `stub_amf.py` is only an AMF-side answer injector:
the establishment transfer is forwarded to the real Mock AMF unchanged.

`scenario.yaml` and `amf-profile.json` are the copies used for the recorded
runs (the `runId` is rewritten by the runner).
