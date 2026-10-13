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

	"github.com/odango-chan/env-5gc-sim/internal/binding"
	"github.com/odango-chan/env-5gc-sim/internal/config"
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/observability"
	"github.com/odango-chan/env-5gc-sim/internal/operation"
	"github.com/odango-chan/env-5gc-sim/internal/smf"
	"github.com/odango-chan/env-5gc-sim/internal/upf"
	"github.com/odango-chan/env-5gc-sim/internal/world"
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
	mu                     sync.RWMutex
	controlMu              sync.Mutex
	managementMu           sync.Mutex
	managementDraining     bool
	drainOperations        map[string]string
	cfg                    config.Config
	configDigest           string
	processInstanceRef     string
	startedAt              time.Time
	phase                  Phase
	reason                 string
	store                  *world.Store
	facts                  *fact.Reader
	ops                    *operation.Service
	registry               *endpoint.Registry
	scheduler              binding.Scheduler
	fabric                 binding.Fabric
	refs                   *RefFactory
	active                 atomic.Int64
	contracts              []contract.SupportedContract
	fabricCallbackEndpoint string
	logger                 observability.Logger
}

func New(cfg config.Config, configDigest string, sched binding.Scheduler, fabric binding.Fabric, digests fact.SchemaDigestSource, loggers ...observability.Logger) (*App, error) {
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
	controller := smf.NewController(store, fabric, journal, "smf", "upf", logger)
	upfEndpoint := upf.NewEndpoint(store, fabric, sched, upf.Behavior{}, "upf", "smf", logger)
	if err := registry.Register("smf", controller); err != nil {
		return nil, err
	}
	if err := registry.Register("upf", upfEndpoint); err != nil {
		return nil, err
	}
	ops := operation.NewService(store, sched, controller, refs, journal, logger)
	a := &App{cfg: cfg, configDigest: configDigest, processInstanceRef: newProcessRef(), startedAt: time.Now().UTC(), phase: PhaseBooting, store: store, facts: fact.NewReader(store, digests, indeterminateFacts(cfg)...), ops: ops, registry: registry, scheduler: sched, fabric: fabric, refs: refs, logger: logger, drainOperations: map[string]string{}}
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
	callback := ""
	if a.cfg.Spec.Process.Listen != "" {
		callback = "http://" + a.cfg.Spec.Process.Listen + "/internal/fabric/delivery"
	}
	return a.EstablishWithCallback(ctx, callback)
}

func (a *App) EstablishWithCallback(ctx context.Context, callbackEndpoint string) error {
	a.setPhase(PhaseBinding, "")
	h := a.store.Handle()
	bc := binding.BindingContext(h, a.cfg.Spec.Bindings.Scheduler.EnvironmentRef, a.cfg.Spec.Bindings.Scheduler.ConsumerRef, a.cfg.Spec.Bindings.Scheduler.ConnectionRef)
	if err := a.scheduler.Bind(ctx, bc); err != nil {
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		return err
	}
	fc := binding.FabricBindingContext(h, a.cfg.Spec.Bindings.Fabric.EnvironmentRef, h.WorldGeneration, a.cfg.Spec.Bindings.Fabric.ConnectionRef, callbackEndpoint)
	if err := a.fabric.Bind(ctx, fc, a.registry); err != nil {
		_ = a.scheduler.Unbind(ctx)
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		return err
	}
	a.mu.Lock()
	a.fabricCallbackEndpoint = callbackEndpoint
	a.mu.Unlock()
	a.setPhase(PhaseReady, "")
	return nil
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
	if p != PhaseReady {
		return false
	}
	if r, ok := a.scheduler.(binding.BindingReadiness); ok && !r.Ready() {
		return false
	}
	if r, ok := a.fabric.(binding.BindingReadiness); ok && !r.Ready() {
		return false
	}
	return true
}

func (a *App) managementAccepting() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return !a.managementDraining
}

func (a *App) ManagementDraining() bool {
	return !a.managementAccepting()
}

func (a *App) ManagedReady() bool {
	return a.managementAccepting() && a.Ready()
}

