#!/usr/bin/env bash
# One isolated real-OpenAMSM lifecycle attempt through the mandatory SCP:
# Create -> Namf N1N2 -> Update (real RAN F-TEID) -> independent active read ->
# Release -> PFCP Session Deletion (54/55) -> independent released read.
#
# The script only drives the environment and records raw evidence. It never
# patches OpenAMSM behaviour and never edits a session by hand.
#
# usage: run-lifecycle.sh <attempt-dir>
set -uo pipefail

ATTEMPT=${1:?attempt directory required}
ART=${ART:-$(cd "$(dirname "$0")" && pwd)}
ENVROOT=${ENVROOT:-/home/z00587616/env-openamsm}
VENV=${VENV:-/home/z00587616/d3-run/venv-h2}
TOKEN=${OPENAMSM_ORCH_TOKEN:-<lab-orch-token>}
BASELINE=${BASELINE:-/home/z00587616/d3-run/smf.yaml.original}
SMF=$ENVROOT/.runtime/config/openamsm/local/smf.yaml
LOGDIR=$ENVROOT/.runtime/state/log
NSMF_SCP=http://10.30.20.200:7777
SMF_STATE=http://10.30.20.4:9090/pdu-info
PEER=http://127.0.0.1:18092
AGENT=http://127.0.0.1:18091

mkdir -p "$ATTEMPT"
cd "$ATTEMPT" || exit 1
: > run.log

say() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" | tee -a run.log; }
fail() {
  say "FAIL: $*"
  [ -f tcpdump-pfcp.pid ] && sudo kill "$(cat tcpdump-pfcp.pid)" 2>/dev/null
  [ -f nw-agent.pid ] && kill $(cat nw-agent.pid) 2>/dev/null
  [ -f mock-amf.pid ] && kill "$(cat mock-amf.pid)" 2>/dev/null
  exit 1
}

h2get() { curl -sS --http2-prior-knowledge --max-time 10 "$1"; }
h2post() { curl -sS --http2-prior-knowledge --max-time 10 -X POST -H 'Content-Type: application/json' -d "${2:-{\}}" "$1"; }

say "=== 1. pre-state ==="
ss -lntp > pre-listeners.txt 2>&1
ps -eo pid,lstart,args | grep -E 'open5gs|nw-agent|mock-amf' | grep -v grep > pre-processes.txt
sha256sum "$BASELINE" "$SMF" > pre-config.sha256

