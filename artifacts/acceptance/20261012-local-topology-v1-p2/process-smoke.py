#!/usr/bin/env python3
"""Launch the real standalone process behind a byte-transparent loopback UDP relay."""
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
        "kind": "FiveGCSimStandaloneConfig",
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
        [binary, "serve-standalone", "--config", str(config_path)],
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
            raise RuntimeError("standalone process did not become HTTP-ready")
        identity = request(base + "/identity")
        bindings = health["spec"]["bindings"]
        if not health["spec"]["ready"] or bindings.get("n4", {}).get("status") != "READY" or bindings["fabric"]["status"] != "UNAVAILABLE":
            raise RuntimeError(f"health did not report socket-only N4 readiness: {health}")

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
                    "responseWaitBudget": {"schedulerBindingRef": "standalone-local-scheduler:g1", "logicalDuration": "2s"},
                },
            }
            if semantic == "PDU_SESSION_CREATE":
                payload["spec"]["params"] = {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000000"}}
            return request(base + "/v1/operations", payload)

        create = operation("PDU_SESSION_CREATE")
        release = operation("PDU_SESSION_RELEASE")
        fact = request(base + "/v1/facts/read", {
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
        })
        if create["spec"]["resultCode"] != "COMPLETED" or release["spec"]["resultCode"] != "COMPLETED":
            raise RuntimeError(f"PFCP operation failed: create={create} release={release}")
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
    print(json.dumps({
        "process_profile": identity["spec"]["processProfile"],
        "health_ready": health["spec"]["ready"],
        "n4_status": bindings["n4"]["status"],
        "fabric_status": bindings["fabric"]["status"],
        "create": create["spec"]["resultCode"],
        "release": release["spec"]["resultCode"],
        "post_release_fact": fact["spec"]["resolution"],
        "relay_forwarded_datagrams": observations,
    }, indent=2))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: process-smoke.py <ca-5gc-sim-binary>")
    main(sys.argv[1])
