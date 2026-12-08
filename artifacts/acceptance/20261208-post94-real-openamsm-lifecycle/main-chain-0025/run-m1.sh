#!/usr/bin/env bash
# Stage M1 post-env-5gc-sim#94 real OpenAMSM lifecycle attempt:
# Mock AMF (pinned fb8aa52, unified Codec) -> SCP -> NW-Agent Scheme C facade
# -> real SMF/UPF: Create -> QoS Modify -> Release, same SUPI/PSI/generation.
# Drives the environment and records raw evidence only.
set -uo pipefail

ENVROOT=${ENVROOT:-/tmp/env-openamsm-build}
RUNROOT=${RUNROOT:-/tmp/m1-20261208}
OUT=${OUT:-$RUNROOT/evidence/run-02}
MOCK=${MOCK:-$RUNROOT/mock-amf-linux}
SCEN=${SCEN:-$RUNROOT/m1-lifecycle.yaml}
TOKEN=${OPENAMSM_ORCH_TOKEN:-change-me}
VENV=${VENV:-/home/z00587616/d3-run/venv-h2}
ART=${ART:-/mnt/c/Users/z00587616/Documents/ConnectionAgent/_env-5gc-sim/artifacts/acceptance/20261120-mock-amf-release-lifecycle}
PEER=http://127.0.0.1:18092
AGENT=http://127.0.0.1:18091
SMF_STATE=http://10.30.20.4:9090/pdu-info
UPF_METRICS=http://10.30.20.7:9090/metrics
SMF=$ENVROOT/.runtime/config/openamsm/local/smf.yaml
LOGDIR=$ENVROOT/.runtime/state/log

mkdir -p "$OUT"
cd "$OUT" || exit 1
: > run.log
say() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" | tee -a run.log; }
fail() {
  say "FAIL: $*"
  [ -f tcpdump-pfcp.pid ] && sudo kill "$(cat tcpdump-pfcp.pid)" 2>/dev/null
  [ -f tcpdump-sbi.pid ] && sudo kill "$(cat tcpdump-sbi.pid)" 2>/dev/null
  [ -f nw-agent.pid ] && kill "$(cat nw-agent.pid)" 2>/dev/null
  [ -f mock-amf.pid ] && kill "$(cat mock-amf.pid)" 2>/dev/null
  [ -f baseline-smf.yaml ] && cp baseline-smf.yaml "$SMF" 2>/dev/null
  ( cd "$ENVROOT" && sudo ./bin/env-openamsm stop --profile local ) >> run.log 2>&1
  printf 'FAIL: %s\n' "$*" > run-outcome.txt
  exit 1
}
h2get() { curl -sS --http2-prior-knowledge --max-time 10 "$1"; }
h2post() { curl -sS --http2-prior-knowledge --max-time 10 -X POST -H 'Content-Type: application/json' -d "${2:-{\}}" "$1"; }

cp "$ART/patch-smf-scheme-c.py" "$ART/patch-smf-trace-debug.py" "$SCEN" "$MOCK" ./ 2>/dev/null
mkdir -p tools
mv patch-smf-scheme-c.py patch-smf-trace-debug.py m1-lifecycle.yaml mock-amf-linux tools/ 2>/dev/null
chmod +x tools/mock-amf-linux 2>/dev/null

say "=== 0. run identity ==="
date -u +%FT%TZ
sha256sum tools/mock-amf-linux > mock-amf.sha256
go version -m tools/mock-amf-linux > mock-amf.buildinfo.txt 2>&1 || true
cat mock-amf.buildinfo.txt | head -20 | tee -a run.log
sha256sum tools/m1-lifecycle.yaml > scenario.sha256
uname -a > host.txt; python3 --version >> host.txt 2>&1; go version >> host.txt 2>&1
$VENV/bin/python -c 'import h2;print("h2",h2.__version__)' >> host.txt 2>&1 || true
tee -a run.log < host.txt

