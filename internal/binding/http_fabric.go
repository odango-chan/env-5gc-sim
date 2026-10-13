package binding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type HTTPFabric struct {
	mu               sync.RWMutex
	baseURL          string
	client           httpDoer
	binding          Context
	registry         *endpoint.Registry
	profileDigest    string
	registrationRefs map[string]string
	replay           *AckReplayCache
	bound            bool
}

func NewHTTPFabric(baseURL string, client httpDoer) *HTTPFabric {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &HTTPFabric{
		baseURL:          strings.TrimRight(baseURL, "/"),
		client:           client,
		registrationRefs: map[string]string{},
		replay:           NewAckReplayCache(),
	}
}

type fabricIdentitySpec struct {
	Service                   string   `json:"service"`
	ProcessInstanceRef        string   `json:"processInstanceRef"`
	ServiceVersion            string   `json:"serviceVersion"`
	SupportedContractVersions []string `json:"supportedContractVersions"`
	SupportedAcquisitionModes []string `json:"supportedAcquisitionModes"`
	SupportedProtocolProfiles []struct {
		Interface     string `json:"interface"`
		Protocol      string `json:"protocol"`
		ProfileRef    string `json:"profileRef"`
		ProfileDigest string `json:"profileDigest"`
	} `json:"supportedProtocolProfiles"`
	SupportedEffects                      []string `json:"supportedEffects"`
	SupportedExternalInteractionContracts []string `json:"supportedExternalInteractionContracts"`
	SupportedProviderMCPEffects           []string `json:"supportedProviderMCPEffects"`
	BuildCommit                           string   `json:"buildCommit,omitempty"`
	StartedAt                             string   `json:"startedAt,omitempty"`
	SchemaProfileDigest                   string   `json:"schemaProfileDigest,omitempty"`
}

type registrationRequestSpec struct {
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	EndpointRef           string `json:"endpointRef"`
	Capabilities          []struct {
		Interface     string `json:"interface"`
		Protocol      string `json:"protocol"`
		ProfileRef    string `json:"profileRef"`
		ProfileDigest string `json:"profileDigest"`
	} `json:"capabilities"`
	DeliveryCallback struct {
		Transport string `json:"transport"`
		Endpoint  string `json:"endpoint"`
	} `json:"deliveryCallback"`
	DeliveryReplayPolicy string `json:"deliveryReplayPolicy"`
}

type registrationSpec struct {
	RegistrationRef       string `json:"registrationRef"`
	RegistrationRevision  string `json:"registrationRevision"`
	EnvironmentRef        string `json:"environmentRef"`
	EnvironmentGeneration string `json:"environmentGeneration"`
	SchedulerBindingRef   string `json:"schedulerBindingRef"`
	EndpointRef           string `json:"endpointRef"`
	Capabilities          []struct {
		Interface     string `json:"interface"`
		Protocol      string `json:"protocol"`
		ProfileRef    string `json:"profileRef"`
		ProfileDigest string `json:"profileDigest"`
	} `json:"capabilities"`
	DeliveryCallback struct {
		Transport string `json:"transport"`
		Endpoint  string `json:"endpoint"`
	} `json:"deliveryCallback"`
	DeliveryReplayPolicy string `json:"deliveryReplayPolicy"`
	Status               string `json:"status"`
}

type submitResultSpec struct {
	MessageRef             string `json:"messageRef"`
	ObservedFabricEventRef string `json:"observedFabricEventRef"`
	AcceptedDisposition    string `json:"acceptedDisposition"`
	DeliveryAttemptRef     string `json:"deliveryAttemptRef,omitempty"`
	LatestFabricEventRef   string `json:"latestFabricEventRef,omitempty"`
	FaultReceiptRef        string `json:"faultReceiptRef,omitempty"`
}

type fabricErrorSpec struct {
	Code       string `json:"code"`
	ReasonText string `json:"reasonText,omitempty"`
}

