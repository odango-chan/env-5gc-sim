#!/usr/bin/env python3
"""Cross-process PFCP response-delay and late-owner-state qualification."""

import json
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

OWNER, FABRIC = "http://127.0.0.1:18891", "http://127.0.0.1:18890"
PDU_ID = int(sys.argv[1]) if len(sys.argv) > 1 else 15
OUT = Path(__file__).resolve().parent / f"p2-late-response-postmerge-{PDU_ID}.json"


def call(base, path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        base + path,
        data=raw,
        headers={"Content-Type": "application/json"} if raw else {},
    )
    try:
        with urllib.request.urlopen(req, timeout=12) as response:
            payload = response.read()
            return response.status, json.loads(payload) if payload else None
    except urllib.error.HTTPError as error:
        payload = error.read()
        return error.code, json.loads(payload) if payload else None


def fact(semantic):
    request = {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimFactReadRequest",
        "contractVersion": "v1",
        "spec": {
            "worldRef": "issue26-postmerge-20261014-001",
            "worldGeneration": "g1",
            "factSemantic": semantic,
            "subjectRef": {
                "kind": "PDU_SESSION",
                "supi": "001010000000001",
                "pduSessionId": PDU_ID,
            },
            "readMode": {"mode": "CURRENT"},
        },
    }
    status, result = call(OWNER, "/v1/facts/read", request)
    assert status == 200, (status, result)
    return result


lease_request = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "ExecutableBoundaryLeaseRequest",
    "contractVersion": "service-fabric.v1alpha1",
    "spec": {
        "interventionRef": f"issue26-postmerge-late-response-delay-{PDU_ID}",
        "environmentRef": "env-issue26-postmerge",
        "environmentGeneration": "g1",
        "schedulerBindingRef": "sched-issue26-unavailable",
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
status, lease = call(FABRIC, "/v1/interventions/leases", lease_request)
assert status == 200, (status, lease)
before = fact("PDU_SESSION")
assert before["spec"]["resolution"] == "KNOWN_ABSENT", before

operation_request = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "FiveGCSimOperationRequest",
    "contractVersion": "v1",
    "spec": {
        "worldRef": "issue26-postmerge-20261014-001",
        "worldGeneration": "g1",
        "operationSemantic": "PDU_SESSION_CREATE",
        "subjectRef": {
            "kind": "PDU_SESSION",
            "supi": "001010000000001",
            "pduSessionId": PDU_ID,
        },
        "params": {
            "dnn": "internet",
            "sNssai": {"sst": 1, "sd": "000001"},
            "fiveQi": 8,
        },
        "responseWaitBudget": {
            "schedulerBindingRef": "simulator-local:g1",
            "logicalDuration": "5s",
        },
    },
}
started = time.time()
status, operation = call(OWNER, "/v1/operations", operation_request)
returned = time.time()
assert status == 200 and operation["spec"]["resultCode"] == "WAIT_EXPIRED", (status, operation)

polls = []
deadline = time.monotonic() + 8
while time.monotonic() < deadline:
    current = fact("PDU_SESSION")
    value = current["spec"].get("sourceFact", {}).get("spec", {}).get("value")
    lifecycle = value.get("smLifecycle") if isinstance(value, dict) else None
    polls.append({"at": time.time(), "resolution": current["spec"]["resolution"], "smLifecycle": lifecycle})
    if current["spec"]["resolution"] == "FOUND" and lifecycle == "ESTABLISHED":
        break
    time.sleep(0.05)
assert current["spec"]["resolution"] == "FOUND"
assert current["spec"]["sourceFact"]["spec"]["value"]["smLifecycle"] == "ESTABLISHED"
resource = fact("PFCP_RESOURCE")
assert resource["spec"]["resolution"] == "FOUND", resource

query = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "NetworkObservationQuery",
    "contractVersion": "service-fabric.v1alpha1",
    "spec": {
        "filter": {"acquisitionMode": "REAL_INLINE", "interface": "N4", "protocol": "PFCP"},
        "pageSize": 100,
    },
}
status, observations = call(FABRIC, "/v1/observations/query", query)
assert status == 200, (status, observations)
sequence = str(operation["spec"]["protocolTransactions"][0]["sequenceNumber"])
response_records = [
    item["spec"]
    for item in observations["spec"]["records"] or []
    if item["spec"]["messageKind"] == "PFCP_SESSION_ESTABLISHMENT_RESPONSE"
    and any(ref["type"] == "sequenceNumber" and ref["ref"] == sequence for ref in item["spec"]["correlationRefs"])
]
delayed = [item for item in response_records if item["disposition"] == "DELAYED"]
forwarded = [
    item for item in response_records
    if item["disposition"] == "FORWARDED" and "delayRequested=6s" in item.get("summary", "")
]
assert delayed and forwarded, response_records
assert delayed[-1]["interventionTiming"]["configuredDelay"] == "6s"
assert forwarded[-1]["interventionTiming"]["configuredDelay"] == "6s"
assert forwarded[-1]["interventionTiming"]["actualElapsed"]
assert delayed[-1]["faultReceiptRef"] and delayed[-1]["enforcementCommitRef"]

manifest = {
    "caseId": "P2-PFCP-LATE-RESPONSE-POSTMERGE",
    "issue": "odango-chan/env-5gc-sim#26",
    "sourceShas": {"env-5gc-sim": "92e062bb500e5333f37053ff705d0c084ec6ae91", "ca-service-fabric": "dd9f4940dc75005972caff5748517a24d63ee7a5"},
    "result": "PASS",
    "acceptanceTier": "CROSS_REPO",
    "command": f"python3 {Path(__file__).name} {PDU_ID}",
    "leaseRequest": lease_request,
    "lease": lease,
    "operationRequest": operation_request,
    "operation": operation,
    "returnedAt": returned,
    "waitDurationSeconds": returned - started,
    "ownerFactBefore": before,
    "ownerFactAfter": current,
    "resourceFactAfter": resource,
    "polls": polls,
    "delayedObservations": delayed,
    "forwardedObservations": forwarded,
}
OUT.write_text(json.dumps(manifest, indent=2) + "\n")
print(json.dumps({
    "result": "PASS",
    "operationResult": operation["spec"]["resultCode"],
    "lateOwnerState": current["spec"]["sourceFact"]["spec"]["value"]["smLifecycle"],
    "resourceResolution": resource["spec"]["resolution"],
    "sequence": sequence,
    "delaySummary": forwarded[-1]["summary"],
    "receiptRef": delayed[-1]["faultReceiptRef"],
}, indent=2))
