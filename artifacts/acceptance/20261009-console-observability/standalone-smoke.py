#!/usr/bin/env python3
"""Run the Issue #21 real-process standalone HTTP/logging smoke."""

import json
import os
import select
import subprocess
import sys
import time
from pathlib import Path
from urllib.request import Request, urlopen


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
CONFIG = HERE / "standalone-config.json"
BIN = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / ".agent-tmp/ca-5gc-sim"
SUPI = "001010000000021"
WORLD = "console-observability-smoke"
SCHEDULER = "standalone-local-scheduler:g1"


def request(base, method, path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    req = Request(base + path, data=raw, method=method, headers={"Content-Type": "application/json"})
    with urlopen(req, timeout=5) as response:
        return {"status": response.status, "body": json.loads(response.read())}


def read_ready(proc):
    lines = []
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        ready, _, _ = select.select([proc.stdout], [], [], 0.25)
        if not ready:
            if proc.poll() is not None:
                raise RuntimeError(f"process exited before READY: {proc.returncode}")
            continue
        line = proc.stdout.readline()
        if not line:
            continue
        lines.append(line.rstrip("\n"))
        if " SIM ✓ READY " in line:
            return lines, line
    raise TimeoutError("standalone process did not emit READY")


def op(semantic, pdu):
    return {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimOperationRequest",
        "contractVersion": "v1",
        "spec": {
            "worldRef": WORLD,
            "worldGeneration": "g1",
            "operationSemantic": semantic,
            "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": pdu},
            "params": {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000000"}} if semantic == "PDU_SESSION_CREATE" else None,
            "responseWaitBudget": {"schedulerBindingRef": SCHEDULER, "logicalDuration": "5s"},
        },
    }


def main():
    proc = subprocess.Popen(
        [str(BIN), "serve-standalone", "--config", str(CONFIG), "--log-level", "info"],
        cwd=ROOT,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
        bufsize=1,
    )
    lines = []
    evidence = {"processCommand": [str(BIN), "serve-standalone", "--config", str(CONFIG), "--log-level", "info"]}
    try:
        initial, ready_line = read_ready(proc)
        lines.extend(initial)
        listen = next(part.split("=", 1)[1] for part in ready_line.split() if part.startswith("listen="))
        base = "http://" + listen
        evidence["healthPollCount"] = 5
        for _ in range(evidence["healthPollCount"]):
            evidence["health"] = request(base, "GET", "/healthz")
        evidence["world"] = request(base, "GET", "/v1/world")
        created = request(base, "POST", "/v1/operations", op("PDU_SESSION_CREATE", 10))
        evidence["create"] = created
        if created["body"]["spec"]["resultCode"] != "COMPLETED":
            raise RuntimeError(f"create failed: {created}")
        fact = {
            "apiVersion": "connectionagent.io/v1alpha1",
            "kind": "FiveGCSimFactReadRequest",
            "contractVersion": "v1",
            "spec": {
                "worldRef": WORLD,
                "worldGeneration": "g1",
                "factSemantic": "PDU_SESSION",
                "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": 10},
                "readMode": {"mode": "CURRENT"},
            },
        }
        evidence["c2Readback"] = request(base, "POST", "/v1/facts/read", fact)
        released = request(base, "POST", "/v1/operations", op("PDU_SESSION_RELEASE", 10))
        evidence["release"] = released
        if released["body"]["spec"]["resultCode"] != "COMPLETED":
            raise RuntimeError(f"release failed: {released}")
        evidence["listen"] = listen
        evidence["result"] = "PASS"
    finally:
        if proc.poll() is None:
            proc.terminate()
        try:
            rest, _ = proc.communicate(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            rest, _ = proc.communicate(timeout=5)
        lines.extend(line for line in rest.splitlines() if line)
        (HERE / "console.log").write_text("\n".join(lines) + "\n")
    (HERE / "http-smoke.json").write_text(json.dumps(evidence, indent=2) + "\n")
    print(json.dumps({"result": evidence.get("result", "FAIL"), "listen": evidence.get("listen"), "console": str(HERE / "console.log"), "httpEvidence": str(HERE / "http-smoke.json")}))
    if evidence.get("result") != "PASS":
        raise SystemExit(1)


if __name__ == "__main__":
    main()
