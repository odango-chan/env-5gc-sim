package contract

const (
	APIVersion      = "connectionagent.io/v1alpha1"
	ContractVersion = "v1"
)

type ExplicitRef struct {
	Authority string `json:"authority"`
	Type      string `json:"type"`
	Ref       string `json:"ref"`
}

type SNSSAI struct {
	SST int    `json:"sst"`
	SD  string `json:"sd,omitempty"`
}

type SubjectRef struct {
	Kind            string   `json:"kind"`
	SUPI            string   `json:"supi,omitempty"`
	PDUSessionID    int      `json:"pduSessionId,omitempty"`
	PFCPResourceRef string   `json:"pfcpResourceRef,omitempty"`
	TransferID      string   `json:"transferId,omitempty"`
	GroupID         string   `json:"groupId,omitempty"`
	SenderSUPI      string   `json:"senderSupi,omitempty"`
	ReceiverSUPIs   []string `json:"receiverSupis,omitempty"`
}

type SchedulerWaitBudget struct {
	SchedulerBindingRef string `json:"schedulerBindingRef"`
	LogicalDuration     string `json:"logicalDuration"`
}

type World struct {
	APIVersion      string    `json:"apiVersion"`
	Kind            string    `json:"kind"`
	ContractVersion string    `json:"contractVersion"`
	Spec            WorldSpec `json:"spec"`
}

type WorldSpec struct {
	SourceAuthority     string `json:"sourceAuthority"`
	WorldRef            string `json:"worldRef"`
	WorldGeneration     string `json:"worldGeneration"`
	WorldRevision       string `json:"worldRevision"`
	SchedulerBindingRef string `json:"schedulerBindingRef"`
}

type ReadMode struct {
	Mode     string `json:"mode"`
	Revision string `json:"revision,omitempty"`
}

type FactReadRequest struct {
	APIVersion      string              `json:"apiVersion"`
	Kind            string              `json:"kind"`
	ContractVersion string              `json:"contractVersion"`
	Spec            FactReadRequestSpec `json:"spec"`
}

type FactReadRequestSpec struct {
	WorldRef        string        `json:"worldRef"`
	WorldGeneration string        `json:"worldGeneration"`
	FactSemantic    string        `json:"factSemantic"`
	SubjectRef      SubjectRef    `json:"subjectRef"`
	ReadMode        ReadMode      `json:"readMode"`
	CorrelationRefs []ExplicitRef `json:"correlationRefs,omitempty"`
}

type FactReadResult struct {
	APIVersion      string             `json:"apiVersion"`
	Kind            string             `json:"kind"`
	ContractVersion string             `json:"contractVersion"`
	Spec            FactReadResultSpec `json:"spec"`
}

type FactReadResultSpec struct {
	WorldRef               string        `json:"worldRef"`
	WorldGeneration        string        `json:"worldGeneration"`
	FactSemantic           string        `json:"factSemantic"`
	SubjectRef             SubjectRef    `json:"subjectRef"`
	Resolution             string        `json:"resolution"`
	EvaluatedWorldRevision string        `json:"evaluatedWorldRevision"`
	ReasonCode             string        `json:"reasonCode,omitempty"`
	Summary                string        `json:"summary,omitempty"`
	SourceFact             *SourceFact   `json:"sourceFact,omitempty"`
	CorrelationRefs        []ExplicitRef `json:"correlationRefs,omitempty"`
}

type FactReadAcceptanceError struct {
	APIVersion      string                      `json:"apiVersion"`
	Kind            string                      `json:"kind"`
	ContractVersion string                      `json:"contractVersion"`
	Spec            FactReadAcceptanceErrorSpec `json:"spec"`
}

