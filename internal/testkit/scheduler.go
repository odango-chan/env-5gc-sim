package testkit

import "github.com/odango-chan/env-5gc-sim/internal/scheduler"

// TestScheduler preserves the component-test constructor while delegating
// deterministic queue behavior to the production local scheduler core.
type TestScheduler struct{ *scheduler.Local }

func NewTestScheduler(binding string, durations map[string]int) *TestScheduler {
	return &TestScheduler{Local: scheduler.NewLocal(binding, durations)}
}
