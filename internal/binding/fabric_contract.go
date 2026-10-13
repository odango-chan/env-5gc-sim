package binding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/world"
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
	DeliveryAttemptRef     string          `json:"deliveryAttemptRef"`
	MessageRef             string          `json:"messageRef"`
	TransactionRef         string          `json:"transactionRef"`
	SourceEndpointRef      string          `json:"sourceEndpointRef"`
	DestinationEndpointRef string          `json:"destinationEndpointRef"`
	EnvironmentRef         string          `json:"environmentRef"`
	EnvironmentGeneration  string          `json:"environmentGeneration"`
	SchedulerBindingRef    string          `json:"schedulerBindingRef"`
	Interface              string          `json:"interface"`
	Protocol               string          `json:"protocol"`
	ProtocolProfileRef     string          `json:"protocolProfileRef"`
	ProtocolProfileDigest  string          `json:"protocolProfileDigest"`
	MessageKind            string          `json:"messageKind"`
	Direction              string          `json:"direction"`
	RuntimeInvocationRef   string          `json:"runtimeInvocationRef,omitempty"`
	SubjectRefs            []c3ExplicitRef `json:"subjectRefs"`
	SemanticPayload        json.RawMessage `json:"semanticPayload"`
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
	DeliveryAttemptRef    string `json:"deliveryAttemptRef"`
	MessageRef            string `json:"messageRef"`
	EndpointRef           string `json:"endpointRef"`
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	AckStatus             string `json:"ackStatus"`
	EndpointReceiptRef    string `json:"endpointReceiptRef,omitempty"`
	ReasonCode            string `json:"reasonCode,omitempty"`
}

type DeliveryMetadata struct {
	DeliveryAttemptRef string
	MessageRef         string
	EndpointRef        string
	Fingerprint        string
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
			RuntimeInvocationRef: s.RuntimeInvocationRef,
			Fence:                fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef,
		}
	case "PFCP_SESSION_ESTABLISHMENT_RESPONSE":
		if s.Direction != "RESPONSE" || payload.Accepted == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP establishment response payload mismatch")
		}
		msg = pfcp.SessionEstablishmentResponse{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			RuntimeInvocationRef: s.RuntimeInvocationRef,
			Fence:                fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, Accepted: *payload.Accepted, ReasonCode: payload.ReasonCode,
		}
	case "PFCP_SESSION_DELETION_REQUEST":
		if s.Direction != "REQUEST" || payload.RemoveSessionOnSuccess == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP deletion request payload mismatch")
		}
		msg = pfcp.SessionDeletionRequest{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			RuntimeInvocationRef: s.RuntimeInvocationRef,
			Fence:                fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, RemoveSessionOnSuccess: *payload.RemoveSessionOnSuccess,
		}
	case "PFCP_SESSION_DELETION_RESPONSE":
		if s.Direction != "RESPONSE" || payload.Accepted == nil || payload.RemoveSessionOnSuccess == nil {
			return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("PFCP deletion response payload mismatch")
		}
		msg = pfcp.SessionDeletionResponse{
			TransactionRef: s.TransactionRef, BackendOperationRef: payload.BackendOperationRef,
			RuntimeInvocationRef: s.RuntimeInvocationRef,
			Fence:                fence, SUPI: payload.SUPI, PDUSessionID: payload.PDUSessionID,
			PFCPResourceRef: payload.PFCPResourceRef, Accepted: *payload.Accepted,
			ReasonCode: payload.ReasonCode, RemoveSessionOnSuccess: *payload.RemoveSessionOnSuccess,
		}
	default:
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, fmt.Errorf("unsupported PFCP messageKind %q", s.MessageKind)
	}
	fingerprint, err := deliveryFingerprint(s, payload)
	if err != nil {
		return DeliveryMetadata{}, endpoint.MessageCandidate{}, err
	}
	return DeliveryMetadata{
		DeliveryAttemptRef: s.DeliveryAttemptRef,
		MessageRef:         s.MessageRef,
		EndpointRef:        s.DestinationEndpointRef,
		Fingerprint:        fingerprint,
	}, endpoint.MessageCandidate{SourceRef: s.SourceEndpointRef, DestinationRef: s.DestinationEndpointRef, Message: msg}, nil
}

func EncodeC3Ack(meta DeliveryMetadata, expected Context, endpointReceiptRef string) ([]byte, error) {
	return encodeC3Ack(meta, expected, "ACKNOWLEDGED", endpointReceiptRef, "")
}

