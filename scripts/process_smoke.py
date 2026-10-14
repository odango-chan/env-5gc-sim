#!/usr/bin/env python3
"""Exercise the checked-in YAML process, C2/C6 HTTP, PFCP/UDP, reset and shutdown."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import signal
import subprocess
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

ROOT = Path(__file__).resolve().parent.parent
CONFIG = ROOT / "configs/examples/local-topology-v1.yaml"
PROVIDER = "http://127.0.0.1:8787"
CONTROL = "http://127.0.0.1:8788"
SUPI = "001010000000001"


def request(url: str, payload: dict | None = None, expected: int = 200) -> tuple[int, dict | None]:
    data = None if payload is None else json.dumps(payload, separators=(",", ":")).encode()
    req = Request(url, data=data, headers={"Content-Type": "application/json"} if data else {})
    try:
        with urlopen(req, timeout=3) as response:
            status, body = response.status, response.read()
    except HTTPError as exc:
        status, body = exc.code, exc.read()
    if status != expected:
        raise RuntimeError(f"{url}: expected HTTP {expected}, got {status}: {body.decode(errors='replace')}")
    if not body:
        return status, None
    try:
        decoded = json.loads(body)
    except json.JSONDecodeError:
        decoded = None
    return status, decoded


def fact_request(generation: str, session_id: int) -> dict:
    return {"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimFactReadRequest", "contractVersion": "v1", "spec": {
        "worldRef": "local-example", "worldGeneration": generation, "factSemantic": "PDU_SESSION",
        "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": session_id}, "readMode": {"mode": "CURRENT"}}}


def operation(generation: str, revision: str, semantic: str, session_id: int, five_qi: int | None = None) -> dict:
    spec = {"worldRef": "local-example", "worldGeneration": generation, "expectedWorldRevision": revision,
            "operationSemantic": semantic, "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": session_id},
            "responseWaitBudget": {"schedulerBindingRef": f"simulator-local:{generation}", "logicalDuration": "5s"}}
    if semantic == "PDU_SESSION_CREATE":
        spec["params"] = {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000000"}}
    elif semantic == "PDU_SESSION_MODIFY_QOS":
        spec["params"] = {"fiveQi": five_qi}
    return {"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimOperationRequest", "contractVersion": "v1", "spec": spec}


def assert_true(condition: bool, message: str) -> None:
    if not condition:
        raise RuntimeError(message)


def assert_pfcp_exchange(transactions: list[dict], request_kind: str, response_kind: str) -> None:
    """Validate one PFCP exchange by wire identity, independent of observation order."""
    requests = [item for item in transactions if item.get("direction") == "REQUEST"]
    responses = [item for item in transactions if item.get("direction") == "RESPONSE"]
    assert_true(len(requests) == 1 and len(responses) == 1 and len(transactions) == 2,
                "PFCP exchange must contain exactly one request and one response")
    request_item, response_item = requests[0], responses[0]
    sequence = request_item.get("sequenceNumber")
    assert_true(isinstance(sequence, int) and response_item.get("sequenceNumber") == sequence,
                "PFCP exchange sequence mismatch")
    assert_true(request_item.get("protocol") == "PFCP" and response_item.get("protocol") == "PFCP",
                "PFCP exchange protocol mismatch")
    assert_true(request_item.get("messageKind") == request_kind and response_item.get("messageKind") == response_kind,
                "PFCP exchange message kind mismatch")
    assert_true(request_item.get("protocolTransactionRef") == f"pfcp:{sequence:06x}:request" and
                response_item.get("protocolTransactionRef") == f"pfcp:{sequence:06x}:response",
                "PFCP exchange transaction reference mismatch")
    assert_true(request_item.get("sourceEndpoint") == response_item.get("destinationEndpoint") and
                request_item.get("destinationEndpoint") == response_item.get("sourceEndpoint"),
                "PFCP exchange endpoints do not reverse for the response")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--config", type=Path, default=CONFIG)
    parser.add_argument("--evidence-dir", type=Path)
    args = parser.parse_args()
    env = dict(os.environ, GOWORK="off", NO_PROXY="127.0.0.1,localhost", no_proxy="127.0.0.1,localhost")
    source_commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    try:
        config_locator = args.config.resolve().relative_to(ROOT).as_posix()
    except ValueError:
        config_locator = "release-asset:configs/examples/local-topology-v1.yaml"
    binary_bytes = args.binary.read_bytes()
    config_bytes = args.config.read_bytes()
    harness_bytes = Path(__file__).read_bytes()
    evidence: dict[str, object] = {
        "caseId": "REL-05", "repository": "odango-chan/env-5gc-sim",
        "sourceBaseCommit": source_commit, "config": config_locator,
        "binarySha256": hashlib.sha256(binary_bytes).hexdigest(),
        "configSha256": hashlib.sha256(config_bytes).hexdigest(),
        "harnessSha256": hashlib.sha256(harness_bytes).hexdigest(),
        "requests": {}, "responses": {},
    }
    creationflags = subprocess.CREATE_NEW_PROCESS_GROUP if os.name == "nt" else 0
    process = subprocess.Popen([str(args.binary), "serve", "--config", str(args.config)], cwd=ROOT,
                               env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
                               creationflags=creationflags)
    try:
        ready = None
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError(f"simulator exited before ready with code {process.returncode}")
            try:
                _, ready = request(f"{CONTROL}/management/v1/readyz")
                break
            except (URLError, TimeoutError, RuntimeError):
                time.sleep(0.1)
        assert_true(bool(ready and ready["spec"]["ready"]), "process did not become ready")
        evidence["responses"]["readyz"] = ready
        _, identity = request(f"{CONTROL}/management/v1/identity")
        evidence["responses"]["identity"] = identity
        assert_true(identity["spec"]["componentRef"] == "env-5gc-sim", "wrong Managed Node componentRef")
        request(f"{CONTROL}/identity", expected=404)
        request(f"{CONTROL}/healthz", expected=404)
        request(f"{PROVIDER}/management/v1/identity", expected=404)
        request(f"{CONTROL}/v1/world", expected=404)
        _, world = request(f"{PROVIDER}/v1/world")
        evidence["responses"]["world-before"] = world
        assert_true(world["spec"]["worldGeneration"] == "g1", "canonical YAML generation mismatch")

        create_req = operation("g1", world["spec"]["worldRevision"], "PDU_SESSION_CREATE", 11)
        evidence["requests"]["create"] = create_req
        _, created = request(f"{PROVIDER}/v1/operations", create_req)
        evidence["responses"]["create"] = created
        assert_true(created["spec"]["resultCode"] == "COMPLETED", "PDU create did not complete")
        tx = created["spec"].get("protocolTransactions", [])
        assert_pfcp_exchange(tx, "SESSION_ESTABLISHMENT_REQUEST", "SESSION_ESTABLISHMENT_RESPONSE")
        qos_req = operation("g1", created["spec"]["endWorldRevision"], "PDU_SESSION_MODIFY_QOS", 11, five_qi=7)
        evidence["requests"]["qos-modify"] = qos_req
        _, qos_modified = request(f"{PROVIDER}/v1/operations", qos_req)
        evidence["responses"]["qos-modify"] = qos_modified
        assert_true(qos_modified["spec"]["resultCode"] == "COMPLETED", "PDU QoS modify did not complete")
        read_req = fact_request("g1", 11)
        evidence["requests"]["fact-found"] = read_req
        _, found = request(f"{PROVIDER}/v1/facts/read", read_req)
        evidence["responses"]["fact-found"] = found
        assert_true(found["spec"]["resolution"] == "FOUND", "created PDU session not readable")
        qos_value = found["spec"]["sourceFact"]["spec"]["value"]
        assert_true(qos_value.get("required5qi") == 7 and qos_value.get("qosFlows", [{}])[0].get("fiveQi") == 7,
                    "C2 did not read back the changed 5QI")

        release_req = operation("g1", qos_modified["spec"]["endWorldRevision"], "PDU_SESSION_RELEASE", 11)
        evidence["requests"]["release"] = release_req
        _, released = request(f"{PROVIDER}/v1/operations", release_req)
        evidence["responses"]["release"] = released
        assert_true(released["spec"]["resultCode"] == "COMPLETED", "PDU release did not complete")
        tx = released["spec"].get("protocolTransactions", [])
        assert_pfcp_exchange(tx, "SESSION_DELETION_REQUEST", "SESSION_DELETION_RESPONSE")
        _, absent = request(f"{PROVIDER}/v1/facts/read", read_req)
        evidence["responses"]["fact-absent"] = absent
        assert_true(absent["spec"]["resolution"] == "KNOWN_ABSENT", "released session not known absent")

        reset_req = {"apiVersion": "connectionagent.io/v1alpha1", "kind": "FiveGCSimWorldResetRequest", "contractVersion": "v1", "spec": {
            "expectedWorldRef": "local-example", "expectedWorldGeneration": "g1", "newWorldGeneration": "g2",
            "newSchedulerBindingRef": "simulator-local:g2", "seedProfile": "registered-active-pdu-sessions-v1",
            "seedParameters": {"supis": ["001010000000001", "001010000000002"], "sessionActivities": [
                {"supi": "001010000000001", "pduSessionId": 10, "active": True, "serviceClass": "video"},
                {"supi": "001010000000002", "pduSessionId": 10, "active": False}]}}}
        evidence["requests"]["reset"] = reset_req
        _, reset = request(f"{CONTROL}/internal/v1/world/reset", reset_req)
        evidence["responses"]["reset"] = reset
        assert_true(reset["spec"]["world"]["spec"]["worldGeneration"] == "g2", "reset did not rotate generation")
        _, ready_after = request(f"{CONTROL}/management/v1/readyz")
        evidence["responses"]["readyz-after-reset"] = ready_after
        assert_true(ready_after["spec"]["ready"], "process not ready after reset")
        evidence["status"] = "PASS"
    except Exception as exc:  # include exact process output on failure
        evidence["status"] = "FAIL"
        evidence["error"] = str(exc)
        raise
    finally:
        if process.poll() is None:
            if os.name == "nt":
                process.send_signal(signal.CTRL_BREAK_EVENT)
                evidence["shutdownSignal"] = "CTRL_BREAK"
            else:
                process.send_signal(signal.SIGTERM)
                evidence["shutdownSignal"] = "SIGTERM"
        try:
            output, _ = process.communicate(timeout=8)
        except subprocess.TimeoutExpired:
            process.kill()
            output, _ = process.communicate()
            evidence["shutdown"] = "TIMEOUT_KILLED"
            evidence["status"] = "FAIL"
        else:
            evidence["shutdown"] = evidence.get("shutdownSignal", "SIGTERM")
            evidence["processExitCode"] = process.returncode
            if process.returncode != 0:
                evidence["status"] = "FAIL"
                evidence["error"] = f"process exited {process.returncode}"
        evidence["processLog"] = output
        if args.evidence_dir:
            args.evidence_dir.mkdir(parents=True, exist_ok=True)
            (args.evidence_dir / "run-manifest.json").write_text(json.dumps(evidence, indent=2) + "\n")
            for key, value in evidence.get("requests", {}).items():
                (args.evidence_dir / f"request-{key}.json").write_text(json.dumps(value, indent=2) + "\n")
            for key, value in evidence.get("responses", {}).items():
                (args.evidence_dir / f"response-{key}.json").write_text(json.dumps(value, indent=2) + "\n")
        print(json.dumps(evidence, indent=2))
    return 0 if evidence.get("status") == "PASS" else 1


if __name__ == "__main__":
    sys.exit(main())