func (f *HTTPFabric) Bind(ctx context.Context, b Context, registry *endpoint.Registry) error {
	if registry == nil {
		return fmt.Errorf("C3 endpoint registry is nil")
	}
	if err := validateHTTPURL(f.baseURL); err != nil {
		return fmt.Errorf("C3 owner connectionRef: %w", err)
	}
	if err := validateHTTPURL(b.CallbackEndpoint); err != nil {
		return fmt.Errorf("C3 callback endpoint: %w", err)
	}
	if b.EnvironmentRef == "" || b.EnvironmentGeneration == "" || b.SchedulerBindingRef == "" {
		return fmt.Errorf("C3 binding identity incomplete")
	}

	var identity c3Document[fabricIdentitySpec]
	if err := f.doJSON(ctx, http.MethodGet, "/identity", nil, &identity); err != nil {
		return err
	}
	if identity.APIVersion != C3APIVersion || identity.Kind != "ServiceFabricProcessIdentity" || identity.ContractVersion != C3ContractVersion || identity.Spec.Service != "ca-service-fabric" {
		return fmt.Errorf("unexpected Service Fabric identity")
	}
	if !contains(identity.Spec.SupportedContractVersions, C3ContractVersion) {
		return fmt.Errorf("Service Fabric does not advertise contract %s", C3ContractVersion)
	}
	if !contains(identity.Spec.SupportedAcquisitionModes, "SIMULATED") {
		return fmt.Errorf("Service Fabric does not support SIMULATED acquisition")
	}
	profileDigest := ""
	for _, p := range identity.Spec.SupportedProtocolProfiles {
		if p.Interface == "N4" && p.Protocol == "PFCP" && p.ProfileRef == C3PFCPProfileRef {
			profileDigest = p.ProfileDigest
			break
		}
	}
	if profileDigest == "" {
		return fmt.Errorf("Service Fabric does not advertise %s", C3PFCPProfileRef)
	}

	regs := map[string]string{}
	for _, endpointRef := range registry.Refs() {
		req := c3Document[registrationRequestSpec]{
			APIVersion: C3APIVersion, Kind: "SimulatedEndpointRegistrationRequest", ContractVersion: C3ContractVersion,
		}
		req.Spec.EnvironmentRef = b.EnvironmentRef
		req.Spec.EnvironmentGeneration = b.EnvironmentGeneration
		req.Spec.SchedulerBindingRef = b.SchedulerBindingRef
		req.Spec.EndpointRef = endpointRef
		req.Spec.Capabilities = append(req.Spec.Capabilities, struct {
			Interface     string `json:"interface"`
			Protocol      string `json:"protocol"`
			ProfileRef    string `json:"profileRef"`
			ProfileDigest string `json:"profileDigest"`
		}{Interface: "N4", Protocol: "PFCP", ProfileRef: C3PFCPProfileRef, ProfileDigest: profileDigest})
		req.Spec.DeliveryCallback.Transport = "HTTP_JSON"
		req.Spec.DeliveryCallback.Endpoint = b.CallbackEndpoint
		req.Spec.DeliveryReplayPolicy = "SAME_ATTEMPT_ACK_REPLAY"

		var res c3Document[registrationSpec]
		if err := f.doJSON(ctx, http.MethodPost, "/v1/sim/endpoints", req, &res); err != nil {
			f.cleanupRegistrations(context.Background(), regs)
			return err
		}
		if res.Kind != "SimulatedEndpointRegistration" || res.Spec.Status != "ACTIVE" ||
			res.Spec.EndpointRef != endpointRef ||
			res.Spec.EnvironmentRef != b.EnvironmentRef ||
			res.Spec.EnvironmentGeneration != b.EnvironmentGeneration ||
			res.Spec.SchedulerBindingRef != b.SchedulerBindingRef ||
			res.Spec.RegistrationRef == "" {
			f.cleanupRegistrations(context.Background(), regs)
			return fmt.Errorf("Service Fabric returned inconsistent endpoint registration")
		}
		regs[endpointRef] = res.Spec.RegistrationRef
	}

	f.mu.Lock()
	f.binding = b
	f.registry = registry
	f.profileDigest = profileDigest
	f.registrationRefs = regs
	f.bound = true
	f.replay.Reset()
	f.mu.Unlock()
	return nil
}

func (f *HTTPFabric) Unbind(ctx context.Context) error {
	f.mu.Lock()
	regs := make(map[string]string, len(f.registrationRefs))
	for k, v := range f.registrationRefs {
		regs[k] = v
	}
	f.bound = false
	f.registry = nil
	f.registrationRefs = map[string]string{}
	f.profileDigest = ""
	f.replay.Reset()
	f.mu.Unlock()
	return f.cleanupRegistrations(ctx, regs)
}