func (a *App) admitExecute() (func(), *contract.ProcessError) {
	a.mu.Lock()
	if a.managementDraining {
		a.mu.Unlock()
		e := a.ProcessError("SERVICE_DRAINING", "managed-node drain has closed new operation admission")
		return nil, &e
	}
	if a.phase != PhaseReady {
		a.mu.Unlock()
		e := a.ProcessError("SERVICE_NOT_READY", "required owner bindings are not ready")
		return nil, &e
	}
	a.active.Add(1)
	a.mu.Unlock()

	if r, ok := a.scheduler.(binding.BindingReadiness); ok && !r.Ready() {
		a.active.Add(-1)
		e := a.ProcessError("SERVICE_NOT_READY", "required owner bindings are not ready")
		return nil, &e
	}
	if r, ok := a.fabric.(binding.BindingReadiness); ok && !r.Ready() {
		a.active.Add(-1)
		e := a.ProcessError("SERVICE_NOT_READY", "required owner bindings are not ready")
		return nil, &e
	}
	return func() { a.active.Add(-1) }, nil
}

func (a *App) managedDrainQuiescent() bool {
	return a.active.Load() == 0 && a.ops.Journal().PendingAuthoritativeCount() == 0
}

func (a *App) managedDrainOperation(operationID string) map[string]any {
	state := "RUNNING"
	if a.managedDrainQuiescent() {
		state = "SUCCEEDED"
	}
	return map[string]any{
		"apiVersion":      "sandbox.control/v1alpha1",
		"kind":            "ManagedNodeOperation",
		"contractVersion": "managed-node.drain/v1",
		"spec": map[string]any{
			"operationId":        operationID,
			"operationKind":      "DRAIN",
			"state":              state,
			"processInstanceRef": a.processInstanceRef,
		},
	}
}

func (a *App) BeginManagedDrain(operationID, expectedProcessInstanceRef string) (map[string]any, string) {
	if operationID == "" || expectedProcessInstanceRef == "" {
		return nil, "MALFORMED_REQUEST"
	}

	a.controlMu.Lock()
	defer a.controlMu.Unlock()

	a.managementMu.Lock()
	if previous, ok := a.drainOperations[operationID]; ok {
		if previous != expectedProcessInstanceRef {
			a.managementMu.Unlock()
			return nil, "OPERATION_CONFLICT"
		}
		a.managementMu.Unlock()
		return a.managedDrainOperation(operationID), ""
	}
	if expectedProcessInstanceRef != a.processInstanceRef {
		a.managementMu.Unlock()
		return nil, "PROCESS_INSTANCE_MISMATCH"
	}
	a.drainOperations[operationID] = expectedProcessInstanceRef
	a.managementMu.Unlock()

	// Closing admission is atomic with Execute admission because both use a.mu.
	a.mu.Lock()
	a.managementDraining = true
	a.mu.Unlock()
	return a.managedDrainOperation(operationID), ""
}

