package pfcp

import "github.com/odango-chan/env-5gc-sim/internal/world"

type Message interface{ PFCPMessage() }

type SessionEstablishmentRequest struct {
	TransactionRef       string
	BackendOperationRef  string
	RuntimeInvocationRef string
	Fence                world.Fence
	SUPI                 string
	PDUSessionID         int
	PFCPResourceRef      string
}

func (SessionEstablishmentRequest) PFCPMessage() {}

type SessionEstablishmentResponse struct {
	TransactionRef       string
	BackendOperationRef  string
	RuntimeInvocationRef string
	Fence                world.Fence
	SUPI                 string
	PDUSessionID         int
	PFCPResourceRef      string
	Accepted             bool
	ReasonCode           string
}

func (SessionEstablishmentResponse) PFCPMessage() {}

type SessionDeletionRequest struct {
	TransactionRef         string
	BackendOperationRef    string
	RuntimeInvocationRef   string
	Fence                  world.Fence
	SUPI                   string
	PDUSessionID           int
	PFCPResourceRef        string
	RemoveSessionOnSuccess bool
}

func (SessionDeletionRequest) PFCPMessage() {}

type SessionDeletionResponse struct {
	TransactionRef         string
	BackendOperationRef    string
	RuntimeInvocationRef   string
	Fence                  world.Fence
	SUPI                   string
	PDUSessionID           int
	PFCPResourceRef        string
	Accepted               bool
	ReasonCode             string
	RemoveSessionOnSuccess bool
}

func (SessionDeletionResponse) PFCPMessage() {}
