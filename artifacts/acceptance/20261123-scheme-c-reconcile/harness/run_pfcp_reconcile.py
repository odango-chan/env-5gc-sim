#!/usr/bin/env python3
"""P3.1/P3.2: real PFCP UNKNOWN -> explicit Owner reconcile -> recovery.

One real ac-stack session is established through the Mock AMF; the Session
Deletion response is dropped for that exact SUPI/PSI (or the deletion is sent
with a deliberately wrong SEID and its answer dropped). The SMF must reach
UNKNOWN, the Owner reconcile endpoint must resolve it from a real read-only
UPF /session-info observation, and only then may the explicit Agent recovery
finalize the context. No second PFCP Session Deletion may appear.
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
SCP = "http://127.0.2.200:7777"
AGENT = "http://127.0.0.1:18091"
SMF = "http://127.0.2.4:7777"
QUERY_TOKEN = "change-me"


def log(msg: str) -> None:
    print(f"[reconcile] {msg}", flush=True)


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
    boundary = "rec-" + uuid.uuid4().hex
    chunks = [f"--{boundary}\r\n".encode(), b"Content-Type: application/json\r\n\r\n"]
    chunks.append(json.dumps(root).encode() + b"\r\n")
    for cid, ctype, payload in parts:
        chunks.append(f"--{boundary}\r\n".encode())
        chunks.append(f"Content-Type: {ctype}\r\nContent-ID: {cid}\r\n\r\n".encode())
        chunks.append(payload + b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode())
    ct = f'multipart/related; type="application/json"; boundary="{boundary}"'
    return ct, b"".join(chunks)


def send_update(update_url: str, root: dict, parts: list) -> tuple[int, dict]:
    ct, body = multipart(root, parts)
    status, out, _ = h2_request(
        "POST", update_url, body=body,
        headers={"Content-Type": ct, "3gpp-Sbi-Target-ApiRoot": AGENT,
                 "User-Agent": "AMF-reconcile-runner"}, timeout=45)
    try:
        parsed = json.loads(out.decode() or "{}")
    except Exception:  # noqa: BLE001
        parsed = {}
    return int(status), parsed


def sbi_json(url: str, body: dict, token_header: str) -> tuple[int, dict]:
    status, out, _ = h2_request(
        "POST", url, body=json.dumps(body).encode(),
        headers={"Content-Type": "application/json", token_header: QUERY_TOKEN},
        timeout=10)
    try:
        return int(status), json.loads(out.decode() or "{}")
    except Exception:  # noqa: BLE001
        return int(status), {}


def owner_context(mas: str, supi: str, psi: int) -> tuple[int, dict]:
    status, parsed = sbi_json(
        f"{SMF}/nsmf-{mas}-context/v1/query",
        {"supi": supi, "pduSessionId": psi}, "X-OpenAMSM-Query-Token")
    ctx = parsed.get("context") if isinstance(parsed, dict) else None
    return status, ctx if isinstance(ctx, dict) else {}


def upf_observation() -> tuple[str, dict]:
    with urllib.request.urlopen(
            "http://127.0.2.7:9090/session-info?page=0&page_size=20",
            timeout=5) as resp:
        raw = resp.read().decode()
    return raw, json.loads(raw or "{}")


def stop_all(profile: str) -> None:
    subprocess.run(["sudo", "-n", "./bin/env-openamsm", "stop", "--profile", profile],
                   cwd=ENV_ROOT, stdout=subprocess.DEVNULL,
                   stderr=subprocess.DEVNULL, timeout=180)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--scenario", required=True)
    ap.add_argument("--amf-profile", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--profile", default="ac")
    ap.add_argument("--supi", required=True)
    ap.add_argument("--psi", type=int, required=True)
    ap.add_argument("--mode", choices=("deleted", "present"), required=True)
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
    target = f"{args.supi}:{args.psi}"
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
            "OPENAMSM_TEST_PFCP_DROP_DEL_RESP": target,
            "OPENAMSM_PLAN_LIBRARY_DIR": str(NW_AGENT / "plans"),
        }
        if args.mode == "present":
            # The deletion is answered Session-Context-Not-Found for a wrong
            # SEID and that answer is dropped, so the real session remains.
            inject["OPENAMSM_TEST_PFCP_DEL_SEID_OVERRIDE"] = f"{target}=424242"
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
        mock.wait(timeout=180)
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
            raise RuntimeError("no sm-context update URL")
        url = re.sub(r"^https?://[^/]+", SCP, url)
        sm_ref = url.split("/sm-contexts/")[1].split("/")[0]
        (out / "update-url.txt").write_text(url + "\n")

        n1_rel = bytes.fromhex("2e0601d1")
        n1_done = bytes.fromhex("2e0601d4")
        n2_part = bytes.fromhex("10")
        root_n1 = lambda cid: {"n1SmMsg": {"contentId": cid}}  # noqa: E731
        root_n2 = {"n2SmInfoType": "PDU_RES_REL_RSP", "n2SmInfo": {"contentId": "ngap-sm"}}

        st, _ = send_update(url, root_n1("5gnas-sm"),
                            [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_rel)])
        checks["release_request_status"] = st
        st, _ = send_update(url, root_n2,
                            [("ngap-sm", "application/vnd.3gpp.ngap", n2_part)])
        checks["n2_status"] = st
        st, body = send_update(url, root_n1("5gnas-sm"),
                               [("5gnas-sm", "application/vnd.3gpp.5gnas", n1_done)])
        checks["complete_status"] = st
        checks["complete_body"] = body
        # Wait for the real PFCP timeout path, never assume it.
        us, upn = 0, {}
        deadline = time.time() + 45
        while time.time() < deadline:
            us, upn = owner_context("upn", args.supi, args.psi)
            if us == 200 and upn.get("pfcpDeleteState") == "UNKNOWN":
                break
            time.sleep(0.5)
        ss, ssm = owner_context("ssm", args.supi, args.psi)
        checks["upn_query_status"] = us
        checks["ssm_query_status"] = ss
        checks["upn"] = upn
        checks["ssm"] = ssm
        raw, obs = upf_observation()
        (out / "upf-session-info.json").write_text(raw)
        target_seid = str(upn.get("n4Seid") or "")
        present_at_upf = any(
            str(it.get("upf_n4_seid")) == target_seid
            for it in (obs.get("items") or []) if isinstance(it, dict))
        checks["targetSeid"] = target_seid
        checks["targetPresentAtUpf"] = present_at_upf

        gen = int(upn.get("pfcpDeleteGeneration") or 0)
        reconcile = {
            "reconcileId": f"rec-{uuid.uuid4().hex[:12]}",
            "supi": args.supi,
            "pduSessionId": args.psi,
            "sessionGeneration": gen,
            "masStepId": upn.get("pfcpDeleteStepId"),
            "masCorrId": upn.get("pfcpDeleteCorrId"),
            "masEpoch": int(upn.get("pfcpDeleteEpoch") or 0),
            "n4Seid": target_seid,
            "upfId": upn.get("pfcpDeleteUpfId"),
            "expectedDeleteState": "UNKNOWN",
            "operator": "acceptance-harness",
            "reason": "P3.1 real UNKNOWN reconcile",
            "evidence": {
                "source": "UPF_OBSERVATION",
                "observedAtUnix": int(time.time()),
                "raw": raw,
                "sha256": hashlib.sha256(raw.encode()).hexdigest(),
            },
        }
        (out / "reconcile-request.json").write_text(json.dumps(reconcile, indent=2))
        rs, rb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", reconcile,
                          "X-OpenAMSM-Reconcile-Token")
        checks["reconcile_status"] = rs
        checks["reconcile_body"] = rb

        # Negative identities must be rejected without changing the state.
        neg = dict(reconcile)
        neg["reconcileId"] = f"rec-neg-{uuid.uuid4().hex[:8]}"
        neg["sessionGeneration"] = gen + 1
        ns, nb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", neg,
                          "X-OpenAMSM-Reconcile-Token")
        checks["wrong_generation_status"] = ns
        checks["wrong_generation_cause"] = (nb or {}).get("cause")

        # Duplicate identical reconcile is a stable replay, never a new mutation.
        ds, db = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", reconcile,
                          "X-OpenAMSM-Reconcile-Token")
        checks["duplicate_reconcile_status"] = ds
        checks["duplicate_outcome"] = (db or {}).get("outcome")

        # Wrong SEID / cross-PSI / stale observation / bad digest must all be
        # refused without touching the recorded decision.
        wrong = dict(reconcile)
        wrong["reconcileId"] = f"rec-neg-seid-{uuid.uuid4().hex[:8]}"
        wrong["n4Seid"] = "999999999"
        ws, wb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", wrong,
                          "X-OpenAMSM-Reconcile-Token")
        checks["wrong_seid_status"] = ws
        checks["wrong_seid_cause"] = (wb or {}).get("cause")

        cross = dict(reconcile)
        cross["reconcileId"] = f"rec-neg-psi-{uuid.uuid4().hex[:8]}"
        cross["pduSessionId"] = args.psi + 1
        cs, cb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", cross,
                          "X-OpenAMSM-Reconcile-Token")
        checks["cross_session_status"] = cs

        stale = dict(reconcile)
        stale["reconcileId"] = f"rec-neg-stale-{uuid.uuid4().hex[:8]}"
        stale["evidence"] = dict(reconcile["evidence"])
        stale["evidence"]["observedAtUnix"] = int(time.time()) - 3600
        sts, stb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", stale,
                            "X-OpenAMSM-Reconcile-Token")
        checks["stale_observation_status"] = sts
        checks["stale_observation_cause"] = (stb or {}).get("cause")

        bad = dict(reconcile)
        bad["reconcileId"] = f"rec-neg-digest-{uuid.uuid4().hex[:8]}"
        bad["evidence"] = dict(reconcile["evidence"])
        bad["evidence"]["sha256"] = "0" * 64
        bs, bb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", bad,
                          "X-OpenAMSM-Reconcile-Token")
        checks["bad_digest_status"] = bs
        checks["bad_digest_cause"] = (bb or {}).get("cause")

        no_operator = dict(reconcile)
        no_operator["reconcileId"] = f"rec-neg-op-{uuid.uuid4().hex[:8]}"
        no_operator["operator"] = ""
        ops, opb = sbi_json(f"{SMF}/nsmf-upn-context/v1/reconcile", no_operator,
                            "X-OpenAMSM-Reconcile-Token")
        checks["no_operator_status"] = ops
        checks["no_operator_cause"] = (opb or {}).get("cause")

        after_u, after = owner_context("upn", args.supi, args.psi)
        checks["reconcile_state_after"] = after.get("pfcpReconcileState")
        checks["pfcp_state_after"] = after.get("pfcpDeleteState")
        checks["pfcp_outstanding_after"] = after.get("pfcpDeleteOutstanding")

        # Verify the pdu-info view before any recovery.
        with urllib.request.urlopen(
                "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
            checks["pdu_info_before_recovery"] = json.loads(r.read().decode())

        # P3.2: restart the NW-Agent before recovery. Its assoc/cursor is
        # memory-only; the explicit recovery may only use Owner observation.
        agent.terminate()
        try:
            agent.wait(timeout=10)
        except subprocess.TimeoutExpired:
            agent.kill()
        agent = subprocess.Popen(
            [str(VENV), "-u", "server.py", "--host", "127.0.0.1", "--port", "18091"],
            cwd=NW_AGENT, env=env,
            stdout=(out / "nw-agent-restarted.log").open("wb"),
            stderr=subprocess.STDOUT)
        checks["agent_restarted"] = wait_port("127.0.0.1", 18091, 20)

        recovery = {
            "supi": args.supi,
            "pduSessionId": args.psi,
            "smContextRef": sm_ref,
            "sessionGeneration": int(ssm.get("releaseGeneration") or 0),
            "releaseTxn": ssm.get("releaseTxn") or "",
            "operator": "acceptance-harness",
            "reason": "P3.2 explicit recovery after real UNKNOWN",
            "confirm": "RECOVER",
        }
        rec_status, rec_body_raw = 0, b"{}"
        try:
            rec_status, rec_body_raw, _ = h2_request(
                "POST", f"{AGENT}/nnwagent-admin/v1/release-recovery",
                body=json.dumps(recovery).encode(),
                headers={"Content-Type": "application/json"}, timeout=40)
        except Exception as exc:  # noqa: BLE001
            checks["recovery_error"] = str(exc)
        try:
            rec_body = json.loads(rec_body_raw.decode() or "{}")
        except Exception:  # noqa: BLE001
            rec_body = {}
        checks["recovery_status"] = int(rec_status)
        checks["recovery_body"] = rec_body

        with urllib.request.urlopen(
                "http://127.0.2.4:9090/pdu-info?page_size=100", timeout=5) as r:
            checks["pdu_info_after"] = json.loads(r.read().decode())
        ag_status, ag_body, _ = h2_request("GET", f"{AGENT}/admin/statez", timeout=5)
        checks["agent_statez_status"] = int(ag_status)
        try:
            checks["agent_statez"] = json.loads(ag_body.decode() or "{}")
        except Exception:  # noqa: BLE001
            checks["agent_statez"] = {}

        smf_text = smf_log.read_text(errors="replace")[log_start:]
        (out / "smf-window.log").write_text(smf_text)
        checks["pfcp_unknown_logged"] = "outcome UNKNOWN" in smf_text
        checks["no_second_deletion"] = smf_text.count("SESSION_DEL") - smf_text.count("SESSION_EST") <= 1
        checks["session_removed_after_recovery"] = not bool(
            (checks.get("pdu_info_after") or {}).get("items"))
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
                reqs = 0
                for line in (ts.stdout or "").splitlines():
                    parts = line.split("\t")
                    if len(parts) >= 2 and parts[0].strip() == "54":
                        reqs += 1
                        seqs.add(parts[1].strip())
                checks["pfcp_delete_requests"] = reqs
                checks["pfcp_delete_distinct_transactions"] = len(seqs)
            except Exception as exc:  # noqa: BLE001
                checks["pfcp_capture_error"] = str(exc)

        if args.mode == "deleted":
            ok = all([
                checks.get("base_mock_status") == "PASS",
                checks.get("release_request_status") == 200,
                checks.get("complete_status") in (502, 504),
                checks.get("upn", {}).get("pfcpDeleteState") == "UNKNOWN",
                checks.get("targetPresentAtUpf") is False,
                checks.get("reconcile_status") == 200,
                checks.get("reconcile_body", {}).get("outcome") == "CONFIRMED_DELETED",
                checks.get("reconcile_body", {}).get("finalizeUnblocked") is True,
                checks.get("reconcile_body", {}).get("autoDelete") is False,
                checks.get("wrong_generation_status") == 409,
                checks.get("wrong_seid_status") == 409,
                checks.get("cross_session_status") == 404,
                checks.get("stale_observation_status") == 400,
                checks.get("bad_digest_status") == 400,
                checks.get("no_operator_status") == 400,
                checks.get("duplicate_outcome") == "CONFIRMED_DELETED",
                checks.get("pfcp_state_after") == "UNKNOWN",
                checks.get("agent_restarted") is True,
                checks.get("recovery_status") == 200,
                checks.get("recovery_body", {}).get("status") == "COMPLETED",
                checks.get("session_removed_after_recovery") is True,
                checks.get("pfcp_delete_distinct_transactions") == 1,
            ])
        else:
            ok = all([
                checks.get("base_mock_status") == "PASS",
                checks.get("release_request_status") == 200,
                checks.get("complete_status") in (502, 504),
                checks.get("upn", {}).get("pfcpDeleteState") == "UNKNOWN",
                checks.get("targetPresentAtUpf") is True,
                checks.get("reconcile_status") == 200,
                checks.get("reconcile_body", {}).get("outcome") == "CONFIRMED_PRESENT",
                checks.get("reconcile_body", {}).get("finalizeUnblocked") is False,
                checks.get("wrong_generation_status") == 409,
                checks.get("wrong_seid_status") == 409,
                checks.get("cross_session_status") == 404,
                checks.get("agent_restarted") is True,
                checks.get("recovery_status") == 409,
                checks.get("recovery_body", {}).get("cause") == "PFCP_UNRESOLVED",
                checks.get("session_removed_after_recovery") is False,
                checks.get("pfcp_delete_distinct_transactions") == 1,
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
          f"PFCP reconcile ({args.mode})")
    return rc if rc else (0 if checks.get("verdict") == "PASS" else 1)


if __name__ == "__main__":
    raise SystemExit(main())
