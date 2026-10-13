#!/usr/bin/env python3
import json, subprocess, time, urllib.error, urllib.request
from pathlib import Path
root=Path(__file__).resolve().parents[3]
out=Path(__file__).resolve().parent
binary=root/".agent-tmp/env-5gc-sim-issue31"
config=out/"process-config.json"
log=(out/"process.log").open("wb")
proc=subprocess.Popen([str(binary),"serve","--config",str(config)],stdout=log,stderr=subprocess.STDOUT)
def call(base,path,method="GET",body=None):
    raw=None if body is None else json.dumps(body).encode()
    req=urllib.request.Request(base+path,data=raw,method=method,headers={"Content-Type":"application/json"} if raw else {})
    try:
        with urllib.request.urlopen(req,timeout=3) as res:
            value=res.read(); return res.status, (json.loads(value) if value and "json" in res.headers.get("Content-Type","") else value.decode())
    except urllib.error.HTTPError as e:
        value=e.read(); return e.code,(json.loads(value) if value and "json" in e.headers.get("Content-Type","") else value.decode())
def wait_ready():
    for _ in range(100):
        if proc.poll() is not None: raise RuntimeError("process exited: "+str(proc.returncode))
        try:
            status,ready=call("http://127.0.0.1:18788","/management/v1/readyz")
            if status==200: return ready
        except Exception: pass
        time.sleep(.05)
    raise RuntimeError("process failed to become ready")
manifest={"caseId":"HTTP-SURFACE-LISTENER-ISOLATION","tier":"OWNER_LOCAL_REAL_PROCESS","result":"NOT_RUN","command":"python3 run-real-process.py","binary":"env-5gc-sim contractVersion=v3"}
try:
    manifest["readiness"]=wait_ready()
    manifest["controlIdentity"]=call("http://127.0.0.1:18788","/management/v1/identity")[1]
    manifest["controlHealth"]=call("http://127.0.0.1:18788","/management/v1/healthz")[1]
    manifest["providerWorld"]=call("http://127.0.0.1:18787","/v1/world")[1]
    manifest["providerOpenAPI"]=call("http://127.0.0.1:18787","/openapi.yaml")[1]
    manifest["controlOpenAPI"]=call("http://127.0.0.1:18788","/openapi.yaml")[1]
    manifest["providerDocsStatus"]=call("http://127.0.0.1:18787","/docs/")[0]
    manifest["controlDocsStatus"]=call("http://127.0.0.1:18788","/docs/")[0]
    manifest["providerToControlStatus"]=call("http://127.0.0.1:18787","/management/v1/identity")[0]
    manifest["controlToProviderStatus"]=call("http://127.0.0.1:18788","/v1/world")[0]
    manifest["removedRoutes"]={}
    for base in ("http://127.0.0.1:18787","http://127.0.0.1:18788"):
        for path in ("/identity","/healthz","/readyz","/internal/fabric/delivery"):
            manifest["removedRoutes"][base+path]=call(base,path)[0]
    req={"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":"issue31-surface","worldGeneration":"g1","operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":10},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000001"},"fiveQi":8},"responseWaitBudget":{"schedulerBindingRef":"simulator-local:g1","logicalDuration":"5s"}}}
    manifest["create"]=call("http://127.0.0.1:18787","/v1/operations","POST",req)[1]
    req["spec"]["operationSemantic"]="PDU_SESSION_RELEASE"
    manifest["release"]=call("http://127.0.0.1:18787","/v1/operations","POST",req)[1]
    assert manifest["create"]["spec"]["resultCode"]=="COMPLETED",manifest["create"]
    assert manifest["release"]["spec"]["resultCode"]=="COMPLETED",manifest["release"]
    assert manifest["providerToControlStatus"]==404 and manifest["controlToProviderStatus"]==404
    assert manifest["providerDocsStatus"]==manifest["controlDocsStatus"]==200
    assert all(v==404 for v in manifest["removedRoutes"].values())
    assert "/v1/world" in manifest["providerOpenAPI"] and "/management/v1/identity" in manifest["controlOpenAPI"]
    manifest["result"]="PASS"
finally:
    proc.terminate()
    try: proc.wait(timeout=5)
    except subprocess.TimeoutExpired: proc.kill(); proc.wait()
    log.close()
    manifest["processExitCode"]=proc.returncode
    (out/"run-manifest.json").write_text(json.dumps(manifest,indent=2)+"\n")
print(json.dumps({"result":manifest["result"],"create":manifest.get("create",{}).get("spec",{}).get("resultCode"),"release":manifest.get("release",{}).get("spec",{}).get("resultCode"),"providerToControl":manifest.get("providerToControlStatus"),"controlToProvider":manifest.get("controlToProviderStatus"),"removedRoutes":sorted(set(manifest.get("removedRoutes",{}).values()))},indent=2))
