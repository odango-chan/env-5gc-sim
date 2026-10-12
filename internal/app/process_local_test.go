package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/binding"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
)

type processTransportFake struct{ ready bool }

func (f *processTransportFake) Bind(ctx context.Context, _ binding.Context, _ *endpoint.Registry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.ready = true
	return nil
}
func (f *processTransportFake) Unbind(context.Context) error { f.ready = false; return nil }
func (f *processTransportFake) Ready() bool                  { return f.ready }
func (f *processTransportFake) Send(context.Context, endpoint.MessageCandidate) error {
	return errors.New("test transport has no peer")
}

func TestProcessResetRepinsProcessOwnedSchedulerAndN4Transport(t *testing.T) {
	const worldRef = "world-local"
	cfg := config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: config.ProcessConfigContractVersion, Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:8080"},
		World: config.WorldSpec{WorldRef: worldRef, WorldGeneration: "g1", SchedulerBindingRef: config.ProcessSchedulerBindingRef("g1"), SeedProfile: config.SeedProfileRegisteredActivePDUSessions, SeedParameters: map[string]any{
			"supis": []any{"001010000000001", "001010000000002"},
		}},
		N4: config.N4Spec{SMF: config.N4SMFSpec{Local: "127.0.0.1:28805", Peer: "127.0.0.1:38805"}, UPF: config.N4UPFSpec{Local: "127.0.0.1:38805"}, ResponseTimeout: "5s"},
	}}
	scheduler := binding.NewProcessScheduler(cfg.Spec.World.SchedulerBindingRef)
	transport := &processTransportFake{}
	a, err := New(cfg, "sha256:0000000000000000000000000000000000000000000000000000000000000000", scheduler, transport, digests{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.Establish(ctx); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
	if !a.Ready() {
		t.Fatal("local process not ready after all resources were marked ready")
	}
	invalid := contract.WorldResetRequest{Spec: contract.WorldResetRequestSpec{ExpectedWorldRef: worldRef, ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: "wrong-ref", SeedProfile: cfg.Spec.World.SeedProfile, SeedParameters: cfg.Spec.World.SeedParameters}}
	if _, processErr := a.Reset(ctx, invalid); processErr == nil || a.Store().Handle().WorldGeneration != "g1" || !a.Ready() {
		t.Fatalf("invalid process scheduler ref mutated state: err=%v handle=%+v ready=%v", processErr, a.Store().Handle(), a.Ready())
	}
	reset := contract.WorldResetRequest{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetRequest", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetRequestSpec{
		ExpectedWorldRef: worldRef, ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: config.ProcessSchedulerBindingRef("g2"),
		SeedProfile: cfg.Spec.World.SeedProfile, SeedParameters: cfg.Spec.World.SeedParameters,
	}}
	result, processErr := a.Reset(ctx, reset)
	if processErr != nil {
		t.Fatal(processErr)
	}
	if result.Spec.World.Spec.WorldGeneration != "g2" || result.Spec.World.Spec.SchedulerBindingRef != "simulator-local:g2" || result.Spec.World.Spec.WorldRevision != "0" {
		t.Fatalf("unexpected reset world: %+v", result.Spec.World.Spec)
	}
	if !a.Ready() || !scheduler.Ready() || !transport.Ready() || !scheduler.ValidateBinding("simulator-local:g2") {
		t.Fatalf("local resources not ready after reset: health=%+v", a.Health())
	}
}

func TestProcessIdentityAndHealthExposeOnlyCanonicalLocalProfile(t *testing.T) {
	cfg := config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: config.ProcessConfigContractVersion, Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:8080"},
		World:   config.WorldSpec{WorldRef: "local-world", WorldGeneration: "g1", SchedulerBindingRef: config.ProcessSchedulerBindingRef("g1"), SeedProfile: config.SeedProfileFirstSliceRegisteredUE, SeedParameters: map[string]any{"supi": "001010000000001"}},
	}}
	a, err := New(cfg, "sha256:0000000000000000000000000000000000000000000000000000000000000000", binding.NewProcessScheduler(config.ProcessSchedulerBindingRef("g1")), &processTransportFake{}, digests{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Establish(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.MarkOwnerHTTPReady()
	identity, err := json.Marshal(a.Identity())
	if err != nil {
		t.Fatal(err)
	}
	health, err := json.Marshal(a.Health())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(identity), `"processProfile":"local-topology-v1"`) || !strings.Contains(string(health), `"readiness"`) {
		t.Fatalf("canonical local identity/readiness missing: identity=%s health=%s", identity, health)
	}
	for _, retired := range []string{"standalone-deterministic-simulator", "integrated-reference-simulation", `"bindings"`, `"fabric"`} {
		if strings.Contains(string(identity), retired) || strings.Contains(string(health), retired) {
			t.Fatalf("retired profile/binding leaked into public identity or health: %q", retired)
		}
	}
}
