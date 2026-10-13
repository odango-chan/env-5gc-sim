package testkit

import (
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/operation"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type Composition struct {
	Store      *world.Store
	Scheduler  *TestScheduler
	Registry   *endpoint.Registry
	Fabric     *ImmediateLocalFabric
	Journal    *operation.Journal
	Refs       *RefFactory
	SMF        *smf.Controller
	UPF        *upf.Endpoint
	Operations *operation.Service
}

func NewComposition(store *world.Store, behavior upf.Behavior) *Composition {
	sched := NewTestScheduler(store.Handle().SchedulerBindingRef, map[string]int{"0": 0, "1": 1, "5s": 5, "10s": 10, "late": 10})
	reg := endpoint.NewRegistry()
	fabric := NewImmediateLocalFabric(reg)
	journal := operation.NewJournal()
	refs := NewRefFactory()
	smfEP := smf.NewController(store, fabric, journal, "smf", "upf")
	upfEP := upf.NewEndpoint(store, fabric, sched, behavior, "upf", "smf")
	_ = reg.Register("smf", smfEP)
	_ = reg.Register("upf", upfEP)
	ops := operation.NewService(store, sched, smfEP, refs, journal)
	return &Composition{Store: store, Scheduler: sched, Registry: reg, Fabric: fabric, Journal: journal, Refs: refs, SMF: smfEP, UPF: upfEP, Operations: ops}
}
