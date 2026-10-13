package app

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
)

func TestStandaloneResetDeterministicallyRepinsLocalBindings(t *testing.T) {
	const worldRef = "world-standalone"
	cfg := config.Config{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessConfig", ContractVersion: contract.ContractVersion, Spec: config.Spec{
		Process: config.ProcessSpec{Listen: "127.0.0.1:0", Profile: config.ProcessProfileStandalone},
		World: config.WorldSpec{WorldRef: worldRef, WorldGeneration: "g1", SchedulerBindingRef: "standalone-local-scheduler:g1", SeedProfile: config.SeedProfileRegisteredActivePDUSessions, SeedParameters: map[string]any{
			"supis":         []any{"001010000000001", "001010000000002"},
			"networkPolicy": map[string]any{"dnn": "internet", "sst": 1, "sd": "000000", "pduSessionId": 10, "fiveQi": 9},
		}},
		Bindings: config.BindingsSpec{
			Scheduler: config.SchedulerAdapterSpec{Adapter: "standalone-local", BindingRef: "standalone-local-scheduler:g1", ConnectionRef: "inproc://standalone-local-scheduler", EnvironmentRef: "standalone-local-environment:" + worldRef, ConsumerRef: "env-5gc-sim/serve-standalone"},
			Fabric:    config.FabricAdapterSpec{Adapter: "standalone-local", ConnectionRef: "inproc://standalone-local-fabric", EnvironmentRef: "standalone-local-environment:" + worldRef},
		},
	}}
	scheduler := binding.NewStandaloneLocalScheduler(cfg.Spec.World.SchedulerBindingRef)
	fabric := binding.NewStandaloneLocalFabric()
	a, err := New(cfg, "sha256:0000000000000000000000000000000000000000000000000000000000000000", scheduler, fabric, digests{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.Establish(ctx); err != nil || !a.Ready() {
		t.Fatalf("initial establish err=%v ready=%v", err, a.Ready())
	}
	invalid := contract.WorldResetRequest{Spec: contract.WorldResetRequestSpec{ExpectedWorldRef: worldRef, ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: "wrong-ref", SeedProfile: cfg.Spec.World.SeedProfile, SeedParameters: cfg.Spec.World.SeedParameters}}
	if _, processErr := a.Reset(ctx, invalid); processErr == nil || a.Store().Handle().WorldGeneration != "g1" || !a.Ready() {
		t.Fatalf("invalid deterministic scheduler ref was not rejected before reset: err=%v handle=%+v ready=%v", processErr, a.Store().Handle(), a.Ready())
	}
	reset := contract.WorldResetRequest{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetRequest", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetRequestSpec{
		ExpectedWorldRef: worldRef, ExpectedWorldGeneration: "g1", NewWorldGeneration: "g2", NewSchedulerBindingRef: "standalone-local-scheduler:g2",
		SeedProfile: cfg.Spec.World.SeedProfile, SeedParameters: cfg.Spec.World.SeedParameters,
	}}
	result, processErr := a.Reset(ctx, reset)
	if processErr != nil {
		t.Fatal(processErr)
	}
	if result.Spec.World.Spec.WorldGeneration != "g2" || result.Spec.World.Spec.SchedulerBindingRef != "standalone-local-scheduler:g2" || result.Spec.World.Spec.WorldRevision != "0" {
		t.Fatalf("unexpected reset world: %+v", result.Spec.World.Spec)
	}
	if !a.Ready() || !scheduler.Ready() || !fabric.Ready() || !scheduler.ValidateBinding("standalone-local-scheduler:g2") {
		t.Fatalf("local bindings not restored after reset: health=%+v", a.Health())
	}
}
