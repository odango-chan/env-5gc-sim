package binding

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

func standaloneSchedulerContext(generation, ref string) Context {
	return Context{WorldRef: "world-1", WorldGeneration: generation, EnvironmentRef: "standalone-local-environment:world-1", EnvironmentGeneration: generation, SchedulerBindingRef: ref, ConnectionRef: standaloneSchedulerConnection, ConsumerRef: standaloneSchedulerConsumer}
}

func TestStandaloneLocalSchedulerRequiresBindAndExplicitRebind(t *testing.T) {
	s := NewStandaloneLocalScheduler("standalone-local-scheduler:g1")
	if s.Ready() || s.ValidateBinding(s.BindingRef()) {
		t.Fatal("new scheduler reported ready before Bind")
	}
	if err := s.Schedule(scheduler.Work{DelayToken: "0"}); err == nil {
		t.Fatal("unbound scheduler accepted work")
	}
	if err := s.Bind(context.Background(), standaloneSchedulerContext("g1", s.BindingRef())); err != nil {
		t.Fatal(err)
	}
	if !s.Ready() || !s.ValidateBinding(s.BindingRef()) {
		t.Fatal("scheduler did not become ready after Bind")
	}
	if err := s.Unbind(context.Background()); err != nil {
		t.Fatal(err)
	}
	newRef := "standalone-local-scheduler:g2"
	if err := s.Bind(context.Background(), standaloneSchedulerContext("g2", newRef)); err == nil {
		t.Fatal("Bind silently repinned a new generation")
	}
	if err := s.Rebind(context.Background(), standaloneSchedulerContext("g2", newRef)); err != nil {
		t.Fatal(err)
	}
	if !s.Ready() || s.BindingRef() != newRef || s.ValidateBinding("standalone-local-scheduler:g1") {
		t.Fatal("explicit Rebind did not rotate scheduler identity")
	}
}

func TestStandaloneLocalSchedulerRejectsBadContext(t *testing.T) {
	s := NewStandaloneLocalScheduler("standalone-local-scheduler:g1")
	b := standaloneSchedulerContext("g1", s.BindingRef())
	b.ConsumerRef = "other"
	if err := s.Bind(context.Background(), b); err == nil {
		t.Fatal("mismatched consumer accepted")
	}
	if s.Ready() {
		t.Fatal("failed Bind marked scheduler ready")
	}
}
