package fact_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/fact"
	"github.com/odango-chan/env-5gc-sim/internal/fixture"
	"github.com/odango-chan/env-5gc-sim/internal/testkit"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

func fixtureLock(t *testing.T) *fact.SchemaLock {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	lock, err := fact.LoadSchemaLock(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

func ownerNativeSetup(t *testing.T) (*world.Store, *fact.Reader) {
	t.Helper()
	seed := fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{
			{SUPI: "imsi-001", State: world.RegistrationRegistered, ContextPresent: true},
			{SUPI: "imsi-dereg", State: world.RegistrationDeregistered},
			{SUPI: "imsi-incoherent", State: world.RegistrationRegistered},
		},
		Sessions: []fixture.SessionSeed{
			{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1, SD: "000001"}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}},
			{SUPI: "imsi-001", PDUSessionID: 11, Lifecycle: world.SessionCreating, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1, SD: "000001"}},
			{SUPI: "imsi-001", PDUSessionID: 12, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1, SD: "000001"}, UPConnectionState: world.UPConnectionDeactivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 6}}},
		},
	}
	st, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	return store, fact.NewReader(store, fixtureLock(t))
}

func readOwnerNative(t *testing.T, r *fact.Reader, semantic string, subject contract.SubjectRef) contract.FactReadResult {
	t.Helper()
	res, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, req(semantic, subject))
	if ae != nil {
		t.Fatalf("%s: unexpected acceptance error %+v", semantic, ae.Spec)
	}
	return res
}

func ueSubject(supi string) contract.SubjectRef {
	return contract.SubjectRef{Kind: "UE", SUPI: supi}
}
func sessionSubject(supi string, id int) contract.SubjectRef {
	return contract.SubjectRef{Kind: "PDU_SESSION", SUPI: supi, PDUSessionID: id}
}

// TestOwnerNative_RegistrationStates exercises FOUND and KNOWN_NEGATIVE for
// the qualified registration state and confirms an unknown UE is KNOWN_ABSENT.
func TestOwnerNative_RegistrationStates(t *testing.T) {
	store, r := ownerNativeSetup(t)
	before := store.Handle().WorldRevision

	found := readOwnerNative(t, r, "UE_REGISTRATION", ueSubject("imsi-001"))
	if found.Spec.Resolution != "FOUND" || found.Spec.SourceFact.Spec.Value.RegistrationManagementState != "REGISTERED" {
		t.Fatalf("registered read = %+v", found.Spec)
	}
	negative := readOwnerNative(t, r, "UE_REGISTRATION", ueSubject("imsi-dereg"))
	if negative.Spec.Resolution != "KNOWN_NEGATIVE" || negative.Spec.SourceFact == nil || negative.Spec.SourceFact.Spec.Value == nil || negative.Spec.SourceFact.Spec.Value.RegistrationManagementState != "DEREGISTERED" {
		t.Fatalf("deregistered read = %+v", negative.Spec)
	}
	absent := readOwnerNative(t, r, "UE_REGISTRATION", ueSubject("imsi-unknown"))
	if absent.Spec.Resolution != "KNOWN_ABSENT" || absent.Spec.SourceFact == nil || absent.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("unknown read = %+v", absent.Spec)
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("registration read mutated world")
	}
	testkit.RecordEvidence(t, "ONR-01", map[string]any{"found": found, "knownNegative": negative, "knownAbsent": absent})
}

