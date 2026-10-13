package binding

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

func processSchedulerContext(generation, ref string) Context {
	return Context{WorldRef: "world-1", WorldGeneration: generation, SchedulerBindingRef: ref}
}

func TestProcessSchedulerRequiresBindAndExplicitRebind(t *testing.T) {
	s := NewProcessScheduler("simulator-local:g1")
	if s.Ready() || s.ValidateBinding(s.BindingRef()) {
		t.Fatal("new scheduler reported ready before Bind")
	}
	if err := s.Schedule(scheduler.Work{DelayToken: "0"}); err == nil {
		t.Fatal("unbound scheduler accepted work")
	}
	if err := s.Bind(context.Background(), processSchedulerContext("g1", s.BindingRef())); err != nil {
		t.Fatal(err)
	}
	if !s.Ready() || !s.ValidateBinding(s.BindingRef()) {
		t.Fatal("scheduler did not become ready after Bind")
	}
	if err := s.Unbind(context.Background()); err != nil {
		t.Fatal(err)
	}
	newRef := "simulator-local:g2"
	if err := s.Bind(context.Background(), processSchedulerContext("g2", newRef)); err == nil {
		t.Fatal("Bind silently repinned a new generation")
	}
	if err := s.Rebind(context.Background(), processSchedulerContext("g2", newRef)); err != nil {
		t.Fatal(err)
	}
	if !s.Ready() || s.BindingRef() != newRef || s.ValidateBinding("simulator-local:g1") {
		t.Fatal("explicit Rebind did not rotate scheduler identity")
	}
}

func TestProcessSchedulerRejectsBadContext(t *testing.T) {
	s := NewProcessScheduler("simulator-local:g1")
	b := processSchedulerContext("g1", s.BindingRef())
	b.SchedulerBindingRef = "wrong:g1"
	if err := s.Bind(context.Background(), b); err == nil {
		t.Fatal("mismatched generation identity accepted")
	}
	if s.Ready() {
		t.Fatal("failed Bind marked scheduler ready")
	}
}
