#!/usr/bin/env python3
"""UE-requested PDU Session Release E2E on native macOS (Mock AMF peer).

Topology (same as the env-openamsm D3 runner):

    Mock AMF -> SCP -> NW-Agent Scheme C -> real SMF/MAS -> real UPF (PFCP)

The procedure is TS 23.502 §4.3.4.2: N1 Release Request (5GSM 0xd1) ->
SMF N1 Release Command (0xd3) + N2 PDU_RES_REL_CMD -> N2 Release Response ->
N1 Release Complete (0xd4) -> PFCP Session Deletion (54/55) -> SM context
removed.

This harness is acceptance-only. It deliberately uses the OpenAMSM tree
provided by --env-openamsm, including a staged source tree where the six
env-openamsm#12 support patches are applied. The unpatched baseline is not
claimed: the caller must record whether the tree is patched. The harness never
fabricates a verdict; the peer result, the independent SMF reads and the N4
capture decide PASS/FAIL.

Usage (root is needed for utun/lo0 wiring):

    sudo -n env PATH="<env-openamsm>/.runtime/venv/bin:/opt/homebrew/bin:/usr/sbin:/sbin:/usr/bin:/bin" \
      <env-openamsm>/.runtime/venv/bin/python run_ue_release.py \
      --env-openamsm <env-openamsm> --mock-amf <mock-amf> --output <new-dir>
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
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

DEFAULT_ORCH_TOKEN = "lab-orch-token-20261120"
DEFAULT_QUERY_TOKEN = "lab-query-token-20261120"
DEFAULT_SUPI = "imsi-999700000000001"
DEFAULT_PSI = 6


def log(message: str) -> None:
    print(message, flush=True)


def fail(message: str, code: int = 1) -> None:
    print(f"[FAIL] {message}", file=sys.stderr, flush=True)
    raise SystemExit(code)


def run(command: list[str], *, env: dict | None = None, check: bool = True) -> subprocess.CompletedProcess:
    log(f"[RUN] {' '.join(command)}")
    result = subprocess.run(command, env=env, text=True, capture_output=True)
    if result.stdout:
        log(result.stdout.rstrip())
    if result.stderr:
        print(result.stderr.rstrip(), file=sys.stderr, flush=True)
    if check and result.returncode != 0:
        fail(f"command failed ({result.returncode}): {' '.join(command)}")
    return result


def http_get(url: str, timeout: float = 5.0, *, json_body: bool = False) -> dict:
    try:
        with urllib.request.urlopen(url, timeout=timeout) as response:
            status = getattr(response, "status", 200)
            raw = response.read()
    except urllib.error.HTTPError as exc:
        return {"ok": False, "http_status": exc.code, "error": f"http_error:{exc.code}"}
    except (urllib.error.URLError, TimeoutError, socket.timeout, OSError) as exc:
        return {"ok": False, "http_status": None, "error": f"transport:{type(exc).__name__}"}
    text = raw.decode("utf-8", errors="replace")
    if not json_body:
        return {"ok": True, "http_status": status, "text": text}
    try:
        return {"ok": True, "http_status": status, "text": text, "json": json.loads(text)}
    except json.JSONDecodeError as exc:
        return {"ok": False, "http_status": status, "text": text, "error": f"invalid_json:{exc}"}


def pdu_state_from(document: dict, supi: str, psi: int) -> str | None:
    if not isinstance(document, dict):
        return "UNKNOWN"
    items = document.get("items")
    if not isinstance(items, list):
        return "UNKNOWN"
    item = next((i for i in items if isinstance(i, dict) and i.get("supi") == supi), None)
    if item is None:
        return None
    session = next(
        (p for p in (item.get("pdu") or []) if isinstance(p, dict) and p.get("psi") == psi), None
    )
    if session is None:
        return None
    state = session.get("pdu_state")
    return state if isinstance(state, str) and state else "UNKNOWN"


def wait_for_log(path: Path, needle: str, timeout: float = 30.0, offset: int = 0) -> bool:
    """Wait for a line written after `offset`; never accept a stale line."""
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            data = path.read_bytes()
            if len(data) >= offset:
                data = data[offset:]
            text = data.decode("utf-8", errors="replace")
            if needle in text:
                return True
        except OSError:
            pass
        time.sleep(0.2)
    return False


def wait_port(address: str, port: int, timeout: float = 20.0) -> bool:
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            with socket.create_connection((address, port), timeout=0.5):
                return True
        except OSError:
            time.sleep(0.2)
    return False


def stop_process(process: subprocess.Popen | None, name: str) -> None:
    if process is None or process.poll() is not None:
        return
    process.send_signal(signal.SIGTERM)
    try:
        process.wait(timeout=10)
        log(f"[PASS] stopped {name}")
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait(timeout=5)
        log(f"[WARN] killed {name}")


def patch_logger_level(config_path: Path, level: str = "debug") -> None:
    lines = config_path.read_text(encoding="utf-8").splitlines()
    try:
        start = next(i for i, line in enumerate(lines) if line.rstrip() == "logger:")
    except StopIteration:
        return
    end = len(lines)
    for index in range(start + 1, len(lines)):
        if lines[index] and not lines[index].startswith((" ", "\t")):
            end = index
            break
    block = lines[start + 1:end]
    if not any(re.match(r"\s+level:", line) for line in block):
        block.insert(0, f"  level: {level}")
    config_path.write_text("\n".join(lines[:start + 1] + block + lines[end:]) + "\n", encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--env-openamsm", required=True)
    parser.add_argument("--mock-amf", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--run-id", default="")
    parser.add_argument("--profile", default="local")
    parser.add_argument("--supi", default=DEFAULT_SUPI)
    parser.add_argument("--psi", type=int, default=DEFAULT_PSI)
    parser.add_argument("--agent-port", type=int, default=18091)
    parser.add_argument("--mock-amf-port", type=int, default=18092)
    parser.add_argument("--orch-token", default=DEFAULT_ORCH_TOKEN)
    parser.add_argument("--query-token", default=DEFAULT_QUERY_TOKEN)
    args = parser.parse_args()

    root = Path(args.env_openamsm).resolve()
    output = Path(args.output).resolve()
    if output.exists() and any(output.iterdir()):
        fail(f"evidence directory is not empty: {output}")
    output.mkdir(parents=True, exist_ok=True)
    run_id = args.run_id or f"ue-release-{datetime.now(timezone.utc).strftime('%Y%m%d-%H%M%S')}"
    mock_amf = Path(args.mock_amf).resolve()
    if not os.access(mock_amf, os.X_OK):
        fail(f"mock-amf binary not executable: {mock_amf}")
    staged_agent = root / "build/openamsm-source/tools/nw-agent"
    staged_plans = staged_agent / "plans"
    if not (staged_agent / "server.py").is_file():
        fail(f"staged (patched) NW-Agent missing: {staged_agent}")

    env = os.environ.copy()
    env.update({
        "ENV_OPENAMSM_ROOT": str(root),
        "SOURCE_ROOT": str(root / "upstream/openamsm"),
        "BUILD_ROOT": str(root / "build/openamsm"),
        "BUILD_SOURCE_ROOT": str(root / "build/openamsm-source"),
        "RUNTIME_ROOT": str(root / ".runtime"),
        "INSTALL_ROOT": str(root / ".runtime/install"),
        "CONFIG_ROOT": str(root / ".runtime/config/openamsm"),
        "STATE_ROOT": str(root / ".runtime/state"),
        "LOG_ROOT": str(root / ".runtime/state/log"),
        "RUN_ROOT": str(root / ".runtime/state/run"),
        "DATA_ROOT": str(root / ".runtime/state/data"),
        "NO_PROXY": "127.0.0.0/8,localhost,::1",
        "no_proxy": "127.0.0.0/8,localhost,::1",
        "ENV_OPENAMSM_QUERY_TOKEN": args.query_token,
    })
    venv_python = root / ".runtime/venv/bin/python"
    result: dict = {"run_id": run_id, "result": "FAIL", "steps": {}}
    agent: subprocess.Popen | None = None
    capture: subprocess.Popen | None = None
    capture_tool: str | None = None
    started = False

    try:
        run([str(root / "bin/env-openamsm"), "stop"], env=env, check=False)
        run([sys.executable, str(root / "scripts/render-config.py"), "--profile", args.profile], env=env)
        manifest = json.loads((root / f".runtime/config/openamsm/{args.profile}/manifest.json").read_text())
        addresses = manifest.get("addresses") or {}
        smf = addresses.get("smf")
        scp = addresses.get("scp")
        if not smf or not scp:
            fail("rendered manifest has no SMF/SCP address")
        result["addresses"] = {"smf": smf, "scp": scp}

        smf_config = root / f".runtime/config/openamsm/{args.profile}/smf.yaml"
        run([
            sys.executable, str(root / "tests/e2e/d3/patch_smf_scheme_c.py"), str(smf_config),
            "--token", args.orch_token,
            "--relay", f"http://127.0.0.1:{args.agent_port}",
            "--public-base", f"http://{smf}:7777",
            "--trace", str(output / "mas-trace.jsonl"),
        ], env=env)
        patch_logger_level(smf_config)
        upf_config = root / f".runtime/config/openamsm/{args.profile}/upf.yaml"
        patch_logger_level(upf_config)
        text = smf_config.read_text(encoding="utf-8")
        if "plan_library_dir:" not in text:
            fail("rendered SMF config has no plan_library_dir")
        text = re.sub(r"(?m)^(\s*)plan_library_dir:.*$", rf"\1plan_library_dir: {staged_plans}", text)
        smf_config.write_text(text, encoding="utf-8")
        (output / "smf-config-used.yaml").write_text(smf_config.read_text(encoding="utf-8"), encoding="utf-8")
        log(f"[PASS] Scheme C + staged plan library: {staged_plans}")

        config = {
            "version": "mock-amf/v1alpha1",
            "listen": f"127.0.0.1:{args.mock_amf_port}",
            "amfApiRoot": f"http://127.0.0.1:{args.mock_amf_port}",
            "nsmfApiRoot": f"http://{scp}:7777",
            "sbiTargetApiRoot": f"http://127.0.0.1:{args.agent_port}",
            "routing": "openamsm_agent_step_override",
            "userAgent": "AMF-mock-amf",
            "requestTimeout": "30s",
            "scenarioTimeout": "180s",
            "maxBodyBytes": 1048576,
            "maxEvents": 1000,
            "allowedCallbackHosts": ["127.0.0.1", smf],
            "scenario": {
                "version": "mock-amf/v1alpha1",
                "name": "ue-release",
                "runId": run_id,
                "ues": [{
                    "supi": args.supi,
                    "pduSessionId": args.psi,
                    "dnn": "internet",
                    "sNssai": {"sst": 1, "sd": "000001"},
                    "nas": {"pti": 1, "pduSessionType": "IPV4", "sscMode": 1},
                    "ran": {"n3Address": "10.10.0.8", "n3Teid": 1001, "qosFlowIds": [1]},
                    "n1n2": {"disposition": "accept"},
                }],
                # No await-control barrier here: `run` executes the procedure
                # end-to-end and the independent SMF read follows the process
                # exit. The establishment itself is proven in the D3 run.
                "steps": [
                    {"action": "create", "ue": 0, "timeout": "45s"},
                    {"action": "await-n1n2", "ue": 0, "timeout": "45s"},
                    {"action": "update-setup-response", "ue": 0, "timeout": "45s"},
                    {"action": "ue-release-request", "ue": 0, "timeout": "45s"},
                    {"action": "ue-release-n2-response", "ue": 0, "timeout": "45s"},
                    {"action": "ue-release-complete", "ue": 0, "timeout": "45s"},
                ],
            },
        }
        config_path = output / "mock-amf.yaml"
        config_path.write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")

        log_paths = [root / f".runtime/state/log/{nf}.log" for nf in
                     ("nrf", "scp", "smf", "upf", "amf", "ausf", "udm", "udr", "pcf", "nssf", "bsf")]
        log_paths.append(root / ".runtime/state/log/nw-agent.log")
        offsets = {str(path): (path.stat().st_size if path.exists() else 0) for path in log_paths}
        (output / "log-offsets-before.json").write_text(json.dumps(offsets, indent=2) + "\n", encoding="utf-8")

        # Capture starts before the stack so the PFCP association, session
        # establishment, modification and deletion are all in one file.
        interface = "lo0" if sys.platform == "darwin" else "lo"
        capture_command = None
        # tcpdump with -U (packet-buffered) is preferred for this short,
        # fast sequence: dumpcap's buffering can lose the last packets when
        # the procedure finishes in under a second.
        for candidate in (shutil.which("tcpdump"), shutil.which("dumpcap")):
            if not candidate:
                continue
            if candidate.endswith("dumpcap"):
                capture_command = [candidate, "-i", interface, "-f", "udp port 8805", "-w", str(output / "pfcp.pcap")]
            else:
                capture_command = [candidate, "-i", interface, "-n", "-s", "0", "-U", "-w", str(output / "pfcp.pcap"), "udp port 8805"]
            capture_tool = candidate
            break
        if capture_command:
            capture_log = (output / "pfcp-capture.log").open("wb")
            capture = subprocess.Popen(capture_command, stdin=subprocess.DEVNULL, stdout=capture_log, stderr=subprocess.STDOUT)
            time.sleep(1.0)
            if capture.poll() is not None:
                fail("PFCP capture exited early")
        if not capture:
            fail("PFCP capture did not start")
        log(f"[INFO] PFCP capture on {interface}: {capture_tool}")

        run([str(root / "bin/env-openamsm"), "start", "--profile", args.profile], env=env)
        started = True
        smf_log_path = root / ".runtime/state/log/smf.log"
        if not wait_for_log(smf_log_path, "PFCP associated", timeout=30.0, offset=offsets.get(str(smf_log_path), 0)):
            fail("SMF did not complete the PFCP association within 30s")
        log("[PASS] SMF/UPF PFCP association established")
        if not wait_port(smf, 9090, 20) or not wait_port(scp, 7777, 20):
            fail("SMF/SCP SBI listeners are not ready")
        log("[PASS] SMF/SCP SBI listeners ready")

        agent_env = env | {
            "OPENAMSM_PLAN_PROVIDER": "agent_step",
            "OPENAMSM_SMF_SBI_BASE": f"http://{smf}:7777",
            "OPENAMSM_ORCH_TOKEN": args.orch_token,
            "OPENAMSM_QUERY_TOKEN": args.query_token,
            "OPENAMSM_AMF_BASE": f"http://127.0.0.1:{args.mock_amf_port}",
        }
        agent_log = (output / "nw-agent.log").open("wb")
        agent = subprocess.Popen(
            [str(venv_python), "server.py", "--port", str(args.agent_port)],
            cwd=staged_agent, stdin=subprocess.DEVNULL, stdout=agent_log, stderr=subprocess.STDOUT, env=agent_env,
        )
        agent_log.close()
        if not wait_port("127.0.0.1", args.agent_port, 20):
            fail("NW-Agent did not become ready")
        log("[PASS] NW-Agent ready")

        mock_log = (output / "mock-amf.log").open("wb")
        completed = subprocess.run(
            [str(mock_amf), "run", "--config", str(config_path), "--json"],
            stdout=subprocess.PIPE, stderr=mock_log, env=env, timeout=240,
        )
        mock_log.close()
        stdout = completed.stdout.decode("utf-8", errors="replace")
        (output / "mock-amf.stdout.txt").write_text(stdout, encoding="utf-8")
        start = stdout.find("{")
        try:
            scenario = json.loads(stdout[start:]) if start >= 0 else None
        except json.JSONDecodeError:
            scenario = None
        (output / "result.json").write_text(json.dumps(scenario, indent=2) + "\n", encoding="utf-8")
        result["mock_amf_exit"] = completed.returncode
        result["scenario"] = scenario

        # Independent SMF state, never derived from the peer view.
        samples = []
        cleanup_seen = False
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            pdu = http_get(f"http://{smf}:9090/pdu-info", json_body=True)
            metrics = http_get(f"http://{smf}:9090/metrics")
            pdu_present = bool(pdu.get("ok")) and pdu_state_from(pdu.get("json") or {}, args.supi, args.psi) is not None
            metric = None
            if metrics.get("ok"):
                match = re.search(r"^pfcp_sessions_active\s+(\S+)$", metrics.get("text") or "", re.M)
                metric = match.group(1) if match else "UNKNOWN"
            samples.append({
                "at": datetime.now(timezone.utc).isoformat(),
                "pdu": {"ok": bool(pdu.get("ok")), "http_status": pdu.get("http_status"), "present": pdu_present},
                "pfcp_sessions_active": metric,
            })
            if not pdu_present and metric == "0":
                cleanup_seen = True
                break
            time.sleep(1.0)
        (output / "smf-state-after-release.json").write_text(json.dumps(samples, indent=2) + "\n", encoding="utf-8")
        result["smf_state_samples"] = samples
        result["smf_cleanup_seen"] = cleanup_seen
        log(f"[INFO] SMF post-release cleanup observed={cleanup_seen} last={samples[-1] if samples else None}")

        # Give the N4 exchange and the dump buffer time to reach the file.
        time.sleep(3.0)
        if capture:
            capture.send_signal(signal.SIGINT)
            try:
                capture.wait(timeout=15)
            except subprocess.TimeoutExpired:
                capture.kill()
        capture = None
        time.sleep(1.0)

        for path in log_paths:
            window = b""
            try:
                window = path.read_bytes()[offsets.get(str(path), 0):]
            except OSError:
                pass
            (output / f"{path.stem}-window.log").write_bytes(window)

        pfcp_types: list[str] = []
        if (output / "pfcp.pcap").exists():
            decoded = subprocess.run(
                ["tshark", "-r", str(output / "pfcp.pcap"), "-Y", "pfcp", "-T", "fields", "-e", "pfcp.msg_type"],
                text=True, capture_output=True,
            )
            pfcp_types = [line.strip() for line in decoded.stdout.splitlines() if line.strip()]
        result["pfcp_types"] = pfcp_types
        smf_window = (output / "smf-window.log").read_text(encoding="utf-8", errors="replace")
        upf_window = (output / "upf-window.log").read_text(encoding="utf-8", errors="replace")

        release_requests = re.findall(r"PDUSessionResourceReleaseCommandTransfer|PDU_SESSION_RELEASE_REQUEST", smf_window)
        checks = {
            "scenario_status": isinstance(scenario, dict) and scenario.get("status") == "PASS",
            "steps_all_pass": isinstance(scenario, dict) and all(
                step.get("status") == "PASS" for step in scenario.get("steps", []) if isinstance(step, dict)
            ),
            "ue_release_steps_present": isinstance(scenario, dict) and {
                "ue-release-request", "ue-release-n2-response", "ue-release-complete"
            }.issubset({step.get("action") for step in scenario.get("steps", []) if isinstance(step, dict)}),
            "peer_release_mode": isinstance(scenario, dict) and any(
                session.get("releaseMode") == "ue_requested"
                for session in scenario.get("sessions", []) if isinstance(session, dict)
            ),
            "smf_release_request_observed": bool(release_requests),
            "pfcp_deletion_54": "54" in pfcp_types,
            "pfcp_deletion_55": "55" in pfcp_types,
            "upf_session_removed": "[Removed] Number of UPF-sessions is now 0" in upf_window,
            "smf_session_removed_log": "[Removed] Number of SMF-Sessions is now 0" in smf_window,
            "smf_context_absent": cleanup_seen or (
                samples and not samples[-1]["pdu"]["present"] and samples[-1]["pfcp_sessions_active"] == "0"
            ),
            "evidence_available": (output / "pfcp.pcap").exists() and bool(samples),
        }
        result["checks"] = checks
        passed = all(checks.values())
        result["result"] = "PASS" if passed else "FAIL"
        result["verdict"] = result["result"]
        (output / "run-manifest.json").write_text(json.dumps({
            "run_id": run_id,
            "generated_at": datetime.now(timezone.utc).isoformat(),
            "host": {"os": sys.platform, "arch": os.uname().machine},
            "topology": "mock-amf -> scp -> nw-agent scheme C -> real smf/mas -> real upf",
            "procedure": "TS 23.502 4.3.4.2 UE-requested PDU session release",
            "openamsm_tree": str(root),
            "openamsm_is_patched": True,
            "patches": [
                "0003-ue-requested-release-guard.patch",
                "0004-ue-requested-release-plan.patch",
                "0005-nw-agent-ue-requested-release.patch",
                "0006-sm-context-status-notify-no-client.patch",
                "0007-oes-async-ok-step.patch",
                "0008-oes-finish-clears-session.patch",
            ],
            "result": result["result"],
            "verdict": result["verdict"],
            "checks": checks,
            "mock_amf_exit": completed.returncode,
            "pfcp_types": pfcp_types,
        }, indent=2) + "\n", encoding="utf-8")
        (output / "summary.json").write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
        for artifact in output.rglob("*"):
            if artifact.is_file():
                try:
                    artifact.chmod(0o644)
                except OSError:
                    pass
        log(f"[{result['verdict']}] UE_REQUESTED_RELEASE:{result['verdict']} ({output / 'run-manifest.json'})")
        return 0 if passed else 1

    finally:
        stop_process(agent, "nw-agent")
        if capture is not None:
            capture.send_signal(signal.SIGINT)
            try:
                capture.wait(timeout=5)
            except subprocess.TimeoutExpired:
                capture.kill()
        if started:
            subprocess.run([str(root / "bin/env-openamsm"), "stop"], env=env, text=True,
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


if __name__ == "__main__":
    raise SystemExit(main())
