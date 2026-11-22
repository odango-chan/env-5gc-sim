#!/usr/bin/env python3
"""Concurrent UE/session isolation (isolated `ac`).

Runs two real UEs through the Mock AMF `parallel` step groups:

  * concurrent Create / N1N2 await / setup response for both UEs;
  * UE A UE-requested Release while UE B UE-requested Modify, concurrently;
  * concurrent Release Complete and Modify Complete, then the N2 responses.

Proves no MAS invocation / session-generation / PFCP SEID cross-talk:
both operations finish independently, only the released session disappears,
the modified session survives with its PFCP modification, no second deletion,
and no unclaimed/foreign southbound event.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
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
MOCK_AMF = Path("/Users/xiaotuanzi/ConnectionAgent/.agent-tmp/p1-release/mock-amf")
TRACE_DIR = Path("/tmp")


def log(msg: str) -> None:
    print(f"[concurrent] {msg}", flush=True)


def wait_port(host: str, port: int, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with socket.create_connection((host, port), 0.5):
                return True
        except OSError:
            time.sleep(0.1)
    return False


def trace_files() -> set[str]:
    return {p.name for p in TRACE_DIR.glob("openamsm-mas-trace-*.ndjson")}


def copy_new_trace(out: Path, before: set[str]) -> str | None:
    new = [p for p in TRACE_DIR.glob("openamsm-mas-trace-*.ndjson")
           if p.name not in before]
    if not new:
        return None
    newest = max(new, key=lambda p: p.stat().st_mtime)
    target = out / "mas-trace.ndjson"
    shutil.copy(newest, target)
    return str(target)


def pdu_info() -> dict:
    with urllib.request.urlopen(
            "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
        return json.loads(r.read().decode())


def sessions_of(pdu: dict) -> list:
    return [
        {"supi": ue.get("supi"), "psi": sess.get("psi"),
         "state": sess.get("pdu_state")}
        for ue in pdu.get("items", [])
        for sess in ue.get("pdu", [])
    ]


def pfcp_sequences(pcap: Path) -> dict:
    def seqs(msg_type: int) -> list[int]:
        out = subprocess.run(
            ["sudo", "-n", "/opt/homebrew/bin/tshark", "-r", str(pcap), "-Y",
             f"pfcp.msg_type=={msg_type}", "-T", "fields", "-e", "pfcp.seqno"],
            capture_output=True, text=True, timeout=30,
        )
        return sorted({int(x) for x in out.stdout.split() if x.strip().isdigit()})
    return {
        "modify_request": seqs(52),
        "modify_response": seqs(53),
        "delete_request": seqs(54),
        "delete_response": seqs(55),
    }


def upf_session_count(metrics: str) -> int | None:
    for line in metrics.splitlines():
        if line.startswith("fivegs_upffunction_upf_sessionnbr"):
            try:
                return int(float(line.split()[-1]))
            except ValueError:
                return None
    return None


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--scenario", required=True)
    ap.add_argument("--amf-profile", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--released-supi", required=True)
    ap.add_argument("--released-psi", type=int, required=True)
    ap.add_argument("--survivor-supi", required=True)
    ap.add_argument("--survivor-psi", type=int, required=True)
    ap.add_argument("--profile", default="ac")
    args = ap.parse_args()
    out = Path(args.out)
    if out.exists() and any(out.iterdir()):
        print(f"[FAIL] output dir not empty: {out}", file=sys.stderr)
        return 2
    out.mkdir(parents=True, exist_ok=True)
    procs: dict[str, subprocess.Popen] = {}
    captures: list[subprocess.Popen] = []
    checks: dict = {}
    rc = 0
    smf_log = ENV_ROOT / ".runtime/state/log/smf.log"
    log_start = 0
    try:
        scenario = re.sub(r"(?m)^(\s*runId:\s*).*$", rf"\g<1>{args.run_id}",
                          Path(args.scenario).read_text())
        (out / "scenario.yaml").write_text(scenario)
        env = dict(os.environ)
        env.update({
            "NO_PROXY": "127.0.0.0/8,localhost,::1",
            "no_proxy": "127.0.0.0/8,localhost,::1",
            "OPENAMSM_PLAN_PROVIDER": "agent_step",
            "OPENAMSM_SMF_SBI_BASE": "http://127.0.2.4:7777",
            "OPENAMSM_AMF_BASE": "http://127.0.0.1:18094",
            "OPENAMSM_ORCH_TOKEN": "ac-c-token",
            "OPENAMSM_QUERY_TOKEN": "change-me",
            "OPENAMSM_PLAN_LIBRARY_DIR": str(NW_AGENT / "plans"),
        })
        procs["nw-agent"] = subprocess.Popen(
            [str(VENV), "-u", "server.py", "--host", "127.0.0.1", "--port", "18091"],
            cwd=NW_AGENT, env=env,
            stdout=(out / "nw-agent.log").open("wb"), stderr=subprocess.STDOUT)
        if not wait_port("127.0.0.1", 18091, 20):
            raise RuntimeError("NW-Agent did not listen")
        traced_before = trace_files()
        log_start = smf_log.stat().st_size if smf_log.exists() else 0
        with (out / "stack-start.log").open("wb") as f:
            start = subprocess.run(
                ["sudo", "-n", "env", f"OPENAMSM_PLAN_LIBRARY_DIR={NW_AGENT/'plans'}",
                 "./bin/env-openamsm", "start", "--profile", args.profile],
                cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=300)
        if start.returncode != 0:
            raise RuntimeError("stack start failed")
        deadline = time.time() + 20
        while time.time() < deadline:
            if "PFCP associated" in smf_log.read_text(errors="replace")[log_start:]:
                break
            time.sleep(0.2)
        profile = json.loads(Path(args.amf_profile).read_text())
        profile["nfInstanceId"] = f"mock-amf-{args.run_id}"
        h2_request("PUT", f"http://127.0.2.10:7777/nnrf-nfm/v1/nf-instances/{profile['nfInstanceId']}",
                   body=json.dumps(profile).encode(),
                   headers={"Content-Type": "application/json"}, timeout=10)

        captures.append(subprocess.Popen(
            ["sudo", "-n", "/opt/homebrew/bin/dumpcap", "-i", "lo0", "-f", "udp port 8805",
             "-w", str((out / "pfcp.pcap").resolve())],
            cwd=out, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        procs["mock-amf"] = subprocess.Popen(
            [str(MOCK_AMF), "run", "--config", str((out / "scenario.yaml").resolve()), "--json"],
            cwd=out, stdout=(out / "mock-amf.stdout.txt").open("wb"),
            stderr=(out / "mock-amf.log").open("wb"))
        try:
            procs["mock-amf"].wait(timeout=300)
        except subprocess.TimeoutExpired:
            checks["mock_timeout"] = True
        time.sleep(0.5)
        text = (out / "mock-amf.stdout.txt").read_text(errors="replace")
        i = text.find("{")
        res = json.loads(text[i:text.rfind("}") + 1])
        checks["mock_status"] = res.get("status")
        checks["mock_steps"] = [
            {"action": s.get("action"), "ue": s.get("ue"),
             "status": s.get("status"), "detail": s.get("detail"),
             "subSteps": s.get("subSteps")}
            for s in res.get("steps", [])
        ]
        checks["mock_all_steps_pass"] = all(
            s.get("status") == "PASS" for s in res.get("steps", []))
        checks["parallel_groups"] = sum(
            1 for s in res.get("steps", []) if s.get("subSteps"))

        pdu = pdu_info()
        (out / "pdu-info.json").write_text(json.dumps(pdu, indent=2) + "\n")
        checks["sessions_after"] = sessions_of(pdu)
        checks["released_session_gone"] = not any(
            s["supi"] == args.released_supi and s["psi"] == args.released_psi
            for s in checks["sessions_after"])
        checks["survivor_present"] = any(
            s["supi"] == args.survivor_supi and s["psi"] == args.survivor_psi
            for s in checks["sessions_after"])
        checks["survivor_only"] = (
            len(checks["sessions_after"]) == 1)

        smf_window = smf_log.read_text(errors="replace")[log_start:]
        (out / "smf-window.log").write_text(smf_window)
        checks["smf_session_removed"] = (
            "Number of SMF-Sessions is now 0" in smf_window)

        try:
            with urllib.request.urlopen("http://127.0.2.7:9090/metrics", timeout=5) as r:
                metrics = r.read().decode()
            (out / "upf-metrics-after.txt").write_text(metrics)
            checks["upf_sessionnbr"] = upf_session_count(metrics)
        except Exception as exc:  # noqa: BLE001
            checks["upf_metrics_error"] = str(exc)

        time.sleep(0.5)
        for cap in captures:
            subprocess.run(["sudo", "-n", "kill", str(cap.pid)],
                           capture_output=True)
        captures.clear()
        time.sleep(0.5)
        checks["pfcp_sequences"] = pfcp_sequences(out / "pfcp.pcap")
        checks["one_delete"] = len(checks["pfcp_sequences"]["delete_request"]) == 1
        checks["one_delete_response"] = (
            len(checks["pfcp_sequences"]["delete_response"]) == 1)
        checks["one_modify"] = len(checks["pfcp_sequences"]["modify_request"]) >= 1
        checks["modify_response"] = (
            len(checks["pfcp_sequences"]["modify_response"]) >= 1)

        trace_path = copy_new_trace(out, traced_before)
        trace_text = Path(trace_path).read_text(errors="replace") if trace_path else ""
        checks["mas_trace"] = trace_path
        checks["trace_release_ops"] = trace_text.count('"op":"RELEASE_SM_CONTEXT"')
        checks["trace_modify_ops"] = trace_text.count('"op":"MODIFY_UP_SESSION"')
        checks["trace_release_cleanup"] = trace_text.count('"op":"DELETE_UP_SESSION"')
        checks["trace_discard"] = trace_text.count("OnSouthbound discard")
        checks["trace_nf_mismatch"] = trace_text.count("nf mismatch")
        checks["trace_corr_mismatch"] = trace_text.count("correlation mismatch")
        checks["nw_agent_errors"] = [
            l for l in (out / "nw-agent.log").read_text(
                errors="replace").splitlines() if "ERROR" in l][:10]
        checks["session_refs"] = sorted(set(re.findall(
            r'"sessionRef":"([^"]+)"', trace_text)))
    except Exception as exc:  # noqa: BLE001
        checks["error"] = str(exc)
        rc = 1
    finally:
        with (out / "stack-stop.log").open("wb") as f:
            subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                           cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=180)
        for p in captures:
            subprocess.run(["sudo", "-n", "kill", str(p.pid)], capture_output=True)
        for name in ("mock-amf", "nw-agent"):
            p = procs.get(name)
            if p and p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()

    checks["expected"] = {
        "released_supi": args.released_supi,
        "released_psi": args.released_psi,
        "survivor": f"{args.survivor_supi}/{args.survivor_psi}",
    }
    ok = all([
        checks.get("mock_status") == "PASS",
        checks.get("mock_all_steps_pass"),
        checks.get("parallel_groups", 0) >= 5,
        checks.get("released_session_gone"),
        checks.get("survivor_present"),
        checks.get("survivor_only"),
        checks.get("upf_sessionnbr") == 1,
        checks.get("one_delete"),
        checks.get("one_delete_response"),
        checks.get("one_modify"),
        checks.get("modify_response"),
        checks.get("trace_release_ops", 0) >= 2,
        checks.get("trace_modify_ops", 0) >= 1,
        checks.get("trace_discard") == 0,
        checks.get("trace_nf_mismatch") == 0,
        checks.get("trace_corr_mismatch") == 0,
    ])
    checks["verdict"] = "PASS" if ok else "FAIL"
    (out / "checks.json").write_text(json.dumps(checks, indent=2) + "\n")
    print(("PASS" if ok else "FAIL"), "concurrent UE/session isolation")
    if rc == 0 and not ok:
        rc = 1
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
