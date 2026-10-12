package app

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/binding"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/fixture"
	"github.com/odango-chan/ca-5gc-sim/internal/scheduler"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

type digests struct{}

func (digests) DigestForPath(string) (string, bool) {
	return "sha256:0000000000000000000000000000000000000000000000000000000000000000", true
}

type readyScheduler struct {
	mu      sync.Mutex
	binding string
}

func (s *readyScheduler) BindingRef() string            { s.mu.Lock(); defer s.mu.Unlock(); return s.binding }
func (s *readyScheduler) ValidateBinding(v string) bool { return v == s.BindingRef() }
func (s *readyScheduler) Schedule(w scheduler.Work) error {
	if w.Run != nil {
		w.Run()
	}
	return nil
}
func (s *readyScheduler) Wait(_ string, terminal func() bool) (bool, error) { return terminal(), nil }
func (s *readyScheduler) Bind(_ context.Context, c binding.Context) error {
	s.mu.Lock()
	s.binding = c.SchedulerBindingRef
	s.mu.Unlock()
	return nil
}
func (s *readyScheduler) Unbind(context.Context) error { return nil }

type dynamicReadyScheduler struct {
	*readyScheduler
	available bool
}

func (s *dynamicReadyScheduler) Ready() bool { return s.available }

type readyFabric struct {
	mu    sync.Mutex
	r     *endpoint.Registry
	bound bool
}

