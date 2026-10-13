package fact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type AccessClass string

const (
	Ordinary      AccessClass = "ORDINARY"
	EvaluatorOnly AccessClass = "EVALUATOR_ONLY"
)

type AccessContext struct{ AccessClass AccessClass }

type SchemaDigestSource interface{ DigestForPath(string) (string, bool) }
type SchemaLock struct {
	Roots []struct {
		Path   string `json:"path"`
		Digest string `json:"digest"`
	} `json:"roots"`
}

func LoadSchemaLock(path string) (*SchemaLock, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l SchemaLock
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	return &l, nil
}
func (l *SchemaLock) DigestForPath(path string) (string, bool) {
	for _, r := range l.Roots {
		if r.Path == path {
			return r.Digest, true
		}
	}
	return "", false
}

type Reader struct {
	store   *world.Store
	digests SchemaDigestSource
	// indeterminate lists fact semantics the deployment-private behavior
	// fixture reports as INDETERMINATE: a present, fenced, authoritative
	// "cannot be decided" result with a reason code. It never authors a value.
	indeterminate map[string]bool
}

func NewReader(store *world.Store, digests SchemaDigestSource, indeterminate ...string) *Reader {
	reader := &Reader{store: store, digests: digests}
	if len(indeterminate) > 0 {
		reader.indeterminate = make(map[string]bool, len(indeterminate))
		for _, semantic := range indeterminate {
			reader.indeterminate[semantic] = true
		}
	}
	return reader
}

