package mockamf

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// twoUEScenario is baseScenario plus a second independent UE/session.
func twoUEScenario() Scenario {
	sc := baseScenario()
	sc.Name = "parallel-two-ue"
	sc.UEs = append(sc.UEs, UEScenario{
		SUPI: testSUPI2, PDUSessionID: 1, DNN: "internet",
		SNSSAI: SNSSAI{SST: 1, SD: "000001"},
		NAS:    NASInput{PTI: 1, PDUSessionType: "IPV4", SSCMode: 1},
		RAN:    RANInput{N3Address: "10.10.0.9", N3Teid: 1002, QosFlowIDs: []uint8{1}},
	})
	return sc
}

func parallelCreateSteps() []Step {
	return []Step{{
		Action: ParallelAction,
		Steps: []Step{
			{Action: "create", UE: 0},
			{Action: "create", UE: 1},
		},
	}}
}

// createArrivalBarrier blocks the first two CreateSMContext requests until both
// have arrived. A sequential runner would never release the first request.
type createArrivalBarrier struct {
	next http.Handler

	mu      sync.Mutex
	arrived int
	both    chan struct{}
}

func newCreateArrivalBarrier(next http.Handler) *createArrivalBarrier {
	return &createArrivalBarrier{next: next, both: make(chan struct{})}
}

func (b *createArrivalBarrier) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/nsmf-pdusession/v1/sm-contexts" {
		b.mu.Lock()
		b.arrived++
		n := b.arrived
		b.mu.Unlock()
		if n == 2 {
			close(b.both)
		}
		select {
		case <-b.both:
		case <-time.After(3 * time.Second):
			http.Error(w, "the sibling Create did not overlap", http.StatusGatewayTimeout)
			return
		case <-r.Context().Done():
			return
		}
	}
	b.next.ServeHTTP(w, r)
}

// TestParallelCreatesForTwoUEsComplete proves two Create substeps for two
// different UEs run as a parallel group and both reach their bound session.
func TestParallelCreatesForTwoUEsComplete(t *testing.T) {
	smf := newFakeSMF(t)
	smfURL, closeSMF := startH2CServer(t, smf.handler())
	defer closeSMF()

	sc := twoUEScenario()
	sc.Steps = append(parallelCreateSteps(),
		Step{Action: "await-n1n2", UE: 0},
		Step{Action: "await-n1n2", UE: 1},
	)
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := peer.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("RunScenario: %v\nresult=%+v", err, res)
	}
	if res.Status != "PASS" {
		t.Fatalf("status = %s, result=%+v", res.Status, res)
	}
	if creates, _, _ := smf.snapshot(); creates != 2 {
		t.Fatalf("creates = %d, want 2", creates)
	}
	for _, ue := range sc.UEs {
		sess, ok := peer.Session(ue.SUPI, ue.PDUSessionID)
		if !ok {
			t.Fatalf("session %s not bound", sessionKey(ue.SUPI, ue.PDUSessionID))
		}
		if sess.State != stateN1N2Received {
			t.Fatalf("session %s state = %s, want %s", sess.Key, sess.State, stateN1N2Received)
		}
	}

	if len(res.Steps) != 3 || len(res.Steps[0].SubSteps) != 2 {
		t.Fatalf("step/sub-step shape = %+v", res.Steps)
	}
	for i, sub := range res.Steps[0].SubSteps {
		if sub.Index != i || sub.Action != "create" || sub.UE != i || sub.Status != "PASS" {
			t.Fatalf("subSteps[%d] = %+v, want declared index/action/ue order and PASS", i, sub)
		}
	}
}

// TestParallelSubStepsActuallyOverlap fails with a sequential runner: the fake
// SMF only answers the first Create after the second one has arrived.
func TestParallelSubStepsActuallyOverlap(t *testing.T) {
	smf := newFakeSMF(t)
	barrier := newCreateArrivalBarrier(smf.handler())
	smfURL, closeSMF := startH2CServer(t, barrier)
	defer closeSMF()

	sc := twoUEScenario()
	sc.Steps = []Step{{
		Action:  ParallelAction,
		Timeout: Duration(6 * time.Second),
		Steps: []Step{
			{Action: "create", UE: 0, Timeout: Duration(5 * time.Second)},
			{Action: "create", UE: 1, Timeout: Duration(5 * time.Second)},
		},
	}}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := peer.RunScenario(ctx, sc)
	if err != nil {
		t.Fatalf("two Create sub-steps did not overlap: %v\nresult=%+v", err, res)
	}
	if res.Status != "PASS" || len(res.Steps) != 1 || len(res.Steps[0].SubSteps) != 2 {
		t.Fatalf("result = %+v", res)
	}
	barrier.mu.Lock()
	arrived := barrier.arrived
	barrier.mu.Unlock()
	if arrived != 2 {
		t.Fatalf("Create requests that overlapped = %d, want 2", arrived)
	}
}

// createFailureAndBlock answers one Create with 500 after both requests have
// arrived, and holds the sibling's Create until the parallel group cancels its
// request context. It proves a failing sub-step does not strand the other.
type createFailureAndBlock struct {
	next http.Handler

	mu        sync.Mutex
	arrived   int
	both      chan struct{}
	cancelled chan struct{}
	cancelOne sync.Once
}

func newCreateFailureAndBlock(next http.Handler) *createFailureAndBlock {
	return &createFailureAndBlock{
		next: next, both: make(chan struct{}), cancelled: make(chan struct{}),
	}
}

