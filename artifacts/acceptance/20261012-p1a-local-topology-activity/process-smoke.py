#!/usr/bin/env python3
"""Launch the real serve process behind a byte-transparent loopback UDP relay."""
import hashlib
import json
import socket
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path


ROOT = Path(__file__).resolve().parent


def free_address(kind):
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM if kind == "udp" else socket.SOCK_STREAM)
    sock.bind(("127.0.0.1", 0))
    address = sock.getsockname()
    sock.close()
    return address


def free_udp_pair():
    sockets = [socket.socket(socket.AF_INET, socket.SOCK_DGRAM) for _ in range(2)]
    try:
        for sock in sockets:
            sock.bind(("127.0.0.1", 0))
        return [sock.getsockname() for sock in sockets]
    finally:
        for sock in sockets:
            sock.close()


def request(url, payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=3) as response:
        return json.loads(response.read())


def save_json(name, value):
    (ROOT / name).write_text(json.dumps(value, indent=2) + "\n")


def status(url, payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=3) as response:
            return response.status
    except urllib.error.HTTPError as error:
        return error.code


def main(binary):
    smf, upf = free_udp_pair()
    relay_addr = free_address("udp")
    http = free_address("tcp")
    relay = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    relay.bind(relay_addr)
    relay.settimeout(0.1)
    stop = threading.Event()
    client = [None]
    observations = []

    def forward():
        while not stop.is_set():
            try:
                packet, source = relay.recvfrom(65535)
            except socket.timeout:
                continue
            except OSError:
                return
            digest = hashlib.sha256(packet).hexdigest()[:16]
            if source == upf:
                observations.append(("UPF_TO_RELAY", len(packet), digest, packet[1] if len(packet) > 1 else -1))
                if client[0] is not None:
                    relay.sendto(packet, client[0])
            else:
                client[0] = source
                observations.append(("SMF_TO_RELAY", len(packet), digest, packet[1] if len(packet) > 1 else -1))
                relay.sendto(packet, upf)

    thread = threading.Thread(target=forward, daemon=True)
    thread.start()
    config = {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimProcessConfig",
        "contractVersion": "v2",
        "spec": {
            "process": {"listen": f"127.0.0.1:{http[1]}"},
            "world": {
                "worldRef": "local-topology-v1-process-smoke",
                "worldGeneration": "g1",
                "seedProfile": "registered-active-pdu-sessions-v1",
                "seedParameters": {
                    "supis": ["001010000000001", "001010000000002"],
                    "networkPolicy": {"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 9},
                    "sessionActivities": [
                        {"supi": "001010000000001", "pduSessionId": 10, "active": True, "serviceClass": "video"}
                    ],
                },
            },
            "n4": {
                "smf": {"local": f"127.0.0.1:{smf[1]}", "peer": f"127.0.0.1:{relay_addr[1]}"},
                "upf": {"local": f"127.0.0.1:{upf[1]}"},
                "responseTimeout": "2s",
            },
        },
    }
    config_path = ROOT / "loopback-process-config.json"
    config_path.write_text(json.dumps(config, indent=2) + "\n")
    process = subprocess.Popen(
        [binary, "serve", "--config", str(config_path)],
        cwd=ROOT.parents[2],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    base = f"http://127.0.0.1:{http[1]}"
    try:
        deadline = time.monotonic() + 10
        health = None
        while time.monotonic() < deadline:
            if process.poll() is not None:
                raise RuntimeError(f"simulator exited during startup: {process.stdout.read()}")
            try:
                health = request(base + "/healthz")
                break
            except (urllib.error.URLError, TimeoutError):
                time.sleep(0.05)
        if health is None:
            raise RuntimeError("serve process did not become HTTP-ready")
        identity = request(base + "/identity")
        readiness = health["spec"]["readiness"]
        if not health["spec"]["ready"] or not all(readiness.values()):
            raise RuntimeError(f"health did not report all local components ready: {health}")
        if identity["spec"]["processProfile"] != "local-topology-v1":
            raise RuntimeError(f"wrong process profile: {identity}")
        callback_status = status(base + "/internal/fabric/delivery", {})
        if callback_status != 404:
            raise RuntimeError(f"retired Fabric delivery callback route returned {callback_status}")

        activity_request = {
            "apiVersion": "connectionagent.io/v1alpha1",
            "kind": "FiveGCSimFactReadRequest",
            "contractVersion": "v1",
            "spec": {
                "worldRef": config["spec"]["world"]["worldRef"],
                "worldGeneration": "g1",
                "factSemantic": "PDU_SESSION_ACTIVITY",
                "subjectRef": {"kind": "PDU_SESSION", "supi": "001010000000001", "pduSessionId": 10},
                "readMode": {"mode": "CURRENT"},
            },
        }
        activity = request(base + "/v1/facts/read", activity_request)
        save_json("pdu-session-activity-request.json", activity_request)
        save_json("pdu-session-activity-response.json", activity)
        activity_fact = activity["spec"].get("sourceFact", {}).get("spec", {})
        activity_value = activity_fact.get("value", {})
        if (
            activity["spec"]["resolution"] != "FOUND"
            or activity_fact.get("recordFamily") != "5gc.pdu_session_activity"
            or activity_fact.get("recordType") != "PduSessionActivityFact.v1"
            or activity_fact.get("subjectRef") != activity_request["spec"]["subjectRef"]
            or activity_value != {"active": True, "serviceClass": "video"}
        ):
            raise RuntimeError(f"activity fact does not match exact seeded session: {activity}")

        def operation(semantic):
            payload = {
                "apiVersion": "connectionagent.io/v1alpha1",
                "kind": "FiveGCSimOperationRequest",
                "contractVersion": "v1",
                "spec": {
                    "worldRef": config["spec"]["world"]["worldRef"],
                    "worldGeneration": "g1",
                    "operationSemantic": semantic,
                    "subjectRef": {"kind": "PDU_SESSION", "supi": "001010000000001", "pduSessionId": 11},
                    "responseWaitBudget": {"schedulerBindingRef": "simulator-local:g1", "logicalDuration": "2s"},
                },
            }
            if semantic == "PDU_SESSION_CREATE":
                payload["spec"]["params"] = {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000000"}}
            return request(base + "/v1/operations", payload)

        create = operation("PDU_SESSION_CREATE")
        save_json("pdu-session-create-response.json", create)
        fact_request = {
            "apiVersion": "connectionagent.io/v1alpha1",
            "kind": "FiveGCSimFactReadRequest",
            "contractVersion": "v1",
            "spec": {
                "worldRef": config["spec"]["world"]["worldRef"],
                "worldGeneration": "g1",
                "factSemantic": "PDU_SESSION",
                "subjectRef": {"kind": "PDU_SESSION", "supi": "001010000000001", "pduSessionId": 11},
                "readMode": {"mode": "CURRENT"},
            },
        }
        present = request(base + "/v1/facts/read", fact_request)
        release = operation("PDU_SESSION_RELEASE")
        save_json("pdu-session-release-response.json", release)
        fact = request(base + "/v1/facts/read", fact_request)
        if create["spec"]["resultCode"] != "COMPLETED" or release["spec"]["resultCode"] != "COMPLETED":
            raise RuntimeError(f"PFCP operation failed: create={create} release={release}")
        if present["spec"]["resolution"] not in ("FOUND", "KNOWN", "KNOWN_PRESENT"):
            raise RuntimeError(f"created session missing from owner state: {present}")
        if fact["spec"]["resolution"] != "KNOWN_ABSENT":
            raise RuntimeError(f"released session remained in owner state: {fact}")
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=2)
        console = process.stdout.read() if process.stdout else ""
        (ROOT / "console.log").write_text(console)
        stop.set()
        relay.close()
        thread.join(timeout=2)

    if len(observations) != 4:
        raise RuntimeError(f"opaque relay forwarded {len(observations)} datagrams, expected four: {observations}")
    if [item[3] for item in observations] != [50, 51, 54, 55]:
        raise RuntimeError(f"PFCP session message type octets differ: {observations}")
    result = {
        "process_profile": identity["spec"]["processProfile"],
        "health_ready": health["spec"]["ready"],
        "fabric_callback_route_status": callback_status,
        "readiness": readiness,
        "create": create["spec"]["resultCode"],
        "release": release["spec"]["resultCode"],
        "activity_fact": activity["spec"]["resolution"],
        "activity_record_family": activity_fact["recordFamily"],
        "activity_record_type": activity_fact["recordType"],
        "activity_subject": activity_fact["subjectRef"],
        "activity_value": activity_value,
        "pre_release_fact": present["spec"]["resolution"],
        "post_release_fact": fact["spec"]["resolution"],
        "sigterm_exit": process.returncode,
        "relay_forwarded_datagrams": observations,
    }
    (ROOT / "serve-smoke.json").write_text(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: process-smoke.py <ca-5gc-sim-binary>")
    main(sys.argv[1])
