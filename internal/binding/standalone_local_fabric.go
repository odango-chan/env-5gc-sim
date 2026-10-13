package binding

import (
	"context"
	"fmt"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
)

const standaloneFabricConnection = "inproc://standalone-local-fabric"

// StandaloneLocalFabric is an immediate in-process transport to the current
// owner endpoint registry. It does not model delivery faults or observations.
type StandaloneLocalFabric struct {
	mu       sync.RWMutex
	bound    bool
	context  Context
	registry *endpoint.Registry
}

func NewStandaloneLocalFabric() *StandaloneLocalFabric { return &StandaloneLocalFabric{} }

func (f *StandaloneLocalFabric) Bind(ctx context.Context, b Context, registry *endpoint.Registry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.WorldRef == "" || b.WorldGeneration == "" || b.EnvironmentRef == "" ||
		b.EnvironmentGeneration != b.WorldGeneration || b.SchedulerBindingRef == "" ||
		b.EnvironmentRef != "standalone-local-environment:"+b.WorldRef ||
		b.SchedulerBindingRef != "standalone-local-scheduler:"+b.WorldGeneration ||
		b.ConnectionRef != standaloneFabricConnection || registry == nil {
		return fmt.Errorf("incomplete or mismatched standalone fabric binding context")
	}
	f.mu.Lock()
	f.context = b
	f.registry = registry
	f.bound = true
	f.mu.Unlock()
	return nil
}

func (f *StandaloneLocalFabric) Unbind(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.bound = false
	f.context = Context{}
	f.registry = nil
	f.mu.Unlock()
	return nil
}

func (f *StandaloneLocalFabric) Ready() bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.bound && f.registry != nil
}

func (f *StandaloneLocalFabric) Send(ctx context.Context, candidate endpoint.MessageCandidate) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.RLock()
	if !f.bound || f.registry == nil {
		f.mu.RUnlock()
		return fmt.Errorf("standalone fabric is not bound")
	}
	registry := f.registry
	f.mu.RUnlock()
	handler, ok := registry.Resolve(candidate.DestinationRef)
	if !ok {
		return fmt.Errorf("endpoint not found: %s", candidate.DestinationRef)
	}
	return handler.Handle(ctx, candidate.Message)
}
