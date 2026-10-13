#!/usr/bin/env python3
import json, time, urllib.error, urllib.request
from pathlib import Path
OWNER, FABRIC = "http://127.0.0.1:8791", "http://127.0.0.1:8081"
OUT = Path(__file__).resolve().parent
WORLD, GENERATION, BINDING = "issue26-fabric-e2e", "g1", "simulator-local:g1"
def request(base, path, body=None):
    raw = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=raw, headers={"Content-Type":"application/json"} if raw else {})
    try:
        with urllib.request.urlopen(req, timeout=12) as response:
            payload = response.read(); return response.status, json.loads(payload) if payload else None
    except urllib.error.HTTPError as err:
        payload = err.read(); return err.code, json.loads(payload) if payload else None
def fact(semantic, pdu_id):
    body = {"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimFactReadRequest","contractVersion":"v1","spec":{"worldRef":WORLD,"worldGeneration":GENERATION,"factSemantic":semantic,"subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":pdu_id},"readMode":{"mode":"CURRENT"}}}
    status, result = request(OWNER,"/v1/facts/read",body); assert status == 200,(status,result); return result
def operation(semantic,pdu_id):
    body = {"apiVersion":"connectionagent.io/v1alpha1","kind":"FiveGCSimOperationRequest","contractVersion":"v1","spec":{"worldRef":WORLD,"worldGeneration":GENERATION,"operationSemantic":semantic,"subjectRef":{"kind":"PDU_SESSION","supi":"001010000000001","pduSessionId":pdu_id},"params":{"dnn":"internet","sNssai":{"sst":1,"sd":"000001"},"fiveQi":8},"responseWaitBudget":{"schedulerBindingRef":BINDING,"logicalDuration":"5s"}}}
    status,result=request(OWNER,"/v1/operations",body); assert status==200,(status,result); return result
manifest={"caseId":"P2-N4-LOCAL-TOPOLOGY-V1","tier":"CROSS_REPO","result":"PASS","scope":"current env-5gc-sim and ca-service-fabric binaries; isolated 10.30.20.5/.8 N4 roles; no Planning process reuse"}
for path in ("/management/v1/identity","/management/v1/healthz","/management/v1/readyz"):
    status,value=request(OWNER,path); assert status==200,(path,status,value); manifest[path.rsplit("/",1)[-1]]=value
status,service_health=request(OWNER,"/healthz"); assert status==200; manifest["serviceHealth"]=service_health
assert service_health["spec"]["bindings"]["n4"]["status"]=="READY"
manifest["fabricHealth"]=request(FABRIC,"/healthz")[1]
status,ready=request(FABRIC,"/readyz"); manifest["fabricReadinessStatus"]=status; manifest["fabricReadiness"]=ready
assert any(x["interface"]=="N4" and x["status"]=="READY" for x in ready["spec"]["adapters"])
manifest["activityBefore"]=fact("PDU_SESSION_ACTIVITY",10)
activity=manifest["activityBefore"]["spec"]["sourceFact"]["spec"]["value"]
assert activity["active"] is True and activity["serviceClass"]=="video",activity
manifest["establishment"]=operation("PDU_SESSION_CREATE",11)
assert manifest["establishment"]["spec"]["resultCode"]=="COMPLETED",manifest["establishment"]
manifest["resourceAfterCreate"]=fact("PFCP_RESOURCE",11)
assert manifest["resourceAfterCreate"]["spec"]["resolution"]=="FOUND",manifest["resourceAfterCreate"]
manifest["activityAfterCreate"]=fact("PDU_SESSION_ACTIVITY",10)
manifest["deletion"]=operation("PDU_SESSION_RELEASE",11)
assert manifest["deletion"]["spec"]["resultCode"]=="COMPLETED",manifest["deletion"]
manifest["resourceAfterRelease"]=fact("PFCP_RESOURCE",11)
assert manifest["resourceAfterRelease"]["spec"]["resolution"]=="KNOWN_ABSENT",manifest["resourceAfterRelease"]
manifest["activityAfterRelease"]=fact("PDU_SESSION_ACTIVITY",10)
released_activity=manifest["activityAfterRelease"]["spec"]["sourceFact"]["spec"]["value"]
assert released_activity==activity,"unrelated active/video fact changed"
query={"apiVersion":"connectionagent.io/v1alpha1","kind":"NetworkObservationQuery","contractVersion":"service-fabric.v1alpha1","spec":{"filter":{"acquisitionMode":"REAL_INLINE","interface":"N4","protocol":"PFCP"},"pageSize":100}}
status,obs=request(FABRIC,"/v1/observations/query",query); assert status==200,(status,obs)
records=obs["spec"]["records"]; by_type={}
for record in records:
    spec=record["spec"]; by_type.setdefault(spec["messageKind"],[]).append(spec)
for kind in ("PFCP_SESSION_ESTABLISHMENT_REQUEST","PFCP_SESSION_ESTABLISHMENT_RESPONSE","PFCP_SESSION_DELETION_REQUEST","PFCP_SESSION_DELETION_RESPONSE"):
    pair=by_type.get(kind,[]); assert sorted(x["disposition"] for x in pair)==["FORWARDED","OBSERVED"],(kind,pair)
    assert len({x["transactionRef"] for x in pair})==1,(kind,pair)
    seqs=[next(r["ref"] for r in x["correlationRefs"] if r["type"]=="sequenceNumber") for x in pair]
    assert len(set(seqs))==1,(kind,pair)
manifest["fabricObservations"]=obs; manifest["messageKinds"]={kind:len(items) for kind,items in by_type.items()}
manifest["addresses"]={"smf":"10.30.20.5:8805","upf":"10.30.20.8:8805","fabric":"10.30.30.2:18805"}
manifest["writeTimestamp"]=time.strftime("%Y-%m-%dT%H:%M:%SZ",time.gmtime())
(OUT/"p2-happy-evidence.json").write_text(json.dumps(manifest,indent=2)+"\n")
print(json.dumps({"result":"PASS","create":manifest["establishment"]["spec"]["resultCode"],"release":manifest["deletion"]["spec"]["resultCode"],"messageKinds":manifest["messageKinds"],"fabricN4Ready":True},indent=2))