type FactReadAcceptanceErrorSpec struct {
	Code            string        `json:"code"`
	WorldRef        string        `json:"worldRef,omitempty"`
	WorldGeneration string        `json:"worldGeneration,omitempty"`
	FactSemantic    string        `json:"factSemantic,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	CorrelationRefs []ExplicitRef `json:"correlationRefs,omitempty"`
}

type SourceFact struct {
	APIVersion      string         `json:"apiVersion"`
	Kind            string         `json:"kind"`
	ContractVersion string         `json:"contractVersion"`
	Spec            SourceFactSpec `json:"spec"`
}

type SourceFactSpec struct {
	SourceAuthority string        `json:"sourceAuthority"`
	FactRef         string        `json:"factRef"`
	MaterialRef     string        `json:"materialRef,omitempty"`
	SchemaRef       string        `json:"schemaRef"`
	SchemaDigest    string        `json:"schemaDigest"`
	RecordFamily    string        `json:"recordFamily"`
	RecordType      string        `json:"recordType"`
	WorldRef        string        `json:"worldRef"`
	WorldGeneration string        `json:"worldGeneration"`
	WorldRevision   string        `json:"worldRevision"`
	SubjectRef      SubjectRef    `json:"subjectRef"`
	Resolution      string        `json:"resolution"`
	AccessClass     string        `json:"accessClass"`
	Value           *FactValue    `json:"value,omitempty"`
	CorrelationRefs []ExplicitRef `json:"correlationRefs,omitempty"`
	ContentDigest   string        `json:"contentDigest,omitempty"`
}

// FactValue is the owner-native typed value carried by a FiveGCSimSourceFact.
// Optional boolean views are pointers so an authoritative false is emitted
// on the wire instead of being dropped by omitempty.
type MemberEndpoint struct {
	IMSI string `json:"imsi"`
	IP   string `json:"ip"`
}

type FactValue struct {
	RegistrationManagementState string                `json:"registrationManagementState,omitempty"`
	ContextState                string                `json:"contextState,omitempty"`
	Consistency                 string                `json:"consistency,omitempty"`
	SUPI                        string                `json:"supi,omitempty"`
	PDUSessionID                int                   `json:"pduSessionId,omitempty"`
	SMLifecycle                 string                `json:"smLifecycle,omitempty"`
	DNN                         string                `json:"dnn,omitempty"`
	SNSSAI                      *SNSSAI               `json:"sNssai,omitempty"`
	UPConnectionState           string                `json:"upConnectionState,omitempty"`
	Established                 *bool                 `json:"established,omitempty"`
	QoSSatisfied                *bool                 `json:"qosSatisfied,omitempty"`
	RequiredFiveQI              *int                  `json:"required5qi,omitempty"`
	ResolvedFiveQI              *int                  `json:"resolved5qi,omitempty"`
	QoSFlows                    []QoSFlowSummary      `json:"qosFlows,omitempty"`
	Available                   *bool                 `json:"available,omitempty"`
	ResourceCount               int                   `json:"resourceCount,omitempty"`
	Resources                   []PFCPResourceSummary `json:"resources,omitempty"`
	TransferID                  string                `json:"transferId,omitempty"`
	GroupID                     string                `json:"groupId,omitempty"`
	GroupState                  string                `json:"groupState,omitempty"`
	Members                     []MemberEndpoint      `json:"members,omitempty"`
	MembersAssigned             *bool                 `json:"membersAssigned,omitempty"`
	QoSBoostState               string                `json:"qosBoostState,omitempty"`
	EdgeCacheState              string                `json:"edgeCacheState,omitempty"`
	Active                      *bool                 `json:"active,omitempty"`
	ServiceClass                string                `json:"serviceClass,omitempty"`
}

// QoSFlowSummary is one installed QoS flow: a QFI plus the 5QI installed for it.
type QoSFlowSummary struct {
	QFI    int `json:"qfi"`
	FiveQI int `json:"fiveQi"`
}

type PFCPResourceSummary struct {
	PFCPResourceRef string `json:"pfcpResourceRef"`
	Lifecycle       string `json:"lifecycle"`
}

type OperationRequest struct {
	APIVersion      string               `json:"apiVersion"`
	Kind            string               `json:"kind"`
	ContractVersion string               `json:"contractVersion"`
	Spec            OperationRequestSpec `json:"spec"`
}

type OperationRequestSpec struct {
	WorldRef              string              `json:"worldRef"`
	WorldGeneration       string              `json:"worldGeneration"`
	ExpectedWorldRevision string              `json:"expectedWorldRevision,omitempty"`
	OperationSemantic     string              `json:"operationSemantic"`
	SubjectRef            SubjectRef          `json:"subjectRef"`
	Params                *OperationParams    `json:"params,omitempty"`
	ResponseWaitBudget    SchedulerWaitBudget `json:"responseWaitBudget"`
	CallerCorrelationRefs []ExplicitRef       `json:"callerCorrelationRefs,omitempty"`
}

type OperationParams struct {
	DNN             string           `json:"dnn,omitempty"`
	SNSSAI          *SNSSAI          `json:"sNssai,omitempty"`
	FiveQI          int              `json:"fiveQi,omitempty"`
	SenderSUPI      string           `json:"senderSupi,omitempty"`
	ReceiverSUPIs   []string         `json:"receiverSupis,omitempty"`
	DurationSeconds int              `json:"durationSeconds,omitempty"`
	Members         []MemberEndpoint `json:"members,omitempty"`
}

type OperationOutput struct {
	GroupID string           `json:"groupId,omitempty"`
	Members []MemberEndpoint `json:"members,omitempty"`
}

type OperationResult struct {
	APIVersion      string              `json:"apiVersion"`
	Kind            string              `json:"kind"`
	ContractVersion string              `json:"contractVersion"`
	Spec            OperationResultSpec `json:"spec"`
}

type OperationResultSpec struct {
	BackendOperationRef     string                         `json:"backendOperationRef"`
	OperationSemantic       string                         `json:"operationSemantic"`
	SubjectRef              SubjectRef                     `json:"subjectRef"`
	WorldRef                string                         `json:"worldRef"`
	WorldGeneration         string                         `json:"worldGeneration"`
	StartWorldRevision      string                         `json:"startWorldRevision"`
	EndWorldRevision        string                         `json:"endWorldRevision"`
	ResultCode              string                         `json:"resultCode"`
	BackendEffectDispatch   string                         `json:"backendEffectDispatch"`
	ReasonCode              string                         `json:"reasonCode,omitempty"`
	Summary                 string                         `json:"summary,omitempty"`
	CallerCorrelationRefs   []ExplicitRef                  `json:"callerCorrelationRefs,omitempty"`
	ProtocolTransactionRefs []string                       `json:"protocolTransactionRefs,omitempty"`
	ProtocolTransactions    []OperationProtocolTransaction `json:"protocolTransactions,omitempty"`
	SourceFactRefs          []string                       `json:"sourceFactRefs,omitempty"`
	Output                  *OperationOutput               `json:"output,omitempty"`
}

// OperationProtocolTransaction maps one public protocol transaction ref to
// protocol-native wire identity captured by the real transport.
type OperationProtocolTransaction struct {
	ProtocolTransactionRef string `json:"protocolTransactionRef"`
	Protocol               string `json:"protocol"`
	MessageKind            string `json:"messageKind"`
	Direction              string `json:"direction"`
	SequenceNumber         uint32 `json:"sequenceNumber"`
	SourceEndpoint         string `json:"sourceEndpoint"`
	DestinationEndpoint    string `json:"destinationEndpoint"`
}

type OperationAcceptanceError struct {
	APIVersion      string                       `json:"apiVersion"`
	Kind            string                       `json:"kind"`
	ContractVersion string                       `json:"contractVersion"`
	Spec            OperationAcceptanceErrorSpec `json:"spec"`
}

type OperationAcceptanceErrorSpec struct {
	Code                  string        `json:"code"`
	WorldRef              string        `json:"worldRef,omitempty"`
	WorldGeneration       string        `json:"worldGeneration,omitempty"`
	OperationSemantic     string        `json:"operationSemantic,omitempty"`
	Summary               string        `json:"summary,omitempty"`
	CallerCorrelationRefs []ExplicitRef `json:"callerCorrelationRefs,omitempty"`
}

func NewFactReadRequest(worldRef, generation, semantic string, subject SubjectRef) FactReadRequest {
	return FactReadRequest{APIVersion: APIVersion, Kind: "FiveGCSimFactReadRequest", ContractVersion: ContractVersion, Spec: FactReadRequestSpec{WorldRef: worldRef, WorldGeneration: generation, FactSemantic: semantic, SubjectRef: subject, ReadMode: ReadMode{Mode: "CURRENT"}}}
}

func NewOperationRequest(worldRef, generation, semantic string, subject SubjectRef, budget SchedulerWaitBudget) OperationRequest {
	return OperationRequest{APIVersion: APIVersion, Kind: "FiveGCSimOperationRequest", ContractVersion: ContractVersion, Spec: OperationRequestSpec{WorldRef: worldRef, WorldGeneration: generation, OperationSemantic: semantic, SubjectRef: subject, ResponseWaitBudget: budget}}
}