say "=== 2. restore baseline config, stop helpers and the lab stack ==="
[ -f "$BASELINE" ] || fail "baseline smf.yaml missing: $BASELINE"
# Task-owned helpers must be gone before the stack restarts: a stale NW-Agent
# keeps an h2 connection to the previous SMF and would serve the Create. Kill
# by listening port only, never by a name that also appears in this script's
# own command line.
kill_port() {
  local port=$1
  local pid
  for pid in $(ss -lntp 2>/dev/null | grep -E ":$port " | sed -n 's/.*pid=\([0-9]*\).*/\1/p'); do
    kill "$pid" 2>/dev/null && say "killed stale listener on :$port pid=$pid"
  done
}
kill_port 18091
kill_port 18092
sudo pkill -x tcpdump 2>/dev/null || true
sleep 0.5
ss -lnt 2>/dev/null | grep -E ':18091|:18092' && fail "a helper listener survived cleanup"
cp "$BASELINE" "$SMF"
UPF_ASSOC_BEFORE=$(grep -c 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" 2>/dev/null || echo 0)
( cd "$ENVROOT" && sudo ./bin/env-openamsm stop ) 2>&1 | tee -a run.log
# The CLI stop only knows the PID files it wrote. A previous run can leave
# untracked NFs holding 10.30.20.7:8805; stop any of this environment's NFs.
sudo pkill -f "$ENVROOT/.runtime/install/bin/open5gs-" 2>/dev/null || true
sleep 1
ss -lun 2>/dev/null | grep -q ':8805 ' && fail "port 8805 is still bound after stop"

say "=== 3. configure Scheme C + MAS trace ==="
OPENAMSM_ORCH_TOKEN="$TOKEN" python3 "$ART/patch-smf-scheme-c.py" "$SMF" 2>&1 | tee -a run.log
python3 "$ART/patch-smf-trace-debug.py" "$SMF" "$ATTEMPT/mas-trace.jsonl" 2>&1 | tee -a run.log
grep -qF "      - $TOKEN" "$SMF" || fail "the orchestration token was not written into smf.yaml"
# The SMF's local release plan must come from the staged, patch-applied tree
# (0004 declares start_inputs.trigger); the upstream plans copy is unpatched.
STAGED_PLANS="$ENVROOT/build/openamsm-source/tools/nw-agent/plans"
[ -d "$STAGED_PLANS" ] || fail "staged patched plans missing: $STAGED_PLANS"
sed -i "s#^    plan_library_dir: .*#    plan_library_dir: $STAGED_PLANS#" "$SMF"
grep -qF "    plan_library_dir: $STAGED_PLANS" "$SMF" || fail "plan_library_dir was not overridden"
cp "$SMF" smf-config-used.yaml
diff -u "$BASELINE" smf-config-used.yaml > smf-config.diff || true
say "smf config digest: $(sha256sum smf-config-used.yaml)"

say "=== 4. capture N4 (PFCP) on lo (includes the startup association) ==="
sudo sh -c "tcpdump -i lo -U -w '$ATTEMPT/pfcp.pcap' 'udp port 8805' > '$ATTEMPT/tcpdump-pfcp.log' 2>&1 & echo \$! > '$ATTEMPT/tcpdump-pfcp.pid'"
sleep 1
[ -s tcpdump-pfcp.pid ] || fail "PFCP capture did not start"

say "=== 5. start the lab stack ==="
( cd "$ENVROOT" && sudo ./bin/env-openamsm start ) 2>&1 | tee -a run.log
for _ in $(seq 1 100); do
  ss -lnt 2>/dev/null | grep -q '10.30.20.4:9090' && ss -lnt 2>/dev/null | grep -q '10.30.20.200:7777' && break
  sleep 0.2
done
ss -lnt 2>/dev/null | grep -q '10.30.20.4:9090' || fail "SMF metrics listener did not come up"
ss -lnt 2>/dev/null | grep -q '10.30.20.200:7777' || fail "SCP listener did not come up"

# The SMF refuses a PDU session until the UPF has completed the PFCP
# association ("No UPFs are PFCP associated that are suited to RR"). A freshly
# started UPF associates a few seconds after its listeners appear, so wait for
# the real association instead of racing it.
UPF_ASSOC_NOW=$UPF_ASSOC_BEFORE
for _ in $(seq 1 300); do
  UPF_ASSOC_NOW=$(grep -c 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" 2>/dev/null || echo 0)
  [ "$UPF_ASSOC_NOW" -gt "$UPF_ASSOC_BEFORE" ] && break
  sleep 0.2
done
[ "$UPF_ASSOC_NOW" -gt "$UPF_ASSOC_BEFORE" ] || fail "UPF did not PFCP-associate with the SMF"
grep 'PFCP associated \[10.30.20.4\]' "$LOGDIR/upf.log" | tail -1 > n4-association.txt
say "N4 association: $(cat n4-association.txt)"
sleep 1
wc -c "$LOGDIR/smf.log" "$LOGDIR/upf.log" > log-offsets-before.txt
cat log-offsets-before.txt

say "=== 6. start NW-Agent Scheme C facade (UE-release forwarding patch on a run copy) ==="
rm -rf nw-agent-run
cp -a "$ENVROOT/upstream/openamsm/tools/nw-agent" nw-agent-run
patch -p3 -d nw-agent-run < "$ART/0005-nw-agent-ue-requested-release.patch" 2>&1 | tee -a run.log
grep -q "_is_ue_release_update" nw-agent-run/server.py || fail "Agent UE-release patch not applied"
( cd nw-agent-run && \
  OPENAMSM_PLAN_PROVIDER=agent_step \
  OPENAMSM_SMF_SBI_BASE=http://10.30.20.4:7777 \
  OPENAMSM_AMF_BASE="$PEER" \
  OPENAMSM_ORCH_TOKEN="$TOKEN" \
  OPENAMSM_QUERY_TOKEN="$TOKEN" \
  nohup "$VENV/bin/python" -u server.py --host 127.0.0.1 --port 18091 \
  > "$ATTEMPT/nw-agent.log" 2>&1 & echo $! > "$ATTEMPT/nw-agent.pid" )
for _ in $(seq 1 100); do
  timeout 1 bash -c "</dev/tcp/127.0.0.1/18091" 2>/dev/null && break
  sleep 0.1
done
timeout 1 bash -c "</dev/tcp/127.0.0.1/18091" 2>/dev/null || fail "NW-Agent did not listen on 18091"
pgrep -f 'server.py --host 127.0.0.1 --port 18091' > nw-agent.pid || fail "NW-Agent process not found"
say "nw-agent pid $(cat nw-agent.pid)"
head -5 nw-agent.log

say "=== 7. start Mock AMF scenario (create/update, then explicit barrier) ==="
cp "${MOCK_AMF_BIN:?MOCK_AMF_BIN must be the linux mock-amf binary}" ./mock-amf-linux
sha256sum mock-amf-linux >> run.log
./mock-amf-linux run --config "$ART/mock-amf.yaml" --json > result.json 2> mock-amf.log &
MOCKPID=$!
echo "$MOCKPID" > mock-amf.pid

BARRIER=0
for _ in $(seq 1 600); do
  if ! kill -0 "$MOCKPID" 2>/dev/null; then break; fi
  if h2get "$PEER/mock-amf/v1/sessions" 2>/dev/null | grep -q '"state":"UPDATE_ACKNOWLEDGED"'; then
    BARRIER=1
    break
  fi
  sleep 0.2
done
[ "$BARRIER" = "1" ] || fail "peer never reached UPDATE_ACKNOWLEDGED (see mock-amf.log)"

say "=== 8. independent state while the session is established and not released ==="
h2get "$PEER/mock-amf/v1/sessions" > peer-sessions-before-release.json
h2get "$PEER/mock-amf/v1/events" > peer-events-before-release.json
curl -sS --max-time 10 "$SMF_STATE?page_size=10" > smf-state-before-release.json
curl -sS --max-time 10 "http://10.30.20.7:9090/metrics" > upf-metrics-before-release.txt 2>/dev/null || true
sudo cp pfcp.pcap pfcp-before-release.pcap
tshark -r pfcp-before-release.pcap -Y pfcp -T fields \
  -e frame.number -e ip.src -e ip.dst -e pfcp.msg_type -e pfcp.seid \
  > pfcp-before-release-messages.tsv 2> pfcp-before-release-tshark.log || true
grep -q '"pdu_state":"active"' smf-state-before-release.json || fail "SMF did not report an active PDU session at the barrier"
say "pre-release SMF state: $(cat smf-state-before-release.json)"
say "pre-release PFCP messages: $(tr '\n' ' ' < pfcp-before-release-messages.tsv)"

say "=== 9. signal the barrier: the peer sends the real ReleaseSMContext ==="
h2post "$PEER/mock-amf/v1/continue" '{}' > continue-response.json
cat continue-response.json

WAITED=0
while kill -0 "$MOCKPID" 2>/dev/null; do
  WAITED=$((WAITED + 1))
  [ "$WAITED" -gt 900 ] && fail "mock-amf did not exit after the release"
  sleep 0.2
done
wait "$MOCKPID"
MOCKEXIT=$?
echo "mock_amf_exit=$MOCKEXIT" | tee -a run.log

say "=== 10. wait for the real release to complete and collect evidence ==="
# The Release HTTP answer only proves the plan was executed. Poll independent
# SMF state and the N4 capture so the artifact records what the real backend
# actually did afterwards, including an eventual-cleanup window.
: > smf-state-timeline.tsv
RELEASED=0
for i in $(seq 1 60); do
  TS=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  curl -sS --max-time 10 "$SMF_STATE?page_size=10" > smf-state-poll.json 2>/dev/null || true
  if grep -q 'imsi-999700000000001' smf-state-poll.json; then
    printf '%s\tpresent\t%s\n' "$TS" "$(grep -o '"pdu_state":"[a-z]*"' smf-state-poll.json)" >> smf-state-timeline.tsv
  else
    printf '%s\tabsent\t-\n' "$TS" >> smf-state-timeline.tsv
    RELEASED=1
    break
  fi
  sleep 1
done
cp smf-state-poll.json smf-state-after-release.json 2>/dev/null || true
say "SMF state after release polling: $(cat smf-state-after-release.json)"
[ "$RELEASED" = "1" ] && say "SMF reported the session absent" || say "SMF still lists the UE after the polling window"
curl -sS --max-time 10 "http://10.30.20.7:9090/metrics" > upf-metrics-after-release.txt 2>/dev/null || true
curl -sS --max-time 10 "http://10.30.20.4:9090/metrics" > smf-metrics-after-release.txt 2>/dev/null || true

# The PFCP Session Deletion may land just after the Release HTTP answer; wait
# for it in the capture before stopping tcpdump.
DELETION_SEEN=0
for _ in $(seq 1 100); do
  if tshark -r pfcp.pcap -Y 'pfcp.msg_type == 54' -c 1 >/dev/null 2>&1; then
    DELETION_SEEN=1
    break
  fi
  sleep 0.2
done
say "PFCP session deletion seen in capture: $DELETION_SEEN"
sudo kill "$(cat tcpdump-pfcp.pid)" 2>/dev/null || true
sleep 0.5
h2get "$PEER/mock-amf/v1/sessions" > peer-sessions-after-release.json 2>/dev/null || true
h2get "$PEER/mock-amf/v1/events" > peer-events-after-release.json 2>/dev/null || true

# Decode the full N4 capture and the real-NF windows.
tshark -r pfcp.pcap -Y pfcp -T fields \
  -e frame.number -e ip.src -e ip.dst -e pfcp.msg_type -e pfcp.seid \
  > pfcp-messages.tsv 2> pfcp-tshark-fields.log || true
tshark -r pfcp.pcap -V > pfcp-detail.txt 2>/dev/null || true

SMF_OFF=$(awk '$2 ~ /smf\.log$/ {print $1}' log-offsets-before.txt)
UPF_OFF=$(awk '$2 ~ /upf\.log$/ {print $1}' log-offsets-before.txt)
tail -c +$((SMF_OFF + 1)) "$LOGDIR/smf.log" > smf-window.log
tail -c +$((UPF_OFF + 1)) "$LOGDIR/upf.log" > upf-window.log
wc -l smf-window.log upf-window.log | tee -a run.log
sed -e 's/\x1b\[[0-9;]*m//g' smf-window.log | grep -E 'stepId":"r|Session Deletion|RELEASE_SM_CONTEXT|DELETE_SM_POLICY|DEREGISTER_UECM|ACK_AMF_RELEASE|\[Removed\]|\[Added\]' > smf-release-steps.txt || true
sed -e 's/\x1b\[[0-9;]*m//g' upf-window.log | grep -E '\[Added\]|\[Removed\]|F-SEID|gtp_connect' > upf-session-steps.txt || true

say "=== 11. restore baseline config and restart a clean stack ==="
kill "$(cat nw-agent.pid)" 2>/dev/null || true
cp "$BASELINE" "$SMF"
( cd "$ENVROOT" && sudo ./bin/env-openamsm stop ) 2>&1 | tee -a run.log
( cd "$ENVROOT" && sudo ./bin/env-openamsm start ) 2>&1 | tee -a run.log
sha256sum "$SMF" | tee -a run.log
say "=== done (mock_amf_exit=$MOCKEXIT) ==="
exit "$MOCKEXIT"
