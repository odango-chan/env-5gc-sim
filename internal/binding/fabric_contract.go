package binding

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/odango-chan/ca-5gc-sim/internal/endpoint"
	"github.com/odango-chan/ca-5gc-sim/internal/pfcp"
	"github.com/odango-chan/ca-5gc-sim/internal/world"
)

const (
	C3APIVersion      = "connectionagent.io/v1alpha1"
	C3ContractVersion = "service-fabric.v1alpha1"
	C3PFCPProfileRef  = "pfcp-semantic-v1"
)

type c3Document[T any] struct {
	APIVersion      string `json:"apiVersion"`
	Kind            string `json:"kind"`
	ContractVersion string `json:"contractVersion"`
	Spec            T      `json:"spec"`
}

type c3ExplicitRef struct {
	Authority string `json:"authority"`
	Type      string `json:"type"`
	Ref       string `json:"ref"`
}

type c3DeliverySpec struct {
	DeliveryAttemptRef    string          `json:"deliveryAttemptRef"`
	MessageRef            string          `json:"messageRef"`
	TransactionRef        string          `json:"transactionRef"`
	SourceEndpointRef     string          `json:"sourceEndpointRef"`
	DestinationEndpointRef string         `json:"destinationEndpointRef"`
	EnvironmentRef        string          `json:"environmentRef"`
	EnvironmentGeneration string          `json:"environmentGeneration"`
	SchedulerBindingRef   string          `json:"schedulerBindingRef"`
	Interface             string          `json:"interface"`
	Protocol              string          `json:"protocol"`
	ProtocolProfileRef    string          `json:"protocolProfileRef"`
	ProtocolProfileDigest string          `json:"protocolProfileDigest"`
	MessageKind           string          `json:"messageKind"`
	Direction             string          `json:"direction"`
	SubjectRefs           []c3ExplicitRef `json:"subjectRefs"`
	SemanticPayload       json.RawMessage `json:"semanticPayload"`
}

type c3PFCPPayload struct {
	BackendOperationRef    string `json:"backendOperationRef"`
	SUPI                   string `json:"supi"`
	PDUSessionID           int    `json:"pduSessionId"`
	PFCPResourceRef        string `json:"pfcpResourceRef"`
	SequenceNumber         *int   `json:"sequenceNumber,omitempty"`
	Accepted               *bool  `json:"accepted,omitempty"`
	ReasonCode             string `json:"reasonCode,omitempty"`
	RemoveSessionOnSuccess *bool  `json:"removeSessionOnSuccess,omitempty"`
}

type c3AckSpec struct {
	DeliveryAttemptRef     string `json:"deliveryAttemptRef"`
	MessageRef             string `json:"messageRef"`
	EndpointRef            string `json:"endpointRef"`
	EnvironmentRef         string `json:"environmentRef"`
	EnvironmentGeneration  string `json:"environmentGeneration"`
	AckStatus              string `json:"ackStatus"`
	EndpointReceiptRef     string `json:"endpointReceiptRef,omitempty"`
	ReasonCode             string `json:"reasonCode,omitempty"`
}

type DeliveryMetadata struct {
	DeliveryAttemptRef string
	MessageRef         string
	EndpointRef        string
}

