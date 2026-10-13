#!/usr/bin/env python3
"""Prove invalid process wait input fails before PFCP dispatch or owner mutation."""

import json
import urllib.error
import urllib.request
from pathlib import Path

OWNER, FABRIC = "http://127.0.0.1:18891", "http://127.0.0.1:18890"
PDU_ID = 16
OUT = Path(__file__).resolve().parent / "p2-invalid-wait-postmerge.json"


def call(base, path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(
        base + path,
        data=raw,
        headers={"Content-Type": "application/json"} if raw else {},
    )
    try:
        with urllib.request.urlopen(request, timeout=8) as response:
            payload = response.read()
            return response.status, json.loads(payload) if payload else None
    except urllib.error.HTTPError as error:
        payload = error.read()
        return error.code, json.loads(payload) if payload else None


def read_session():
    request = {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "FiveGCSimFactReadRequest",
        "contractVersion": "v1",
        "spec": {
            "worldRef": "issue26-postmerge-20261014-001",
            "worldGeneration": "g1",
            "factSemantic": "PDU_SESSION",
            "subjectRef": {"kind": "PDU_SESSION", "supi": "001010000000001", "pduSessionId": PDU_ID},
            "readMode": {"mode": "CURRENT"},
        },
    }
    status, result = call(OWNER, "/v1/facts/read", request)
    assert status == 200, (status, result)
    return result


def observation_count():
    query = {
        "apiVersion": "connectionagent.io/v1alpha1",
        "kind": "NetworkObservationQuery",
        "contractVersion": "service-fabric.v1alpha1",
        "spec": {"filter": {"acquisitionMode": "REAL_INLINE", "interface": "N4", "protocol": "PFCP"}, "pageSize": 100},
    }
    status, result = call(FABRIC, "/v1/observations/query", query)
    assert status == 200, (status, result)
    return len(result["spec"].get("records") or [])


before = read_session()
observations_before = observation_count()
request = {
    "apiVersion": "connectionagent.io/v1alpha1",
    "kind": "FiveGCSimOperationRequest",
    "contractVersion": "v1",
    "spec": {
        "worldRef": "issue26-postmerge-20261014-001",
        "worldGeneration": "g1",
        "operationSemantic": "PDU_SESSION_CREATE",
        "subjectRef": {"kind": "PDU_SESSION", "supi": "001010000000001", "pduSessionId": PDU_ID},
        "params": {"dnn": "internet", "sNssai": {"sst": 1, "sd": "000001"}, "fiveQi": 8},
        "responseWaitBudget": {"schedulerBindingRef": "simulator-local:g1", "logicalDuration": "normal"},
    },
}
status, rejection = call(OWNER, "/v1/operations", request)
after = read_session()
observations_after = observation_count()
assert status == 400 and rejection["spec"]["code"] == "INVALID_PARAMETER", (status, rejection)
assert before["spec"]["resolution"] == after["spec"]["resolution"] == "KNOWN_ABSENT"
assert observations_before == observations_after, (observations_before, observations_after)

manifest = {
    "caseId": "P2-INVALID-WAIT-PREVALIDATION-POSTMERGE",
    "issue": "odango-chan/env-5gc-sim#26",
    "sourceShas": {"env-5gc-sim": "92e062bb500e5333f37053ff705d0c084ec6ae91", "ca-service-fabric": "dd9f4940dc75005972caff5748517a24d63ee7a5"},
    "result": "PASS",
    "acceptanceTier": "CROSS_REPO",
    "command": "python3 run-p2-invalid-wait.py",
    "request": request,
    "httpStatus": status,
    "rejection": rejection,
    "ownerFactBefore": before,
    "ownerFactAfter": after,
    "fabricObservationCountBefore": observations_before,
    "fabricObservationCountAfter": observations_after,
}
OUT.write_text(json.dumps(manifest, indent=2) + "\n")
print(json.dumps({"result": "PASS", "code": rejection["spec"]["code"], "ownerFact": after["spec"]["resolution"], "fabricObservations": observations_after}, indent=2))