func EncodeC3RejectedAck(meta DeliveryMetadata, expected Context, reasonCode string) ([]byte, error) {
	if reasonCode == "" {
		reasonCode = "ENDPOINT_REJECTED"
	}
	return encodeC3Ack(meta, expected, "REJECTED", "", reasonCode)
}

func encodeC3Ack(meta DeliveryMetadata, expected Context, status, endpointReceiptRef, reasonCode string) ([]byte, error) {
	if meta.DeliveryAttemptRef == "" || meta.MessageRef == "" || meta.EndpointRef == "" {
		return nil, fmt.Errorf("incomplete delivery metadata")
	}
	doc := c3Document[c3AckSpec]{
		APIVersion: C3APIVersion, Kind: "SimulatedDeliveryAck", ContractVersion: C3ContractVersion,
		Spec: c3AckSpec{
			DeliveryAttemptRef:    meta.DeliveryAttemptRef,
			MessageRef:            meta.MessageRef,
			EndpointRef:           meta.EndpointRef,
			EnvironmentRef:        expected.EnvironmentRef,
			EnvironmentGeneration: expected.EnvironmentGeneration,
			AckStatus:             status,
			EndpointReceiptRef:    endpointReceiptRef,
			ReasonCode:            reasonCode,
		},
	}
	return json.Marshal(doc)
}

func deliveryFingerprint(s c3DeliverySpec, payload c3PFCPPayload) (string, error) {
	refs := append([]c3ExplicitRef(nil), s.SubjectRefs...)
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Authority != refs[j].Authority {
			return refs[i].Authority < refs[j].Authority
		}
		if refs[i].Type != refs[j].Type {
			return refs[i].Type < refs[j].Type
		}
		return refs[i].Ref < refs[j].Ref
	})
	material := struct {
		DeliveryAttemptRef     string
		MessageRef             string
		TransactionRef         string
		SourceEndpointRef      string
		DestinationEndpointRef string
		EnvironmentRef         string
		EnvironmentGeneration  string
		SchedulerBindingRef    string
		Interface              string
		Protocol               string
		ProtocolProfileRef     string
		ProtocolProfileDigest  string
		MessageKind            string
		Direction              string
		SubjectRefs            []c3ExplicitRef
		Payload                c3PFCPPayload
	}{
		s.DeliveryAttemptRef, s.MessageRef, s.TransactionRef,
		s.SourceEndpointRef, s.DestinationEndpointRef,
		s.EnvironmentRef, s.EnvironmentGeneration, s.SchedulerBindingRef,
		s.Interface, s.Protocol, s.ProtocolProfileRef, s.ProtocolProfileDigest,
		s.MessageKind, s.Direction, refs, payload,
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// AckReplayCache serializes the first execution of each deliveryAttemptRef and replays
// the canonical ACK to concurrent/transport retries. Reusing an attemptRef with different
// delivery content fails closed.
type ackReplayEntry struct {
	fingerprint string
	ack         []byte
	err         error
	done        chan struct{}
}

type AckReplayCache struct {
	mu      sync.Mutex
	entries map[string]*ackReplayEntry
}

func NewAckReplayCache() *AckReplayCache {
	return &AckReplayCache{entries: map[string]*ackReplayEntry{}}
}

func (c *AckReplayCache) Do(attemptRef, fingerprint string, produce func() ([]byte, error)) ([]byte, bool, error) {
	if attemptRef == "" || fingerprint == "" {
		return nil, false, fmt.Errorf("delivery replay identity is incomplete")
	}
	c.mu.Lock()
	if existing, ok := c.entries[attemptRef]; ok {
		if existing.fingerprint != fingerprint {
			c.mu.Unlock()
			return nil, false, fmt.Errorf("deliveryAttemptRef reused with different content")
		}
		done := existing.done
		c.mu.Unlock()
		<-done
		c.mu.Lock()
		ack := append([]byte(nil), existing.ack...)
		err := existing.err
		c.mu.Unlock()
		return ack, true, err
	}
	entry := &ackReplayEntry{fingerprint: fingerprint, done: make(chan struct{})}
	c.entries[attemptRef] = entry
	c.mu.Unlock()

	ack, err := produce()
	c.mu.Lock()
	entry.ack = append([]byte(nil), ack...)
	entry.err = err
	close(entry.done)
	c.mu.Unlock()
	return append([]byte(nil), ack...), false, err
}

func (c *AckReplayCache) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]*ackReplayEntry{}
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
