package binding

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

const serviceFabricC3FixtureCommit = "b4e544a2741512da3b813d87546a65ab6cf9af88"

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate binding testdata")
	}
	return filepath.Join(filepath.Dir(file), "testdata", "service-fabric-v1alpha1", name)
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(fixturePath(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestC3ConsumerSnapshotMapsPFCPDelivery(t *testing.T) {
	if serviceFabricC3FixtureCommit == "" {
		t.Fatal("owner fixture commit must be pinned")
	}
	expected := Context{
		WorldRef: "world-1",
		WorldGeneration: "gen-1",
		EnvironmentRef: "env-1",
		EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1",
		ConnectionRef: "fabric-conn-1",
	}
	meta, candidate, err := DecodeC3Delivery(readFixture(t, "c3-delivery.valid.json"), expected)
	if err != nil {
		t.Fatal(err)
	}
	if meta.DeliveryAttemptRef != "attempt-1" || meta.MessageRef != "msg-1" || meta.EndpointRef != "upf-sim" {
		t.Fatalf("bad delivery metadata %+v", meta)
	}
	if candidate.SourceRef != "smf-sim" || candidate.DestinationRef != "upf-sim" {
		t.Fatalf("bad endpoint mapping %+v", candidate)
	}
	msg, ok := candidate.Message.(pfcp.SessionEstablishmentRequest)
	if !ok {
		t.Fatalf("unexpected PFCP type %T", candidate.Message)
	}
	if msg.TransactionRef != "pfcp-tx-1" ||
		msg.BackendOperationRef != "op-1" ||
		msg.Fence.WorldRef != "world-1" ||
		msg.Fence.WorldGeneration != "gen-1" ||
		msg.SUPI != "imsi-001" ||
		msg.PDUSessionID != 10 ||
		msg.PFCPResourceRef != "pfcp-1" {
		t.Fatalf("bad PFCP mapping %+v", msg)
	}
}

func TestC3ConsumerRejectsEnvironmentFenceMismatch(t *testing.T) {
	expected := Context{
		WorldRef: "world-1",
		WorldGeneration: "gen-1",
		EnvironmentRef: "env-other",
		EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1",
	}
	if _, _, err := DecodeC3Delivery(readFixture(t, "c3-delivery.valid.json"), expected); err == nil {
		t.Fatal("Environment ref mismatch unexpectedly accepted")
	}
	expected.EnvironmentRef = "env-1"
	expected.EnvironmentGeneration = "gen-2"
	if _, _, err := DecodeC3Delivery(readFixture(t, "c3-delivery.valid.json"), expected); err == nil {
		t.Fatal("Environment generation mismatch unexpectedly accepted")
	}
}

func TestC3AckEncodingMatchesOwnerIdentity(t *testing.T) {
	expected := Context{EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1"}
	meta := DeliveryMetadata{DeliveryAttemptRef: "attempt-1", MessageRef: "msg-1", EndpointRef: "upf-sim"}
	raw, err := EncodeC3Ack(meta, expected, "upf-receipt-1")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	spec := got["spec"].(map[string]any)
	if got["apiVersion"] != C3APIVersion ||
		got["kind"] != "SimulatedDeliveryAck" ||
		got["contractVersion"] != C3ContractVersion ||
		spec["deliveryAttemptRef"] != "attempt-1" ||
		spec["messageRef"] != "msg-1" ||
		spec["endpointRef"] != "upf-sim" ||
		spec["environmentRef"] != "env-1" ||
		spec["environmentGeneration"] != "gen-1" ||
		spec["ackStatus"] != "ACKNOWLEDGED" {
		t.Fatalf("bad ACK payload %s", raw)
	}
}

func TestC3AckReplayCacheKeepsFirstAck(t *testing.T) {
	cache := NewAckReplayCache()
	first := []byte(`{"ack":"first"}`)
	second := []byte(`{"ack":"second"}`)
	got, inserted := cache.PutIfAbsent("attempt-1", first)
	if !inserted || string(got) != string(first) {
		t.Fatalf("first insert failed: inserted=%v got=%s", inserted, got)
	}
	got, inserted = cache.PutIfAbsent("attempt-1", second)
	if inserted || string(got) != string(first) {
		t.Fatalf("replay changed ACK: inserted=%v got=%s", inserted, got)
	}
	cache.Reset()
	if _, ok := cache.Get("attempt-1"); ok {
		t.Fatal("reset retained old-generation ACK")
	}
}

func TestFabricBindingContextKeepsWorldAndEnvironmentDistinct(t *testing.T) {
	h := world.Handle{
		WorldRef: "world-1",
		WorldGeneration: "gen-7",
		SchedulerBindingRef: "sched-7",
	}
	got := FabricBindingContext(h, "env-1", "fabric-conn")
	if got.WorldRef != "world-1" ||
		got.EnvironmentRef != "env-1" ||
		got.WorldGeneration != "gen-7" ||
		got.EnvironmentGeneration != "gen-7" ||
		got.SchedulerBindingRef != "sched-7" {
		t.Fatalf("bad Fabric binding context %+v", got)
	}
	if got.WorldRef == got.EnvironmentRef {
		t.Fatal("test requires distinct worldRef and environmentRef")
	}
}