func TestOwnerNative_PduSessionActivityExactIdentityAndAbsence(t *testing.T) {
	seed := fixture.SeedSpec{
		Registrations: []fixture.RegistrationSeed{{SUPI: "imsi-001", State: world.RegistrationRegistered}, {SUPI: "imsi-002", State: world.RegistrationRegistered}},
		Sessions: []fixture.SessionSeed{
			{SUPI: "imsi-001", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}},
			{SUPI: "imsi-001", PDUSessionID: 11, Lifecycle: world.SessionCreating, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}},
			{SUPI: "imsi-001", PDUSessionID: 12, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}},
			{SUPI: "imsi-002", PDUSessionID: 10, Lifecycle: world.SessionEstablished, DNN: "internet", SNSSAI: world.SNSSAI{SST: 1}, UPConnectionState: world.UPConnectionActivated, RequiredFiveQI: 8, QoSFlows: []world.QoSFlowState{{QFI: 1, FiveQI: 8}}},
		},
		SessionActivities: []fixture.SessionActivitySeed{
			{SUPI: "imsi-001", PDUSessionID: 10, Active: true, ServiceClass: "video"},
			{SUPI: "imsi-001", PDUSessionID: 11, Active: true, ServiceClass: "music"},
			{SUPI: "imsi-002", PDUSessionID: 10, Active: false},
		},
	}
	st, err := fixture.Build(seed)
	if err != nil {
		t.Fatal(err)
	}
	store, err := world.NewStore(world.Handle{WorldRef: "world-1", WorldGeneration: "gen-1", SchedulerBindingRef: "sched-1"}, st)
	if err != nil {
		t.Fatal(err)
	}
	r := fact.NewReader(store, fixtureLock(t))

	found := readOwnerNative(t, r, "PDU_SESSION_ACTIVITY", sessionSubject("imsi-001", 10))
	value := found.Spec.SourceFact.Spec.Value
	if found.Spec.Resolution != "FOUND" || found.Spec.SourceFact.Spec.RecordFamily != "5gc.pdu_session_activity" || found.Spec.SourceFact.Spec.RecordType != "PduSessionActivityFact.v1" || value == nil || value.Active == nil || !*value.Active || value.ServiceClass != "video" {
		t.Fatalf("activity read = %+v", found.Spec)
	}
	inactive := readOwnerNative(t, r, "PDU_SESSION_ACTIVITY", sessionSubject("imsi-002", 10))
	if inactive.Spec.Resolution != "FOUND" || inactive.Spec.SourceFact.Spec.Value == nil || inactive.Spec.SourceFact.Spec.Value.Active == nil || *inactive.Spec.SourceFact.Spec.Value.Active || inactive.Spec.SourceFact.Spec.Value.ServiceClass != "" {
		t.Fatalf("explicit inactive activity must retain false: %+v", inactive.Spec)
	}
	secondSession := readOwnerNative(t, r, "PDU_SESSION_ACTIVITY", sessionSubject("imsi-001", 11))
	if secondSession.Spec.Resolution != "FOUND" || secondSession.Spec.SourceFact.Spec.Value == nil || secondSession.Spec.SourceFact.Spec.Value.Active == nil || !*secondSession.Spec.SourceFact.Spec.Value.Active || secondSession.Spec.SourceFact.Spec.Value.ServiceClass != "music" {
		t.Fatalf("activity keyed to second session was not independent: %+v", secondSession.Spec)
	}
	for _, subject := range []contract.SubjectRef{sessionSubject("imsi-001", 12), sessionSubject("imsi-unknown", 10)} {
		absent := readOwnerNative(t, r, "PDU_SESSION_ACTIVITY", subject)
		if absent.Spec.Resolution != "KNOWN_ABSENT" || absent.Spec.SourceFact == nil || absent.Spec.SourceFact.Spec.Value != nil {
			t.Fatalf("exact absent activity %s/%d = %+v", subject.SUPI, subject.PDUSessionID, absent.Spec)
		}
	}
	wrongScope := req("PDU_SESSION_ACTIVITY", ueSubject("imsi-001"))
	if _, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, wrongScope); ae == nil || ae.Spec.Code != "MALFORMED_REQUEST" {
		t.Fatalf("non-session scope accepted: %+v", ae)
	}
	indeterminate := fact.NewReader(store, fixtureLock(t), "PDU_SESSION_ACTIVITY")
	uncertain := readOwnerNative(t, indeterminate, "PDU_SESSION_ACTIVITY", sessionSubject("imsi-001", 10))
	if uncertain.Spec.Resolution != "INDETERMINATE" || uncertain.Spec.SourceFact != nil || uncertain.Spec.ReasonCode != "OWNER_BEHAVIOR_INDETERMINATE" {
		t.Fatalf("indeterminate activity = %+v", uncertain.Spec)
	}
	tooOld := req("PDU_SESSION_ACTIVITY", sessionSubject("imsi-001", 10))
	tooOld.Spec.ReadMode = contract.ReadMode{Mode: "AT_REVISION", Revision: "99"}
	unavailable, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, tooOld)
	if ae != nil {
		t.Fatal(ae)
	}
	if unavailable.Spec.Resolution != "UNAVAILABLE" || unavailable.Spec.ReasonCode != "REVISION_NOT_AVAILABLE" || unavailable.Spec.SourceFact != nil {
		t.Fatalf("unavailable activity = %+v", unavailable.Spec)
	}
	// The activity value is independent from lifecycle, QoS, and user-plane facts.
	creating := readOwnerNative(t, r, "PDU_SESSION", sessionSubject("imsi-001", 11))
	if creating.Spec.Resolution != "FOUND" || creating.Spec.SourceFact.Spec.Value.SMLifecycle != string(world.SessionCreating) {
		t.Fatalf("creating session evidence = %+v", creating.Spec)
	}
	testkit.RecordEvidence(t, "ONR-PDU-SESSION-ACTIVITY", map[string]any{"found": found, "inactive": inactive, "secondSession": secondSession, "knownAbsent": true, "indeterminate": uncertain})
}