say "=== 1. pinned OpenAMSM build identity ==="
cp "$ENVROOT/build/build-identity.json" build-identity.json 2>/dev/null || true
python3 - <<'PY' | tee build-summary.txt
import json,pathlib
p=pathlib.Path('build-identity.json')
d=json.loads(p.read_text()) if p.exists() else {}
src=d.get('source',{})
print('source.tree_sha256:',src.get('tree_sha256'))
print('build_patch_identity:',src.get('patch_identity'))
print('patches:',','.join(src.get('patches',[])))
print('host:',json.dumps(d.get('host',{}),sort_keys=True))
print('tools:',json.dumps(d.get('tools',{}),sort_keys=True))
PY
sha256sum "$ENVROOT"/.runtime/install/bin/open5gs-* > binary-sha256.txt
cp "$ENVROOT"/patches/openamsm/*.patch . 2>/dev/null
sha256sum *.patch > patches.sha256 2>/dev/null || true
cat build-summary.txt >> run.log

say "=== 2. pre-state ==="
ss -lntp > pre-listeners.txt 2>&1 || true
ps -eo pid,lstart,args | grep -E 'open5gs|nw-agent|mock-amf' | grep -v grep > pre-processes.txt
docker ps --format '{{.Names}} {{.Image}} {{.Status}}' > pre-docker.txt 2>&1 || true

say "=== 3. render local profile, snapshot baseline ==="
( cd "$ENVROOT" && ENV_OPENAMSM_QUERY_TOKEN="$TOKEN" ./bin/env-openamsm configure --profile local ) 2>&1 | tee -a run.log
cp "$SMF" baseline-smf.yaml || fail "rendered smf.yaml missing"

say "=== 4. Scheme C + MAS trace ==="
OPENAMSM_ORCH_TOKEN="$TOKEN" python3 tools/patch-smf-scheme-c.py "$SMF" 2>&1 | tee -a run.log
python3 tools/patch-smf-trace-debug.py "$SMF" "$OUT/mas-trace.jsonl" 2>&1 | tee -a run.log
grep -qF "      - $TOKEN" "$SMF" || fail "orchestration token not written"
grep -qF 'plan_provider: agent_step' "$SMF" || fail "plan_provider not agent_step"
cp "$SMF" smf-config-used.yaml
diff -u baseline-smf.yaml smf-config-used.yaml > smf-config.diff || true
sha256sum smf-config-used.yaml baseline-smf.yaml | tee -a run.log

say "=== 5. start the real OpenAMSM stack (local profile) ==="
( cd "$ENVROOT" && sudo ./bin/env-openamsm start --profile local ) 2>&1 | tee -a run.log
for _ in $(seq 1 150); do
  ss -lnt 2>/dev/null | grep -q '10.30.20.4:9090' && ss -lnt 2>/dev/null | grep -q '10.30.20.200:7777' && break
  sleep 0.2
done
ss -lnt 2>/dev/null | grep -q '10.30.20.4:9090' || fail "SMF metrics listener did not come up"
ss -lnt 2>/dev/null | grep -q '10.30.20.200:7777' || fail "SCP listener did not come up"
UPF_ASSOC_BEFORE=$(grep -c 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" 2>/dev/null || true)
UPF_ASSOC_BEFORE=${UPF_ASSOC_BEFORE:-0}
UPF_ASSOC_NOW=$UPF_ASSOC_BEFORE
for _ in $(seq 1 300); do
  UPF_ASSOC_NOW=$(grep -c 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" 2>/dev/null || true)
  UPF_ASSOC_NOW=${UPF_ASSOC_NOW:-0}
  [ "$UPF_ASSOC_NOW" -gt "$UPF_ASSOC_BEFORE" ] && break
  sleep 0.2
done
[ "${UPF_ASSOC_NOW:-0}" -gt "$UPF_ASSOC_BEFORE" ] || fail "UPF did not PFCP-associate with the SMF"
grep 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" | tail -1 > n4-association.txt
say "N4 association: $(cat n4-association.txt)"

say "=== 6. remove the real AMF: Mock AMF is the only AMF-side peer ==="
AMF_PID=$(python3 -c "import json;print(json.load(open('$ENVROOT/.runtime/state/run/amf.json'))['pid'])") || fail "cannot read the AMF runtime record"
say "real AMF pid=$AMF_PID"
sudo kill -TERM "$AMF_PID" 2>/dev/null
for _ in $(seq 1 100); do ps -p "$AMF_PID" >/dev/null 2>&1 || break; sleep 0.1; done
if ps -p "$AMF_PID" >/dev/null 2>&1; then sudo kill -KILL "$AMF_PID" 2>/dev/null; sleep 0.3; fi
if ps -p "$AMF_PID" >/dev/null 2>&1; then fail "real AMF pid $AMF_PID still running after TERM/KILL"; fi
ps -eo pid,args | grep '[o]pen5gs-' > nf-processes.txt
cat nf-processes.txt | tee -a run.log
grep -q '[o]pen5gs-amfd' nf-processes.txt && fail "real AMF still in the process table"
ss -lnt 2>/dev/null | grep -q '10.30.20.4:9090' || fail "SMF died while removing the AMF"
say "remaining NFs: $(awk '{print $NF}' nf-processes.txt | tr '\n' ' ')"
wc -c "$LOGDIR/smf.log" "$LOGDIR/upf.log" > log-offsets-before.txt
cat log-offsets-before.txt

say "=== 7. capture N4 (PFCP) and SBI HTTP/2 on lo ==="
sudo sh -c "tcpdump -i lo -U -w '$OUT/pfcp.pcap' 'udp port 8805' > '$OUT/tcpdump-pfcp.log' 2>&1 & echo \$! > '$OUT/tcpdump-pfcp.pid'"
sudo sh -c "tcpdump -i lo -U -w '$OUT/sbi.pcap' 'tcp port 7777 or tcp port 18091 or tcp port 18092' > '$OUT/tcpdump-sbi.log' 2>&1 & echo \$! > '$OUT/tcpdump-sbi.pid'"
sleep 1
[ -s tcpdump-pfcp.pid ] || fail "PFCP capture did not start"
[ -s tcpdump-sbi.pid ] || fail "SBI capture did not start"

say "=== 8. start NW-Agent Scheme C facade (patched staged source) ==="
( cd "$ENVROOT/build/openamsm-source/tools/nw-agent" && \
  OPENAMSM_PLAN_PROVIDER=agent_step \
  OPENAMSM_SMF_SBI_BASE=http://10.30.20.4:7777 \
  OPENAMSM_AMF_BASE="$PEER" \
  OPENAMSM_ORCH_TOKEN="$TOKEN" \
  OPENAMSM_QUERY_TOKEN="$TOKEN" \
  nohup "$VENV/bin/python" -u server.py --host 127.0.0.1 --port 18091 \
  > "$OUT/nw-agent.log" 2>&1 & echo $! > "$OUT/nw-agent.pid" )
for _ in $(seq 1 100); do
  timeout 1 bash -c "</dev/tcp/127.0.0.1/18091" 2>/dev/null && break
  sleep 0.1
done
timeout 1 bash -c "</dev/tcp/127.0.0.1/18091" 2>/dev/null || fail "NW-Agent did not listen on 18091"
pgrep -f 'server.py --host 127.0.0.1 --port 18091' > nw-agent.pid || fail "NW-Agent process not found"
sha256sum "$ENVROOT/build/openamsm-source/tools/nw-agent/server.py" \
          "$ENVROOT/build/openamsm-source/tools/nw-agent/orch_engine.py" > nw-agent-source.sha256
cat nw-agent-source.sha256 | tee -a run.log
say "nw-agent pid $(cat nw-agent.pid)"

say "=== 9. run the combined Mock AMF scenario ==="
./tools/mock-amf-linux run --config tools/m1-lifecycle.yaml --json > result.json 2> mock-amf.log &
MOCKPID=$!
echo "$MOCKPID" > mock-amf.pid
BARRIER=0
for _ in $(seq 1 1500); do
  if ! kill -0 "$MOCKPID" 2>/dev/null; then break; fi
  if h2get "$PEER/mock-amf/v1/events" 2>/dev/null | grep -q 'scenario.await_control'; then
    BARRIER=1
    break
  fi
  sleep 0.2
done
[ "$BARRIER" = "1" ] || { cp mock-amf.log mock-amf-at-fail.log 2>/dev/null; h2get "$PEER/mock-amf/v1/events" > peer-events-at-fail.json 2>/dev/null; fail "peer never reached the modify->release barrier"; }

say "=== 10. independent state at the barrier (session active, QoS modified) ==="
h2get "$PEER/mock-amf/v1/sessions" > peer-sessions-at-barrier.json
h2get "$PEER/mock-amf/v1/events" > peer-events-at-barrier.json
curl -sS --max-time 10 "$SMF_STATE?page_size=10" > smf-pdu-info-at-barrier.json
curl -sS --max-time 10 "$UPF_METRICS" > upf-metrics-at-barrier.txt 2>/dev/null || true
sudo cp pfcp.pcap pfcp-at-barrier.pcap
tshark -r pfcp-at-barrier.pcap -Y pfcp -T fields \
  -e frame.number -e ip.src -e ip.dst -e pfcp.msg_type -e pfcp.seid \
  > pfcp-at-barrier-messages.tsv 2> pfcp-at-barrier-tshark.log || true
say "barrier SMF state: $(cat smf-pdu-info-at-barrier.json)"
say "barrier PFCP: $(tr '\n' ' ' < pfcp-at-barrier-messages.tsv)"
say "barrier peer sessions: $(cat peer-sessions-at-barrier.json)"
grep -q 'imsi-999700000000001' smf-pdu-info-at-barrier.json || fail "SMF does not list the session at the barrier"
grep -q '"pdu_state":"active"' smf-pdu-info-at-barrier.json || fail "SMF session is not active at the barrier"
grep -qi 'gbr\|"qfi"' smf-pdu-info-at-barrier.json || say "WARN: no explicit QoS fields in /pdu-info at the barrier"

say "=== 11. release the barrier (peer sends UE-requested 5GSM release) ==="
h2post "$PEER/mock-amf/v1/continue" '{}' > continue-response.json
cat continue-response.json
WAITED=0
while kill -0 "$MOCKPID" 2>/dev/null; do
  WAITED=$((WAITED + 1))
  [ "$WAITED" -gt 1500 ] && fail "mock-amf did not exit after the release"
  sleep 0.2
done
wait "$MOCKPID"; MOCKEXIT=$?
echo "mock_amf_exit=$MOCKEXIT" | tee -a run.log
h2get "$PEER/mock-amf/v1/sessions" > peer-sessions-after-release.json 2>/dev/null || true
h2get "$PEER/mock-amf/v1/events" > peer-events-after-release.json 2>/dev/null || true

say "=== 12. independent state after release (SM context must be deleted) ==="
: > smf-pdu-info-timeline.tsv
RELEASED=0
for i in $(seq 1 60); do
  TS=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  curl -sS --max-time 10 "$SMF_STATE?page_size=10" > smf-pdu-info-poll.json 2>/dev/null || true
  if grep -q 'imsi-999700000000001' smf-pdu-info-poll.json; then
    printf '%s\tpresent\t%s\n' "$TS" "$(grep -o '"pdu_state":"[a-z]*"' smf-pdu-info-poll.json)" >> smf-pdu-info-timeline.tsv
  else
    printf '%s\tabsent\t-\n' "$TS" >> smf-pdu-info-timeline.tsv
    RELEASED=1
    break
  fi
  sleep 1
done
cp smf-pdu-info-poll.json smf-pdu-info-after-release.json 2>/dev/null || true
say "SMF state after release: $(cat smf-pdu-info-after-release.json)"
[ "$RELEASED" = "1" ] && say "SMF removed the SM context" || say "SMF still lists the UE after the polling window"
curl -sS --max-time 10 "$UPF_METRICS" > upf-metrics-after-release.txt 2>/dev/null || true
curl -sS --max-time 10 "http://10.30.20.4:9090/metrics" > smf-metrics-after-release.txt 2>/dev/null || true

say "=== 13. collect N4/SBI captures and log windows ==="
sleep 1
sudo kill "$(cat tcpdump-pfcp.pid)" 2>/dev/null || true
sudo kill "$(cat tcpdump-sbi.pid)" 2>/dev/null || true
sleep 0.5
tshark -r pfcp.pcap -Y pfcp -T fields \
  -e frame.number -e ip.src -e ip.dst -e pfcp.msg_type -e pfcp.seid \
  > pfcp-messages.tsv 2> pfcp-tshark-fields.log || true
tshark -r pfcp.pcap -V > pfcp-detail.txt 2>/dev/null || true
tshark -r sbi.pcap -Y http2 -T fields -e frame.number -e ip.src -e ip.dst -e tcp.srcport -e tcp.dstport \
  > sbi-frames.tsv 2> sbi-tshark.log || true
SMF_OFF=$(awk '$2 ~ /smf\.log$/ {print $1}' log-offsets-before.txt)
UPF_OFF=$(awk '$2 ~ /upf\.log$/ {print $1}' log-offsets-before.txt)
tail -c +$((SMF_OFF + 1)) "$LOGDIR/smf.log" > smf-window.log
tail -c +$((UPF_OFF + 1)) "$LOGDIR/upf.log" > upf-window.log
sed -e 's/\x1b\[[0-9;]*m//g' smf-window.log > smf-window.txt
sed -e 's/\x1b\[[0-9;]*m//g' upf-window.log > upf-window.txt
grep -E 'stepId|Session Deletion|RELEASE_SM_CONTEXT|MODIFY_UP_SESSION|CREATE_UP_SESSION|\[Removed\]|\[Added\]|pdu-info|State machine' smf-window.txt > smf-key-lines.txt || true
grep -E '\[Added\]|\[Removed\]|F-SEID|PFCP' upf-window.txt > upf-key-lines.txt || true
wc -l smf-window.txt upf-window.txt | tee -a run.log

say "=== 14. restore baseline config and stop the stack ==="
kill "$(cat nw-agent.pid)" 2>/dev/null || true
cp baseline-smf.yaml "$SMF"
( cd "$ENVROOT" && sudo ./bin/env-openamsm stop --profile local ) 2>&1 | tee -a run.log

say "=== done (mock_amf_exit=$MOCKEXIT released=$RELEASED) ==="
printf 'mock_amf_exit=%s\nreleased=%s\n' "$MOCKEXIT" "$RELEASED" > run-outcome.txt
exit 0
