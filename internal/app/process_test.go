package app

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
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
	return config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: contract.ContractVersion, Spec: config.Spec{Process: config.ProcessSpec{ProviderListen: "127.0.0.1:0", ControlListen: "127.0.0.1:1"}, World: config.WorldSpec{WorldRef: "w", WorldGeneration: "g1", SchedulerBindingRef: "sched1", SeedProfile: "first-slice-registered-ue-v1", SeedParameters: map[string]any{"supi": "imsi-001"}}, Bindings: config.BindingsSpec{Scheduler: config.SchedulerAdapterSpec{Adapter: "test", BindingRef: "sched1", ConnectionRef: "http://127.0.0.1:8788", EnvironmentRef: "env-1", ConsumerRef: "env-5gc-sim/test"}, Fabric: config.FabricAdapterSpec{Adapter: "test", ConnectionRef: "c3", EnvironmentRef: "env-1"}}, Contracts: config.ContractsSpec{APIProfile: contract.APIVersion, SchemaLockDigest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}}}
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
	return a
}
func TestProcessReadinessRequiresBothBindings(t *testing.T) {
	cat := binding.NewCatalog()
	binding.RegisterOwnerSkeletons(cat)
	s, _ := cat.Scheduler("c1-owner", "sched1", "c1")
	f, _ := cat.Fabric("c3-owner", "c3")
	a, err := New(cfg(), "sha256:0000000000000000000000000000000000000000000000000000000000000000", s, f, digests{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err == nil {
		t.Fatal("blocked owner adapters reported ready")
	}
	if a.Health().Spec.Ready {
		t.Fatal("health ready with blocked bindings")
	}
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

func managedDrainState(t *testing.T, op map[string]any) string {
	t.Helper()
	spec, ok := op["spec"].(map[string]any)
	if !ok {
		t.Fatalf("operation spec=%#v", op["spec"])
	}
	state, _ := spec["state"].(string)
	return state
}

func TestManagedDrainClosesAdmissionWithoutStoppingOwner(t *testing.T) {
	a := newReady(t)
	processRef := a.Identity().Spec.ProcessInstanceRef
	op, code := a.BeginManagedDrain("drain-1", processRef)
	if code != "" {
		t.Fatalf("begin drain code=%q", code)
	}
	if state := managedDrainState(t, op); state != "SUCCEEDED" {
		t.Fatalf("empty drain state=%q", state)
	}
	if a.ManagedReady() {
		t.Fatal("managed readiness remained true after drain")
	}
	if !a.Ready() {
		t.Fatal("generic drain changed owner readiness/phase")
	}
	_, _, pe := a.Execute(context.Background(), contract.OperationRequest{})
	if pe == nil || pe.Spec.Code != "SERVICE_DRAINING" {
		t.Fatalf("new operation was not rejected as draining: %#v", pe)
	}
	_, pe = a.Reset(context.Background(), contract.WorldResetRequest{})
	if pe == nil || pe.Spec.Code != "SERVICE_DRAINING" {
		t.Fatalf("reset was not rejected as draining: %#v", pe)
	}
	if phase, _ := a.Phase(); phase != PhaseReady {
		t.Fatalf("generic drain changed owner phase: %s", phase)
	}
}

func TestManagedDrainWaitsForReturnedDispatchedWorkUntilTerminal(t *testing.T) {
	a := newReady(t)
	journal := a.ops.Journal()
	journal.Start("backend-pending")
	journal.SetReturned("backend-pending", contract.OperationResult{
		Spec: contract.OperationResultSpec{
			BackendOperationRef:   "backend-pending",
			ResultCode:            "WAIT_EXPIRED",
			BackendEffectDispatch: "DISPATCHED",
		},
	})

	processRef := a.Identity().Spec.ProcessInstanceRef
	op, code := a.BeginManagedDrain("drain-pending", processRef)
	if code != "" {
		t.Fatal(code)
	}
	if state := managedDrainState(t, op); state != "RUNNING" {
		t.Fatalf("drain falsely quiescent with pending backend: %q", state)
	}
	if a.active.Load() != 0 {
		t.Fatalf("test requires no active Execute calls, got %d", a.active.Load())
	}

	journal.ObserveTerminal(smf.TerminalEvent{BackendOperationRef: "backend-pending"})
	op, ok := a.ManagedDrainOperation("drain-pending")
	if !ok {
		t.Fatal("drain operation disappeared")
	}
	if state := managedDrainState(t, op); state != "SUCCEEDED" {
		t.Fatalf("terminal backend did not release drain: %q", state)
	}
}

func TestManagedDrainFenceAndReplaySemantics(t *testing.T) {
	a := newReady(t)
	processRef := a.Identity().Spec.ProcessInstanceRef
	if _, code := a.BeginManagedDrain("stale", "old-process"); code != "PROCESS_INSTANCE_MISMATCH" {
		t.Fatalf("stale fence code=%q", code)
	}
	first, code := a.BeginManagedDrain("drain-replay", processRef)
	if code != "" {
		t.Fatal(code)
	}
	replay, code := a.BeginManagedDrain("drain-replay", processRef)
	if code != "" || managedDrainState(t, replay) != managedDrainState(t, first) {
		t.Fatalf("replay code=%q first=%v replay=%v", code, first, replay)
	}
	if _, code := a.BeginManagedDrain("drain-replay", "different-process"); code != "OPERATION_CONFLICT" {
		t.Fatalf("operation conflict code=%q", code)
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
	if !a.Ready() || !a.Health().Spec.Ready {
		t.Fatal("established dynamic scheduler not ready")
	}
	s.available = false
	if a.Ready() {
		t.Fatal("scheduler loss did not remove process readiness")
	}
	h := a.Health()
	if h.Spec.Ready || h.Spec.Phase != "BINDING" || h.Spec.ReasonCode != "BINDING_UNAVAILABLE" {
		t.Fatalf("bad degraded health %+v", h.Spec)
	}
	s.available = true
	h = a.Health()
	if !h.Spec.Ready || h.Spec.Phase != "READY" {
		t.Fatalf("readiness did not recover %+v", h.Spec)
	}
}
