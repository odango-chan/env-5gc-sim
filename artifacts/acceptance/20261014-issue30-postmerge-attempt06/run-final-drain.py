#!/usr/bin/env python3
"""Fresh v3 YAML process + Service Fabric delayed PFCP drain acceptance."""
import json, os, subprocess, time, urllib.error, urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
OUT = Path(__file__).resolve().parent
SIM_BIN = ROOT / ".agent-tmp/env-5gc-sim-issue30"
FABRIC_ROOT = Path("/home/z00587616/ca-service-fabric/.agent-tmp/env-5gc-sim-issue11")
FABRIC_BIN = Path("/home/z00587616/ca-5gc-sim/.agent-tmp/ca-service-fabric-dd9f494")
SIM_CONFIG = OUT / "process-config.yaml"
FABRIC_CONFIG = OUT / "fabric-config.json"
PROVIDER, CONTROL, FABRIC = "http://127.0.0.1:18891", "http://127.0.0.1:18892", "http://127.0.0.1:18890"
WORLD, GENERATION, SUPI = "issue30-postmerge-yaml-20261014-002", "g1", "001010000000001"
PDU_ID, DRAIN_ID = 20, "issue30-postmerge-drain-002"
procs = []
logs = []

def start(binary, args, log_name, cwd):
    f = (OUT / log_name).open("wb")
    logs.append(f)
    p = subprocess.Popen([str(binary), *args], cwd=cwd, stdout=f, stderr=subprocess.STDOUT,
                         env={**os.environ, "NO_PROXY":"127.0.0.1,localhost,10.30.20.4,10.30.20.7,10.30.30.1",
                              "no_proxy":"127.0.0.1,localhost,10.30.20.4,10.30.20.7,10.30.30.1"})
    procs.append(p)
    return p

def call(base, path, body=None, timeout=12):
    raw = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base+path, data=raw, headers={"Content-Type":"application/json"} if raw else {})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as res:
            b = res.read(); return res.status, json.loads(b) if b else None
    except urllib.error.HTTPError as e:
        b = e.read(); return e.code, json.loads(b) if b else None

def wait_json(base, path, pred, label, seconds=12):
    end=time.monotonic()+seconds
    last=None
    while time.monotonic()<end:
        if any(p.poll() is not None for p in procs):
            raise RuntimeError(f"owned process exited during {label}: {[p.returncode for p in procs]}")
        try:
            status,last=call(base,path,timeout=2)
            if pred(status,last): return last
        except Exception: pass
        time.sleep(.05)
    raise RuntimeError(f"timeout waiting for {label}; last={last}")

def fact(semantic, pdu=PDU_ID):
    req={"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":WORLD,"worldGeneration":GENERATION,"factSemantic":semantic,"subjectRef":{"kind":"PDU_SESSION","supi":SUPI,"pduSessionId":pdu},"readMode":{"mode":"CURRENT"}}}
    status, result=call(PROVIDER,"/v1/facts/read",req); assert status==200,(status,result); return result