func (a *App) ManagedDrainOperation(operationID string) (map[string]any, bool) {
	a.managementMu.Lock()
	_, ok := a.drainOperations[operationID]
	a.managementMu.Unlock()
	if !ok {
		return nil, false
	}
	return a.managedDrainOperation(operationID), true
}
func (a *App) Store() *world.Store          { return a.store }
func (a *App) Logger() observability.Logger { return a.logger }
func (a *App) World() contract.World {
	h := a.store.Handle()
	return contract.World{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorld", ContractVersion: contract.ContractVersion, Spec: contract.WorldSpec{SourceAuthority: "env-5gc-sim", WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, WorldRevision: strconv.FormatUint(h.WorldRevision, 10), SchedulerBindingRef: h.SchedulerBindingRef}}
}
func (a *App) Identity() contract.ProcessIdentity {
	h := a.store.Handle()
	profile := a.cfg.Spec.Process.Profile
	if profile == "" {
		profile = config.ProcessProfileIntegratedReference
	}
	return contract.ProcessIdentity{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessIdentity", ContractVersion: contract.ContractVersion, Spec: contract.ProcessIdentitySpec{Service: "env-5gc-sim", ProcessInstanceRef: a.processInstanceRef, PID: os.Getpid(), ProcessStartedAt: a.startedAt.Format(time.RFC3339Nano), ProcessProfile: profile, ConfigDigest: a.configDigest, WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, SupportedContracts: append([]contract.SupportedContract(nil), a.contracts...)}}
}
func (a *App) ManagedNodeIdentity() map[string]any {
	return map[string]any{
		"apiVersion":      "sandbox.control/v1alpha1",
		"kind":            "ManagedNodeIdentity",
		"contractVersion": "managed-node.v1",
		"spec": map[string]any{
			"componentRef":       "env-5gc-sim",
			"processInstanceRef": a.processInstanceRef,
			"extensions":         []string{"managed-node.drain/v1"},
		},
	}
}

func (a *App) ManagedNodeHealth() map[string]any {
	return map[string]any{
		"apiVersion":      "sandbox.control/v1alpha1",
		"kind":            "ManagedNodeHealth",
		"contractVersion": "managed-node.v1",
		"spec": map[string]any{
			"componentRef":       "env-5gc-sim",
			"processInstanceRef": a.processInstanceRef,
			"alive":              true,
		},
	}
}

func (a *App) ManagedNodeReadiness() map[string]any {
	h := a.Health()
	accepting := a.managementAccepting()
	ready := h.Spec.Ready && accepting
	checks := make([]any, 0, 3)
	for _, name := range []string{"scheduler", "fabric"} {
		status := h.Spec.Bindings[name]
		check := map[string]any{
			"name":     name,
			"required": true,
			"ready":    status.Status == "READY",
		}
		if status.ReasonCode != "" {
			check["reasonCode"] = status.ReasonCode
		}
		checks = append(checks, check)
	}
	admissionCheck := map[string]any{
		"name":     "admission-open",
		"required": true,
		"ready":    accepting,
	}
	if !accepting {
		admissionCheck["reasonCode"] = "SERVICE_DRAINING"
	}
	checks = append(checks, admissionCheck)
	spec := map[string]any{
		"componentRef":       "env-5gc-sim",
		"processInstanceRef": a.processInstanceRef,
		"ready":              ready,
		"checks":             checks,
	}
	if !accepting {
		spec["reasonCode"] = "SERVICE_DRAINING"
	} else if h.Spec.ReasonCode != "" {
		spec["reasonCode"] = h.Spec.ReasonCode
	}
	return map[string]any{
		"apiVersion":      "sandbox.control/v1alpha1",
		"kind":            "ManagedNodeReadiness",
		"contractVersion": "managed-node.v1",
		"spec":            spec,
	}
}

func (a *App) Health() contract.ProcessHealth {
	h := a.store.Handle()
	p, reason := a.Phase()
	schedulerReady := p == PhaseReady
	fabricReady := p == PhaseReady
	if r, ok := a.scheduler.(binding.BindingReadiness); ok {
		schedulerReady = schedulerReady && r.Ready()
	}
	if r, ok := a.fabric.(binding.BindingReadiness); ok {
		fabricReady = fabricReady && r.Ready()
	}
	ready := p == PhaseReady && schedulerReady && fabricReady
	projectedPhase := p
	if p == PhaseReady && !ready {
		projectedPhase = PhaseBinding
		reason = "BINDING_UNAVAILABLE"
	}
	schedulerStatus := "BLOCKED"
	if schedulerReady {
		schedulerStatus = "READY"
	}
	fabricStatus := "BLOCKED"
	if fabricReady {
		fabricStatus = "READY"
	}
	return contract.ProcessHealth{APIVersion: contract.APIVersion, Kind: "FiveGCSimProcessHealth", ContractVersion: contract.ContractVersion, Spec: contract.ProcessHealthSpec{Service: "env-5gc-sim", ProcessInstanceRef: a.processInstanceRef, Phase: string(projectedPhase), Ready: ready, ReasonCode: reason, ConfigDigest: a.configDigest, WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration, Bindings: map[string]contract.BindingStatus{"scheduler": {Status: schedulerStatus, ReasonCode: reason, BindingRef: h.SchedulerBindingRef}, "fabric": {Status: fabricStatus, ReasonCode: reason}}}}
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
	release, pe := a.admitExecute()
	if pe != nil {
		return contract.OperationResult{}, nil, pe
	}
	defer release()
	r, ae := a.ops.Execute(ctx, req)
	return r, ae, nil
}
func (a *App) Reset(ctx context.Context, req contract.WorldResetRequest) (contract.WorldResetResult, *contract.ProcessError) {
	a.controlMu.Lock()
	defer a.controlMu.Unlock()
	if !a.managementAccepting() {
		e := a.ProcessError("SERVICE_DRAINING", "managed-node drain has closed reset admission")
		return contract.WorldResetResult{}, &e
	}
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
	if a.cfg.Spec.Process.Profile == config.ProcessProfileStandalone &&
		req.Spec.NewSchedulerBindingRef != "standalone-local-scheduler:"+req.Spec.NewWorldGeneration {
		e := a.ProcessError("CONFIGURATION_INVALID", "standalone scheduler bindingRef must match the new world generation")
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
	_ = a.fabric.Unbind(ctx)
	_ = a.scheduler.Unbind(ctx)
	if _, err := a.store.Reset(ctx, world.Fence{WorldRef: h.WorldRef, WorldGeneration: h.WorldGeneration}, req.Spec.NewWorldGeneration, req.Spec.NewSchedulerBindingRef, st); err != nil {
		a.setPhase(PhaseFailed, "INTERNAL_ERROR")
		e := a.ProcessError("INTERNAL_ERROR", err.Error())
		return contract.WorldResetResult{}, &e
	}
	newHandle := a.store.Handle()
	schedCtx := binding.BindingContext(newHandle, a.cfg.Spec.Bindings.Scheduler.EnvironmentRef, a.cfg.Spec.Bindings.Scheduler.ConsumerRef, a.cfg.Spec.Bindings.Scheduler.ConnectionRef)
	// Cross-generation rotation re-pins the C1 binding through the explicit
	// reset point. Rebind verifies the new ref against the authoritative
	// owner before accepting it; adapters without rotation support keep the
	// strict Bind path and fail closed on drift.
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
	a.mu.RLock()
	callbackEndpoint := a.fabricCallbackEndpoint
	a.mu.RUnlock()
	if err := a.fabric.Bind(ctx, binding.FabricBindingContext(newHandle, a.cfg.Spec.Bindings.Fabric.EnvironmentRef, newHandle.WorldGeneration, a.cfg.Spec.Bindings.Fabric.ConnectionRef, callbackEndpoint), a.registry); err != nil {
		_ = a.scheduler.Unbind(ctx)
		a.setPhase(PhaseBinding, "BINDING_UNAVAILABLE")
		e := a.ProcessError("BINDING_UNAVAILABLE", err.Error())
		return contract.WorldResetResult{}, &e
	}
	a.setPhase(PhaseReady, "")
	a.logger.Emit(observability.Event{Level: observability.Info, Subject: observability.Subject{System: true}, Layer: observability.LayerSIM, Direction: observability.Ready, Name: "WORLD_RESET", Fields: observability.Fields("generation", h.WorldGeneration+"->"+newHandle.WorldGeneration)})
	return contract.WorldResetResult{APIVersion: contract.APIVersion, Kind: "FiveGCSimWorldResetResult", ContractVersion: contract.ContractVersion, Spec: contract.WorldResetResultSpec{PreviousWorldGeneration: h.WorldGeneration, World: a.World(), Health: a.Health()}}, nil
}
func (a *App) HandleFabricDelivery(ctx context.Context, raw []byte) ([]byte, error) {
	consumer, ok := a.fabric.(interface {
		HandleDelivery(context.Context, []byte) ([]byte, error)
	})
	if !ok {
		return nil, fmt.Errorf("configured Fabric adapter does not expose C3 delivery callback")
	}
	return consumer.HandleDelivery(ctx, raw)
}

func (a *App) Drain(ctx context.Context) {
	a.setPhase(PhaseDraining, "")
	_ = a.fabric.Unbind(ctx)
	_ = a.scheduler.Unbind(ctx)
	a.setPhase(PhaseStopped, "")
}
