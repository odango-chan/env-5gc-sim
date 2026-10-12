package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/odango-chan/ca-5gc-sim/internal/binding"
	"github.com/odango-chan/ca-5gc-sim/internal/config"
	"github.com/odango-chan/ca-5gc-sim/internal/contract"
	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/fact"
	"github.com/odango-chan/ca-5gc-sim/internal/fixture"
	"github.com/odango-chan/ca-5gc-sim/internal/observability"
	"github.com/odango-chan/ca-5gc-sim/internal/operation"
	"github.com/odango-chan/ca-5gc-sim/internal/smf"
	"github.com/odango-chan/ca-5gc-sim/internal/upf"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

type Phase string

const (
	PhaseBooting  Phase = "BOOTING"
	PhaseBinding  Phase = "BINDING"
	PhaseReady    Phase = "READY"
	PhaseDraining Phase = "DRAINING"
	PhaseStopped  Phase = "STOPPED"
	PhaseFailed   Phase = "FAILED"
)

type RefFactory struct{ n atomic.Uint64 }

func (r *RefFactory) Next(kind string) string { return fmt.Sprintf("%s-%06d", kind, r.n.Add(1)) }

type App struct {
	mu                 sync.RWMutex
	cfg                config.Config
	configDigest       string
	processInstanceRef string
	startedAt          time.Time
	phase              Phase
	reason             string
	store              *world.Store
	facts              *fact.Reader
	ops                *operation.Service
	registry           *endpoint.Registry
	scheduler          binding.Scheduler
	transport          binding.ProcessTransport
	refs               *RefFactory
	active             atomic.Int64
	contracts          []contract.SupportedContract
	ownerHTTPReady     bool
	logger             observability.Logger
}

func New(cfg config.Config, configDigest string, sched binding.Scheduler, transport binding.ProcessTransport, digests fact.SchemaDigestSource, loggers ...observability.Logger) (*App, error) {
	var logger observability.Logger = observability.NopLogger{}
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	seed, err := seedFrom(cfg.Spec.World.SeedProfile, cfg.Spec.World.SeedParameters, logger)
	if err != nil {
		return nil, err
	}
	st, err := fixture.Build(seed)
	if err != nil {
		return nil, err
	}
	store, err := world.NewStore(world.Handle{WorldRef: cfg.Spec.World.WorldRef, WorldGeneration: cfg.Spec.World.WorldGeneration, SchedulerBindingRef: cfg.Spec.World.SchedulerBindingRef}, st)
	if err != nil {
		return nil, err
	}
	registry := endpoint.NewRegistry()
	refs := &RefFactory{}
	journal := operation.NewJournal()
	controller := smf.NewController(store, transport, journal, "smf", "upf", logger)
	upfEndpoint := upf.NewEndpoint(store, transport, sched, upf.Behavior{}, "upf", "smf", logger)
	if err := registry.Register("smf", controller); err != nil {
		return nil, err
	}
	if err := registry.Register("upf", upfEndpoint); err != nil {
		return nil, err
	}
	ops := operation.NewService(store, sched, controller, refs, journal, logger)
	a := &App{cfg: cfg, configDigest: configDigest, processInstanceRef: newProcessRef(), startedAt: time.Now().UTC(), phase: PhaseBooting, store: store, facts: fact.NewReader(store, digests, indeterminateFacts(cfg)...), ops: ops, registry: registry, scheduler: sched, transport: transport, refs: refs, logger: logger}
	a.contracts = advertisedContracts(digests)
	return a, nil
}

// indeterminateFacts returns the deployment-private behavior fixture's fact
// semantics, if the world declares one.
func indeterminateFacts(cfg config.Config) []string {
	if cfg.Spec.World.Behavior == nil {
		return nil
	}
	return append([]string(nil), cfg.Spec.World.Behavior.IndeterminateFacts...)
}

// legacyPrePolicyPolicyRef identifies the deprecated, frozen pre-policy default.
const legacyPrePolicyPolicyRef = "ca-5gc-sim/legacy-pre-policy-default@v0"

// legacyPrePolicyNetworkPolicy is the pinned pre-policy value set. It exists only
// for a caller that omits `networkPolicy`; it is never a canonical policy.
var legacyPrePolicyNetworkPolicy = config.SeedNetworkPolicy{DNN: "internet", SST: 1, SD: "000000", PDUSessionID: 10, FiveQI: 0}