// TestOwnerNative_RegistrationContext covers READY/CONSISTENT, the
// authoritative inconsistent state, and KNOWN_ABSENT for an unknown UE.
func TestOwnerNative_RegistrationContext(t *testing.T) {
	store, r := ownerNativeSetup(t)
	before := store.Handle().WorldRevision

	ready := readOwnerNative(t, r, "UE_REGISTRATION_CONTEXT", ueSubject("imsi-001"))
	v := ready.Spec.SourceFact.Spec.Value
	if ready.Spec.Resolution != "FOUND" || v.ContextState != "READY" || v.Consistency != "CONSISTENT" {
		t.Fatalf("ready context = %+v", ready.Spec)
	}
	if ready.Spec.SourceFact.Spec.RecordFamily != "5gc.registration_context" || ready.Spec.SourceFact.Spec.RecordType != "RegistrationContextFact.v1" {
		t.Fatalf("context record identity = %+v", ready.Spec.SourceFact.Spec)
	}
	inconsistent := readOwnerNative(t, r, "UE_REGISTRATION_CONTEXT", ueSubject("imsi-incoherent"))
	iv := inconsistent.Spec.SourceFact.Spec.Value
	if inconsistent.Spec.Resolution != "FOUND" || iv.ContextState != "NOT_READY" || iv.Consistency != "INCONSISTENT" {
		t.Fatalf("inconsistent context = %+v", inconsistent.Spec)
	}
	dereg := readOwnerNative(t, r, "UE_REGISTRATION_CONTEXT", ueSubject("imsi-dereg"))
	dv := dereg.Spec.SourceFact.Spec.Value
	if dereg.Spec.Resolution != "FOUND" || dv.ContextState != "NOT_READY" || dv.Consistency != "CONSISTENT" {
		t.Fatalf("deregistered context = %+v", dereg.Spec)
	}
	absent := readOwnerNative(t, r, "UE_REGISTRATION_CONTEXT", ueSubject("imsi-unknown"))
	if absent.Spec.Resolution != "KNOWN_ABSENT" || absent.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("unknown context = %+v", absent.Spec)
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("registration-context read mutated world")
	}
	testkit.RecordEvidence(t, "ONR-02", map[string]any{"ready": ready, "inconsistent": inconsistent, "deregistered": dereg, "knownAbsent": absent})
}