func (f *HTTPFabric) cleanupRegistrations(ctx context.Context, regs map[string]string) error {
	var first error
	for _, registrationRef := range regs {
		path := "/v1/sim/endpoints/" + url.PathEscape(registrationRef)
		var ignored c3Document[registrationSpec]
		if err := f.doJSON(ctx, http.MethodDelete, path, nil, &ignored); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (f *HTTPFabric) Send(ctx context.Context, candidate endpoint.MessageCandidate) error {
	f.mu.RLock()
	if !f.bound {
		f.mu.RUnlock()
		return fmt.Errorf("C3 Fabric adapter is not bound")
	}
	b := f.binding
	profileDigest := f.profileDigest
	f.mu.RUnlock()

	doc, err := encodeC3Envelope(candidate, b, profileDigest)
	if err != nil {
		return err
	}
	var res c3Document[submitResultSpec]
	if err := f.doJSON(ctx, http.MethodPost, "/v1/sim/messages", doc, &res); err != nil {
		return err
	}
	if res.Kind != "SimulatedMessageSubmitResult" || res.ContractVersion != C3ContractVersion ||
		res.Spec.MessageRef == "" || res.Spec.ObservedFabricEventRef == "" {
		return fmt.Errorf("invalid Service Fabric submit result")
	}
	switch res.Spec.AcceptedDisposition {
	case "OBSERVED", "FORWARDED", "DROPPED", "DELAYED":
		return nil
	default:
		return fmt.Errorf("unsupported Fabric disposition %q", res.Spec.AcceptedDisposition)
	}
}

func (f *HTTPFabric) HandleDelivery(ctx context.Context, raw []byte) ([]byte, error) {
	f.mu.RLock()
	if !f.bound || f.registry == nil {
		f.mu.RUnlock()
		return nil, fmt.Errorf("C3 Fabric adapter is not bound")
	}
	b := f.binding
	registry := f.registry
	replay := f.replay
	f.mu.RUnlock()

	meta, candidate, err := DecodeC3Delivery(raw, b)
	if err != nil {
		return nil, err
	}
	ack, _, err := replay.Do(meta.DeliveryAttemptRef, meta.Fingerprint, func() ([]byte, error) {
		handler, ok := registry.Resolve(candidate.DestinationRef)
		if !ok {
			return EncodeC3RejectedAck(meta, b, "ENDPOINT_NOT_FOUND")
		}
		if err := handler.Handle(ctx, candidate.Message); err != nil {
			return EncodeC3RejectedAck(meta, b, "ENDPOINT_HANDLER_REJECTED")
		}
		return EncodeC3Ack(meta, b, "endpoint-receipt:"+meta.DeliveryAttemptRef)
	})
	return ack, err
}

func encodeC3Envelope(candidate endpoint.MessageCandidate, b Context, profileDigest string) (c3Document[map[string]any], error) {
	if profileDigest == "" {
		return c3Document[map[string]any]{}, fmt.Errorf("C3 PFCP profile is not bound")
	}
	spec := map[string]any{
		"environmentRef":         b.EnvironmentRef,
		"environmentGeneration":  b.EnvironmentGeneration,
		"schedulerBindingRef":    b.SchedulerBindingRef,
		"sourceEndpointRef":      candidate.SourceRef,
		"destinationEndpointRef": candidate.DestinationRef,
		"interface":              "N4",
		"protocol":               "PFCP",
		"protocolProfileRef":     C3PFCPProfileRef,
		"protocolProfileDigest":  profileDigest,
	}
	var transactionRef, backendOperationRef, messageKind, direction, supi, resourceRef string
	var pduSessionID int
	payload := map[string]any{}
	switch m := candidate.Message.(type) {
	case pfcp.SessionEstablishmentRequest:
		if err := validateCandidateFence(m.Fence, b); err != nil {
			return c3Document[map[string]any]{}, err
		}
		transactionRef, backendOperationRef = m.TransactionRef, m.BackendOperationRef
		messageKind, direction = "PFCP_SESSION_ESTABLISHMENT_REQUEST", "REQUEST"
		supi, pduSessionID, resourceRef = m.SUPI, m.PDUSessionID, m.PFCPResourceRef
	case pfcp.SessionEstablishmentResponse:
		if err := validateCandidateFence(m.Fence, b); err != nil {
			return c3Document[map[string]any]{}, err
		}
		transactionRef, backendOperationRef = m.TransactionRef, m.BackendOperationRef
		messageKind, direction = "PFCP_SESSION_ESTABLISHMENT_RESPONSE", "RESPONSE"
		supi, pduSessionID, resourceRef = m.SUPI, m.PDUSessionID, m.PFCPResourceRef
		payload["accepted"] = m.Accepted
		if m.ReasonCode != "" {
			payload["reasonCode"] = m.ReasonCode
		}
	case pfcp.SessionDeletionRequest:
		if err := validateCandidateFence(m.Fence, b); err != nil {
			return c3Document[map[string]any]{}, err
		}
		transactionRef, backendOperationRef = m.TransactionRef, m.BackendOperationRef
		messageKind, direction = "PFCP_SESSION_DELETION_REQUEST", "REQUEST"
		supi, pduSessionID, resourceRef = m.SUPI, m.PDUSessionID, m.PFCPResourceRef
		payload["removeSessionOnSuccess"] = m.RemoveSessionOnSuccess
	case pfcp.SessionDeletionResponse:
		if err := validateCandidateFence(m.Fence, b); err != nil {
			return c3Document[map[string]any]{}, err
		}
		transactionRef, backendOperationRef = m.TransactionRef, m.BackendOperationRef
		messageKind, direction = "PFCP_SESSION_DELETION_RESPONSE", "RESPONSE"
		supi, pduSessionID, resourceRef = m.SUPI, m.PDUSessionID, m.PFCPResourceRef
		payload["accepted"] = m.Accepted
		if m.ReasonCode != "" {
			payload["reasonCode"] = m.ReasonCode
		}
		payload["removeSessionOnSuccess"] = m.RemoveSessionOnSuccess
	default:
		return c3Document[map[string]any]{}, fmt.Errorf("unsupported PFCP message type %T", candidate.Message)
	}
	if transactionRef == "" || backendOperationRef == "" || supi == "" || pduSessionID <= 0 || resourceRef == "" {
		return c3Document[map[string]any]{}, fmt.Errorf("incomplete PFCP message identity")
	}
	payload["backendOperationRef"] = backendOperationRef
	payload["supi"] = supi
	payload["pduSessionId"] = pduSessionID
	payload["pfcpResourceRef"] = resourceRef
	spec["producerCandidateRef"] = "env-5gc-sim:" + backendOperationRef + ":" + transactionRef + ":" + messageKind
	switch m := candidate.Message.(type) {
	case pfcp.SessionEstablishmentRequest:
		spec["runtimeInvocationRef"] = m.RuntimeInvocationRef
	case pfcp.SessionEstablishmentResponse:
		spec["runtimeInvocationRef"] = m.RuntimeInvocationRef
	case pfcp.SessionDeletionRequest:
		spec["runtimeInvocationRef"] = m.RuntimeInvocationRef
	case pfcp.SessionDeletionResponse:
		spec["runtimeInvocationRef"] = m.RuntimeInvocationRef
	}
	spec["messageKind"] = messageKind
	spec["direction"] = direction
	spec["transactionRef"] = transactionRef
	spec["subjectRefs"] = []c3ExplicitRef{{Authority: "env-5gc-sim", Type: "pdu-session", Ref: fmt.Sprintf("%s/%d", supi, pduSessionID)}}
	spec["semanticPayload"] = payload
	return c3Document[map[string]any]{APIVersion: C3APIVersion, Kind: "SimulatedProtocolEnvelope", ContractVersion: C3ContractVersion, Spec: spec}, nil
}

func validateCandidateFence(fence world.Fence, b Context) error {
	if fence.WorldRef != b.WorldRef || fence.WorldGeneration != b.WorldGeneration {
		return fmt.Errorf("PFCP candidate world fence does not match current Fabric binding")
	}
	return nil
}

func (f *HTTPFabric) doJSON(ctx context.Context, method, path string, requestBody, responseBody any) error {
	var body io.Reader
	if requestBody != nil {
		raw, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, f.baseURL+path, body)
	if err != nil {
		return err
	}
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("Service Fabric %s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var ferr c3Document[fabricErrorSpec]
		if len(raw) != 0 && strictDecodeJSON(raw, &ferr) == nil && ferr.Spec.Code != "" {
			return fmt.Errorf("Service Fabric %s: %s: %s", res.Status, ferr.Spec.Code, ferr.Spec.ReasonText)
		}
		return fmt.Errorf("Service Fabric %s %s returned %s", method, path, res.Status)
	}
	if responseBody == nil {
		return nil
	}
	if len(raw) == 0 {
		return fmt.Errorf("Service Fabric %s %s returned empty body", method, path)
	}
	return strictDecodeJSON(raw, responseBody)
}

func validateHTTPURL(value string) error {
	u, err := url.Parse(value)
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("expected absolute http(s) URL")
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
