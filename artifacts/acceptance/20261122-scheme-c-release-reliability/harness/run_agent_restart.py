#!/usr/bin/env python3
"""Agent restart interruption test (isolated `ac`, one kill point per run).

Kills the NW-Agent at a deterministic release point through the documented
test seam (`OPENAMSM_AGENT_TEST_KILL_AT`), restarts it with the same env, and
proves the restarted Agent fails closed:

  * a release retry is rejected with 409 OUTCOME_UNKNOWN (never 200/204, never
    a rebuilt N1/N2 command);
  * the Owner keeps the SM context ( /pdu-info + SMF window );
  * the PFCP deletion is not re-executed (unique PFCP sequence for msg 54);
  * the release facts are observable through the Owner QueryContext.

Kill points: after_build, before_cleanup, during_cleanup_pfcp, before_sc_finalize.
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
import uuid
from pathlib import Path

sys.path.insert(0, "/Users/xiaotuanzi/ConnectionAgent/env-openamsm-qdelta/build/openamsm-source/tools/nw-agent")
from h2_client import h2_request  # noqa: E402

ENV_ROOT = Path("/Users/xiaotuanzi/ConnectionAgent/env-openamsm-qdelta")
NW_AGENT = ENV_ROOT / "build/openamsm-source/tools/nw-agent"
VENV = Path("/Users/xiaotuanzi/ConnectionAgent/env-openamsm/.runtime/venv/bin/python")
MOCK_AMF = Path("/Users/xiaotuanzi/ConnectionAgent/.agent-tmp/p1-release/mock-amf")
SCP = "http://127.0.2.200:7777"
TARGET = "http://127.0.0.1:18091"
SUPI = "imsi-999700000000001"
PSI = 6
TRACE_DIR = Path("/tmp")


def log(msg: str) -> None:
    print(f"[restart] {msg}", flush=True)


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


def multipart(root: dict, parts: list[tuple[str, str, bytes]]) -> tuple[str, bytes]:
    boundary = "rst-" + uuid.uuid4().hex
    chunks = [f"--{boundary}\r\n".encode()]
    chunks.append(b"Content-Type: application/json\r\n\r\n")
    chunks.append(json.dumps(root).encode() + b"\r\n")
    for cid, ctype, payload in parts:
        chunks.append(f"--{boundary}\r\n".encode())
        chunks.append(f"Content-Type: {ctype}\r\nContent-ID: {cid}\r\n\r\n".encode())
        chunks.append(payload + b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode())
    ct = f'multipart/related; type="application/json"; boundary="{boundary}"'
    return ct, b"".join(chunks)


def send(update_url: str, root: dict, parts: list) -> tuple[int, dict]:
    ct, body = multipart(root, parts)
    try:
        status, out, _ = h2_request(
            "POST", update_url, body=body,
            headers={"Content-Type": ct, "3gpp-Sbi-Target-ApiRoot": TARGET,
                     "User-Agent": "AMF-restart"},
            timeout=45,
        )
    except Exception as exc:  # noqa: BLE001 - the Agent may die mid-request
        return -1, {"transport_error": str(exc)}
    if isinstance(out, (bytes, bytearray)):
        try:
            out = json.loads(out.decode() or "{}")
        except Exception:  # noqa: BLE001
            out = {}
    return int(status), out or {}


def pdu_info() -> dict:
    with urllib.request.urlopen(
            "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
        return json.loads(r.read().decode())


def sessions_of(pdu: dict) -> list:
    return [
        {"supi": ue.get("supi"), "psi": sess.get("psi")}
        for ue in pdu.get("items", [])
        for sess in ue.get("pdu", [])
    ]


def query_mas(mas: str) -> dict:
    body = json.dumps({"supi": SUPI, "pduSessionId": PSI}).encode()
    try:
        status, out, _ = h2_request(
            "POST", f"http://127.0.2.4:7777/nsmf-{mas.lower()}-context/v1/query",
            body=body,
            headers={"Content-Type": "application/json",
                     "X-OpenAMSM-Query-Token": "change-me"},
            timeout=10,
        )
        if isinstance(out, (bytes, bytearray)):
            out = json.loads(out.decode() or "{}")
        return {"status": int(status), "body": out}
    except Exception as exc:  # noqa: BLE001
        return {"error": str(exc)}


def pfcp_delete_seqs(pcap: Path) -> list[int]:
    try:
        out = subprocess.run(
            ["sudo", "-n", "/opt/homebrew/bin/tshark", "-r", str(pcap), "-Y",
             "pfcp.msg_type==54", "-T", "fields", "-e", "pfcp.seqno"],
            capture_output=True, text=True, timeout=30,
        )
        return sorted({int(x) for x in out.stdout.split() if x.strip().isdigit()})
    except Exception:  # noqa: BLE001
        return []


def upf_session_count(metrics: str) -> int | None:
    for line in metrics.splitlines():
        if line.startswith("fivegs_upffunction_upf_sessionnbr"):
            try:
                return int(float(line.split()[-1]))
            except ValueError:
                return None
    return None


def start_agent(env: dict, out: Path, tag: str, kill_at: str) -> subprocess.Popen:
    env = dict(env)
    if kill_at:
        env["OPENAMSM_AGENT_TEST_KILL_AT"] = kill_at
    else:
        env.pop("OPENAMSM_AGENT_TEST_KILL_AT", None)
    proc = subprocess.Popen(
        [str(VENV), "-u", "server.py", "--host", "127.0.0.1", "--port", "18091"],
        cwd=NW_AGENT, env=env,
        stdout=(out / f"nw-agent.{tag}.log").open("wb"),
        stderr=subprocess.STDOUT,
    )
    if not wait_port("127.0.0.1", 18091, 20):
        raise RuntimeError(f"NW-Agent ({tag}) did not listen")
    return proc


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--point", required=True,
                    choices=("after_build", "before_cleanup",
                             "during_cleanup_pfcp", "before_sc_finalize"))
    ap.add_argument("--scenario", required=True)
    ap.add_argument("--amf-profile", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--profile", default="ac")
    args = ap.parse_args()
    out = Path(args.out)
    if out.exists() and any(out.iterdir()):
        print(f"[FAIL] output dir not empty: {out}", file=sys.stderr)
        return 2
    out.mkdir(parents=True, exist_ok=True)
    procs: dict[str, subprocess.Popen] = {}
    captures: list[subprocess.Popen] = []
    checks: dict = {"point": args.point}
    rc = 0
    smf_log = ENV_ROOT / ".runtime/state/log/smf.log"
    log_start = 0
    agent = None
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
        agent = start_agent(env, out, "before", args.point)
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
        procs["mock-amf"].wait(timeout=120)
        time.sleep(0.5)
        text = (out / "mock-amf.stdout.txt").read_text(errors="replace")
        i = text.find("{")
        res = json.loads(text[i:text.rfind("}") + 1])
        checks["base_mock_status"] = res.get("status")
        url = None
        for ev in res.get("events", []):
            u = (ev.get("detail") or {}).get("effectiveRequestUri") or ""
            if "/sm-contexts/" in u:
                url = u
        if not url:
            raise RuntimeError("no sm-context update URL in the mock ledger")
        url = re.sub(r"^https?://[^/]+", SCP, url)
        (out / "update-url.txt").write_text(url + "\n")
        checks["base_session"] = sessions_of(pdu_info())

        n1_release = bytes.fromhex("2e0601d1")
        n1_complete = bytes.fromhex("2e0601d4")
        n2_part = bytes.fromhex("10")
        root_n1 = lambda cid: {"n1SmMsg": {"contentId": cid}}  # noqa: E731
        root_n2 = {"n2SmInfoType": "PDU_RES_REL_RSP",
                   "n2SmInfo": {"contentId": "ngap-sm"}}

        # Drive the release to the kill point.
        if args.point == "after_build":
            st, body = send(url, root_n1("5gnas-sm"),
                            [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_release)])
            checks["trigger_status"] = st
            checks["trigger_body"] = body
            trigger_kind = "0xd1"
        else:
            st, body = send(url, root_n1("5gnas-sm"),
                            [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_release)])
            checks["release_request_status"] = st
            st, body = send(url, root_n1("5gnas-sm"),
                            [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_complete)])
            checks["n1_complete_status"] = st
            st, body = send(url, root_n2,
                            [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
            checks["trigger_status"] = st
            checks["trigger_body"] = body
            trigger_kind = "n2"

        # The seam must have killed the Agent exactly at this point.
        try:
            rc_before = agent.wait(timeout=15)
        except subprocess.TimeoutExpired:
            rc_before = None
        checks["agent_exit_code"] = rc_before
        checks["agent_died_at_point"] = rc_before is not None
        log(f"Agent died at {args.point} rc={rc_before}")

        # Restart the same Agent without the kill seam.
        agent = start_agent(env, out, "after", "")
        checks["agent_restarted"] = True

        # The retry must fail closed, never rebuild/re-execute the procedure.
        if trigger_kind == "0xd1":
            st, body = send(url, root_n1("5gnas-sm"),
                            [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_release)])
        else:
            st, body = send(url, root_n2,
                            [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["retry_status"] = st
        checks["retry_body"] = body
        checks["retry_cause"] = (body or {}).get("cause")
        checks["retry_rejected"] = st == 409
        checks["retry_outcome_unknown"] = (
            checks["retry_cause"] == "OUTCOME_UNKNOWN")
        checks["retry_no_success"] = st not in (200, 204)
        checks["retry_no_command"] = not bool(
            body.get("n1SmHex") or body.get("n2SmHex"))

        # Also retry the N1 complete path when the trigger was 0xd1.
        if trigger_kind == "0xd1":
            st2, body2 = send(url, root_n1("5gnas-sm"),
                              [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_complete)])
            checks["retry_complete_status"] = st2
            checks["retry_complete_cause"] = (body2 or {}).get("cause")
            checks["retry_complete_rejected"] = st2 == 409

        # Owner truth before teardown.
        pdu_before = pdu_info()
        (out / "pdu-info-before-stop.json").write_text(
            json.dumps(pdu_before, indent=2) + "\n")
        checks["sessions_after_restart"] = sessions_of(pdu_before)
        checks["context_retained"] = any(
            s["supi"] == SUPI and s["psi"] == PSI
            for s in checks["sessions_after_restart"])
        smf_window = smf_log.read_text(errors="replace")[log_start:]
        (out / "smf-window-before-stop.log").write_text(smf_window)
        checks["session_removed_log"] = (
            "Number of SMF-Sessions is now 0" in smf_window)
        checks["owner_ssm"] = query_mas("ssm")
        checks["owner_upn"] = query_mas("upn")
        checks["owner_sc"] = query_mas("sc")
        ssm_ctx = (checks["owner_ssm"].get("body") or {}).get("context") or {}
        upn_ctx = (checks["owner_upn"].get("body") or {}).get("context") or {}
        sc_ctx = (checks["owner_sc"].get("body") or {}).get("context") or {}
        checks["owner_release_in_progress"] = ssm_ctx.get("releaseInProgress")
        checks["owner_pfcp_delete_state"] = upn_ctx.get("pfcpDeleteState")
        checks["owner_sc_lifecycle"] = sc_ctx.get("lifecycle")
        checks["owner_sc_commit_phase"] = sc_ctx.get("releaseCommitPhase")
        checks["owner_release_n1_complete"] = ssm_ctx.get("releaseN1Complete")
        checks["owner_release_n2_complete"] = ssm_ctx.get("releaseN2Complete")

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
        seqs = pfcp_delete_seqs(out / "pfcp.pcap")
        checks["pfcp_delete_sequences"] = seqs
        checks["pfcp_delete_count"] = len(seqs)

        trace_path = copy_new_trace(out, traced_before)
        trace_text = Path(trace_path).read_text(errors="replace") if trace_path else ""
        checks["mas_trace"] = trace_path
        checks["release_command_builds"] = trace_text.count(
            "release_command_built")
        checks["trace_pfcp_delete"] = trace_text.count("DELETE_UP_SESSION")
        checks["trace_sc_release"] = trace_text.count("RELEASE_SM_CONTEXT")
    except Exception as exc:  # noqa: BLE001
        checks["error"] = str(exc)
        rc = 1
    finally:
        with (out / "stack-stop.log").open("wb") as f:
            subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                           cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=180)
        for p in captures:
            subprocess.run(["sudo", "-n", "kill", str(p.pid)], capture_output=True)
        for p in (agent, procs.get("mock-amf")):
            if p and p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()

    point = args.point
    expect = {
        "after_build": {"pfcp": 0, "upf": 1},
        "before_cleanup": {"pfcp": 0, "upf": 1},
        "during_cleanup_pfcp": {"pfcp": 1, "upf": 0},
        "before_sc_finalize": {"pfcp": 1, "upf": 0},
    }[point]
    checks["expected_pfcp_deletes"] = expect["pfcp"]
    checks["expected_upf_sessions"] = expect["upf"]
    checks["pfcp_matches_expected"] = (
        checks.get("pfcp_delete_count") == expect["pfcp"])
    checks["upf_matches_expected"] = (
        checks.get("upf_sessionnbr") == expect["upf"])
    ok = all([
        checks.get("base_mock_status") == "PASS",
        checks.get("agent_died_at_point"),
        checks.get("agent_restarted"),
        checks.get("retry_rejected"),
        checks.get("retry_outcome_unknown"),
        checks.get("retry_no_success"),
        checks.get("retry_no_command"),
        checks.get("context_retained"),
        not checks.get("session_removed_log"),
        checks.get("release_command_builds") == 1,
        checks.get("pfcp_matches_expected"),
        checks.get("upf_matches_expected"),
        checks.get("owner_release_in_progress") is True,
    ])
    checks["verdict"] = "PASS" if ok else "FAIL"
    checks["note"] = (
        "No automatic replay: the restarted Agent answers OUTCOME_UNKNOWN and "
        "the Owner keeps the session. Explicit reconcile is a reported gap.")
    (out / "checks.json").write_text(json.dumps(checks, indent=2) + "\n")
    print(("PASS" if ok else "FAIL"), f"agent restart {point}")
    if rc == 0 and not ok:
        rc = 1
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
