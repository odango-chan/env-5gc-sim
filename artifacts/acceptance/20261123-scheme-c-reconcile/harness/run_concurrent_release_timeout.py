#!/usr/bin/env python3
"""P3.3: one normal Session Release in parallel with one PFCP delete timeout.

Both UEs are established and released by Mock AMF `parallel` groups; the
Session Deletion response is dropped for exactly one SUPI/PSI. Session A must
complete and clear, Session B must stay UNKNOWN with its own MAS Frame,
generation and SEID, and A's success must not unblock B.
"""

from __future__ import annotations

import argparse
import hashlib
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
MOCK_AMF = Path("/Users/xiaotuanzi/ConnectionAgent/.agent-tmp/p1-release/mock-amf")
SMF = "http://127.0.2.4:7777"
AGENT = "http://127.0.0.1:18091"
QUERY_TOKEN = "change-me"
A_SUPI = "imsi-999700000000001"
B_SUPI = "imsi-999700000000020"
PSI = 6


def log(msg: str) -> None:
    print(f"[conc] {msg}", flush=True)


def wait_port(host: str, port: int, timeout: float = 20.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with socket.create_connection((host, port), 0.5):
                return True
        except OSError:
            time.sleep(0.1)
    return False


def sbi_json(url: str, body: dict, token: str = "X-OpenAMSM-Query-Token") -> tuple[int, dict]:
    status, out, _ = h2_request(
        "POST", url, body=json.dumps(body).encode(),
        headers={"Content-Type": "application/json", token: QUERY_TOKEN},
        timeout=10)
    try:
        return int(status), json.loads(out.decode() or "{}")
    except Exception:  # noqa: BLE001
        return int(status), {}


def owner_context(mas: str, supi: str, psi: int) -> tuple[int, dict]:
    status, parsed = sbi_json(f"{SMF}/nsmf-{mas}-context/v1/query",
                              {"supi": supi, "pduSessionId": psi})
    ctx = parsed.get("context") if isinstance(parsed, dict) else None
    return status, ctx if isinstance(ctx, dict) else {}


def pdu_info() -> dict:
    with urllib.request.urlopen(
            "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
        return json.loads(r.read().decode())


def sessions_of(pdu: dict) -> set[tuple[str, int]]:
    out = set()
    for ue in pdu.get("items") or []:
        for pdu_item in ue.get("pdu") or []:
            out.add((ue.get("supi"), int(pdu_item.get("psi"))))
    return out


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
    checks: dict = {}
    rc = 0
    agent = None
    capture = None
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
            "OPENAMSM_SMF_SBI_BASE": SMF,
            "OPENAMSM_AMF_BASE": "http://127.0.0.1:18094",
            "OPENAMSM_ORCH_TOKEN": "ac-c-token",
            "OPENAMSM_QUERY_TOKEN": QUERY_TOKEN,
            "OPENAMSM_PLAN_LIBRARY_DIR": str(NW_AGENT / "plans"),
        })
        agent = subprocess.Popen(
            [str(VENV), "-u", "server.py", "--host", "127.0.0.1", "--port", "18091"],
            cwd=NW_AGENT, env=env,
            stdout=(out / "nw-agent.log").open("wb"), stderr=subprocess.STDOUT)
        if not wait_port("127.0.0.1", 18091, 20):
            raise RuntimeError("NW-Agent did not listen")
        inject = {
            "OPENAMSM_TEST_PFCP_DROP_DEL_RESP": f"{B_SUPI}:{PSI}",
            "OPENAMSM_PLAN_LIBRARY_DIR": str(NW_AGENT / "plans"),
        }
        start_argv = ["sudo", "-n", "env"] + [f"{k}={v}" for k, v in inject.items()] + [
            "./bin/env-openamsm", "start", "--profile", args.profile]
        log_start = smf_log.stat().st_size if smf_log.exists() else 0
        with (out / "stack-start.log").open("wb") as f:
            start = subprocess.run(start_argv, cwd=ENV_ROOT, stdout=f,
                                   stderr=subprocess.STDOUT, timeout=300)
        if start.returncode != 0:
            raise RuntimeError("stack start failed")
        deadline = time.time() + 20
        while time.time() < deadline:
            if "PFCP associated" in smf_log.read_text(errors="replace")[log_start:]:
                break
            time.sleep(0.2)
        profile_doc = json.loads(Path(args.amf_profile).read_text())
        profile_doc["nfInstanceId"] = f"mock-amf-{args.run_id}"
        h2_request("PUT", f"http://127.0.2.10:7777/nnrf-nfm/v1/nf-instances/{profile_doc['nfInstanceId']}",
                   body=json.dumps(profile_doc).encode(),
                   headers={"Content-Type": "application/json"}, timeout=10)
        capture = subprocess.Popen(
            ["sudo", "-n", "/opt/homebrew/bin/dumpcap", "-i", "lo0",
             "-f", "udp port 8805", "-w", str((out / "pfcp.pcap").resolve())],
            cwd=out, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        mock = subprocess.Popen(
            [str(MOCK_AMF), "run", "--config", str((out / "scenario.yaml").resolve()), "--json"],
            cwd=out, stdout=(out / "mock-amf.stdout.txt").open("wb"),
            stderr=(out / "mock-amf.log").open("wb"))
        mock.wait(timeout=240)
        time.sleep(1.0)
        text = (out / "mock-amf.stdout.txt").read_text(errors="replace")
        i = text.find("{")
        res = json.loads(text[i:text.rfind("}") + 1])
        checks["mock_status"] = res.get("status")
        checks["parallel_groups"] = sum(
            1 for s in res.get("steps") or [] if s.get("action") == "parallel")
        urls: dict[str, str] = {}
        for ev in res.get("events") or []:
            u = (ev.get("detail") or {}).get("effectiveRequestUri") or ""
            supi = ev.get("supi")
            if "/sm-contexts/" in u and supi:
                urls[str(supi)] = re.sub(r"^https?://[^/]+", "http://127.0.2.200:7777", u)
        checks["urls"] = urls
        checks["release_steps"] = [
            {"ue": s.get("ue"), "status": s.get("status")}
            for s in res.get("steps") or []
        ]

        pdu = pdu_info()
        checks["pdu_info_after_parallel"] = pdu
        live = sessions_of(pdu)
        checks["sessionA_cleared"] = (A_SUPI, PSI) not in live
        checks["sessionB_retained"] = (B_SUPI, PSI) in live

        sa, ssmA = owner_context("ssm", A_SUPI, PSI)
        sb, ssmB = owner_context("ssm", B_SUPI, PSI)
        ua, upnA = owner_context("upn", A_SUPI, PSI)
        ub, upnB = owner_context("upn", B_SUPI, PSI)
        checks["ssm_A"] = ssmA
        checks["ssm_B"] = ssmB
        checks["upn_status_A"] = ua
        checks["upn_status_B"] = ub
        checks["upn_A"] = upnA
        checks["upn_B"] = upnB
        checks["B_unknown"] = upnB.get("pfcpDeleteState") == "UNKNOWN"
        checks["B_generation"] = upnB.get("pfcpDeleteGeneration")
        checks["A_reconcile_state"] = upnA.get("pfcpReconcileState")

        ag_status, ag_body, _ = h2_request("GET", f"{AGENT}/admin/statez", timeout=5)
        try:
            statez = json.loads(ag_body.decode() or "{}")
        except Exception:  # noqa: BLE001
            statez = {}
        checks["agent_statez"] = statez
        checks["B_agent_unknown"] = any(
            a.get("supi") == B_SUPI and a.get("releasePhase") == "UNKNOWN"
            for a in statez.get("assocs") or [])
        checks["A_agent_tombstoned"] = any(
            t.get("supi") == A_SUPI and t.get("outcome") == "COMPLETED"
            for t in statez.get("tombstones") or [])

        # Reconcile only B from a real read-only UPF observation.
        with urllib.request.urlopen(
                "http://127.0.2.7:9090/session-info?page=0&page_size=20",
                timeout=5) as r:
            raw = r.read().decode()
        (out / "upf-session-info.json").write_text(raw)
        obs = json.loads(raw or "{}")
        seid_b = str(upnB.get("n4Seid") or "")
        present_b = any(str(it.get("upf_n4_seid")) == seid_b
                        for it in obs.get("items") or [] if isinstance(it, dict))
        checks["targetSeid_B"] = seid_b
        checks["targetPresent_B"] = present_b
        gen_b = int(upnB.get("pfcpDeleteGeneration") or 0)
        reconcile = {
            "reconcileId": f"rec-{uuid.uuid4().hex[:12]}",
            "supi": B_SUPI,
            "pduSessionId": PSI,
            "sessionGeneration": gen_b,
            "masStepId": upnB.get("pfcpDeleteStepId"),
            "masCorrId": upnB.get("pfcpDeleteCorrId"),
            "masEpoch": int(upnB.get("pfcpDeleteEpoch") or 0),
            "n4Seid": seid_b,
            "upfId": upnB.get("pfcpDeleteUpfId"),
            "expectedDeleteState": "UNKNOWN",
            "operator": "acceptance-harness",
            "reason": "P3.3 B-only reconcile after parallel timeout",
            "evidence": {
                "source": "UPF_OBSERVATION",
                "observedAtUnix": int(time.time()),
                "raw": raw,
                "sha256": hashlib.sha256(raw.encode()).hexdigest(),
            },
        }
        rs, rb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", reconcile,
                          "X-OpenAMSM-Reconcile-Token")
        checks["reconcile_status"] = rs
        checks["reconcile_body"] = rb
        checks["A_reconcile_state_after"] = owner_context("upn", A_SUPI, PSI)[1].get(
            "pfcpReconcileState")
        checks["A_still_gone"] = (A_SUPI, PSI) not in sessions_of(pdu_info())

        b_url = urls.get(B_SUPI) or ""
        sm_ref = b_url.split("/sm-contexts/")[1].split("/")[0] if "/sm-contexts/" in b_url else ""
        recovery = {
            "supi": B_SUPI,
            "pduSessionId": PSI,
            "smContextRef": sm_ref,
            "sessionGeneration": int(ssmB.get("releaseGeneration") or 0),
            "releaseTxn": ssmB.get("releaseTxn") or "",
            "operator": "acceptance-harness",
            "reason": "P3.3 B-only explicit recovery",
            "confirm": "RECOVER",
        }
        rec_status, rec_raw, _ = h2_request(
            "POST", f"{AGENT}/nnwagent-admin/v1/release-recovery",
            body=json.dumps(recovery).encode(),
            headers={"Content-Type": "application/json"}, timeout=40)
        try:
            rec_body = json.loads(rec_raw.decode() or "{}")
        except Exception:  # noqa: BLE001
            rec_body = {}
        checks["recovery_status"] = int(rec_status)
        checks["recovery_body"] = rec_body
        final_pdu = pdu_info()
        checks["pdu_info_final"] = final_pdu
        checks["all_cleared"] = not sessions_of(final_pdu)

        smf_text = smf_log.read_text(errors="replace")[log_start:]
        (out / "smf-window.log").write_text(smf_text)
        checks["B_unknown_logged"] = "outcome UNKNOWN" in smf_text

        pcap = out / "pfcp.pcap"
        if pcap.exists():
            subprocess.run(["sudo", "-n", "chmod", "a+r", str(pcap)],
                           capture_output=True)
            checks["pcap_sha256"] = hashlib.sha256(pcap.read_bytes()).hexdigest()
            try:
                ts = subprocess.run(
                    ["tshark", "-r", str(pcap), "-Y", "pfcp",
                     "-T", "fields", "-e", "pfcp.msg_type",
                     "-e", "pfcp.seqno"],
                    capture_output=True, text=True, timeout=60)
                seqs = set()
                for line in (ts.stdout or "").splitlines():
                    parts = line.split("\t")
                    if len(parts) >= 2 and parts[0].strip() == "54":
                        seqs.add(parts[1].strip())
                checks["pfcp_delete_distinct_transactions"] = len(seqs)
            except Exception as exc:  # noqa: BLE001
                checks["pfcp_capture_error"] = str(exc)

        ok = all([
            checks.get("sessionA_cleared") is True,
            checks.get("sessionB_retained") is True,
            checks.get("B_unknown") is True,
            checks.get("B_agent_unknown") is True,
            checks.get("A_agent_tombstoned") is True,
            checks.get("targetPresent_B") is False,
            checks.get("reconcile_status") == 200,
            checks.get("reconcile_body", {}).get("outcome") == "CONFIRMED_DELETED",
            checks.get("A_reconcile_state_after") in (None, "NONE"),
            checks.get("A_still_gone") is True,
            checks.get("recovery_status") == 200,
            checks.get("recovery_body", {}).get("status") == "COMPLETED",
            checks.get("all_cleared") is True,
            checks.get("B_unknown_logged") is True,
            checks.get("pfcp_delete_distinct_transactions") == 2,
        ])
        checks["verdict"] = "PASS" if ok else "FAIL"
    except Exception as exc:  # noqa: BLE001
        checks["error"] = str(exc)
        checks["verdict"] = "FAIL"
        rc = 1
        import traceback
        traceback.print_exc()
    finally:
        with (out / "stack-stop.log").open("wb") as f:
            subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", args.profile],
                           cwd=ENV_ROOT, stdout=f, stderr=subprocess.STDOUT, timeout=180)
        if capture is not None:
            subprocess.run(["sudo", "-n", "kill", str(capture.pid)], capture_output=True)
        if agent is not None:
            agent.terminate()
    (out / "checks.json").write_text(json.dumps(checks, indent=2) + "\n")
    print(("PASS" if checks.get("verdict") == "PASS" else "FAIL"),
          "concurrent release vs PFCP timeout")
    return rc if rc else (0 if checks.get("verdict") == "PASS" else 1)


if __name__ == "__main__":
    raise SystemExit(main())
