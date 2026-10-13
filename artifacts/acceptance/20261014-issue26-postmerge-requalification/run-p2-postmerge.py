import json, time, urllib.error, urllib.request
from pathlib import Path
OUT=Path(__file__).resolve().parent
OWNER='http://127.0.0.1:18891'; CONTROL='http://127.0.0.1:18892'; FABRIC='http://127.0.0.1:18890'
WORLD='issue26-postmerge-20261014-001'; GENERATION='g1'; BINDING='simulator-local:g1'; SUPI='001010000000002'; SESSION=11

def request(base,path,body=None):
    raw=None if body is None else json.dumps(body).encode()
    req=urllib.request.Request(base+path,data=raw,headers={'Content-Type':'application/json'} if raw else {})
    try:
        with urllib.request.urlopen(req,timeout=12) as response:
            payload=response.read(); return response.status,json.loads(payload) if payload else None
    except urllib.error.HTTPError as err:
        payload=err.read(); return err.code,json.loads(payload) if payload else None

def fact(semantic, sid=SESSION):
    body={'apiVersion':'connectionagent.io/v1alpha1','kind':'FiveGCSimFactReadRequest','contractVersion':'v1','spec':{'worldRef':WORLD,'worldGeneration':GENERATION,'factSemantic':semantic,'subjectRef':{'kind':'PDU_SESSION','supi':SUPI,'pduSessionId':sid},'readMode':{'mode':'CURRENT'}}}
    status,value=request(OWNER,'/v1/facts/read',body); assert status==200,(status,value); return value

def operation(semantic):
    body={'apiVersion':'connectionagent.io/v1alpha1','kind':'FiveGCSimOperationRequest','contractVersion':'v1','spec':{'worldRef':WORLD,'worldGeneration':GENERATION,'operationSemantic':semantic,'subjectRef':{'kind':'PDU_SESSION','supi':SUPI,'pduSessionId':SESSION},'params':{'dnn':'internet','sNssai':{'sst':1,'sd':'000000'},'fiveQi':9},'responseWaitBudget':{'schedulerBindingRef':BINDING,'logicalDuration':'5s'}}}
    status,value=request(OWNER,'/v1/operations',body); assert status==200,(status,value); return value

manifest={'caseId':'P2-08','issue':'odango-chan/env-5gc-sim#26','tier':'CROSS_REPO','result':'PASS','sourceShas':{'env-5gc-sim':'92e062bb500e5333f37053ff705d0c084ec6ae91','ca-service-fabric':'dd9f4940dc75005972caff5748517a24d63ee7a5'},'world':WORLD,'endpoints':{'provider':OWNER,'control':CONTROL,'smf':'10.30.20.4:8805','semanticUPF':'10.30.20.7:8805','fabricN4':'10.30.30.1:18805','fabricOwnerAPI':FABRIC}}
for label,path in [('identity','/management/v1/identity'),('health','/management/v1/healthz'),('readiness','/management/v1/readyz')]:
    status,value=request(CONTROL,path); assert status==200,(path,status,value); manifest[label]=value
assert manifest['readiness']['spec']['ready'] is True
status,health=request(FABRIC,'/healthz'); assert status==200; manifest['fabricHealth']=health
status,ready=request(FABRIC,'/readyz'); manifest['fabricReadinessStatus']=status; manifest['fabricReadiness']=ready
assert any(x.get('interface')=='N4' and x.get('status')=='READY' for x in ready['spec']['adapters'])
activity=fact('PDU_SESSION_ACTIVITY',10); manifest['activityBefore']=activity
assert activity['spec']['resolution']=='FOUND' and activity['spec']['sourceFact']['spec']['value']=={'active':True,'serviceClass':'video'}
manifest['sessionBefore']=fact('PDU_SESSION'); assert manifest['sessionBefore']['spec']['resolution']=='KNOWN_ABSENT'
manifest['establishment']=operation('PDU_SESSION_CREATE'); assert manifest['establishment']['spec']['resultCode']=='COMPLETED'
manifest['resourceAfterCreate']=fact('PFCP_RESOURCE'); assert manifest['resourceAfterCreate']['spec']['resolution']=='FOUND'
manifest['activityAfterCreate']=fact('PDU_SESSION_ACTIVITY',10)
manifest['release']=operation('PDU_SESSION_RELEASE'); assert manifest['release']['spec']['resultCode']=='COMPLETED'
manifest['resourceAfterRelease']=fact('PFCP_RESOURCE'); assert manifest['resourceAfterRelease']['spec']['resolution']=='KNOWN_ABSENT'
manifest['activityAfterRelease']=fact('PDU_SESSION_ACTIVITY',10)
assert manifest['activityAfterRelease']['spec']['sourceFact']['spec']['value']==activity['spec']['sourceFact']['spec']['value']
query={'apiVersion':'connectionagent.io/v1alpha1','kind':'NetworkObservationQuery','contractVersion':'service-fabric.v1alpha1','spec':{'filter':{'acquisitionMode':'REAL_INLINE','interface':'N4','protocol':'PFCP'},'pageSize':100}}
status,observations=request(FABRIC,'/v1/observations/query',query); assert status==200,(status,observations)
manifest['fabricObservations']=observations; events=[x['spec'] for x in observations['spec']['records']]
expected={'PFCP_SESSION_ESTABLISHMENT_REQUEST':50,'PFCP_SESSION_ESTABLISHMENT_RESPONSE':51,'PFCP_SESSION_DELETION_REQUEST':54,'PFCP_SESSION_DELETION_RESPONSE':55}
for name,msg_type in expected.items():
    pair=[x for x in events if x['messageKind']==name]
    assert sorted(x['disposition'] for x in pair)==['FORWARDED','OBSERVED'],(name,pair)
    assert len({x['transactionRef'] for x in pair})==1
    seq=[next(r['ref'] for r in x['correlationRefs'] if r['type']=='sequenceNumber') for x in pair]
    assert len(set(seq))==1 and int(seq[0])>0
manifest['observedMessageKinds']=sorted(expected)
manifest['writtenAtUtc']=time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())
(OUT/'p2-postmerge-evidence.json').write_text(json.dumps(manifest,indent=2)+'\n')
print(json.dumps({'result':'PASS','create':manifest['establishment']['spec']['resultCode'],'release':manifest['release']['spec']['resultCode'],'fabricEventCount':len(events),'fabricReadinessHttpStatus':manifest['fabricReadinessStatus']},indent=2))
