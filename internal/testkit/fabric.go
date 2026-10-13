package testkit

import (
	"context"
	"fmt"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"sync"
)

type ImmediateLocalFabric struct {
	mu       sync.Mutex
	registry *endpoint.Registry
	sent     []endpoint.MessageCandidate
}

func NewImmediateLocalFabric(r *endpoint.Registry) *ImmediateLocalFabric {
	return &ImmediateLocalFabric{registry: r}
}
func (f *ImmediateLocalFabric) Send(ctx context.Context, c endpoint.MessageCandidate) error {
	f.mu.Lock()
	f.sent = append(f.sent, c)
	f.mu.Unlock()
	h, ok := f.registry.Resolve(c.DestinationRef)
	if !ok {
		return fmt.Errorf("endpoint not found: %s", c.DestinationRef)
	}
	return h.Handle(ctx, c.Message)
}
func (f *ImmediateLocalFabric) Count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }
func (f *ImmediateLocalFabric) Sent() []endpoint.MessageCandidate {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]endpoint.MessageCandidate(nil), f.sent...)
}
