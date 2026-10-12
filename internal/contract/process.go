package contract

type SupportedContract struct {
	Kind            string `json:"kind"`
	APIVersion      string `json:"apiVersion"`
	ContractVersion string `json:"contractVersion"`
	SchemaRef       string `json:"schemaRef"`
	SchemaDigest    string `json:"schemaDigest"`
}

type ProcessIdentity struct {
	APIVersion      string              `json:"apiVersion"`
	Kind            string              `json:"kind"`
	ContractVersion string              `json:"contractVersion"`
	Spec            ProcessIdentitySpec `json:"spec"`
}
type ProcessIdentitySpec struct {
	Service            string              `json:"service"`
	ProcessInstanceRef string              `json:"processInstanceRef"`
	PID                int                 `json:"pid,omitempty"`
	ProcessStartedAt   string              `json:"processStartedAt,omitempty"`
	ProcessProfile     string              `json:"processProfile"`
	ConfigDigest       string              `json:"configDigest"`
	WorldRef           string              `json:"worldRef"`
	WorldGeneration    string              `json:"worldGeneration"`
	SupportedContracts []SupportedContract `json:"supportedContracts"`
}

type ProcessHealth struct {
	APIVersion      string            `json:"apiVersion"`
	Kind            string            `json:"kind"`
	ContractVersion string            `json:"contractVersion"`
	Spec            ProcessHealthSpec `json:"spec"`
}
type ProcessHealthSpec struct {
	Service            string           `json:"service"`
	ProcessInstanceRef string           `json:"processInstanceRef"`
	Phase              string           `json:"phase"`
	Ready              bool             `json:"ready"`
	ReasonCode         string           `json:"reasonCode,omitempty"`
	ConfigDigest       string           `json:"configDigest"`
	WorldRef           string           `json:"worldRef"`
	WorldGeneration    string           `json:"worldGeneration"`
	Readiness          ProcessReadiness `json:"readiness"`
}
type ProcessReadiness struct {
	World            bool `json:"world"`
	OwnerHTTP        bool `json:"ownerHTTP"`
	SMFN4            bool `json:"smfN4"`
	UPFN4            bool `json:"upfN4"`
	OperationService bool `json:"operationService"`
}

type ProcessError struct {
	APIVersion      string           `json:"apiVersion"`
	Kind            string           `json:"kind"`
	ContractVersion string           `json:"contractVersion"`
	Spec            ProcessErrorSpec `json:"spec"`
}
type ProcessErrorSpec struct {
	Code               string `json:"code"`
	Summary            string `json:"summary,omitempty"`
	ProcessInstanceRef string `json:"processInstanceRef,omitempty"`
	WorldRef           string `json:"worldRef,omitempty"`
	WorldGeneration    string `json:"worldGeneration,omitempty"`
	Phase              string `json:"phase,omitempty"`
}

type WorldResetRequest struct {
	APIVersion      string                `json:"apiVersion"`
	Kind            string                `json:"kind"`
	ContractVersion string                `json:"contractVersion"`
	Spec            WorldResetRequestSpec `json:"spec"`
}
type WorldResetRequestSpec struct {
	ExpectedWorldRef        string         `json:"expectedWorldRef"`
	ExpectedWorldGeneration string         `json:"expectedWorldGeneration"`
	NewWorldGeneration      string         `json:"newWorldGeneration"`
	NewSchedulerBindingRef  string         `json:"newSchedulerBindingRef"`
	SeedProfile             string         `json:"seedProfile"`
	SeedParameters          map[string]any `json:"seedParameters,omitempty"`
}
type WorldResetResult struct {
	APIVersion      string               `json:"apiVersion"`
	Kind            string               `json:"kind"`
	ContractVersion string               `json:"contractVersion"`
	Spec            WorldResetResultSpec `json:"spec"`
}
type WorldResetResultSpec struct {
	PreviousWorldGeneration string        `json:"previousWorldGeneration"`
	World                   World         `json:"world"`
	Health                  ProcessHealth `json:"health"`
}
