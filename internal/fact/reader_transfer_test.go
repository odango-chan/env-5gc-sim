package fact_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func transferFactReader(t *testing.T) (*world.Store, *fact.Reader) {
	t.Helper()
	st, err := fixture.Build(fixture.SeedSpec{Registrations: []fixture.RegistrationSeed{
		{SUPI: "001019876543210", State: world.RegistrationRegistered, ContextPresent: true},
		{SUPI: "001019876543211", State: world.RegistrationRegistered, ContextPresent: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	st.EdgeCaches["tr-1"] = world.EdgeCacheState{TransferID: "tr-1", State: "READY"}
	st.VirtualGroups["tr-1"] = world.VirtualGroupState{
		TransferID: "tr-1", GroupID: "vg-00000001-001", State: "MEMBERS_ASSIGNED",
		SenderSUPI: "001019876543210", ReceiverSUPIs: []string{"001019876543211"},
		Members: []world.MemberEndpoint{
			{SUPI: "001019876543210", IP: world.EndpointForSUPI("001019876543210")},
			{SUPI: "001019876543211", IP: world.EndpointForSUPI("001019876543211")},
		},
		BaselineFiveQI: 7, QoSBoostState: "COMMITTED",
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	lock, err := fact.LoadSchemaLock(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store, fact.NewReader(store, lock)
}

func TestTransferParticipantsComeFromCurrentWorld(t *testing.T) {
	store, r := transferFactReader(t)
	before := store.Handle().WorldRevision
	q := contract.NewFactReadRequest("world-1", "gen-1", "TRANSFER_PARTICIPANTS", contract.SubjectRef{
		Kind: "TRANSFER_PARTICIPANTS", SenderSUPI: "001019876543210", ReceiverSUPIs: []string{"001019876543211"},
	})
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, q)
	if ae != nil || res.Spec.Resolution != "FOUND" || res.Spec.SourceFact == nil || res.Spec.SourceFact.Spec.Value == nil {
		t.Fatalf("participants=%+v ae=%+v", res, ae)
	}
	members := res.Spec.SourceFact.Spec.Value.Members
	if len(members) != 2 || members[0].IP != world.EndpointForSUPI(members[0].IMSI) || members[1].IP != world.EndpointForSUPI(members[1].IMSI) {
		t.Fatalf("members=%+v", members)
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("participant read mutated world")
	}
}

func TestVirtualGroupAndTransferQoSFactsAreOwnerNative(t *testing.T) {
	_, r := transferFactReader(t)
	vg, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, contract.NewFactReadRequest(
		"world-1", "gen-1", "VIRTUAL_GROUP", contract.SubjectRef{Kind: "TRANSFER", TransferID: "tr-1"},
	))
	if ae != nil || vg.Spec.Resolution != "FOUND" || vg.Spec.SourceFact == nil {
		t.Fatalf("vg=%+v ae=%+v", vg, ae)
	}
	v := vg.Spec.SourceFact.Spec.Value
	if v.TransferID != "tr-1" || v.GroupID != "vg-00000001-001" || v.GroupState != "MEMBERS_ASSIGNED" || v.MembersAssigned == nil || !*v.MembersAssigned || len(v.Members) != 2 {
		t.Fatalf("vg value=%+v", v)
	}

	qos, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, contract.NewFactReadRequest(
		"world-1", "gen-1", "TRANSFER_QOS", contract.SubjectRef{Kind: "TRANSFER", TransferID: "tr-1"},
	))
	if ae != nil || qos.Spec.Resolution != "FOUND" || qos.Spec.SourceFact == nil || qos.Spec.SourceFact.Spec.Value.QoSBoostState != "COMMITTED" {
		t.Fatalf("qos=%+v ae=%+v", qos, ae)
	}
}
