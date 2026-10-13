#!/usr/bin/env python3
"""Launch fresh pinned owners, run #26 post-merge cases, retain process evidence."""
import hashlib, json, os, signal, subprocess, sys, time, urllib.error, urllib.request
from pathlib import Path

ART=Path(__file__).resolve().parent
ROOT=Path(__file__).resolve().parents[5]
SIM=ROOT/'.agent-tmp/closeout-postmerge/.agent-tmp/bin/env-5gc-sim-92e062b'
FABRIC=ROOT/'.agent-tmp/closeout-postmerge/.agent-tmp/bin/ca-service-fabric-dd9f494'
SIMCFG=ART/'process.json'; FABRICCFG=ART/'fabric.json'
PINS={'env-5gc-sim':'92e062bb500e5333f37053ff705d0c084ec6ae91','ca-service-fabric':'dd9f4940dc75005972caff5748517a24d63ee7a5'}

def sha(path):
    h=hashlib.sha256()
    with path.open('rb') as f:
        for block in iter(lambda:f.read(1024*1024),b''): h.update(block)
    return h.hexdigest()

def get(url):
    req=urllib.request.Request(url,headers={'Accept':'application/json'})
    try:
        with urllib.request.urlopen(req,timeout=5.0) as r: return r.status,json.loads(r.read())
    except urllib.error.HTTPError as e:
        try: return e.code,json.loads(e.read())
        except Exception: return e.code,{}
    except (urllib.error.URLError, TimeoutError, OSError) as e:
        return 0,{'error':str(e)}

logs={}
processes={}
steps=[]
error=None
readinessEvidence=[]
env=os.environ.copy(); env['NO_PROXY']='127.0.0.1,localhost'; env['no_proxy']=env['NO_PROXY']
env['TMPDIR']=str(ROOT/'.agent-tmp/tmp'); env['TMP']=env['TMPDIR']; env['TEMP']=env['TMPDIR']
try:
    for name,binary,config in [('fabric',FABRIC,FABRICCFG),('simulator',SIM,SIMCFG)]:
        log=(ART/f'{name}-process.log').open('w',encoding='utf-8')
        logs[name]=log
        processes[name]=subprocess.Popen([str(binary),'serve','--config',str(config)],stdout=log,stderr=subprocess.STDOUT,env=env)
    deadline=time.monotonic()+15
    while time.monotonic()<deadline:
        if any(p.poll() is not None for p in processes.values()):
            raise RuntimeError('fresh owner process exited during readiness')
        sim_status,sim_ready=get('http://127.0.0.1:18892/management/v1/readyz')
        fab_status,fab_ready=get('http://127.0.0.1:18890/readyz')
        n4=any(x.get('interface')=='N4' and x.get('status')=='READY' for x in fab_ready.get('spec',{}).get('adapters',[]))
        readinessEvidence.append({'simulatorHttpStatus':sim_status,'simulatorReady':sim_ready.get('spec',{}).get('ready'),'fabricHttpStatus':fab_status,'fabricN4Ready':n4,'fabricBody':fab_ready})
        if sim_status==200 and sim_ready.get('spec',{}).get('ready') is True and n4:
            break
        time.sleep(.05)
    else: raise RuntimeError('fresh owners did not reach required process/N4 readiness')
    checks=[('P2-08','run-p2-postmerge.py'),('P2-05','run-late-postmerge.py 12'),('P2-INVALID-WAIT','run-invalid-wait-postmerge.py')]
    for case,command in checks:
        result=subprocess.run([sys.executable,*command.split()],cwd=ART,env=env,text=True,stdout=subprocess.PIPE,stderr=subprocess.STDOUT)
        step={'caseId':case,'command':f'python3 {command}','exitCode':result.returncode,'output':result.stdout}
        steps.append(step)
        if result.returncode: raise RuntimeError(f'{case} failed; see steps.json')
except Exception as exc:
    error=f'{type(exc).__name__}: {exc}'
finally:
    for name,proc in processes.items():
        if proc.poll() is None: proc.send_signal(signal.SIGINT)
    exits={}
    for name,proc in processes.items():
        try: exits[name]=proc.wait(timeout=10)
        except subprocess.TimeoutExpired:
            proc.terminate(); exits[name]=proc.wait(timeout=5)
        logs[name].close()
    lifecycle={'processes':{name:{'pid':p.pid,'exitCode':exits.get(name),'command':[str(FABRIC if name=='fabric' else SIM),'serve','--config',str(FABRICCFG if name=='fabric' else SIMCFG)]} for name,p in processes.items()},'shutdownSignal':'SIGINT','allExitZero':bool(exits) and all(value==0 for value in exits.values())}
    (ART/'process-lifecycle.json').write_text(json.dumps(lifecycle,indent=2)+'\n')
    (ART/'steps.json').write_text(json.dumps(steps,indent=2)+'\n')
    (ART/'readiness-attempts.json').write_text(json.dumps(readinessEvidence,indent=2)+'\n')
    manifest={'caseId':'ENV-5GC-SIM-ISSUE26-POSTMERGE-REQUALIFICATION','issue':'odango-chan/env-5gc-sim#26','result':'PASS' if error is None and len(steps)==3 and all(s['exitCode']==0 for s in steps) and lifecycle['allExitZero'] else 'FAIL','acceptanceTier':'CROSS_REPO','sourceShas':PINS,'binarySha256':{'env-5gc-sim':sha(SIM),'ca-service-fabric':sha(FABRIC)},'configArtifacts':['process.json','fabric.json'],'ownerReadiness':'simulator READY; Fabric N4 adapter READY; Fabric global readiness remains scheduler-dependent','cases':[{'caseId':s['caseId'],'result':'PASS' if s['exitCode']==0 else 'FAIL','evidence':{'P2-08':'p2-postmerge-evidence.json','P2-05':'p2-late-response-postmerge-12.json','P2-INVALID-WAIT':'p2-invalid-wait-postmerge.json'}[s['caseId']]} for s in steps],'error':error,'readinessAttempts':'readiness-attempts.json','processLifecycle':'process-lifecycle.json','logs':['simulator-process.log','fabric-process.log'],'writeTimestampUtc':time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())}
    (ART/'run-manifest.json').write_text(json.dumps(manifest,indent=2)+'\n')
    print(json.dumps(manifest,indent=2))
    if manifest['result']!='PASS': raise SystemExit(1)
