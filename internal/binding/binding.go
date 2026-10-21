package binding

import (
	"context"
	"fmt"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/scheduler"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type Context struct {
	WorldRef, WorldGeneration             string
	EnvironmentRef, EnvironmentGeneration string
	SchedulerBindingRef, ConnectionRef    string
	ConsumerRef                           string
	CallbackEndpoint                      string
}
type Scheduler interface {
	scheduler.Port
	Bind(context.Context, Context) error
	Unbind(context.Context) error
}

type BindingReadiness interface {
	Ready() bool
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

// RegisterOwnerAdapters registers the real owner-facing adapters.
func RegisterOwnerAdapters(c *Catalog) {
	c.RegisterScheduler("c1-owner", func(bindingRef, connectionRef string) Scheduler {
		return NewHTTPScheduler(bindingRef, connectionRef, nil)
	})
	c.RegisterFabric("c3-owner", func(connectionRef string) Fabric { return NewHTTPFabric(connectionRef, nil) })
}

// RegisterOwnerSkeletons is retained as a compatibility alias for existing process tests/config.
func RegisterOwnerSkeletons(c *Catalog) { RegisterOwnerAdapters(c) }

func BindingContext(h world.Handle, environmentRef, consumerRef, connectionRef string) Context {
	return Context{
		WorldRef:              h.WorldRef,
		WorldGeneration:       h.WorldGeneration,
		EnvironmentRef:        environmentRef,
		EnvironmentGeneration: h.WorldGeneration,
		SchedulerBindingRef:   h.SchedulerBindingRef,
		ConnectionRef:         connectionRef,
		ConsumerRef:           consumerRef,
	}
}

// ProcessLocalContexts returns the minimal binding identity for the v3
// process-local scheduler and PFCP/UDP adapter. These adapters are scoped to
// the current world and generation; they do not consume legacy owner HTTP or
// Fabric connection fields.
func ProcessLocalContexts(h world.Handle) (schedulerContext, n4Context Context) {
	schedulerContext = Context{
		WorldRef:            h.WorldRef,
		WorldGeneration:     h.WorldGeneration,
		SchedulerBindingRef: h.SchedulerBindingRef,
	}
	n4Context = Context{
		WorldRef:            h.WorldRef,
		WorldGeneration:     h.WorldGeneration,
		SchedulerBindingRef: h.SchedulerBindingRef,
	}
	return schedulerContext, n4Context
}

// FabricBindingContext preserves the simulator world identity while explicitly binding it
// to the Environment identity owned outside this repository. The first-slice profile maps
// Environment generation 1:1 to the current world generation; the refs remain distinct.
func FabricBindingContext(h world.Handle, environmentRef, environmentGeneration, connectionRef, callbackEndpoint string) Context {
	return Context{
		WorldRef:              h.WorldRef,
		WorldGeneration:       h.WorldGeneration,
		EnvironmentRef:        environmentRef,
		EnvironmentGeneration: environmentGeneration,
		SchedulerBindingRef:   h.SchedulerBindingRef,
		ConnectionRef:         connectionRef,
		CallbackEndpoint:      callbackEndpoint,
	}
}