func seedFrom(profile string, p map[string]any, loggers ...observability.Logger) (fixture.SeedSpec, error) {
	if err := config.ValidateSeedParameters(profile, p); err != nil {
		return fixture.SeedSpec{}, err
	}
	switch profile {
	case config.SeedProfileFirstSliceRegisteredUE:
		supi := p["supi"].(string)
		return fixture.DefaultFirstSlice(supi), nil
	case config.SeedProfileRegisteredActivePDUSessions:
		values := p["supis"].([]any)
		policy, declared, err := config.SeedNetworkPolicyFrom(p["networkPolicy"])
		if err != nil {
			return fixture.SeedSpec{}, err
		}
		if !declared {
			// Frozen legacy default. `registered-active-pdu-sessions-v1` predates
			// the canonical network/session policy surface (ca-lab#15), and this
			// value set is pinned by TestSimulated5GCSeedPreservesConfiguredMultiUESet.
			// It is NOT a policy value: when the deployment declares
			// `networkPolicy`, the declared value always wins, and the Environment
			// owner fences the owner readback against it. Removing this fallback
			// would silently change the legacy profile shape, so it is kept and
			// named as the explicitly deprecated pre-policy default.
			var logger observability.Logger = observability.NopLogger{}
			if len(loggers) > 0 && loggers[0] != nil {
				logger = loggers[0]
			}
			logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Notice, Name: "LEGACY_SEED_DEFAULT", Fields: observability.Fields("profile", profile, "policyRef", legacyPrePolicyPolicyRef)})
			policy = legacyPrePolicyNetworkPolicy
		}
		registrations := make([]fixture.RegistrationSeed, 0, len(values))
		sessions := make([]fixture.SessionSeed, 0, len(values))
		for _, raw := range values {
			supi := raw.(string)
			registrations = append(registrations, fixture.RegistrationSeed{SUPI: supi, State: world.RegistrationRegistered, ContextPresent: true, EndpointIP: world.EndpointForSUPI(supi)})
			session := fixture.SessionSeed{
				SUPI: supi, PDUSessionID: policy.PDUSessionID, Lifecycle: world.SessionEstablished,
				DNN: policy.DNN, SNSSAI: world.SNSSAI{SST: policy.SST, SD: policy.SD}, UPConnectionState: world.UPConnectionActivated,
			}
			if policy.FiveQI > 0 {
				// The declared Environment policy materializes the session's
				// required 5QI and its installed flow, so the owner readback
				// reports qosSatisfied for the prepared baseline.
				session.RequiredFiveQI = policy.FiveQI
				session.QoSFlows = []world.QoSFlowState{{QFI: 1, FiveQI: policy.FiveQI}}
			}
			sessions = append(sessions, session)
		}
		activities := make([]fixture.SessionActivitySeed, 0)
		if raw, present := p["sessionActivities"]; present {
			for _, rawActivity := range raw.([]any) {
				item := rawActivity.(map[string]any)
				id, _ := config.SeedInteger(item["pduSessionId"])
				activity := fixture.SessionActivitySeed{SUPI: item["supi"].(string), PDUSessionID: id, Active: item["active"].(bool)}
				if serviceClass, ok := item["serviceClass"].(string); ok {
					activity.ServiceClass = serviceClass
				}
				activities = append(activities, activity)
			}
		}
		return fixture.SeedSpec{Registrations: registrations, Sessions: sessions, SessionActivities: activities}, nil
	default:
		return fixture.SeedSpec{}, fmt.Errorf("unsupported seed profile %q", profile)
	}
}
func newProcessRef() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "process-" + hex.EncodeToString(b[:])
}
func advertisedContracts(d fact.SchemaDigestSource) []contract.SupportedContract {
	specs := []struct{ k, s string }{{"FiveGCSimWorld", "fivegc-sim-world.schema.yaml"}, {"FiveGCSimFactReadRequest", "fivegc-sim-fact-read-request.schema.yaml"}, {"FiveGCSimFactReadResult", "fivegc-sim-fact-read-result.schema.yaml"}, {"FiveGCSimOperationRequest", "fivegc-sim-operation-request.schema.yaml"}, {"FiveGCSimOperationResult", "fivegc-sim-operation-result.schema.yaml"}}
	out := make([]contract.SupportedContract, 0, len(specs))
	for _, x := range specs {
		dg, _ := d.DigestForPath(x.s)
		out = append(out, contract.SupportedContract{Kind: x.k, APIVersion: contract.APIVersion, ContractVersion: contract.ContractVersion, SchemaRef: x.s, SchemaDigest: dg})
	}
	return out
}