func (r *Reader) Read(ctx context.Context, access AccessContext, req contract.FactReadRequest) (contract.FactReadResult, *contract.FactReadAcceptanceError) {
	if err := ctx.Err(); err != nil {
		return contract.FactReadResult{}, r.err(req, "MALFORMED_REQUEST", err.Error())
	}
	h := r.store.Handle()
	if req.Spec.WorldRef != h.WorldRef {
		return contract.FactReadResult{}, r.err(req, "WORLD_NOT_FOUND", "worldRef mismatch")
	}
	if req.Spec.WorldGeneration != h.WorldGeneration {
		return contract.FactReadResult{}, r.err(req, "WORLD_GENERATION_MISMATCH", "generation mismatch")
	}
	snap := r.store.Snapshot()
	rev := strconv.FormatUint(snap.Handle.WorldRevision, 10)
	if r.indeterminate[req.Spec.FactSemantic] {
		// Owner behavior fixture: the fact is genuinely present but cannot be
		// decided. The result carries the world fence and a reason code, and no
		// source fact, so consumers must keep the uncertainty instead of reading
		// a definite value.
		base := contract.FactReadResult{APIVersion: contract.APIVersion, Kind: "FiveGCSimFactReadResult", ContractVersion: contract.ContractVersion, Spec: contract.FactReadResultSpec{
			WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration, FactSemantic: req.Spec.FactSemantic,
			SubjectRef: req.Spec.SubjectRef, Resolution: "INDETERMINATE", ReasonCode: "OWNER_BEHAVIOR_INDETERMINATE",
			Summary:                "owner behavior fixture: the fact semantic is declared indeterminate for this world",
			EvaluatedWorldRevision: rev, CorrelationRefs: canonicalRefs(req.Spec.CorrelationRefs),
		}}
		return base, nil
	}
	base := contract.FactReadResult{APIVersion: contract.APIVersion, Kind: "FiveGCSimFactReadResult", ContractVersion: contract.ContractVersion, Spec: contract.FactReadResultSpec{WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration, FactSemantic: req.Spec.FactSemantic, SubjectRef: req.Spec.SubjectRef, EvaluatedWorldRevision: rev, CorrelationRefs: canonicalRefs(req.Spec.CorrelationRefs)}}
	if req.Spec.ReadMode.Mode == "AT_REVISION" && req.Spec.ReadMode.Revision != rev {
		base.Spec.Resolution = "UNAVAILABLE"
		wanted, parseErr := strconv.ParseUint(req.Spec.ReadMode.Revision, 10, 64)
		if parseErr != nil {
			base.Spec.ReasonCode = "REVISION_NOT_AVAILABLE"
		} else if wanted < snap.Handle.WorldRevision {
			base.Spec.ReasonCode = "REVISION_NOT_RETAINED"
		} else {
			base.Spec.ReasonCode = "REVISION_NOT_AVAILABLE"
		}
		return base, nil
	}
	resolution := "KNOWN_ABSENT"
	family := ""
	recordType := ""
	var value *contract.FactValue
	switch req.Spec.FactSemantic {
	case "UE_REGISTRATION":
		family, recordType = "5gc.registration", "RegistrationFact.v1"
		st, ok := snap.State.Registrations[req.Spec.SubjectRef.SUPI]
		if ok {
			if st.State == world.RegistrationRegistered {
				resolution = "FOUND"
			} else {
				resolution = "KNOWN_NEGATIVE"
			}
			value = &contract.FactValue{RegistrationManagementState: string(st.State)}
		}
	case "UE_REGISTRATION_CONTEXT":
		family, recordType = "5gc.registration_context", "RegistrationContextFact.v1"
		st, ok := snap.State.Registrations[req.Spec.SubjectRef.SUPI]
		if ok {
			resolution = "FOUND"
			value = &contract.FactValue{ContextState: string(st.ContextState()), Consistency: string(st.Consistency())}
		}
	case "PDU_SESSION":
		family, recordType = "5gc.pdu_session", "PduSessionFact.v1"
		key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
		if st, ok := snap.State.Sessions[key]; ok {
			resolution = "FOUND"
			established, satisfied := st.Established(), st.QoSSatisfied()
			v := &contract.FactValue{SUPI: st.SUPI, PDUSessionID: st.PDUSessionID, SMLifecycle: string(st.Lifecycle), DNN: st.DNN, SNSSAI: &contract.SNSSAI{SST: st.SNSSAI.SST, SD: st.SNSSAI.SD}, UPConnectionState: string(st.UPConnectionState), Established: &established, QoSSatisfied: &satisfied}
			if st.RequiredFiveQI > 0 {
				required := st.RequiredFiveQI
				v.RequiredFiveQI = &required
			}
			if resolved := st.ResolvedFiveQI(); resolved > 0 {
				v.ResolvedFiveQI = &resolved
			}
			for _, f := range st.SortedQoSFlows() {
				v.QoSFlows = append(v.QoSFlows, contract.QoSFlowSummary{QFI: f.QFI, FiveQI: f.FiveQI})
			}
			value = v
		}
	case "USER_PLANE_CONNECTIVITY":
		family, recordType = "5gc.user_plane_connectivity", "UserPlaneConnectivityFact.v1"
		key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
		if st, ok := snap.State.Sessions[key]; ok {
			resolution = "FOUND"
			available := st.UserPlaneAvailable()
			value = &contract.FactValue{Available: &available}
		}
	case "PDU_SESSION_ACTIVITY":
		family, recordType = "5gc.pdu_session_activity", "PduSessionActivityFact.v1"
		if req.Spec.SubjectRef.Kind != "PDU_SESSION" || req.Spec.SubjectRef.SUPI == "" || req.Spec.SubjectRef.PDUSessionID <= 0 {
			return contract.FactReadResult{}, r.err(req, "MALFORMED_REQUEST", "PDU_SESSION_ACTIVITY requires an exact PDU_SESSION subject")
		}
		key := world.SessionActivityKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
		if _, exists := snap.State.Sessions[world.SessionKey{SUPI: key.SUPI, PDUSessionID: key.PDUSessionID}]; exists {
			if activity, present := snap.State.SessionActivities[key]; present {
				resolution = "FOUND"
				active := activity.Active
				value = &contract.FactValue{Active: &active, ServiceClass: activity.ServiceClass}
			} else {
				resolution = "KNOWN_ABSENT"
			}
		}
	case "PFCP_RESOURCE":
		family, recordType = "5gc.pfcp_resource", "PfcpResourceFact.v1"
		key := world.SessionKey{SUPI: req.Spec.SubjectRef.SUPI, PDUSessionID: req.Spec.SubjectRef.PDUSessionID}
		resources := world.ResourcesFor(snap.State, key)
		if len(resources) > 0 {
			resolution = "FOUND"
			sums := make([]contract.PFCPResourceSummary, 0, len(resources))
			for _, res := range resources {
				sums = append(sums, contract.PFCPResourceSummary{PFCPResourceRef: res.PFCPResourceRef, Lifecycle: string(res.Lifecycle)})
			}
			value = &contract.FactValue{ResourceCount: len(sums), Resources: sums}
		}
	case "TRANSFER_PARTICIPANTS":
		family, recordType = "5gc.transfer_participants", "TransferParticipantsFact.v1"
		members, ready := participantMembers(snap.State, req.Spec.SubjectRef)
		available := ready
		if ready {
			resolution = "FOUND"
		} else {
			resolution = "KNOWN_NEGATIVE"
		}
		value = &contract.FactValue{Available: &available, Members: members}
	case "VIRTUAL_GROUP":
		family, recordType = "5gc.virtual_group", "VirtualGroupFact.v1"
		group, ok := findVirtualGroup(snap.State, req.Spec.SubjectRef)
		if ok {
			resolution = "FOUND"
			assigned := group.State == "MEMBERS_ASSIGNED"
			members := make([]contract.MemberEndpoint, 0, len(group.Members))
			for _, member := range group.Members {
				members = append(members, contract.MemberEndpoint{IMSI: member.SUPI, IP: member.IP})
			}
			value = &contract.FactValue{
				TransferID: group.TransferID, GroupID: group.GroupID, GroupState: group.State,
				Members: members, MembersAssigned: &assigned,
			}
		}
	case "TRANSFER_QOS":
		family, recordType = "5gc.transfer_qos", "TransferQoSFact.v1"
		group, ok := snap.State.VirtualGroups[req.Spec.SubjectRef.TransferID]
		if ok {
			resolution = "FOUND"
			state := group.QoSBoostState
			if state == "" {
				state = "NOT_COMMITTED"
			}
			value = &contract.FactValue{TransferID: group.TransferID, GroupID: group.GroupID, QoSBoostState: state}
		}
	default:
		return contract.FactReadResult{}, r.err(req, "UNSUPPORTED_FACT_SEMANTIC", "unsupported semantic")
	}
	factRef := stableFactRef(snap.Handle, recordType, req.Spec.SubjectRef, resolution, access, req.Spec.CorrelationRefs)
	digest, ok := r.digests.DigestForPath("fivegc-sim-source-fact.schema.yaml")
	if !ok {
		return contract.FactReadResult{}, r.err(req, "MALFORMED_REQUEST", "source-fact schema digest unavailable")
	}
	sf := contract.SourceFact{APIVersion: contract.APIVersion, Kind: "FiveGCSimSourceFact", ContractVersion: contract.ContractVersion, Spec: contract.SourceFactSpec{SourceAuthority: "env-5gc-sim", FactRef: factRef, SchemaRef: "fivegc-sim-source-fact.schema.yaml", SchemaDigest: digest, RecordFamily: family, RecordType: recordType, WorldRef: snap.Handle.WorldRef, WorldGeneration: snap.Handle.WorldGeneration, WorldRevision: rev, SubjectRef: req.Spec.SubjectRef, Resolution: resolution, AccessClass: string(access.AccessClass), Value: value, CorrelationRefs: canonicalRefs(req.Spec.CorrelationRefs)}}
	b, _ := json.Marshal(sf)
	parsed, _ := contractcodec.ParseJSON(b)
	cd, _ := contractcodec.SourceFactContentDigest(parsed)
	sf.Spec.ContentDigest = cd
	base.Spec.Resolution = resolution
	base.Spec.SourceFact = &sf
	return base, nil
}