// TestOwnerNative_PDUSessionEstablishedAndQoS covers the extended PDU session
// value shape: lifecycle, derived established/qosSatisfied, required/resolved
// 5QI, and the installed QoS flow collection.
func TestOwnerNative_PDUSessionEstablishedAndQoS(t *testing.T) {
	store, r := ownerNativeSetup(t)
	before := store.Handle().WorldRevision

	satisfied := readOwnerNative(t, r, "PDU_SESSION", sessionSubject("imsi-001", 10))
	v := satisfied.Spec.SourceFact.Spec.Value
	if satisfied.Spec.Resolution != "FOUND" || v.SMLifecycle != "ESTABLISHED" || v.Established == nil || !*v.Established {
		t.Fatalf("established session = %+v", satisfied.Spec)
	}
	if v.QoSSatisfied == nil || !*v.QoSSatisfied || v.RequiredFiveQI == nil || *v.RequiredFiveQI != 8 || v.ResolvedFiveQI == nil || *v.ResolvedFiveQI != 8 {
		t.Fatalf("QoS view = %+v", v)
	}
	if len(v.QoSFlows) != 1 || v.QoSFlows[0].QFI != 1 || v.QoSFlows[0].FiveQI != 8 {
		t.Fatalf("QoS flows = %+v", v.QoSFlows)
	}

	unsatisfied := readOwnerNative(t, r, "PDU_SESSION", sessionSubject("imsi-001", 12))
	uv := unsatisfied.Spec.SourceFact.Spec.Value
	if uv.Established == nil || !*uv.Established || uv.QoSSatisfied == nil || *uv.QoSSatisfied || uv.RequiredFiveQI == nil || *uv.RequiredFiveQI != 8 || uv.ResolvedFiveQI == nil || *uv.ResolvedFiveQI != 6 {
		t.Fatalf("unsatisfied QoS view = %+v", uv)
	}

	creating := readOwnerNative(t, r, "PDU_SESSION", sessionSubject("imsi-001", 11))
	cv := creating.Spec.SourceFact.Spec.Value
	if creating.Spec.Resolution != "FOUND" || cv.SMLifecycle != "CREATING" || cv.Established == nil || *cv.Established || cv.QoSSatisfied == nil || *cv.QoSSatisfied {
		t.Fatalf("creating session = %+v", creating.Spec)
	}

	// The authoritative false must reach the wire, not be dropped by omitempty.
	raw, err := json.Marshal(cv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"established":false`) || !strings.Contains(string(raw), `"qosSatisfied":false`) {
		t.Fatalf("authoritative false dropped from wire value: %s", raw)
	}

	if store.Handle().WorldRevision != before {
		t.Fatal("PDU session read mutated world")
	}
	testkit.RecordEvidence(t, "ONR-03", map[string]any{"satisfied": satisfied, "unsatisfied": unsatisfied, "creating": creating})
}

// TestOwnerNative_UserPlaneConnectivity covers available true/false and the
// definite absence of a user-plane context.
func TestOwnerNative_UserPlaneConnectivity(t *testing.T) {
	store, r := ownerNativeSetup(t)
	before := store.Handle().WorldRevision

	available := readOwnerNative(t, r, "USER_PLANE_CONNECTIVITY", sessionSubject("imsi-001", 10))
	av := available.Spec.SourceFact.Spec.Value
	if available.Spec.Resolution != "FOUND" || av.Available == nil || !*av.Available {
		t.Fatalf("available = %+v", available.Spec)
	}
	deactivated := readOwnerNative(t, r, "USER_PLANE_CONNECTIVITY", sessionSubject("imsi-001", 12))
	dv := deactivated.Spec.SourceFact.Spec.Value
	if deactivated.Spec.Resolution != "FOUND" || dv.Available == nil || *dv.Available {
		t.Fatalf("deactivated = %+v", deactivated.Spec)
	}
	raw, _ := json.Marshal(dv)
	if !strings.Contains(string(raw), `"available":false`) {
		t.Fatalf("authoritative false dropped from connectivity wire value: %s", raw)
	}
	absent := readOwnerNative(t, r, "USER_PLANE_CONNECTIVITY", sessionSubject("imsi-001", 99))
	if absent.Spec.Resolution != "KNOWN_ABSENT" || absent.Spec.SourceFact == nil || absent.Spec.SourceFact.Spec.Value != nil {
		t.Fatalf("absent connectivity = %+v", absent.Spec)
	}
	if store.Handle().WorldRevision != before {
		t.Fatal("user-plane read mutated world")
	}
	testkit.RecordEvidence(t, "ONR-04", map[string]any{"available": available, "deactivated": deactivated, "knownAbsent": absent})
}

// TestOwnerNative_AbsentSessionIsDefiniteNegative proves an absent session
// resolves authoritatively (KNOWN_ABSENT with a SourceFact), never as an
// acceptance error, so a consumer can drive create convergence.
func TestOwnerNative_AbsentSessionIsDefiniteNegative(t *testing.T) {
	_, r := ownerNativeSetup(t)
	for _, semantic := range []string{"PDU_SESSION", "USER_PLANE_CONNECTIVITY", "PFCP_RESOURCE"} {
		res := readOwnerNative(t, r, semantic, sessionSubject("imsi-001", 77))
		if res.Spec.Resolution != "KNOWN_ABSENT" || res.Spec.SourceFact == nil || res.Spec.SourceFact.Spec.Resolution != "KNOWN_ABSENT" {
			t.Fatalf("%s absent = %+v", semantic, res.Spec)
		}
		if res.Spec.SourceFact.Spec.Value != nil {
			t.Fatalf("%s absent invented a value: %+v", semantic, res.Spec.SourceFact.Spec.Value)
		}
	}
	testkit.RecordEvidence(t, "ONR-05", map[string]any{"semantics": []string{"PDU_SESSION", "USER_PLANE_CONNECTIVITY", "PFCP_RESOURCE"}, "resolution": "KNOWN_ABSENT"})
}

// TestOwnerNative_StaleGenerationFailsClosed proves every extended read is
// fenced by worldGeneration.
func TestOwnerNative_StaleGenerationFailsClosed(t *testing.T) {
	_, r := ownerNativeSetup(t)
	cases := []struct {
		semantic string
		subject  contract.SubjectRef
	}{
		{"UE_REGISTRATION", ueSubject("imsi-001")},
		{"UE_REGISTRATION_CONTEXT", ueSubject("imsi-001")},
		{"PDU_SESSION", sessionSubject("imsi-001", 10)},
		{"USER_PLANE_CONNECTIVITY", sessionSubject("imsi-001", 10)},
	}
	for _, tc := range cases {
		q := contract.NewFactReadRequest("world-1", "gen-stale", tc.semantic, tc.subject)
		_, ae := r.Read(context.Background(), fact.AccessContext{AccessClass: fact.Ordinary}, q)
		if ae == nil || ae.Spec.Code != "WORLD_GENERATION_MISMATCH" {
			t.Fatalf("%s stale generation = %+v", tc.semantic, ae)
		}
	}
	testkit.RecordEvidence(t, "ONR-06", map[string]any{"staleGenerationRejected": true, "cases": len(cases)})
}

// TestOwnerNative_ValueShapeRoundTrip marshals every extended value and
// asserts the owner wire keys the consumer normalizes from.
func TestOwnerNative_ValueShapeRoundTrip(t *testing.T) {
	_, r := ownerNativeSetup(t)
	registrationContext, _ := json.Marshal(readOwnerNative(t, r, "UE_REGISTRATION_CONTEXT", ueSubject("imsi-001")).Spec.SourceFact.Spec.Value)
	if !strings.Contains(string(registrationContext), `"contextState":"READY"`) || !strings.Contains(string(registrationContext), `"consistency":"CONSISTENT"`) {
		t.Fatalf("registration context wire shape = %s", registrationContext)
	}
	session, _ := json.Marshal(readOwnerNative(t, r, "PDU_SESSION", sessionSubject("imsi-001", 10)).Spec.SourceFact.Spec.Value)
	for _, want := range []string{`"smLifecycle":"ESTABLISHED"`, `"established":true`, `"qosSatisfied":true`, `"required5qi":8`, `"resolved5qi":8`, `"qosFlows":[{"qfi":1,"fiveQi":8}]`} {
		if !strings.Contains(string(session), want) {
			t.Fatalf("PDU session wire shape missing %s: %s", want, session)
		}
	}
	connectivity, _ := json.Marshal(readOwnerNative(t, r, "USER_PLANE_CONNECTIVITY", sessionSubject("imsi-001", 10)).Spec.SourceFact.Spec.Value)
	if !strings.Contains(string(connectivity), `"available":true`) {
		t.Fatalf("connectivity wire shape = %s", connectivity)
	}
	testkit.RecordEvidence(t, "ONR-07", map[string]any{"registrationContext": json.RawMessage(registrationContext), "pduSession": json.RawMessage(session), "connectivity": json.RawMessage(connectivity)})
}
