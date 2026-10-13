package world_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

const activitySUPI = "001010000000002"

func activitySeed(activities ...fixture.SessionActivitySeed) fixture.SeedSpec {
	return fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{{SUPI: activitySUPI, State: world.RegistrationRegistered}},
		Sessions: []fixture.SessionSeed{{SUPI: activitySUPI, PDUSessionID: 10, Lifecycle: world.SessionEstablished,
			DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}, UPConnectionState: world.UPConnectionActivated,
			RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}}},
		SessionActivities: activities,
	}
}

func TestSessionActivityIsIndependentFromSessionTruth(t *testing.T) {
	without, err := fixture.Build(activitySeed())
	if err != nil {
		t.Fatal(err)
	}
	with, err := fixture.Build(activitySeed(fixture.SessionActivitySeed{
		SUPI: activitySUPI, PDUSessionID: 10, Active: true, ServiceClass: "video",
	}))
	if err != nil {
		t.Fatal(err)
	}
	key := world.SessionKey{SUPI: activitySUPI, PDUSessionID: 10}
	if !reflect.DeepEqual(without.Sessions[key], with.Sessions[key]) {
		t.Fatal("activity changed PDU Session state")
	}
	if !reflect.DeepEqual(without.Registrations, with.Registrations) {
		t.Fatal("activity changed UE registration state")
	}
	session := with.Sessions[key]
	if !session.Established() || !session.QoSSatisfied() || !session.UserPlaneAvailable() {
		t.Fatalf("existing session truth changed: %+v", session)
	}
	activity, ok := with.SessionActivities[world.SessionActivityKey{SUPI: activitySUPI, PDUSessionID: 10}]
	if !ok || !activity.Active || activity.ServiceClass != "video" {
		t.Fatalf("activity truth missing: %+v", activity)
	}
}

func TestSessionActivitySeedRejectsInvalidIdentityAndValue(t *testing.T) {
	tests := []struct {
		name string
		seed fixture.SeedSpec
	}{
		{"unknown SUPI", activitySeed(fixture.SessionActivitySeed{SUPI: "unknown", PDUSessionID: 10, Active: true, ServiceClass: "video"})},
		{"unknown Session", activitySeed(fixture.SessionActivitySeed{SUPI: activitySUPI, PDUSessionID: 11, Active: true, ServiceClass: "video"})},
		{"active without class", activitySeed(fixture.SessionActivitySeed{SUPI: activitySUPI, PDUSessionID: 10, Active: true})},
		{"duplicate", activitySeed(
			fixture.SessionActivitySeed{SUPI: activitySUPI, PDUSessionID: 10, Active: false},
			fixture.SessionActivitySeed{SUPI: activitySUPI, PDUSessionID: 10, Active: true, ServiceClass: "video"},
		)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := fixture.Build(tc.seed); err == nil {
				t.Fatal("invalid activity seed accepted")
			}
		})
	}
}

func TestSessionActivityCloneAndReset(t *testing.T) {
	seed, err := fixture.Build(activitySeed(fixture.SessionActivitySeed{
		SUPI: activitySUPI, PDUSessionID: 10, Active: true, ServiceClass: "video",
	}))
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "w", WorldGeneration: "g1", SchedulerBindingRef: "s1"}, seed)
	if err != nil {
		t.Fatal(err)
	}
	key := world.SessionActivityKey{SUPI: activitySUPI, PDUSessionID: 10}
	snapshot := store.Snapshot()
	snapshot.State.SessionActivities[key] = world.SessionActivityState{SUPI: activitySUPI, PDUSessionID: 10, Active: false}
	if current := store.Snapshot().State.SessionActivities[key]; !current.Active || current.ServiceClass != "video" {
		t.Fatal("snapshot activity mutation escaped into store")
	}
	withoutActivity, err := fixture.Build(activitySeed())
	if err != nil {
		t.Fatal(err)
	}
	handle, err := store.Reset(context.Background(), world.Fence{WorldRef: "w", WorldGeneration: "g1"}, "g2", "s2", withoutActivity)
	if err != nil || handle.WorldGeneration != "g2" || handle.WorldRevision != 0 {
		t.Fatalf("reset failed: handle=%+v err=%v", handle, err)
	}
	if len(store.Snapshot().State.SessionActivities) != 0 {
		t.Fatal("reset retained old activity state")
	}
	configured, err := fixture.Build(activitySeed(fixture.SessionActivitySeed{
		SUPI: activitySUPI, PDUSessionID: 10, Active: true, ServiceClass: "video",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reset(context.Background(), world.Fence{WorldRef: "w", WorldGeneration: "g2"}, "g3", "s3", configured); err != nil {
		t.Fatal(err)
	}
	if got := store.Snapshot().State.SessionActivities[key]; !got.Active || got.ServiceClass != "video" {
		t.Fatalf("reset did not restore configured activity: %+v", got)
	}
}
