import json, subprocess, time, urllib.error, urllib.request
from pathlib import Path
root = Path(__file__).resolve().parents[3]
out = Path(__file__).resolve().parent
binary = root / ".agent-tmp/env-5gc-sim-yaml-smoke"
config = root / "configs/examples/local-topology-v1.yaml"
log = (out / "process.log").open("wb")
proc = subprocess.Popen([str(binary), "serve", "--config", str(config)], stdout=log, stderr=subprocess.STDOUT)

def call(base, path, method="GET", body=None):
    raw = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=raw, method=method,
        headers={"Content-Type": "application/json"} if raw else {})
    try:
        with urllib.request.urlopen(req, timeout=4) as res:
            value = res.read()
            return res.status, json.loads(value) if value else None
    except urllib.error.HTTPError as e:
        value = e.read()
        return e.code, json.loads(value) if value else None

manifest = {"caseId":"PROCESS-CONFIG-YAML-STRICT", "tier":"OWNER_LOCAL_REAL_PROCESS", "result":"NOT_RUN",
            "config":"configs/examples/local-topology-v1.yaml", "configSHA256":None}
try:
    import hashlib
    manifest["configSHA256"] = hashlib.sha256(config.read_bytes()).hexdigest()
    deadline = time.monotonic() + 8
    while True:
        if proc.poll() is not None:
            raise RuntimeError(f"process exited {proc.returncode}")
        try:
            status, ready = call("http://127.0.0.1:8788", "/management/v1/readyz")
            if status == 200 and ready["spec"]["ready"]:
                break
        except Exception:
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError("canonical YAML process did not become ready")
        time.sleep(.05)
    manifest["readiness"] = ready
    manifest["worldStatus"], manifest["world"] = call("http://127.0.0.1:8787", "/v1/world")
    request = {"apiVersion":"connectionagent.io/v1alpha1", "kind":"FiveGCSimOperationRequest", "contractVersion":"v1",
      "spec":{"worldRef":"local-example", "worldGeneration":"g1", "operationSemantic":"PDU_SESSION_CREATE",
        "subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":11},
        "params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000001"},"fiveQi":8},
        "responseWaitBudget":{"schedulerBindingRef":"simulator-local:g1","logicalDuration":"5s"}}}
    manifest["createStatus"], manifest["create"] = call("http://127.0.0.1:8787", "/v1/operations", "POST", request)
    request["spec"]["operationSemantic"] = "PDU_SESSION_RELEASE"
    request["spec"].pop("params")
    manifest["releaseStatus"], manifest["release"] = call("http://127.0.0.1:8787", "/v1/operations", "POST", request)
    assert manifest["worldStatus"] == 200
    assert manifest["createStatus"] == manifest["releaseStatus"] == 200
    assert manifest["create"]["spec"]["resultCode"] == "COMPLETED", manifest["create"]
    assert manifest["release"]["spec"]["resultCode"] == "COMPLETED", manifest["release"]
    manifest["result"] = "PASS"
except Exception as exc:
    manifest["error"] = str(exc)
    raise
finally:
    proc.terminate()
    try: proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill(); proc.wait()
    log.close()
    manifest["processExitCode"] = proc.returncode
    (out / "canonical-process-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
print(json.dumps({"result":manifest["result"], "world":manifest.get("worldStatus"),
                   "create":manifest.get("create",{}).get("spec",{}).get("resultCode"),
                   "release":manifest.get("release",{}).get("spec",{}).get("resultCode"),
                   "processExitCode":manifest["processExitCode"]}, indent=2))
