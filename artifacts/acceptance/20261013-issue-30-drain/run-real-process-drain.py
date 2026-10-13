#!/usr/bin/env python3
"""Managed-node drain must wait for a real late PFCP terminal."""

import json
import time
import urllib.error
import urllib.request
from pathlib import Path

OWNER, FABRIC = "http://127.0.0.1:8791", "http://127.0.0.1:8081"
WORLD, GENERATION, SUPI = "issue26-fabric-e2e", "g1", "001010000000001"
PDU_ID, DRAIN_ID = 20, "issue30-drain-late-pfcp-001"
OUT = Path(__file__).resolve().parent / "run-manifest.json"


def call(base, path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(
        base + path,
        data=raw,
        headers={"Content-Type": "application/json"} if raw else {},
    )
    try:
        with urllib.request.urlopen(request, timeout=12) as response:
            payload = response.read()
            return response.status, json.loads(payload) if payload else None
    except urllib.error.HTTPError as error:
        payload = error.read()
        return error.code, json.loads(payload) if payload else None


def fact(semantic, pdu_id=PDU_ID):
    request = {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimFactReadRequest",
        "contractVersion": "v1",
        "spec": {
            "worldRef": WORLD,
            "worldGeneration": GENERATION,
            "factSemantic": semantic,
            "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": pdu_id},
            "readMode": {"mode": "CURRENT"},
        },
    }
    status, result = call(OWNER, "/v1/facts/read", request)
    assert status == 200, (status, result)
    return result


def create_request(pdu_id, logical_duration="5s"):
    return {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimOperationRequest",
        "contractVersion": "v1",
        "spec": {
            "worldRef": WORLD,
            "worldGeneration": GENERATION,
            "operationSemantic": "PDU_SESSION_CREATE",
            "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": pdu_id},
            "params": {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000001"}, "fiveQi": 8},
            "responseWaitBudget": {"schedulerBindingRef": "simulator-local:g1", "logicalDuration": logical_duration},
        },
    }


identity_status, identity = call(OWNER, "/management/v1/identity")
health_status, health_before = call(OWNER, "/management/v1/healthz")
ready_status, ready_before = call(OWNER, "/management/v1/readyz")
assert identity_status == health_status == ready_status == 200
process_ref = identity["spec"]["processInstanceRef"]
assert ready_before["spec"]["ready"] is True, ready_before
world_before = call(OWNER, "/v1/world")[1]

lease_request = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "ExecutableBoundaryLeaseRequest",
    "contractVersion": "service-fabric.v1alpha1",
    "spec": {
        "interventionRef": "issue30-drain-response-delay-001",
        "environmentRef": "issue26-fabric-e2e",
        "environmentGeneration": "g1",
        "schedulerBindingRef": "sched-unavailable",
        "triggerSelector": {"disposition": "OBSERVED"},
        "matchConstraints": {
            "interface": "N4",
            "protocol": "PFCP",
            "messageKind": "PFCP_SESSION_ESTABLISHMENT_RESPONSE",
            "direction": "RESPONSE",
        },
        "effect": {"kind": "DELAY", "logicalDuration": "6000ms"},
        "maxHitCount": 1,
        "profileRef": "pfcp-semantic-v1",
        "profileDigest": "sha256:3dc9182dfd03a8a88c2af6b66d25ad8cbf1a80b06e738a17104b9946e8e620db",
    },
}
lease_status, lease = call(FABRIC, "/v1/interventions/leases", lease_request)
assert lease_status == 200, (lease_status, lease)
assert fact("PDU_SESSION")["spec"]["resolution"] == "KNOWN_ABSENT"

started = time.time()
operation_status, c6_result = call(OWNER, "/v1/operations", create_request(PDU_ID))
returned = time.time()
assert operation_status == 200 and c6_result["spec"]["resultCode"] == "WAIT_EXPIRED", c6_result

drain_request = {
    "apiVersion": "sandbox.control/v1alpha1",
    "kind": "ManagedNodeDrainRequest",
    "contractVersion": "managed-node.drain/v1",
    "spec": {"operationId": DRAIN_ID, "expectedProcessInstanceRef": process_ref},
}
drain_status, drain_start = call(OWNER, "/management/v1/drain", drain_request)
assert drain_status == 202 and drain_start["spec"]["state"] == "RUNNING", drain_start
drain_running_status, drain_running = call(OWNER, f"/management/v1/operations/{DRAIN_ID}")
assert drain_running_status == 200 and drain_running["spec"]["state"] == "RUNNING", drain_running

