#!/usr/bin/env python3
"""Scheme C relay P0 acceptance runner (isolated `ac` profile).

Modes:
  accept  real Mock AMF answers the N1N2 transfers (positive regression)
  reject  the Modify transfer is answered 200 + N1_MSG_NOT_TRANSFERRED
  hang    the Modify transfer is never answered before the SMF SBI timeout

The stub only injects the Namf answer; the SMF, PFCP, UPF, SCP and NW-Agent
facade are the real components from the patched build.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

sys.path.insert(0, "/Users/xiaotuanzi/ConnectionAgent/env-openamsm-qdelta/build/openamsm-source/tools/nw-agent")
from h2_client import h2_request  # noqa: E402

ENV_ROOT = Path("/Users/xiaotuanzi/ConnectionAgent/env-openamsm-qdelta")
NW_AGENT = ENV_ROOT / "build/openamsm-source/tools/nw-agent"
VENV = Path("/Users/xiaotuanzi/ConnectionAgent/env-openamsm/.runtime/venv/bin/python")
HERE = Path(__file__).resolve().parent
STUB = HERE / "stub_amf.py"
MOCK_AMF = Path("/Users/xiaotuanzi/ConnectionAgent/.agent-tmp/p1-release/mock-amf")


def log(msg: str) -> None:
    print(f"[runner] {msg}", flush=True)


def wait_port(host: str, port: int, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with socket.create_connection((host, port), 0.5):
                return True
        except OSError:
            time.sleep(0.1)
    return False


def wait_file_text(path: Path, needle: str, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            if needle in path.read_text(errors="replace"):
                return True
        except OSError:
            pass
        time.sleep(0.1)
    return False


def http_get(url: str, timeout: float = 5.0) -> dict:
    with urllib.request.urlopen(url, timeout=timeout) as resp:
        return json.loads(resp.read().decode())


TRACE_DIR = Path("/tmp")


def trace_files() -> set[str]:
    return {p.name for p in TRACE_DIR.glob("openamsm-mas-trace-*.ndjson")}


def copy_new_trace(out: Path, before: set[str]) -> str | None:
    new = [p for p in TRACE_DIR.glob("openamsm-mas-trace-*.ndjson") if p.name not in before]
    if not new:
        return None
    newest = max(new, key=lambda p: p.stat().st_mtime)
    target = out / "mas-trace.ndjson"
    shutil.copy(newest, target)
    return str(target)


def stop_proc(proc: subprocess.Popen | None, name: str) -> None:
    if proc is None or proc.poll() is not None:
        return
    try:
        proc.terminate()
        proc.wait(timeout=8)
    except subprocess.TimeoutExpired:
        proc.kill()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            pass
    log(f"stopped {name}")


def register_amf(nrf: str, profile: dict, timeout: float = 10.0) -> int:
    body = json.dumps(profile).encode()
    url = f"http://{nrf}/nnrf-nfm/v1/nf-instances/{profile['nfInstanceId']}"
    status, _out, _hdrs = h2_request(
        "PUT", url, body=body,
        headers={"Content-Type": "application/json", "Accept": "application/json"},
        timeout=timeout,
    )
    return int(status)


def parse_mock_result(stdout_path: Path) -> dict | None:
    text = stdout_path.read_text(errors="replace")
    idx = text.find("{")
    if idx < 0:
        return None
    try:
        return json.loads(text[idx:])
    except json.JSONDecodeError:
        return None


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=("accept", "reject", "hang"), required=True)
    ap.add_argument("--scenario", required=True)
    ap.add_argument("--amf-profile", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--agent-port", type=int, default=18091)
    ap.add_argument("--amf-port", type=int, default=18094)
    ap.add_argument("--stub-port", type=int, default=18096)
    ap.add_argument("--nrf", default="127.0.2.10:7777")
    ap.add_argument("--pdu-info", default="http://127.0.2.4:9090/pdu-info?page_size=100")
    ap.add_argument("--upf-metrics", default="http://127.0.2.7:9090/metrics")
    ap.add_argument("--profile", default="ac")
    ap.add_argument("--scenario-timeout", type=float, default=180.0)
    args = ap.parse_args()

    out = Path(args.out)
    if out.exists() and any(out.iterdir()):
        print(f"[FAIL] output dir not empty: {out}", file=sys.stderr)
        return 2
    out.mkdir(parents=True, exist_ok=True)

    procs: dict[str, subprocess.Popen] = {}
    captures: list[subprocess.Popen] = []
    rc = 0
    observed: dict = {"mode": args.mode, "runId": args.run_id, "steps": {}}
    try:
        # Scenario copy, with the run identity patched.
        scenario = (out / "scenario.yaml").read_text() if False else Path(args.scenario).read_text()
        scenario = re.sub(r"(?m)^(\s*runId:\s*).*$", rf"\g<1>{args.run_id}", scenario)
        (out / "scenario.yaml").write_text(scenario)

        amf_base = f"http://127.0.0.1:{args.stub_port}" if args.mode != "accept" else f"http://127.0.0.1:{args.amf_port}"

        # 1. NW-Agent facade + relay.
        agent_log = (out / "nw-agent.log").open("wb")
        env = dict(os.environ)
        env.update({
            "NO_PROXY": "127.0.0.0/8,localhost,::1",
            "no_proxy": "127.0.0.0/8,localhost,::1",
            "OPENAMSM_PLAN_PROVIDER": "agent_step",
            "OPENAMSM_SMF_SBI_BASE": "http://127.0.2.4:7777",
            "OPENAMSM_AMF_BASE": amf_base,
            "OPENAMSM_ORCH_TOKEN": "ac-c-token",
            "OPENAMSM_QUERY_TOKEN": "change-me",
            "OPENAMSM_PLAN_LIBRARY_DIR": str(NW_AGENT / "plans"),
        })
        procs["nw-agent"] = subprocess.Popen(
            [str(VENV), "-u", "server.py", "--host", "127.0.0.1", "--port", str(args.agent_port)],
            cwd=NW_AGENT, env=env, stdout=agent_log, stderr=subprocess.STDOUT,
        )
        if not wait_port("127.0.0.1", args.agent_port, 20):
            raise RuntimeError("NW-Agent did not listen")
        log("NW-Agent ready")

        # 2. Namf failure-injection stub.
        if args.mode != "accept":
            stub_log = (out / "stub-amf.log").open("wb")
            stub_mode = "reject-transfer" if args.mode == "reject" else "hang-transfer"
            procs["stub"] = subprocess.Popen(
                [str(VENV), "-u", str(STUB), "--listen", f"127.0.0.1:{args.stub_port}",
                 "--upstream", f"http://127.0.0.1:{args.amf_port}", "--mode", stub_mode,
                 "--index", "2", "--hang-seconds", "15"],
                cwd=HERE, stdout=stub_log, stderr=subprocess.STDOUT,
            )
            if not wait_port("127.0.0.1", args.stub_port, 20):
                raise RuntimeError("AMF stub did not listen")
            log(f"AMF stub ready ({stub_mode})")

        # 3. Real 5GC stack first: the Mock AMF scenario starts immediately.
        smf_log = ENV_ROOT / ".runtime/state/log/smf.log"
        log_start = smf_log.stat().st_size if smf_log.exists() else 0
        traced_before = trace_files()
        with (out / "stack-start.log").open("wb") as start_log:
            start = subprocess.run(
                ["sudo", "-n", "env",
                 f"OPENAMSM_PLAN_LIBRARY_DIR={NW_AGENT / 'plans'}",
                 "./bin/env-openamsm", "start", "--profile", args.profile],
                cwd=ENV_ROOT, stdout=start_log, stderr=subprocess.STDOUT, timeout=300,
            )
        observed["stack_start_rc"] = start.returncode
        if start.returncode != 0:
            raise RuntimeError("stack start failed; see stack-start.log")
        # The UPF PFCP association must exist before the first Create.
        deadline = time.time() + 20
        while time.time() < deadline:
            text = smf_log.read_text(errors="replace")[log_start:]
            if "PFCP associated" in text:
                break
            time.sleep(0.2)
        else:
            raise RuntimeError("SMF never PFCP-associated the UPF")
        log("stack started (PFCP associated)")

        # 4. Register the Mock AMF NF profile so the SMF has an AMF identity.
        profile = json.loads(Path(args.amf_profile).read_text())
        profile["nfInstanceId"] = f"mock-amf-{args.run_id}"
        (out / "amf-profile.json").write_text(json.dumps(profile, indent=2) + "\n")
        status = register_amf(args.nrf, profile)
        observed["amf_register_status"] = status
        log(f"AMF profile registration HTTP {status}")

        # 5. PFCP capture (before the first N4 exchange).
        captures.append(subprocess.Popen(
            ["sudo", "-n", "/opt/homebrew/bin/dumpcap", "-i", "lo0", "-f", "udp port 8805",
             "-w", str((out / "pfcp.pcap").resolve())],
            cwd=out, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        ))

        # 6. Mock AMF scenario.
        mock_stdout = (out / "mock-amf.stdout.txt").open("wb")
        mock_log = (out / "mock-amf.log").open("wb")
        procs["mock-amf"] = subprocess.Popen(
            [str(MOCK_AMF), "run", "--config", str((out / "scenario.yaml").resolve()), "--json"],
            cwd=out, stdout=mock_stdout, stderr=mock_log,
        )
        if not wait_file_text(out / "mock-amf.stdout.txt", "MOCK_AMF_READY", 20):
            raise RuntimeError("Mock AMF did not become ready")
        mock_stdout.flush()
        log("Mock AMF ready")

        # 7. Wait for the Mock AMF scenario.
        try:
            mock_rc = procs["mock-amf"].wait(timeout=args.scenario_timeout + 60)
        except subprocess.TimeoutExpired:
            mock_rc = -1
        observed["mock_rc"] = mock_rc

        # 8. Independent reads while the stack is still up.
        try:
            observed["pdu_info"] = http_get(args.pdu_info)
        except Exception as exc:  # noqa: BLE001
            observed["pdu_info_error"] = str(exc)
        try:
            with urllib.request.urlopen(args.upf_metrics, timeout=5) as resp:
                (out / "upf-metrics-after.txt").write_bytes(resp.read())
        except Exception as exc:  # noqa: BLE001
            observed["upf_metrics_error"] = str(exc)

    except Exception as exc:  # noqa: BLE001
        observed["error"] = str(exc)
        rc = 1
    finally:
        with (out / "stack-stop.log").open("wb") as stop_log:
            subprocess.run(
                ["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                cwd=ENV_ROOT, stdout=stop_log, stderr=subprocess.STDOUT, timeout=180,
            )
        for proc in captures:
            subprocess.run(["sudo", "-n", "kill", str(proc.pid)], capture_output=True)
        for name in ("mock-amf", "stub", "nw-agent"):
            stop_proc(procs.get(name), name)

    # 9. Evidence.
    result = parse_mock_result(out / "mock-amf.stdout.txt")
    observed["mock_result"] = result
    smf_log = ENV_ROOT / ".runtime/state/log/smf.log"
    nw_log = out / "nw-agent.log"
    smf_full = smf_log.read_text(errors="replace") if smf_log.exists() else ""
    smf_text = smf_full[log_start:] if log_start <= len(smf_full) else smf_full
    (out / "smf-window.log").write_text(smf_text)
    trace_path = copy_new_trace(out, traced_before)
    trace_text = Path(trace_path).read_text(errors="replace") if trace_path else ""
    nw_text = nw_log.read_text(errors="replace") if nw_log.exists() else ""
    failed_step = next(
        (s for s in (result or {}).get("steps", []) if s.get("status") != "PASS"),
        None,
    )
    observed["checks"] = {
        "mock_status": (result or {}).get("status"),
        "mock_failed_step": failed_step.get("action") if failed_step else None,
        "mock_failed_detail": failed_step.get("detail") if failed_step else None,
        "trace_await_namf": '"detail":"await_namf"' in trace_text,
        "trace_applied": '"op":"QOS_DELTA","result":0,"psi":6,"detail":"applied"' in trace_text
        or '"detail":"applied"' in trace_text,
        "trace_n1n2_failed": '"detail":"n1n2_failed"' in trace_text,
        "smf_namf_rejected": "QoS delta Namf transfer rejected" in smf_text,
        "smf_namf_timeout": "N1N2 transfer timeout; QoS delta fails closed" in smf_text,
        "smf_correlation_mismatch": "QoS delta Namf correlation mismatch" in smf_text,
        "smf_late_sbi_removed": "SBI transaction has already been removed" in smf_text,
        "nw_agent_errors": [line for line in nw_text.splitlines() if "ERROR" in line][:5],
        "mas_trace": trace_path,
        "pdu_info": observed.get("pdu_info"),
    }
    (out / "run-manifest.json").write_text(json.dumps(observed, indent=2) + "\n")

    checks = observed["checks"]
    pdu = checks.get("pdu_info") or {}
    flows = []
    for ue in pdu.get("items", []):
        for sess in ue.get("pdu", []):
            flows.extend(sess.get("qos_flows", []))
    observed["flows"] = flows
    (out / "run-manifest.json").write_text(json.dumps(observed, indent=2) + "\n")

    if args.mode == "accept":
        ok = (
            result is not None
            and result.get("status") == "PASS"
            and checks["trace_await_namf"]
            and checks["trace_applied"]
            and any(f.get("gbr_ul") == 200000 and f.get("mbr_dl") == 1000000 for f in flows)
        )
        print(("PASS" if ok else "FAIL"), "accept mode")
    else:
        expected_log = checks["smf_namf_rejected"] if args.mode == "reject" else checks["smf_namf_timeout"]
        ok = (
            result is not None
            and result.get("status") == "FAIL"
            and checks.get("mock_failed_step") == "ue-modify-request"
            and expected_log
            and checks["trace_await_namf"]
            and checks["trace_n1n2_failed"]
            and not checks["trace_applied"]
            and any(f.get("gbr_ul") == 200000 for f in flows)
        )
        print(("PASS" if ok else "FAIL"), f"{args.mode} fail-closed mode")
        observed["expected"] = "ue-modify-request FAILS with a 502; PFCP delta stays applied; no success output"
        (out / "run-manifest.json").write_text(json.dumps(observed, indent=2) + "\n")

    if rc == 0 and not ok:
        rc = 1
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