func (b *createFailureAndBlock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/nsmf-pdusession/v1/sm-contexts" {
		b.next.ServeHTTP(w, r)
		return
	}
	b.mu.Lock()
	b.arrived++
	n := b.arrived
	b.mu.Unlock()
	if n == 2 {
		close(b.both)
	}
	select {
	case <-b.both:
	case <-time.After(3 * time.Second):
		http.Error(w, "the sibling Create did not overlap", http.StatusGatewayTimeout)
		return
	case <-r.Context().Done():
		return
	}
	if n == 1 {
		http.Error(w, "deliberate Create failure", http.StatusInternalServerError)
		return
	}
	// The group must cancel this in-flight Create once the sibling fails.
	<-r.Context().Done()
	b.cancelOne.Do(func() { close(b.cancelled) })
}

// TestParallelFailingSubStepFailsGroupAndStopsSibling proves a failing sub-step
// makes the group FAIL while the sibling is cancelled and joined rather than
// left running.
func TestParallelFailingSubStepFailsGroupAndStopsSibling(t *testing.T) {
	smf := newFakeSMF(t)
	failing := newCreateFailureAndBlock(smf.handler())
	smfURL, closeSMF := startH2CServer(t, failing)
	defer closeSMF()

	sc := twoUEScenario()
	sc.Steps = []Step{{
		Action:  ParallelAction,
		Timeout: Duration(6 * time.Second),
		Steps: []Step{
			{Action: "create", UE: 0, Timeout: Duration(5 * time.Second)},
			{Action: "create", UE: 1, Timeout: Duration(5 * time.Second)},
		},
	}}
	cfg := Config{
		Listen: "127.0.0.1:0", AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: smfURL,
		Routing: RoutingLocationFollow, Scenario: &sc,
	}
	peer, peerURL, closePeer := startPeerForTest(t, cfg)
	defer closePeer()
	smf.peerURL = peerURL
	smf.selfURL = smfURL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	res, err := peer.RunScenario(ctx, sc)
	if err == nil {
		t.Fatalf("parallel group with a failing sub-step returned nil error: %+v", res)
	}
	if res == nil || res.Status != "FAIL" || len(res.Steps) != 1 {
		t.Fatalf("result = %+v", res)
	}
	group := res.Steps[0]
	if group.Status != "FAIL" || len(group.SubSteps) != 2 {
		t.Fatalf("parallel step = %+v", group)
	}
	for i, sub := range group.SubSteps {
		if sub.Index != i || sub.Action != "create" || sub.UE != i || sub.Status != "FAIL" {
			t.Fatalf("subSteps[%d] = %+v, want declared order and FAIL", i, sub)
		}
	}
	if !strings.Contains(err.Error(), "parallel sub-step") {
		t.Fatalf("error = %v, want a parallel sub-step context", err)
	}

	select {
	case <-failing.cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the sibling Create was not cancelled; a sub-step goroutine is still running")
	}
	// Fail-fast cancellation must beat the 5s sub-step timeouts.
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("parallel group took %s to fail; fail-fast cancellation did not apply", elapsed)
	}
}

func TestParallelValidation(t *testing.T) {
	tests := []struct {
		name    string
		step    Step
		wantErr string
	}{
		{
			name:    "empty parallel",
			step:    Step{Action: ParallelAction},
			wantErr: "requires at least one sub-step",
		},
		{
			name: "nested parallel",
			step: Step{Action: ParallelAction, Steps: []Step{{
				Action: ParallelAction, Steps: []Step{{Action: "create", UE: 0}},
			}}},
			wantErr: "nested parallel groups are not supported",
		},
		{
			name: "sub-step UE out of range",
			step: Step{Action: ParallelAction, Steps: []Step{
				{Action: "create", UE: 0},
				{Action: "create", UE: 3},
			}},
			wantErr: "steps[0].steps[1].ue 3 outside 0..1",
		},
		{
			name: "sub-step action unsupported",
			step: Step{Action: ParallelAction, Steps: []Step{
				{Action: "frobnicate", UE: 0},
			}},
			wantErr: "is not supported",
		},
		{
			name:    "steps on a normal action",
			step:    Step{Action: "create", UE: 0, Steps: []Step{{Action: "create", UE: 1}}},
			wantErr: "only allowed with action \"parallel\"",
		},
		{
			name: "valid two-UE group",
			step: Step{Action: ParallelAction, Steps: []Step{
				{Action: "create", UE: 0},
				{Action: "create", UE: 1},
			}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sc := twoUEScenario()
			sc.Steps = []Step{tc.step}
			err := sc.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validate = %v, want acceptance", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("validate = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestParallelYAMLSyntax(t *testing.T) {
	raw := `version: mock-amf/v1alpha1
name: parallel-two-ue
runId: run-parallel-1
ues:
  - supi: imsi-999700000000001
    pduSessionId: 1
    dnn: internet
    sNssai: {sst: 1, sd: "000001"}
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.8, n3Teid: 1001, qosFlowIds: [1]}
  - supi: imsi-999700000000002
    pduSessionId: 1
    dnn: internet
    sNssai: {sst: 1, sd: "000001"}
    nas: {pti: 1, pduSessionType: IPV4, sscMode: 1}
    ran: {n3Address: 10.10.0.9, n3Teid: 1002, qosFlowIds: [1]}
steps:
  - action: parallel
    timeout: 5s
    steps:
      - action: create
        ue: 0
      - action: create
        ue: 1
`
	var sc Scenario
	if err := yaml.Unmarshal([]byte(raw), &sc); err != nil {
		t.Fatalf("yaml: %v", err)
	}
	if err := sc.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(sc.Steps) != 1 || sc.Steps[0].Action != ParallelAction || len(sc.Steps[0].Steps) != 2 {
		t.Fatalf("parsed steps = %+v", sc.Steps)
	}
	if sc.Steps[0].Timeout != Duration(5*time.Second) {
		t.Fatalf("parallel timeout = %s", sc.Steps[0].Timeout.Value())
	}
}