func (a *App) Establish(ctx context.Context) error {
	a.setPhase(PhaseBinding, "")
	h := a.store.Handle()
	bc := processBindingContext(h)
	if err := a.scheduler.Bind(ctx, bc); err != nil {
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		return err
	}
	if err := a.transport.Bind(ctx, bc, a.registry); err != nil {
		_ = a.scheduler.Unbind(ctx)
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		return err
	}
	a.setPhase(PhaseReady, "")
	return nil
}

func processBindingContext(h world.Handle) binding.Context {
	return binding.Context{WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, SchedulerBindingRef: h.SchedulerBindingRef}
}

func (a *App) MarkOwnerHTTPReady() {
	a.mu.Lock()
	a.ownerHTTPReady = true
	a.mu.Unlock()
}

func (a *App) setPhase(p Phase, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.phase = p
	a.reason = reason
}
func (a *App) Phase() (Phase, string) { a.mu.RLock(); defer a.mu.RUnlock(); return a.phase, a.reason }
func (a *App) Ready() bool {
	p, _ := a.Phase()
	a.mu.RLock()
	httpReady := a.ownerHTTPReady
	a.mu.RUnlock()
	if p != PhaseReady || !httpReady {
		return false
	}
	if r, ok := a.scheduler.(binding.BindingReadiness); ok && !r.Ready() {
		return false
	}
	if r, ok := a.transport.(binding.BindingReadiness); ok && !r.Ready() {
		return false
	}
	return true
}
func (a *App) Store() *world.Store          { return a.store }
func (a *App) Logger() observability.Logger { return a.logger }
func (a *App) World() contract.World {
	h := a.store.Handle()
	return contract.World{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorld", ContractVersion: contract.ContractVersion, Spec: contract.WorldSpec{SourceAuthority: "ca-5gc-sim", WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, WorldRevision: strconv.FormatUint(h.WorldRevision, 10), SchedulerBindingRef: h.SchedulerBindingRef}}
}
func (a *App) Identity() contract.ProcessIdentity {
	h := a.store.Handle()
	return contract.ProcessIdentity{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessIdentity", ContractVersion: config.ProcessIdentityContractVersion, Spec: contract.ProcessIdentitySpec{Service: "ca-5gc-sim", ProcessInstanceRef: a.processInstanceRef, PID: os.Getpid(), ProcessStartedAt: a.startedAt.Format(time.RFC3339Nano), ProcessProfile: config.ProcessIdentityKind, ConfigDigest: a.configDigest, WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, SupportedContracts: append([]contract.SupportedContract(nil), a.contracts...)}}
}
func (a *App) Health() contract.ProcessHealth {
	h := a.store.Handle()
	p, reason := a.Phase()
	a.mu.RLock()
	httpReady := a.ownerHTTPReady
	a.mu.RUnlock()
	schedulerReady := p == PhaseReady
	transportReady := p == PhaseReady
	if r, ok := a.scheduler.(binding.BindingReadiness); ok {
		schedulerReady = schedulerReady && r.Ready()
	}
	if r, ok := a.transport.(binding.BindingReadiness); ok {
		transportReady = transportReady && r.Ready()
	}
	ready := p == PhaseReady && schedulerReady && transportReady && httpReady
	projectedPhase := p
	if p == PhaseReady && !ready {
		projectedPhase = PhaseBinding
		if !httpReady {
			reason = "OWNER_HTTP_NOT_READY"
		} else {
			reason = "LOCAL_RUNTIME_NOT_READY"
		}
	}
	return contract.ProcessHealth{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessHealth", ContractVersion: config.ProcessHealthContractVersion, Spec: contract.ProcessHealthSpec{Service: "ca-5gc-sim", ProcessInstanceRef: a.processInstanceRef, Phase: string(projectedPhase), Ready: ready, ReasonCode: reason, ConfigDigest: a.configDigest, WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, Readiness: contract.ProcessReadiness{World: a.store != nil, OwnerHTTP: httpReady, SMFN4: transportReady, UPFN4: transportReady, OperationService: ready}}}
}
func (a *App) ProcessError(code, summary string) contract.ProcessError {
	h := a.store.Handle()
	p, _ := a.Phase()
	return contract.ProcessError{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessError", ContractVersion: contract.ContractVersion, Spec: contract.ProcessErrorSpec{Code: code, Summary: summary, ProcessInstanceRef: a.processInstanceRef, WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, Phase: string(p)}}
}
func (a *App) Read(ctx context.Context, req contract.FactReadRequest) (contract.FactReadResult, *contract.FactReadAcceptanceError) {
	return a.facts.Read(ctx, fact.AccessContext{AccessClass: fact.Ordinary}, req)
}
func (a *App) Execute(ctx context.Context, req contract.OperationRequest) (contract.OperationResult, *contract.OperationAcceptanceError, *contract.ProcessError) {
	if !a.Ready() {
		e := a.ProcessError("SERVICE_NOT_READY", "local process resources are not ready")
		return contract.OperationResult{}, nil, &e
	}
	a.active.Add(1)
	defer a.active.Add(-1)
	r, ae := a.ops.Execute(ctx, req)
	return r, ae, nil
}
func (a *App) Reset(ctx context.Context, req contract.WorldResetRequest) (contract.WorldResetResult, *contract.ProcessError) {
	if a.active.Load() != 0 {
		e := a.ProcessError("RESET_BUSY", "accepted operation is active")
		return contract.WorldResetResult{}, &e
	}
	h := a.store.Handle()
	if req.Spec.ExpectedWorldRef != h.WorldRef {
		e := a.ProcessError("WORLD_REF_MISMATCH", "worldRef mismatch")
		return contract.WorldResetResult{}, &e
	}
	if req.Spec.ExpectedWorldGeneration != h.WorldGeneration {
		e := a.ProcessError("WORLD_GENERATION_MISMATCH", "world generation mismatch")
		return contract.WorldResetResult{}, &e
	}
	if _, local := a.scheduler.(*binding.ProcessScheduler); local &&
		req.Spec.NewSchedulerBindingRef != config.ProcessSchedulerBindingRef(req.Spec.NewWorldGeneration) {
		e := a.ProcessError("CONFIGURATION_INVALID", "scheduler identity must match the new world generation")
		return contract.WorldResetResult{}, &e
	}
	seed, err := seedFrom(req.Spec.SeedProfile, req.Spec.SeedParameters, a.logger)
	if err != nil {
		e := a.ProcessError("CONFIGURATION_INVALID", err.Error())
		return contract.WorldResetResult{}, &e
	}
	st, err := fixture.Build(seed)
	if err != nil {
		e := a.ProcessError("CONFIGURATION_INVALID", err.Error())
		return contract.WorldResetResult{}, &e
	}
	a.setPhase(PhaseBinding, "")
	_ = a.transport.Unbind(ctx)
	_ = a.scheduler.Unbind(ctx)
	if _, err := a.store.Reset(ctx, world.Fence{WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration}, req.Spec.NewWorldGeneration, req.Spec.NewSchedulerBindingRef, st); err != nil {
		a.setPhase(PhaseFailed, "INTERNAL_ERROR")
		e := a.ProcessError("INTERNAL_ERROR", err.Error())
		return contract.WorldResetResult{}, &e
	}
	newHandle := a.store.Handle()
	schedCtx := processBindingContext(newHandle)
	schedErr := a.scheduler.Bind(ctx, schedCtx)
	if schedErr != nil {
		if rebinder, ok := a.scheduler.(interface {
			Rebind(context.Context, binding.Context) error
		}); ok {
			schedErr = rebinder.Rebind(ctx, schedCtx)
		}
	}
	if schedErr != nil {
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		e := a.ProcessError("BINDING_UNAVAILABLE", schedErr.Error())
		return contract.WorldResetResult{}, &e
	}
	if err := a.transport.Bind(ctx, schedCtx, a.registry); err != nil {
		_ = a.scheduler.Unbind(ctx)
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		e := a.ProcessError("BINDING_UNAVAILABLE", err.Error())
		return contract.WorldResetResult{}, &e
	}
	a.setPhase(PhaseReady, "")
	a.logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "WORLD_RESET", Fields: observability.Fields("generation", h.WorldGeneration+"->"+newHandle.WorldGeneration)})
	return contract.WorldResetResult{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetResult", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetResultSpec{PreviousWorldGeneration: h.WorldGeneration, World: a.World(), Health: a.Health()}}, nil
}
func (a *App) Drain(ctx context.Context) {
	a.setPhase(PhaseDraining, "")
	_ = a.transport.Unbind(ctx)
	_ = a.scheduler.Unbind(ctx)
	a.setPhase(PhaseStopped, "")
}
