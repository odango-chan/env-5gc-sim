package binding

import (
	"context"
	"fmt"
	"sync"

	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/scheduler"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

type Context struct {
	WorldRef, WorldGeneration               string
	EnvironmentRef, EnvironmentGeneration   string
	SchedulerBindingRef, ConnectionRef       string
}
type Scheduler interface {
	scheduler.Port
	Bind(context.Context, Context) error
	Unbind(context.Context) error
}
type Fabric interface {
	endpoint.FabricPort
	Bind(context.Context, Context, *endpoint.Registry) error
	Unbind(context.Context) error
}
type SchedulerFactory func(bindingRef, connectionRef string) Scheduler
type FabricFactory func(connectionRef string) Fabric

type Catalog struct {
	mu     sync.RWMutex
	sched  map[string]SchedulerFactory
	fabric map[string]FabricFactory
}

func NewCatalog() *Catalog {
	return &Catalog{sched: map[string]SchedulerFactory{}, fabric: map[string]FabricFactory{}}
}
func (c *Catalog) RegisterScheduler(id string, f SchedulerFactory) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sched[id] = f
}
func (c *Catalog) RegisterFabric(id string, f FabricFactory) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fabric[id] = f
}
func (c *Catalog) HasScheduler(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.sched[id]
	return ok
}
func (c *Catalog) HasFabric(id string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.fabric[id]
	return ok
}
func (c *Catalog) Scheduler(id, bindingRef, connectionRef string) (Scheduler, error) {
	c.mu.RLock()
	f, ok := c.sched[id]
	c.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown scheduler adapter %q", id)
	}
	return f(bindingRef, connectionRef), nil
}
func (c *Catalog) Fabric(id, connectionRef string) (Fabric, error) {
	c.mu.RLock()
	f, ok := c.fabric[id]
	c.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown fabric adapter %q", id)
	}
	return f(connectionRef), nil
}

// RegisterOwnerSkeletons registers local adapter IDs only. They never emulate owner behavior.
func RegisterOwnerSkeletons(c *Catalog) {
	c.RegisterScheduler("c1-owner", func(bindingRef, connectionRef string) Scheduler {
		return &BlockedScheduler{bindingRef: bindingRef, connectionRef: connectionRef}
	})
	c.RegisterFabric("c3-owner", func(connectionRef string) Fabric { return &BlockedFabric{connectionRef: connectionRef} })
}

type BlockedScheduler struct{ bindingRef, connectionRef string }

func (b *BlockedScheduler) BindingRef() string            { return b.bindingRef }
func (b *BlockedScheduler) ValidateBinding(v string) bool { return v == b.bindingRef }
func (b *BlockedScheduler) Schedule(scheduler.Work) error {
	return fmt.Errorf("C1 scheduler owner adapter unavailable")
}
func (b *BlockedScheduler) Wait(string, func() bool) (bool, error) {
	return false, fmt.Errorf("C1 scheduler owner adapter unavailable")
}
func (b *BlockedScheduler) Bind(context.Context, Context) error {
	return fmt.Errorf("C1 scheduler machine binding unavailable")
}
func (b *BlockedScheduler) Unbind(context.Context) error { return nil }

type BlockedFabric struct{ connectionRef string }

func (b *BlockedFabric) Send(context.Context, endpoint.MessageCandidate) error {
	return fmt.Errorf("C3 fabric owner adapter unavailable")
}
func (b *BlockedFabric) Bind(context.Context, Context, *endpoint.Registry) error {
	return fmt.Errorf("C3 fabric machine binding unavailable")
}
func (b *BlockedFabric) Unbind(context.Context) error { return nil }

func BindingContext(h world.Handle, connectionRef string) Context {
	return Context{
		WorldRef: h.WorldRef,
		WorldGeneration: h.WorldGeneration,
		SchedulerBindingRef: h.SchedulerBindingRef,
		ConnectionRef: connectionRef,
	}
}

// FabricBindingContext preserves the simulator world identity while explicitly binding it
// to the Environment identity owned outside this repository. The first-slice profile maps
// Environment generation 1:1 to the current world generation; the refs remain distinct.
func FabricBindingContext(h world.Handle, environmentRef, connectionRef string) Context {
	return Context{
		WorldRef: h.WorldRef,
		WorldGeneration: h.WorldGeneration,
		EnvironmentRef: environmentRef,
		EnvironmentGeneration: h.WorldGeneration,
		SchedulerBindingRef: h.SchedulerBindingRef,
		ConnectionRef: connectionRef,
	}
}