func participantMembers(st world.State, subject contract.SubjectRef) ([]contract.MemberEndpoint, bool) {
	if subject.Kind != "TRANSFER_PARTICIPANTS" || subject.SenderSUPI == "" || len(subject.ReceiverSUPIs) == 0 {
		return nil, false
	}
	supis := append([]string{subject.SenderSUPI}, subject.ReceiverSUPIs...)
	seen := map[string]struct{}{}
	members := make([]contract.MemberEndpoint, 0, len(supis))
	for _, supi := range supis {
		if _, duplicate := seen[supi]; duplicate {
			return nil, false
		}
		seen[supi] = struct{}{}
		registration, ok := st.Registrations[supi]
		if !ok || registration.State != world.RegistrationRegistered || registration.EndpointIP == "" {
			return nil, false
		}
		members = append(members, contract.MemberEndpoint{IMSI: supi, IP: registration.EndpointIP})
	}
	return members, true
}

func findVirtualGroup(st world.State, subject contract.SubjectRef) (world.VirtualGroupState, bool) {
	if subject.TransferID != "" {
		group, ok := st.VirtualGroups[subject.TransferID]
		if ok && (subject.GroupID == "" || subject.GroupID == group.GroupID) {
			return group, true
		}
	}
	if subject.GroupID != "" {
		for _, group := range st.VirtualGroups {
			if group.GroupID == subject.GroupID {
				return group, true
			}
		}
	}
	return world.VirtualGroupState{}, false
}

func (r *Reader) err(req contract.FactReadRequest, code, summary string) *contract.FactReadAcceptanceError {
	semantic := req.Spec.FactSemantic
	switch semantic {
	case "UE_REGISTRATION", "UE_REGISTRATION_CONTEXT", "PDU_SESSION", "PDU_SESSION_ACTIVITY", "USER_PLANE_CONNECTIVITY", "PFCP_RESOURCE", "TRANSFER_PARTICIPANTS", "VIRTUAL_GROUP", "TRANSFER_QOS":
	default:
		semantic = ""
	}
	return &contract.FactReadAcceptanceError{APIVersion: contract.APIVersion, Kind: "FiveGCSimFactReadAcceptanceError", ContractVersion: contract.ContractVersion, Spec: contract.FactReadAcceptanceErrorSpec{Code: code, WorldRef: req.Spec.WorldRef, WorldGeneration: req.Spec.WorldGeneration, FactSemantic: semantic, Summary: summary, CorrelationRefs: canonicalRefs(req.Spec.CorrelationRefs)}}
}
func stableFactRef(h world.Handle, recordType string, subject contract.SubjectRef, resolution string, access AccessContext, refs []contract.ExplicitRef) string {
	payload := struct {
		W, G       string
		R          uint64
		T          string
		S          contract.SubjectRef
		Resolution string
		Access     string
		Refs       []contract.ExplicitRef
	}{h.WorldRef, h.WorldGeneration, h.WorldRevision, recordType, subject, resolution, string(access.AccessClass), canonicalRefs(refs)}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return "fact-" + hex.EncodeToString(sum[:16])
}
func canonicalRefs(in []contract.ExplicitRef) []contract.ExplicitRef {
	out := append([]contract.ExplicitRef(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Authority != b.Authority {
			return a.Authority < b.Authority
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.Ref < b.Ref
	})
	return out
}

var _ = fmt.Sprintf
