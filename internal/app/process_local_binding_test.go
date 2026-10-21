package app

import (
	"context"
	"net"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type recordingProcessScheduler struct {
	*binding.ProcessScheduler
	contexts []binding.Context
}

func (s *recordingProcessScheduler) Bind(ctx context.Context, c binding.Context) error {
	s.contexts = append(s.contexts, c)
	return s.ProcessScheduler.Bind(ctx, c)
}

func (s *recordingProcessScheduler) Rebind(ctx context.Context, c binding.Context) error {
	s.contexts = append(s.contexts, c)
	return s.ProcessScheduler.Rebind(ctx, c)
}

type recordingProcessN4 struct {
	*binding.PFCPUdp
	contexts []binding.Context
}

func (f *recordingProcessN4) Bind(ctx context.Context, c binding.Context, registry *endpoint.Registry) error {
	f.contexts = append(f.contexts, c)
	return f.PFCPUdp.Bind(ctx, c, registry)
}

func freeUDPAddress(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	addr := conn.LocalAddr().String()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func processConfigForBindingTest(t *testing.T) config.Config {
	t.Helper()
	input := config.ProcessConfig{
		APIVersion:      contract.APIVersion,
		Kind:            "FiveGCSimProcessConfig",
		ContractVersion: config.ProcessConfigContractVersion,
		Spec: config.ProcessConfigSpec{
			Process: config.ProcessSpec{ProviderListen: "127.0.0.1:0", ControlListen: "127.0.0.1:1"},
			World:   config.ProcessWorld{WorldRef: "process-local-test", WorldGeneration: "g1", SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "imsi-001"}},
			N4:      config.N4Spec{SMF: config.N4SMFSpec{Local: freeUDPAddress(t), Peer: ""}, UPF: config.N4UPFSpec{Local: freeUDPAddress(t)}, ResponseTimeout: "1s"},
		},
	}
	input.Spec.N4.SMF.Peer = input.Spec.N4.UPF.Local
	cfg, err := config.MaterializeProcess(input, []byte("schema-lock"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestProcessV3EstablishResetRebindAndC6UseCanonicalContexts(t *testing.T) {
	cfg := processConfigForBindingTest(t)
	// ProcessConfig v3 normally materializes no generic adapter block. Poison a
	// legacy block in memory to prove the process-local path does not consume it.
	cfg.Spec.Bindings.Scheduler = config.SchedulerAdapterSpec{EnvironmentRef: "legacy-env", ConsumerRef: "legacy-consumer", ConnectionRef: "http://127.0.0.1:9"}
	cfg.Spec.Bindings.Fabric = config.FabricAdapterSpec{EnvironmentRef: "legacy-fabric", ConnectionRef: "http://127.0.0.1:10"}
	sched := &recordingProcessScheduler{ProcessScheduler: binding.NewProcessScheduler(cfg.Spec.World.SchedulerBindingRef)}
	n4Adapter, err := binding.NewPFCPUdp(cfg.Spec.N4.SMF.Local, cfg.Spec.N4.SMF.Peer, cfg.Spec.N4.UPF.Local, cfg.Spec.N4.ResponseTimeout)
	if err != nil {
		t.Fatal(err)
	}
	n4 := &recordingProcessN4{PFCPUdp: n4Adapter}
	a, err := New(cfg, "test-config", sched, n4, digests{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Drain(context.Background()) })
	ctx := context.Background()

	createAndRead := func(generation string) {
		t.Helper()
		subject := contract.SubjectRef{Kind: "PDU_SESSION", SUPI: "imsi-001", PDUSessionID: 10}
		request := contract.NewOperationRequest("process-local-test", generation, "PDU_SESSION_CREATE", subject, contract.SchedulerWaitBudget{SchedulerBindingRef: config.ProcessSchedulerBindingRef(generation), LogicalDuration: "5s"})
		request.Spec.Params = &contract.OperationParams{DNN: "internet", SNSSAI: &contract.SNSSAI{SST: 1, SD: "000000"}}
		result, acceptanceErr, processErr := a.Execute(ctx, request)
		if acceptanceErr != nil || processErr != nil || result.Spec.ResultCode != "COMPLETED" {
			t.Fatalf("C6 create failed: result=%+v acceptance=%+v process=%+v", result.Spec, acceptanceErr, processErr)
		}
		read := contract.NewFactReadRequest("process-local-test", generation, "PDU_SESSION", subject)
		fact, readErr := a.Read(ctx, read)
		if readErr != nil || fact.Spec.Resolution != "FOUND" {
			t.Fatalf("PDU_SESSION fact unavailable: fact=%+v error=%+v", fact.Spec, readErr)
		}
	}

	if err := a.Establish(ctx); err != nil {
		t.Fatal(err)
	}
	if !a.Health().Spec.Ready || !n4.Ready() || !sched.Ready() {
		t.Fatal("process v3 is not ready after establish")
	}
	registration, readErr := a.Read(ctx, contract.NewFactReadRequest("process-local-test", "g1", "UE_REGISTRATION_CONTEXT", contract.SubjectRef{Kind: "UE", SUPI: "imsi-001"}))
	if readErr != nil || registration.Spec.Resolution != "FOUND" {
		t.Fatalf("registration fact unavailable: fact=%+v error=%+v", registration.Spec, readErr)
	}
	createAndRead("g1")

	reset, processErr := a.Reset(ctx, contract.WorldResetRequest{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetRequest", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetRequestSpec{ExpectedWorldRef: "process-local-test", ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: config.ProcessSchedulerBindingRef("g2"), SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "imsi-001"}}})
	if processErr != nil {
		t.Fatal(processErr.Spec)
	}
	if !reset.Spec.Health.Spec.Ready || !sched.Ready() || !n4.Ready() {
		t.Fatalf("process v3 is not ready after reset: health=%+v", reset.Spec.Health.Spec)
	}
	createAndRead("g2")

	if len(sched.contexts) != 3 || len(n4.contexts) != 2 {
		t.Fatalf("expected establish and reset contexts, scheduler=%d n4=%d", len(sched.contexts), len(n4.contexts))
	}
	for i, generation := range []string{"g1", "g2"} {
		wantRef := config.ProcessSchedulerBindingRef(generation)
		contexts := map[string]binding.Context{"n4": n4.contexts[i]}
		if i == 0 {
			contexts["scheduler"] = sched.contexts[0]
		} else {
			// Reset first tries Bind; the process scheduler requires its explicit
			// Rebind method to rotate the generation, using the same context.
			contexts["scheduler-bind"] = sched.contexts[1]
			contexts["scheduler-rebind"] = sched.contexts[2]
		}
		for label, c := range contexts {
			if c.WorldRef != "process-local-test" || c.WorldGeneration != generation || c.SchedulerBindingRef != wantRef {
				t.Errorf("%s context %d has wrong world identity: %+v", label, i, c)
			}
			if c.EnvironmentRef != "" || c.EnvironmentGeneration != "" || c.ConnectionRef != "" || c.ConsumerRef != "" || c.CallbackEndpoint != "" {
				t.Errorf("%s context %d contains legacy external binding fields: %+v", label, i, c)
			}
		}
	}
}

func TestProcessLocalContextsAreGenerationScoped(t *testing.T) {
	for _, generation := range []string{"g1", "g2"} {
		h := world.Handle{WorldRef: "w", WorldGeneration: generation, SchedulerBindingRef: config.ProcessSchedulerBindingRef(generation)}
		sched, n4 := binding.ProcessLocalContexts(h)
		for label, c := range map[string]binding.Context{"scheduler": sched, "n4": n4} {
			if c.WorldRef != h.WorldRef || c.WorldGeneration != h.WorldGeneration || c.SchedulerBindingRef != h.SchedulerBindingRef {
				t.Errorf("%s context = %+v, want generation-scoped identity %+v", label, c, h)
			}
			if c.ConnectionRef != "" || c.EnvironmentRef != "" || c.ConsumerRef != "" {
				t.Errorf("%s context includes external adapter fields: %+v", label, c)
			}
		}
	}
}
