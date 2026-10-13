package fixture

import (
	"fmt"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type RegistrationSeed struct {
	SUPI           string
	State          world.RegistrationManagementState
	ContextPresent bool
	EndpointIP     string
}
type SessionSeed struct {
	SUPI              string
	PDUSessionID      int
	Lifecycle         world.SessionLifecycle
	DNN               string
	SNSSAI            world.SNSSAI
	UPConnectionState world.UserPlaneConnectionState
	RequiredFiveQI    int
	QoSFlows          []world.QoSFlowState
}
type SessionActivitySeed struct {
	SUPI         string
	PDUSessionID int
	Active       bool
	ServiceClass string
}
type PFCPResourceSeed struct {
	PFCPResourceRef, SUPI string
	PDUSessionID          int
	Lifecycle             world.ResourceLifecycle
}
type SeedSpec struct {
	Registrations     []RegistrationSeed
	Sessions          []SessionSeed
	SessionActivities []SessionActivitySeed
	PFCPResources     []PFCPResourceSeed
}

func DefaultFirstSlice(supi string) SeedSpec {
	return SeedSpec{Registrations: []RegistrationSeed{{SUPI: supi, State: world.RegistrationRegistered, ContextPresent: true}}}
}

func Build(spec SeedSpec) (world.State, error) {
	st := world.State{
		Registrations:     map[string]world.RegistrationState{},
		Sessions:          map[world.SessionKey]world.PDUSessionState{},
		SessionActivities: map[world.SessionActivityKey]world.SessionActivityState{},
		PFCPResources:     map[string]world.PFCPResourceState{},
		EdgeCaches:        map[string]world.EdgeCacheState{},
		VirtualGroups:     map[string]world.VirtualGroupState{},
	}
	for _, r := range spec.Registrations {
		if _, ok := st.Registrations[r.SUPI]; ok {
			return world.State{}, fmt.Errorf("duplicate registration %s", r.SUPI)
		}
		endpoint := r.EndpointIP
		if endpoint == "" {
			endpoint = world.EndpointForSUPI(r.SUPI)
		}
		st.Registrations[r.SUPI] = world.RegistrationState{SUPI: r.SUPI, State: r.State, ContextPresent: r.ContextPresent, EndpointIP: endpoint}
	}
	for _, s := range spec.Sessions {
		k := world.SessionKey{SUPI: s.SUPI, PDUSessionID: s.PDUSessionID}
		if _, ok := st.Sessions[k]; ok {
			return world.State{}, fmt.Errorf("duplicate session")
		}
		st.Sessions[k] = world.PDUSessionState{SUPI: s.SUPI, PDUSessionID: s.PDUSessionID, Lifecycle: s.Lifecycle, DNN: s.DNN, SNSSAI: s.SNSSAI, UPConnectionState: s.UPConnectionState, RequiredFiveQI: s.RequiredFiveQI, QoSFlows: append([]world.QoSFlowState(nil), s.QoSFlows...)}
	}
	for _, activity := range spec.SessionActivities {
		key := world.SessionActivityKey{SUPI: activity.SUPI, PDUSessionID: activity.PDUSessionID}
		if _, ok := st.SessionActivities[key]; ok {
			return world.State{}, fmt.Errorf("duplicate session activity")
		}
		st.SessionActivities[key] = world.SessionActivityState{SUPI: activity.SUPI, PDUSessionID: activity.PDUSessionID, Active: activity.Active, ServiceClass: activity.ServiceClass}
	}
	for _, r := range spec.PFCPResources {
		if _, ok := st.PFCPResources[r.PFCPResourceRef]; ok {
			return world.State{}, fmt.Errorf("duplicate resource")
		}
		st.PFCPResources[r.PFCPResourceRef] = world.PFCPResourceState{PFCPResourceRef: r.PFCPResourceRef, SUPI: r.SUPI, PDUSessionID: r.PDUSessionID, Lifecycle: r.Lifecycle}
	}
	if err := world.ValidateState(st); err != nil {
		return world.State{}, err
	}
	return st, nil
}