ready_after_status, ready_after = call(OWNER, "/management/v1/readyz")
assert ready_after_status == 503 and not ready_after["spec"]["ready"], ready_after
assert any(item.get("reasonCode") == "SERVICE_DRAINING" for item in ready_after["spec"].get("checks", [])), ready_after
blocked_status, blocked = call(OWNER, "/v1/operations", create_request(PDU_ID + 1))
assert blocked_status == 503 and blocked["spec"]["code"] == "SERVICE_DRAINING", (blocked_status, blocked)

polls = []
deadline = time.monotonic() + 8
while time.monotonic() < deadline:
    status, drain_state = call(OWNER, f"/management/v1/operations/{DRAIN_ID}")
    assert status == 200, (status, drain_state)
    polls.append({"at": time.time(), "state": drain_state["spec"]["state"]})
    if drain_state["spec"]["state"] == "SUCCEEDED":
        break
    time.sleep(0.05)
assert drain_state["spec"]["state"] == "SUCCEEDED", drain_state

fact_status, fact_after_drain = call(OWNER, "/v1/facts/read", {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "FiveGCSimFactReadRequest",
    "contractVersion": "v1",
    "spec": {
        "worldRef": WORLD,
        "worldGeneration": GENERATION,
        "factSemantic": "PDU_SESSION",
        "subjectRef": {"kind": "PDU_SESSION", "supi": SUPI, "pduSessionId": PDU_ID},
        "readMode": {"mode": "CURRENT"},
    },
})
assert fact_status == 503 and fact_after_drain["spec"]["code"] == "SERVICE_DRAINING", (fact_status, fact_after_drain)
world_after_status, world_after = call(OWNER, "/v1/world")
assert world_after_status == 200, world_after
health_after_status, health_after = call(OWNER, "/management/v1/healthz")
assert health_after_status == 200 and health_after["spec"]["alive"] is True, health_after
process_health_status, process_health_after = call(OWNER, "/healthz")
assert process_health_status == 200 and process_health_after["spec"]["phase"] == "READY", process_health_after
assert world_before["spec"]["worldGeneration"] == world_after["spec"]["worldGeneration"] == GENERATION
assert int(world_after["spec"]["worldRevision"]) > int(c6_result["spec"]["endWorldRevision"]), (world_after, c6_result)

observation_query = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "NetworkObservationQuery",
    "contractVersion": "service-fabric.v1alpha1",
    "spec": {"filter": {"acquisitionMode": "REAL_INLINE", "interface": "N4", "protocol": "PFCP"}, "pageSize": 100},
}
obs_status, observations = call(FABRIC, "/v1/observations/query", observation_query)
assert obs_status == 200
sequence = str(c6_result["spec"]["protocolTransactions"][0]["sequenceNumber"])
response = [
    item["spec"] for item in observations["spec"]["records"] or []
    if item["spec"]["messageKind"] == "PFCP_SESSION_ESTABLISHMENT_RESPONSE"
    and any(ref["type"] == "sequenceNumber" and ref["ref"] == sequence for ref in item["spec"]["correlationRefs"])
]
delayed = [item for item in response if item["disposition"] == "DELAYED"]
forwarded = [item for item in response if item["disposition"] == "FORWARDED" and "delayRequested=6s" in item.get("summary", "")]
assert delayed and forwarded, response

manifest = {
    "caseId": "MANAGED-NODE-DRAIN-PFCP-UNRESOLVED",
    "result": "PASS",
    "acceptanceTier": "CROSS_REPO",
    "command": "python3 run-real-process-drain.py",
    "processIdentity": identity,
    "healthBefore": health_before,
    "readinessBefore": ready_before,
    "worldBefore": world_before,
    "lease": lease,
    "c6Result": c6_result,
    "c6WaitSeconds": returned - started,
    "drainRequest": drain_request,
    "drainStart": drain_start,
    "drainWhileUnresolved": drain_running,
    "readinessAfterAdmissionClosed": ready_after,
    "blockedNewOperation": blocked,
    "drainPolls": polls,
    "drainTerminal": drain_state,
    "healthAfterDrain": health_after,
    "worldAfter": world_after,
    "providerFactAfterDrain": fact_after_drain,
    "processHealthAfterDrain": process_health_after,
    "delayedFabricEvents": delayed,
    "forwardedFabricEvents": forwarded,
}
OUT.write_text(json.dumps(manifest, indent=2) + "\n")
print(json.dumps({
    "result": "PASS",
    "c6": c6_result["spec"]["resultCode"],
    "drainWhileUnresolved": drain_running["spec"]["state"],
    "drainAfterTerminal": drain_state["spec"]["state"],
    "worldRevisionAfterLateTerminal": world_after["spec"]["worldRevision"],
    "providerAdmissionAfterDrain": fact_after_drain["spec"]["code"],
    "worldGeneration": world_after["spec"]["worldGeneration"],
    "faultReceipt": delayed[-1]["faultReceiptRef"],
}, indent=2))
