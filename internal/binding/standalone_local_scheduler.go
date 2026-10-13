package binding

import (
	"context"
	"fmt"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

const (
	standaloneSchedulerConnection = "inproc://standalone-local-scheduler"
	standaloneSchedulerConsumer   = "env-5gc-sim/serve-standalone"
)

// StandaloneLocalScheduler binds the deterministic local scheduler to one
// current world generation. It has no network or wall-clock behavior.
type StandaloneLocalScheduler struct {
	mu          sync.RWMutex
	expectedRef string
	bound       bool
	core        *scheduler.Local
}

func NewStandaloneLocalScheduler(bindingRef string) *StandaloneLocalScheduler {
	return &StandaloneLocalScheduler{
		expectedRef: bindingRef,
		core:        scheduler.NewLocal(bindingRef, map[string]int{"0": 0, "1": 1, "5s": 5, "10s": 10, "late": 10}),
	}
}

func (s *StandaloneLocalScheduler) BindingRef() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.expectedRef
}

func (s *StandaloneLocalScheduler) ValidateBinding(ref string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && ref != "" && ref == s.expectedRef && s.core.ValidateBinding(ref)
}

func (s *StandaloneLocalScheduler) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && s.expectedRef != "" && s.core.ValidateBinding(s.expectedRef)
}

func (s *StandaloneLocalScheduler) Bind(ctx context.Context, b Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateStandaloneSchedulerContext(b); err != nil {
		return err
	}
	if b.SchedulerBindingRef != s.expectedRef {
		return fmt.Errorf("standalone scheduler bindingRef mismatch")
	}
	if !s.core.ValidateBinding(b.SchedulerBindingRef) {
		return fmt.Errorf("standalone scheduler core bindingRef mismatch")
	}
	s.bound = true
	return nil
}

// Rebind is the only method that can rotate the scheduler binding identity.
// The app invokes it only after the owner reset has advanced world generation.
func (s *StandaloneLocalScheduler) Rebind(ctx context.Context, b Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateStandaloneSchedulerContext(b); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.core.Rebind(b.SchedulerBindingRef); err != nil {
		return err
	}
	s.expectedRef = b.SchedulerBindingRef
	s.bound = true
	return nil
}

func validateStandaloneSchedulerContext(b Context) error {
	if b.WorldRef == "" || b.WorldGeneration == "" || b.EnvironmentRef == "" ||
		b.EnvironmentGeneration != b.WorldGeneration || b.SchedulerBindingRef == "" ||
		b.EnvironmentRef != "standalone-local-environment:"+b.WorldRef ||
		b.SchedulerBindingRef != "standalone-local-scheduler:"+b.WorldGeneration ||
		b.ConnectionRef != standaloneSchedulerConnection || b.ConsumerRef != standaloneSchedulerConsumer {
		return fmt.Errorf("incomplete or mismatched standalone scheduler binding context")
	}
	return nil
}

func (s *StandaloneLocalScheduler) Unbind(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.bound = false
	s.mu.Unlock()
	return nil
}

func (s *StandaloneLocalScheduler) Schedule(w scheduler.Work) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.bound {
		return fmt.Errorf("standalone scheduler is not bound")
	}
	return s.core.Schedule(w)
}

func (s *StandaloneLocalScheduler) Wait(duration string, terminal func() bool) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.bound {
		return false, fmt.Errorf("standalone scheduler is not bound")
	}
	return s.core.Wait(duration, terminal)
}
