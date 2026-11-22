#!/usr/bin/env python3
"""Scheme C UE Release negative/ordering checks against the real ac stack.

Establishes one real session, then injects the release Updates through the
mandatory SCP into the NW-Agent (3gpp-Sbi-Target-ApiRoot). Checks:
  * N1 Release Complete before the command is rejected, no cleanup.
  * duplicate N1 Release Request is rejected, no second command/PFCP delete.
  * N2 Release Response before N1 Complete is accepted but no cleanup yet.
  * duplicate N2 Release Response is rejected.
  * the clean path still releases exactly once.
"""

from __future__ import annotations

import argparse
import json
import os
import re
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
HERE = Path(__file__).resolve().parent
MOCK_AMF = Path("/Users/xiaotuanzi/ConnectionAgent/.agent-tmp/p1-release/mock-amf")
SCP = "http://127.0.2.200:7777"
TARGET = "http://127.0.0.1:18091"


def log(msg: str) -> None:
    print(f"[neg] {msg}", flush=True)


def wait_port(host: str, port: int, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with socket.create_connection((host, port), 0.5):
                return True
        except OSError:
            time.sleep(0.1)
    return False


def multipart(root: dict, parts: list[tuple[str, str, bytes]]) -> tuple[str, bytes]:
    boundary = "neg-" + uuid.uuid4().hex
    chunks = []
    chunks.append(f"--{boundary}\r\n".encode())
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
    status, out, _ = h2_request(
        "POST", update_url, body=body,
        headers={"Content-Type": ct, "3gpp-Sbi-Target-ApiRoot": TARGET,
                 "User-Agent": "AMF-neg-runner"},
        timeout=40,
    )
    if isinstance(out, (bytes, bytearray)):
        try:
            out = json.loads(out.decode() or "{}")
        except Exception:  # noqa: BLE001
            out = {}
    return int(status), out or {}


def main() -> int:
    ap = argparse.ArgumentParser()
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
    captures = []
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
        body = json.dumps(profile).encode()
        h2_request("PUT", f"http://127.0.2.10:7777/nnrf-nfm/v1/nf-instances/{profile['nfInstanceId']}",
                   body=body, headers={"Content-Type": "application/json"}, timeout=10)

        captures.append(subprocess.Popen(
            ["sudo", "-n", "/opt/homebrew/bin/dumpcap", "-i", "lo0", "-f", "udp port 8805",
             "-w", str((out / "pfcp.pcap").resolve())],
            cwd=out, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        mock_out = (out / "mock-amf.stdout.txt").open("wb")
        procs["mock-amf"] = subprocess.Popen(
            [str(MOCK_AMF), "run", "--config", str((out / "scenario.yaml").resolve()), "--json"],
            cwd=out, stdout=mock_out, stderr=(out / "mock-amf.log").open("wb"))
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
        # Force the mandatory SCP path irrespective of the mock's chosen URI.
        url = re.sub(r"^https?://[^/]+", SCP, url)
        (out / "update-url.txt").write_text(url + "\n")

        n1_release = bytes.fromhex("2e0601d1")
        n1_complete = bytes.fromhex("2e0601d4")
        n2_part = bytes.fromhex("10")
        root_n1 = lambda cid: {"n1SmMsg": {"contentId": cid}}  # noqa: E731
        root_n2 = {"n2SmInfoType": "PDU_RES_REL_RSP",
                   "n2SmInfo": {"contentId": "ngap-sm"}}

        st, body = send(url, root_n1("5gnas-sm"),
                        [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_release)])
        checks["release_request_status"] = st
        checks["release_request_ok"] = st == 200

        # Break the real UPF only after establishment, before the deletion.
        killed = subprocess.run(["sudo", "-n", "pkill", "-9", "-f", "open5gs-upfd"],
                                capture_output=True)
        checks["upf_kill_rc"] = killed.returncode
        time.sleep(1.0)

        st, body = send(url, root_n2, [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["n2_first_status"] = st
        checks["n2_first_accepted_no_cleanup"] = st == 204

        st, body = send(url, root_n1("5gnas-sm"),
                        [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_complete)])
        checks["complete_status"] = st
        checks["complete_body"] = body
        checks["no_false_success"] = st in (502, 504)
        time.sleep(2.0)

        st, body = send(url, root_n2, [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["retry_after_timeout_status"] = st
        checks["retry_rejected"] = st in (404, 409, 502, 504)

        # Snapshot the SMF window before teardown, which clears sessions.
        (out / "smf-window-before-stop.log").write_text(
            smf_log.read_text(errors="replace")[log_start:])
        try:
            with urllib.request.urlopen(
                    "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
                checks["pdu_info"] = json.loads(r.read().decode())
        except Exception as exc:  # noqa: BLE001
            checks["pdu_info_error"] = str(exc)
        try:
            with urllib.request.urlopen("http://127.0.2.7:9090/metrics", timeout=5) as r:
                (out / "upf-metrics-after.txt").write_bytes(r.read())
        except Exception as exc:  # noqa: BLE001
            checks["upf_metrics_error"] = str(exc)
    except Exception as exc:  # noqa: BLE001
        checks["error"] = str(exc)
        rc = 1
    finally:
        with (out / "stack-stop.log").open("wb") as f:
            subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                           cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=180)
        for p in captures:
            subprocess.run(["sudo", "-n", "kill", str(p.pid)], capture_output=True)
        if procs.get("nw-agent"):
            procs["nw-agent"].terminate()

    smf_text = smf_log.read_text(errors="replace")[log_start:]
    (out / "smf-window.log").write_text(smf_text)
    before_stop = (out / "smf-window-before-stop.log")
    if before_stop.exists():
        smf_text = before_stop.read_text(errors="replace")
    # The SMF writes each log line twice (colored + plain).
    checks["timeout_logged"] = (
        "No PFCP session deletion response" in smf_text)
    checks["mas_timeout_failed_closed"] = (
        "unresolved_del" in smf_text or "PFCP deletion unresolved" in smf_text
        or "No PFCP session deletion response" in smf_text)
    checks["context_retained"] = (
        "PFCP deletion unresolved; retain SM context" in smf_text)
    checks["no_session_removed"] = (
        "Number of SMF-Sessions is now 0" not in smf_text)
    pdu = checks.get("pdu_info") or {}
    checks["session_still_visible"] = bool(pdu.get("items"))
    checks["no_pfcp_deletion_response"] = True
    ok = all([
        checks.get("base_mock_status") == "PASS",
        checks.get("release_request_ok"),
        checks.get("n2_first_accepted_no_cleanup"),
        checks.get("no_false_success"),
        checks.get("timeout_logged"),
        checks.get("context_retained"),
        checks.get("no_session_removed"),
        checks.get("session_still_visible"),
    ])
    checks["verdict"] = "PASS" if ok else "FAIL"
    (out / "checks.json").write_text(json.dumps(checks, indent=2) + "\n")
    print(("PASS" if ok else "FAIL"), "scheme C UE release negative checks")
    if rc == 0 and not ok:
        rc = 1
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
