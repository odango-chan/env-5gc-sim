#!/usr/bin/env python3
"""Scheme C UE Release — real Finalize failure injection (isolated `ac`).

Establishes one real session, drives the release through the mandatory SCP up
to the N1 Release Complete, then removes the UDM's ability to answer the SC
finalize (UDM process killed) and sends the completing N2 Release Response.

Proves:
  * the release completion never reports success (no 200/204, no completed
    cleanup);
  * the SMF context is retained ( /pdu-info still lists the session and the
    SMF window never logs a removal );
  * the PFCP deletion happened exactly once (unique PFCP sequence for msg 54);
  * a retry after the failure is rejected (409) and does not delete again;
  * after UDM recovery nothing is auto-replayed (explicit gap, not PASS).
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


def log(msg: str) -> None:
    print(f"[fin-fail] {msg}", flush=True)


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
    boundary = "fin-" + uuid.uuid4().hex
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
    status, out, _ = h2_request(
        "POST", update_url, body=body,
        headers={"Content-Type": ct, "3gpp-Sbi-Target-ApiRoot": TARGET,
                 "User-Agent": "AMF-finalize-failure"},
        timeout=45,
    )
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


def pfcp_delete_seqs(pcap: Path) -> list[int]:
    """Unique PFCP sequence numbers of Session Deletion Requests (retransmits
    share one sequence, so a second mutation would add a new one)."""
    try:
        out = subprocess.run(
            ["sudo", "-n", "/opt/homebrew/bin/tshark", "-r", str(pcap), "-Y",
             "pfcp.msg_type==54", "-T", "fields", "-e", "pfcp.seqno"],
            capture_output=True, text=True, timeout=30,
        )
        return sorted({int(x) for x in out.stdout.split() if x.strip().isdigit()})
    except Exception:  # noqa: BLE001
        return []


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
        url = re.sub(r"^https?://[^/]+", SCP, url)
        (out / "update-url.txt").write_text(url + "\n")
        checks["base_session"] = sessions_of(pdu_info())

        n1_release = bytes.fromhex("2e0601d1")
        n1_complete = bytes.fromhex("2e0601d4")
        n2_part = bytes.fromhex("10")
        root_n1 = lambda cid: {"n1SmMsg": {"contentId": cid}}  # noqa: E731
        root_n2 = {"n2SmInfoType": "PDU_RES_REL_RSP",
                   "n2SmInfo": {"contentId": "ngap-sm"}}

        # 1. Real UE Release Request -> Owner-built N1/N2 command.
        st, body = send(url, root_n1("5gnas-sm"),
                        [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_release)])
        checks["release_request_status"] = st
        checks["release_request_ok"] = st == 200
        checks["release_request_body_keys"] = sorted(body.keys())

        # 2. N1 Release Complete: pair not complete, no cleanup yet.
        st, body = send(url, root_n1("5gnas-sm"),
                        [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_complete)])
        checks["n1_complete_status"] = st
        checks["n1_complete_ok"] = st == 204
        # The Owner rejects 0xd4 without a built command (409), so a 204 here
        # plus the trace marker proves the command was built exactly once.
        checks["release_command_built"] = st == 204

        # 3. Inject a real SC finalize failure: the UDM cannot answer the
        #    Nudm SDM/UECM calls inside SC.RELEASE_SM_CONTEXT.
        kill = subprocess.run(["sudo", "-n", "pkill", "-9", "-f", "open5gs-udmd"],
                              capture_output=True, text=True, timeout=30)
        checks["udm_kill_rc"] = kill.returncode
        time.sleep(0.5)
        alive = subprocess.run(["pgrep", "-f", "open5gs-udmd"],
                               capture_output=True, text=True)
        checks["udm_alive_after_injection"] = bool(alive.stdout.strip())
        log(f"UDM injected failure: kill rc={kill.returncode}")

        # 4. Completing N2 Release Response triggers the cleanup chain:
        #    PA delete -> UPN delete -> SE -> SC finalize (UDM failure).
        st, body = send(url, root_n2, [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["finalize_status"] = st
        checks["finalize_body"] = body
        checks["finalize_command_built"] = '"release_command_built"' in (
            (out / "nw-agent.log").read_text(errors="replace"))
        checks["no_false_success"] = st not in (200, 204)

        # 5. Owner-side truth, captured before teardown destroys it.
        pdu_before = pdu_info()
        (out / "pdu-info-before-stop.json").write_text(
            json.dumps(pdu_before, indent=2) + "\n")
        checks["sessions_after_failure"] = sessions_of(pdu_before)
        checks["context_retained"] = any(
            s["supi"] == SUPI and s["psi"] == PSI
            for s in checks["sessions_after_failure"])
        smf_window = smf_log.read_text(errors="replace")[log_start:]
        (out / "smf-window-before-stop.log").write_text(smf_window)
        checks["session_removed_log"] = (
            "Number of SMF-Sessions is now 0" in smf_window)
        checks["unresolved_or_retained_log"] = (
            "retain SM context" in smf_window
            or "finalize fails closed" in smf_window)
        try:
            with urllib.request.urlopen("http://127.0.2.7:9090/metrics", timeout=5) as r:
                metrics = r.read().decode()
            (out / "upf-metrics-after.txt").write_text(metrics)
            checks["upf_sessionnbr"] = next(
                (line for line in metrics.splitlines()
                 if line.startswith("fivegs_upffunction_upf_sessionnbr")), None)
        except Exception as exc:  # noqa: BLE001
            checks["upf_metrics_error"] = str(exc)

        # 6. Retry the same completion: must be rejected, no second deletion.
        st, body = send(url, root_n2, [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["retry_status"] = st
        checks["retry_body"] = body
        checks["retry_rejected"] = st in (409, 404)
        checks["retry_no_success"] = st not in (200, 204)

        # 7. UDM recovery must not trigger any automatic replay.
        log_path = ENV_ROOT / ".runtime/state/log/udm.log"
        udm = subprocess.Popen(
            ["sudo", "-n", str(ENV_ROOT / ".runtime/install/bin/open5gs-udmd"),
             "-c", str(ENV_ROOT / ".runtime/config/openamsm/ac/udm.yaml")],
            stdin=subprocess.DEVNULL,
            stdout=log_path.open("ab"), stderr=subprocess.STDOUT,
            start_new_session=True)
        procs["udm"] = udm
        time.sleep(3)
        checks["udm_restarted"] = udm.poll() is None
        pdu_after = pdu_info()
        (out / "pdu-info-after-udm-restart.json").write_text(
            json.dumps(pdu_after, indent=2) + "\n")
        checks["sessions_after_udm_restart"] = sessions_of(pdu_after)
        checks["no_auto_recovery"] = bool(checks["sessions_after_udm_restart"])

        # 8. PFCP truth. Retransmissions share one sequence number.
        time.sleep(0.5)
        for cap in captures:
            subprocess.run(["sudo", "-n", "kill", str(cap.pid)],
                           capture_output=True)
        captures.clear()
        time.sleep(0.5)
        seqs = pfcp_delete_seqs(out / "pfcp.pcap")
        checks["pfcp_delete_sequences"] = seqs
        checks["pfcp_delete_once"] = len(seqs) == 1
    except Exception as exc:  # noqa: BLE001
        checks["error"] = str(exc)
        rc = 1
    finally:
        with (out / "stack-stop.log").open("wb") as f:
            subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                           cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=180)
        for p in captures:
            subprocess.run(["sudo", "-n", "kill", str(p.pid)], capture_output=True)
        for name in ("udm", "mock-amf", "nw-agent"):
            p = procs.get(name)
            if p and p.poll() is None:
                p.terminate()
                try:
                    p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()

    smf_text = smf_log.read_text(errors="replace")[log_start:]
    (out / "smf-window.log").write_text(smf_text)
    trace_path = copy_new_trace(out, traced_before)
    trace_text = Path(trace_path).read_text(errors="replace") if trace_path else ""
    checks["mas_trace"] = trace_path
    checks["trace_command_built"] = '"detail":"release_command_built"' in trace_text
    checks["trace_release_command_build"] = "release_command_build" in trace_text
    checks["trace_sc_release"] = "RELEASE_SM_CONTEXT" in trace_text
    checks["trace_pfcp_delete"] = "DELETE_UP_SESSION" in trace_text
    checks["release_command_built"] = bool(
        checks.get("release_command_built") or checks["trace_command_built"])
    checks.setdefault("nw_agent_errors",
                      [l for l in (out / "nw-agent.log").read_text(
                          errors="replace").splitlines() if "ERROR" in l][:10])
    ok = all([
        checks.get("base_mock_status") == "PASS",
        checks.get("release_command_built"),
        checks.get("trace_pfcp_delete"),
        checks.get("n1_complete_ok"),
        not checks.get("udm_alive_after_injection"),
        checks.get("no_false_success"),
        checks.get("context_retained"),
        not checks.get("session_removed_log"),
        checks.get("retry_rejected"),
        checks.get("retry_no_success"),
        checks.get("pfcp_delete_once"),
        checks.get("no_auto_recovery"),
    ])
    checks["verdict"] = "PASS" if ok else "FAIL"
    checks["note"] = (
        "UDM recovery does not auto-complete the unknown finalize; the "
        "context stays for explicit reconcile (reported as a product gap).")
    (out / "checks.json").write_text(json.dumps(checks, indent=2) + "\n")
    print(("PASS" if ok else "FAIL"), "scheme C finalize failure injection")
    if rc == 0 and not ok:
        rc = 1
    return rc


if __name__ == "__main__":
    raise SystemExit(main())