manifest={"caseId":"MANAGED-NODE-DRAIN-PFCP-UNRESOLVED","result":"NOT_RUN","acceptanceTier":"CROSS_REPO","simulatorConfig":"artifacts/acceptance/20261014-issue30-postmerge-attempt06/process-config.yaml","fabricConfig":"artifacts/acceptance/20261014-issue30-postmerge-attempt06/fabric-config.json","addresses":{"provider":"127.0.0.1:18891","control":"127.0.0.1:18892","smf":"10.30.20.4:8805","upf":"10.30.20.7:8805","fabric":"10.30.30.1:18805"}}
try:
    start(FABRIC_BIN,["serve","--config",str(FABRIC_CONFIG)],"fabric.log",FABRIC_ROOT)
    manifest["fabricHealth"]=wait_json(FABRIC,"/healthz",lambda s,v:s==200,"Fabric owner API health")
    fabric_ready=wait_json(FABRIC,"/readyz",lambda s,v:s in (200,503) and v is not None,"Fabric owner readiness")
    manifest["fabricReadinessHTTP"]=call(FABRIC,"/readyz")[0]
    manifest["fabricReadiness"]=fabric_ready
    start(SIM_BIN,["serve","--config",str(SIM_CONFIG)],"simulator.log",ROOT)
    identity=wait_json(CONTROL,"/management/v1/identity",lambda s,v:s==200,"Managed Node identity")
    health_status,health=call(CONTROL,"/management/v1/healthz")
    ready_status,ready=call(CONTROL,"/management/v1/readyz")
    assert health_status==ready_status==200 and ready["spec"]["ready"] is True,(health,ready)
    manifest.update(processIdentity=identity,healthBefore=health,readinessBefore=ready)
    process_ref=identity["spec"]["processInstanceRef"]
    manifest["worldBefore"]=call(PROVIDER,"/v1/world")[1]
    assert fact("PDU_SESSION")["spec"]["resolution"]=="KNOWN_ABSENT"
    assert fact("PDU_SESSION_ACTIVITY",10)["spec"]["sourceFact"]["spec"]["value"]=={"active":True,"serviceClass":"video"}
    lease_request={"apiVersion":"connectionagent.io/v1alpha1","kind":"ExecutableBoundaryLeaseRequest","contractVersion":"service-fabric.v1alpha1","spec":{"interventionRef":"issue30-postmerge-yaml-response-delay","environmentRef":WORLD,"environmentGeneration":GENERATION,"schedulerBindingRef":"sched-unavailable-issue30-postmerge-002","triggerSelector":{"disposition":"OBSERVED"},"matchConstraints":{"interface":"N4","protocol":"PFCP","messageKind":"PFCP_SESSION_ESTABLISHMENT_RESPONSE","direction":"RESPONSE"},"effect":{"kind":"DELAY","logicalDuration":"6000ms"},"maxHitCount":1,"profileRef":"pfcp-semantic-v1","profileDigest":"sha256:3dc9182dfd03a8a88c2af6b66d25ad8cbf1a80b06e738a17104b9946e8e620db"}}
    lease_status,lease=call(FABRIC,"/v1/interventions/leases",lease_request)
    assert lease_status==200,(lease_status,lease)
    manifest["lease"]=lease
    operation={"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":WORLD,"worldGeneration":GENERATION,"operationSemantic":"PDU_SESSION_CREATE","subjectRef":{"kind":"PDU_SESSION","supi":SUPI,"pduSessionId":PDU_ID},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000001"},"fiveQi":8},"responseWaitBudget":{"schedulerBindingRef":"simulator-local:g1","logicalDuration":"5s"}}}
    start_at=time.time(); status,c6=call(PROVIDER,"/v1/operations",operation,timeout=10); end_at=time.time()
    assert status==200 and c6["spec"]["resultCode"]=="WAIT_EXPIRED",(status,c6)
    manifest.update(c6Result=c6,c6StartedAt=start_at,c6ReturnedAt=end_at,c6WaitSeconds=end_at-start_at)
    _, lease_after = call(FABRIC, f"/v1/interventions/leases/{lease['spec']['leaseRef']}")
    query={"apiVersion":"connectionagent.io/v1alpha1","kind":"NetworkObservationQuery","contractVersion":"service-fabric.v1alpha1","spec":{"filter":{"acquisitionMode":"REAL_INLINE","interface":"N4","protocol":"PFCP"},"pageSize":100}}
    _, observations_after_c6 = call(FABRIC, "/v1/observations/query", query)
    manifest["leaseAfterC6"] = lease_after
    manifest["observationsAfterC6"] = observations_after_c6
    drain_req={"apiVersion":"sandbox.control/v1alpha1","kind":"ManagedNodeDrainRequest","contractVersion":"managed-node.drain/v1","spec":{"operationId":DRAIN_ID,"expectedProcessInstanceRef":process_ref}}
    status,drain_start=call(CONTROL,"/management/v1/drain",drain_req)
    assert status==202 and drain_start["spec"]["state"]=="RUNNING",(status,drain_start)
    _,drain_running=call(CONTROL,f"/management/v1/operations/{DRAIN_ID}")
    assert drain_running["spec"]["state"]=="RUNNING",drain_running
    ready_drain_status,ready_drain=call(CONTROL,"/management/v1/readyz")
    assert ready_drain_status==503 and ready_drain["spec"]["reasonCode"]=="SERVICE_DRAINING",ready_drain
    assert all(x["ready"] for x in ready_drain["spec"]["checks"] if x["name"] in ("scheduler","n4")),ready_drain
    status,blocked=call(PROVIDER,"/v1/operations",{**operation,"spec":{**operation["spec"],"subjectRef":{"kind":"PDU_SESSION","supi":SUPI,"pduSessionId":21}}})
    assert status==503 and blocked["spec"]["code"]=="SERVICE_DRAINING",(status,blocked)
    manifest.update(drainRequest=drain_req,drainStart=drain_start,drainWhileUnresolved=drain_running,readinessDuringDrain=ready_drain,blockedNewOperation=blocked)
    deadline=time.monotonic()+9; polls=[]; terminal=None
    while time.monotonic()<deadline:
        status,terminal=call(CONTROL,f"/management/v1/operations/{DRAIN_ID}")
        assert status==200,(status,terminal)
        polls.append({"observedAt":time.time(),"state":terminal["spec"]["state"]})
        if terminal["spec"]["state"]=="SUCCEEDED": break
        time.sleep(.05)
    assert terminal and terminal["spec"]["state"]=="SUCCEEDED",terminal
    manifest["drainPolls"]=polls; manifest["drainTerminal"]=terminal
    fact_status,fact_after=call(PROVIDER,"/v1/facts/read",{"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":WORLD,"worldGeneration":GENERATION,"factSemantic":"PDU_SESSION","subjectRef":{"kind":"PDU_SESSION","supi":SUPI,"pduSessionId":PDU_ID},"readMode":{"mode":"CURRENT"}}})
    assert fact_status==503 and fact_after["spec"]["code"]=="SERVICE_DRAINING",(fact_status,fact_after)
    health_after_status,health_after=call(CONTROL,"/management/v1/healthz")
    _,ready_after=call(CONTROL,"/management/v1/readyz")
    assert health_after_status==200 and health_after["spec"]["alive"] is True,health_after
    assert ready_after["spec"]["checks"][0]["ready"] and ready_after["spec"]["checks"][1]["ready"] and not ready_after["spec"]["checks"][2]["ready"],ready_after
    world_after_status,world_after=call(PROVIDER,"/v1/world")
    assert world_after_status==200 and world_after["spec"]["worldGeneration"]==GENERATION
    assert int(world_after["spec"]["worldRevision"])>int(c6["spec"]["endWorldRevision"])
    q={"apiVersion":"connectionagent.io/v1alpha1","kind":"NetworkObservationQuery","contractVersion":"service-fabric.v1alpha1","spec":{"filter":{"acquisitionMode":"REAL_INLINE","interface":"N4","protocol":"PFCP"},"pageSize":100}}
    obs_status,obs=call(FABRIC,"/v1/observations/query",q); assert obs_status==200,(obs_status,obs)
    seq=str(c6["spec"]["protocolTransactions"][0]["sequenceNumber"])
    records=[x["spec"] for x in obs["spec"]["records"] if x["spec"]["messageKind"]=="PFCP_SESSION_ESTABLISHMENT_RESPONSE" and any(r["type"]=="sequenceNumber" and r["ref"]==seq for r in x["spec"]["correlationRefs"])]
    delayed=[x for x in records if x["disposition"]=="DELAYED"]
    forwarded=[x for x in records if x["disposition"]=="FORWARDED" and "delayRequested=6s" in x.get("summary","")]
    assert delayed and forwarded,records
    assert delayed[-1].get("interventionTiming",{}).get("configuredDelay")=="6s",delayed
    assert "actualElapsed" not in delayed[-1].get("interventionTiming",{}),delayed
    timing=forwarded[-1].get("interventionTiming",{})
    assert timing.get("configuredDelay")=="6s" and timing.get("actualElapsed"),forwarded
    manifest.update(implementationRefs={"env-5gc-sim":"3c8a89da8b3761737dbc243bfd3e6512955d7c50","ca-service-fabric":"dd9f4940dc75005972caff5748517a24d63ee7a5"},binaryDigests={"env-5gc-sim":"sha256:33d16a0c22d09aef07843291c764a292265cc629a5f6d370e4c696dbffcc9923","ca-service-fabric":"sha256:1c4610c6db4bad151c77b55747bc89ba958229c48c8046491fce7d152f9e2aca"},runId="20261014-issue30-postmerge-attempt06",command="GOWORK=off TMPDIR=.agent-tmp python3 artifacts/acceptance/20261014-issue30-postmerge-attempt06/run-final-drain.py",networkEffects="No addresses, routes, or packet-filter rules were added or modified by this acceptance run.",claimBoundary="Fresh v3 YAML simulator process + Fabric REAL_INLINE N4 delay with typed timing + Managed Node Drain. Control stays alive, scheduler/N4 checks stay ready, and only admission closes during drain. This is not full S4/F03 or benchmark SYSTEM_E2E.",providerFactAfterDrain=fact_after,managedHealthAfterDrain=health_after,readinessAfterTerminal=ready_after,worldAfterLateResponse=world_after,fabricObservations=obs,delayedResponse=delayed,forwardedResponse=forwarded,result="PASS")
except Exception as e:
    manifest["error"]=repr(e)
    raise
finally:
    manifest["processes"]=[]
    for p in reversed(procs):
        if p.poll() is None: p.terminate()
        try: p.wait(timeout=8)
        except subprocess.TimeoutExpired: p.kill(); p.wait()
        manifest["processes"].append({"pid":p.pid,"exitCode":p.returncode})
    for f in logs: f.close()
    (OUT/"run-manifest.json").write_text(json.dumps(manifest,indent=2)+"\n")
print(json.dumps({"result":manifest.get("result"),"c6":manifest.get("c6Result",{}).get("spec",{}).get("resultCode"),"drainUnresolved":manifest.get("drainWhileUnresolved",{}).get("spec",{}).get("state"),"drainTerminal":manifest.get("drainTerminal",{}).get("spec",{}).get("state"),"worldRevision":manifest.get("worldAfterLateResponse",{}).get("spec",{}).get("worldRevision"),"cleanup":manifest.get("processes")},indent=2))