func (f *readyFabric) Bind(_ context.Context, _ binding.Context, r *endpoint.Registry) error {
	f.mu.Lock()
	f.r = r
	f.bound = true
	f.mu.Unlock()
	return nil
}
func (f *readyFabric) Unbind(context.Context) error {
	f.mu.Lock()
	f.bound = false
	f.mu.Unlock()
	return nil
}
func (f *readyFabric) Send(ctx context.Context, c endpoint.MessageCandidate) error {
	f.mu.Lock()
	r := f.r
	b := f.bound
	f.mu.Unlock()
	if !b {
		return fmt.Errorf("not bound")
	}
	h, ok := r.Resolve(c.DestinationRef)
	if !ok {
		return fmt.Errorf("missing endpoint")
	}
	return h.Handle(ctx, c.Message)
}
func cfg() config.Config {
	return config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: config.ProcessConfigContractVersion, Spec: config.Spec{Process: config.ProcessSpec{Listen: "127.0.0.1:0"}, World: config.WorldSpec{WorldRef: "w", WorldGeneration: "g1", SchedulerBindingRef: "sched1", SeedProfile: "first-slice-registered-ue-v1", SeedParameters: map[string]any{"supi": "imsi-001"}}, Contracts: config.ContractsSpec{APIProfile: contract.APIVersion, SchemaLockDigest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}}}
}
func newReady(t *testing.T) *App {
	t.Helper()
	s := &readyScheduler{binding: "sched1"}
	f := &readyFabric{}
	a, err := New(cfg(), "sha256:0000000000000000000000000000000000000000000000000000000000000000", s, f, digests{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
	return a
}
func TestProcessOneWorldIdentityAndReadyHealth(t *testing.T) {
	a := newReady(t)
	id := a.Identity()
	h := a.Health()
	w := a.World()
	if !h.Spec.Ready || h.Spec.Phase != "READY" {
		t.Fatalf("bad health %+v", h.Spec)
	}
	if id.Spec.WorldRef != w.Spec.WorldRef || id.Spec.WorldGeneration != w.Spec.WorldGeneration {
		t.Fatal("identity/world lineage mismatch")
	}
	if len(id.Spec.SupportedContracts) < 5 {
		t.Fatal("supported contract advertisement incomplete")
	}
}

func TestRegisteredActivePDUSessionSeedCreatesOwnerFacts(t *testing.T) {
	seed, err := seedFrom(config.SeedProfileRegisteredActivePDUSessions, map[string]any{"supis": []any{"001019876543210", "001019876543211"}})
	if err != nil {
		t.Fatal(err)
	}
	state, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Registrations) != 2 || len(state.Sessions) != 2 {
		t.Fatalf("seeded state sizes registrations=%d sessions=%d", len(state.Registrations), len(state.Sessions))
	}
	for _, supi := range []string{"001019876543210", "001019876543211"} {
		if state.Registrations[supi].State != world.RegistrationRegistered || !state.Registrations[supi].ContextPresent {
			t.Fatalf("registration %s = %+v", supi, state.Registrations[supi])
		}
		session, ok := state.Sessions[world.SessionKey{SUPI: supi, PDUSessionID: 10}]
		if !ok || session.Lifecycle != world.SessionEstablished || session.DNN != "internet" || session.SNSSAI.SST != 1 || session.SNSSAI.SD != "000000" || session.UPConnectionState != world.UPConnectionActivated {
			t.Fatalf("session for %s = %+v, exists=%v", supi, session, ok)
		}
	}
}

// TestRegisteredActivePDUSessionSeedMaterializesDeclaredNetworkPolicy proves the
// optional declared policy (Environment-owned) is materialized into the prepared
// baseline: the owner session carries the declared dnn/sst/sd/pduSessionId and
// an installed flow with the declared 5QI, so the owner read reports
// qosSatisfied for a freshly prepared Environment.
func TestRegisteredActivePDUSessionSeedMaterializesDeclaredNetworkPolicy(t *testing.T) {
	seed, err := seedFrom(config.SeedProfileRegisteredActivePDUSessions, map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"networkPolicy": map[string]any{
			"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 7,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	state, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, supi := range []string{"001019876543210", "001019876543211"} {
		session, ok := state.Sessions[world.SessionKey{SUPI: supi, PDUSessionID: 10}]
		if !ok {
			t.Fatalf("session for %s missing", supi)
		}
		if session.DNN != "internet" || session.SNSSAI.SST != 1 || session.SNSSAI.SD != "000000" {
			t.Fatalf("session policy for %s = %+v", supi, session)
		}
		if session.RequiredFiveQI != 7 || len(session.QoSFlows) != 1 || session.QoSFlows[0].FiveQI != 7 {
			t.Fatalf("session QoS for %s = %+v", supi, session)
		}
		if !session.QoSSatisfied() {
			t.Fatalf("session QoS not satisfied for %s: %+v", supi, session)
		}
	}
}
func TestProcessResetChangesGenerationAndRevisionFence(t *testing.T) {
	a := newReady(t)
	res, pe := a.Reset(context.Background(), contract.WorldResetRequest{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetRequest", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetRequestSpec{ExpectedWorldRef: "w", ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: "sched2", SeedProfile: "first-slice-registered-ue-v1", SeedParameters: map[string]any{"supi": "imsi-001"}}})
	if pe != nil {
		t.Fatal(pe.Spec)
	}
	if res.Spec.PreviousWorldGeneration != "g1" || res.Spec.World.Spec.WorldGeneration != "g2" || res.Spec.World.Spec.WorldRevision != "0" || !res.Spec.Health.Spec.Ready {
		t.Fatalf("bad reset %+v", res.Spec)
	}
}

func TestProcessResetRemovesAndReseedsPduSessionActivity(t *testing.T) {
	a := newReady(t)
	profile := config.SeedProfileRegisteredActivePDUSessions
	params := map[string]any{
		"supis": []any{"001019876543210", "001019876543211"},
		"sessionActivities": []any{map[string]any{
			"supi": "001019876543210", "pduSessionId": 10, "active": true, "serviceClass": "video",
		}},
	}
	reset := func(from, to string, seed map[string]any) {
		t.Helper()
		_, processErr := a.Reset(context.Background(), contract.WorldResetRequest{Spec: contract.WorldResetRequestSpec{
			ExpectedWorldRef: "w", ExpectedWorldGeneration: from, NewWorldGeneration: to,
			NewSchedulerBindingRef: "sched-" + to, SeedProfile: profile, SeedParameters: seed,
		}})
		if processErr != nil {
			t.Fatalf("reset %s -> %s: %+v", from, to, processErr.Spec)
		}
	}
	reset("g1", "g2", params)
	key := world.SessionActivityKey{SUPI: "001019876543210", PDUSessionID: 10}
	if got := a.Store().Snapshot().State.SessionActivities[key]; !got.Active || got.ServiceClass != "video" {
		t.Fatalf("activity was not seeded on reset: %+v", got)
	}
	reset("g2", "g3", map[string]any{"supis": []any{"001019876543210", "001019876543211"}})
	if _, ok := a.Store().Snapshot().State.SessionActivities[key]; ok {
		t.Fatal("reset retained old session activity")
	}
	reset("g3", "g4", params)
	if got := a.Store().Snapshot().State.SessionActivities[key]; !got.Active || got.ServiceClass != "video" {
		t.Fatalf("configured activity was not restored by reseed: %+v", got)
	}
}

func TestProcessResetBusyFailsBeforeMutation(t *testing.T) {
	a := newReady(t)
	a.active.Add(1)
	defer a.active.Add(-1)
	_, pe := a.Reset(context.Background(), contract.WorldResetRequest{Spec: contract.WorldResetRequestSpec{ExpectedWorldRef: "w", ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: "sched2", SeedProfile: "first-slice-registered-ue-v1", SeedParameters: map[string]any{"supi": "imsi-001"}}})
	if pe == nil || pe.Spec.Code != "RESET_BUSY" {
		t.Fatalf("expected RESET_BUSY %#v", pe)
	}
	if a.World().Spec.WorldGeneration != "g1" {
		t.Fatal("busy reset mutated world")
	}
}
func TestProcessDrainRemovesReadiness(t *testing.T) {
	a := newReady(t)
	a.Drain(context.Background())
	h := a.Health()
	if h.Spec.Ready || h.Spec.Phase != "STOPPED" {
		t.Fatalf("bad drained health %+v", h.Spec)
	}
}

func TestProcessReadinessTracksRuntimeSchedulerAvailability(t *testing.T) {
	s := &dynamicReadyScheduler{readyScheduler: &readyScheduler{binding: "sched1"}, available: true}
	f := &readyFabric{}
	a, err := New(cfg(), "sha256:0000000000000000000000000000000000000000000000000000000000000000", s, f, digests{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
	if !a.Ready() || !a.Health().Spec.Ready {
		t.Fatal("established dynamic scheduler not ready")
	}
	s.available = false
	if a.Ready() {
		t.Fatal("scheduler loss did not remove process readiness")
	}
	h := a.Health()
	if h.Spec.Ready || h.Spec.Phase != "BINDING" || h.Spec.ReasonCode != "LOCAL_RUNTIME_NOT_READY" {
		t.Fatalf("bad degraded health %+v", h.Spec)
	}
	s.available = true
	h = a.Health()
	if !h.Spec.Ready || h.Spec.Phase != "READY" {
		t.Fatalf("readiness did not recover %+v", h.Spec)
	}
}
