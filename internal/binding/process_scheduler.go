package binding

import (
	"context"
	"fmt"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
)

// ProcessScheduler binds the deterministic local scheduler to one
// current world generation. It has no network or wall-clock behavior.
type ProcessScheduler struct {
	mu          sync.RWMutex
	expectedRef string
	bound       bool
	core        *scheduler.Local
}

func NewProcessScheduler(bindingRef string) *ProcessScheduler {
	return &ProcessScheduler{
		expectedRef: bindingRef,
		core:        scheduler.NewLocal(bindingRef, map[string]int{"0": 0, "1": 1, "5s": 5, "10s": 10, "late": 10}),
	}
}

func (s *ProcessScheduler) BindingRef() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.expectedRef
}

func (s *ProcessScheduler) ValidateBinding(ref string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && ref != "" && ref == s.expectedRef && s.core.ValidateBinding(ref)
}

func (s *ProcessScheduler) Ready() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bound && s.expectedRef != "" && s.core.ValidateBinding(s.expectedRef)
}

func (s *ProcessScheduler) Bind(ctx context.Context, b Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateProcessSchedulerContext(b); err != nil {
		return err
	}
	if b.SchedulerBindingRef != s.expectedRef {
		return fmt.Errorf("process scheduler bindingRef mismatch")
	}
	if !s.core.ValidateBinding(b.SchedulerBindingRef) {
		return fmt.Errorf("process scheduler core bindingRef mismatch")
	}
	s.bound = true
	return nil
}

// Rebind is the only method that can rotate the scheduler binding identity.
// The app invokes it only after the owner reset has advanced world generation.
func (s *ProcessScheduler) Rebind(ctx context.Context, b Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateProcessSchedulerContext(b); err != nil {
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

func validateProcessSchedulerContext(b Context) error {
	if b.WorldRef == "" || b.WorldGeneration == "" ||
		b.SchedulerBindingRef != "simulator-local:"+b.WorldGeneration {
		return fmt.Errorf("incomplete or mismatched process scheduler binding context")
	}
	return nil
}

func (s *ProcessScheduler) Unbind(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	s.bound = false
	s.mu.Unlock()
	return nil
}

func (s *ProcessScheduler) Schedule(w scheduler.Work) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.bound {
		return fmt.Errorf("process scheduler is not bound")
	}
	return s.core.Schedule(w)
}

func (s *ProcessScheduler) Wait(duration string, terminal func() bool) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.bound {
		return false, fmt.Errorf("process scheduler is not bound")
	}
	return s.core.Wait(duration, terminal)
}