func DecodeC3Delivery(raw []byte, expected Context) (DeliveryMetadata, endpoint.MessageCandidate, error) {
	var doc c3Document[c3DeliverySpec]
	if err := strictDecodeJSON(raw, &doc); err != nil {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, err
	}
	if doc.APIVersion != C3APIVersion || doc.Kind != "SimulatedDeliveryContext" || doc.ContractVersion != C3ContractVersion {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("unsupported C3 delivery contract identity")
	}
	s := doc.Spec
	if expected.EnvironmentRef == "" || expected.EnvironmentGeneration == "" {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("Fabric binding missing Environment identity")
	}
	if s.EnvironmentRef != expected.EnvironmentRef ||
		s.EnvironmentGeneration != expected.EnvironmentGeneration ||
		s.SchedulerBindingRef != expected.SchedulerBindingRef {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("C3 delivery binding fence mismatch")
	}
	if s.Interface != "N4" || s.Protocol != "PFCP" || s.ProtocolProfileRef != C3PFCPProfileRef {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("unsupported C3 protocol profile")
	}
	var payload c3PFCPPayload
	if err := strictDecodeJSON(s.SemanticPayload, &payload); err != nil {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("decode PFCP semantic payload: %w", err)
	}
	if payload.BackendOperationRef == "" || payload.SUPI == "" || payload.PDUSessionID <= 0 || payload.PFCPResourceRef == "" {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("incomplete PFCP semantic payload")
	}
	fence := world.Fence{WorldRef: expected.WorldRef, WorldGeneration: expected.WorldGeneration}
	var msg pfcp.Message
	switch s.MessageKind {
	case "PFCP_SESSION_ESTABLISHMENT_REQUEST":
		if s.Direction != "REQUEST" {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP establishment request direction mismatch")
		}
		msg = pfcp.SessionEstablishmentRequest{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			Fence: fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef,
		}
	case "PFCP_SESSION_ESTABLISHMENT_RESPONSE":
		if s.Direction != "RESPONSE" || payload.Accepted == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP establishment response payload mismatch")
		}
		msg = pfcp.SessionEstablishmentResponse{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			Fence: fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, Accepted: *payload.Accepted, ReasonCode: payload.ReasonCode,
		}
	case "PFCP_SESSION_DELETION_REQUEST":
		if s.Direction != "REQUEST" || payload.RemoveSessionOnSuccess == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP deletion request payload mismatch")
		}
		msg = pfcp.SessionDeletionRequest{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			Fence: fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, RemoveSessionOnSuccess: *payload.RemoveSessionOnSuccess,
		}
	case "PFCP_SESSION_DELETION_RESPONSE":
		if s.Direction != "RESPONSE" || payload.Accepted == nil || payload.RemoveSessionOnSuccess == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP deletion response payload mismatch")
		}
		msg = pfcp.SessionDeletionResponse{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			Fence: fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, Accepted: *payload.Accepted,
			ReasonCode: payload.ReasonCode, RemoveSessionOnSuccess: *payload.RemoveSessionOnSuccess,
		}
	default:
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("unsupported PFCP messageKind %q", s.MessageKind)
	}
	return DeliveryMetadata{
		DeliveryAttemptRef: s.DeliveryAttemptRef,
		MessageRef: s.MessageRef,
		EndpointRef: s.DestinationEndpointRef,
	}, endpoint.MessageCandidate{SourceRef: s.SourceEndpointRef, DestinationRef: s.DestinationEndpointRef, Message: msg}, nil
}

func EncodeC3Ack(meta DeliveryMetadata, expected Context, endpointReceiptRef string) ([]byte, error) {
	if meta.DeliveryAttemptRef == "" || meta.MessageRef == "" || meta.EndpointRef == "" {
		return nil, fmt.Errorf("incomplete delivery metadata")
	}
	doc := c3Document[c3AckSpec]{
		APIVersion: C3APIVersion, Kind: "SimulatedDeliveryAck", ContractVersion: C3ContractVersion,
		Spec: c3AckSpec{
			DeliveryAttemptRef: meta.DeliveryAttemptRef,
			MessageRef: meta.MessageRef,
			EndpointRef: meta.EndpointRef,
			EnvironmentRef: expected.EnvironmentRef,
			EnvironmentGeneration: expected.EnvironmentGeneration,
			AckStatus: "ACKNOWLEDGED",
			EndpointReceiptRef: endpointReceiptRef,
		},
	}
	return json.Marshal(doc)
}

// AckReplayCache is a consumer-side transport replay cache. The first-slice C3 contract
// requires the same deliveryAttemptRef to return the same ACK without invoking the
// endpoint handler twice.
type AckReplayCache struct {
	mu   sync.Mutex
	acks map[string][]byte
}

func NewAckReplayCache() *AckReplayCache {
	return &AckReplayCache{acks: map[string][]byte{}}
}

func (c *AckReplayCache) Get(attemptRef string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, ok := c.acks[attemptRef]
	return append([]byte(nil), raw...), ok
}

func (c *AckReplayCache) PutIfAbsent(attemptRef string, ack []byte) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.acks[attemptRef]; ok {
		return append([]byte(nil), old...), false
	}
	c.acks[attemptRef] = append([]byte(nil), ack...)
	return append([]byte(nil), ack...), true
}

func (c *AckReplayCache) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acks = map[string][]byte{}
}

func strictDecodeJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return err
	}
	return nil
}
