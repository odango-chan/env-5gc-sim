package binding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"github.com/odango-chan/env-5gc-sim/internal/world"
)

type handlerFunc func(context.Context, pfcp.Message) error

func (f handlerFunc) Handle(ctx context.Context, m pfcp.Message) error { return f(ctx, m) }

type fakeFabricOwner struct {
	mu            sync.Mutex
	registrations map[string]map[string]any
	submits       []map[string]any
	deletes       int
	profileDigest string
}

func newFakeFabricOwner(t *testing.T) (*fakeFabricOwner, *httptest.Server) {
	t.Helper()
	state := &fakeFabricOwner{
		registrations: map[string]map[string]any{},
		profileDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /identity", func(w http.ResponseWriter, r *http.Request) {
		writeTestJSON(w, map[string]any{
			"apiVersion":      C3APIVersion,
			"kind":            "ServiceFabricProcessIdentity",
			"contractVersion": C3ContractVersion,
			"spec": map[string]any{
				"service":                   "ca-service-fabric",
				"processInstanceRef":        "fabric-process-1",
				"serviceVersion":            "test",
				"supportedContractVersions": []string{C3ContractVersion},
				"supportedAcquisitionModes": []string{"SIMULATED"},
				"supportedProtocolProfiles": []map[string]any{{
					"interface": "N4", "protocol": "PFCP",
					"profileRef": C3PFCPProfileRef, "profileDigest": state.profileDigest,
				}},
				"supportedEffects": []string{"DROP", "DELAY"},
			},
		})
	})
	mux.HandleFunc("POST /v1/sim/endpoints", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		spec := req["spec"].(map[string]any)
		endpointRef := spec["endpointRef"].(string)
		regRef := "reg-" + endpointRef
		state.mu.Lock()
		state.registrations[regRef] = spec
		state.mu.Unlock()
		writeTestJSON(w, map[string]any{
			"apiVersion": C3APIVersion, "kind": "SimulatedEndpointRegistration", "contractVersion": C3ContractVersion,
			"spec": map[string]any{
				"registrationRef":       regRef,
				"registrationRevision":  "1",
				"environmentRef":        spec["environmentRef"],
				"environmentGeneration": spec["environmentGeneration"],
				"schedulerBindingRef":   spec["schedulerBindingRef"],
				"endpointRef":           endpointRef,
				"capabilities":          spec["capabilities"],
				"deliveryCallback":      spec["deliveryCallback"],
				"deliveryReplayPolicy":  spec["deliveryReplayPolicy"],
				"status":                "ACTIVE",
			},
		})
	})
	mux.HandleFunc("DELETE /v1/sim/endpoints/{registrationRef}", func(w http.ResponseWriter, r *http.Request) {
		regRef := r.PathValue("registrationRef")
		state.mu.Lock()
		spec, ok := state.registrations[regRef]
		if ok {
			delete(state.registrations, regRef)
		}
		state.deletes++
		state.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeTestJSON(w, map[string]any{
			"apiVersion": C3APIVersion, "kind": "SimulatedEndpointRegistration", "contractVersion": C3ContractVersion,
			"spec": map[string]any{
				"registrationRef":       regRef,
				"registrationRevision":  "2",
				"environmentRef":        spec["environmentRef"],
				"environmentGeneration": spec["environmentGeneration"],
				"schedulerBindingRef":   spec["schedulerBindingRef"],
				"endpointRef":           spec["endpointRef"],
				"capabilities":          spec["capabilities"],
				"deliveryCallback":      spec["deliveryCallback"],
				"deliveryReplayPolicy":  spec["deliveryReplayPolicy"],
				"status":                "INVALIDATED",
			},
		})
	})
	mux.HandleFunc("POST /v1/sim/messages", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		state.mu.Lock()
		state.submits = append(state.submits, req)
		state.mu.Unlock()
		writeTestJSON(w, map[string]any{
			"apiVersion": C3APIVersion, "kind": "SimulatedMessageSubmitResult", "contractVersion": C3ContractVersion,
			"spec": map[string]any{
				"messageRef":             "msg-owner-1",
				"observedFabricEventRef": "evt-owner-1",
				"acceptedDisposition":    "FORWARDED",
				"deliveryAttemptRef":     "attempt-owner-1",
				"latestFabricEventRef":   "evt-owner-2",
			},
		})
	})
	return state, httptest.NewServer(mux)
}

func writeTestJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestHTTPFabricBindRegistersEndpointsAndSendUsesOwnerProfile(t *testing.T) {
	owner, server := newFakeFabricOwner(t)
	defer server.Close()

	registry := endpoint.NewRegistry()
	noop := handlerFunc(func(context.Context, pfcp.Message) error { return nil })
	if err := registry.Register("smf", noop); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("upf", noop); err != nil {
		t.Fatal(err)
	}

	fabric := NewHTTPFabric(server.URL, server.Client())
	b := Context{
		WorldRef: "world-1", WorldGeneration: "gen-1",
		EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1",
		ConnectionRef:       server.URL,
		CallbackEndpoint:    "http://127.0.0.1:9901/internal/fabric/delivery",
	}
	if err := fabric.Bind(context.Background(), b, registry); err != nil {
		t.Fatal(err)
	}

	owner.mu.Lock()
	if len(owner.registrations) != 2 {
		t.Fatalf("expected 2 endpoint registrations, got %d", len(owner.registrations))
	}
	for _, spec := range owner.registrations {
		cb := spec["deliveryCallback"].(map[string]any)
		if cb["endpoint"] != b.CallbackEndpoint {
			t.Fatalf("wrong callback endpoint %+v", cb)
		}
		caps := spec["capabilities"].([]any)
		cap := caps[0].(map[string]any)
		if cap["profileDigest"] != owner.profileDigest {
			t.Fatalf("consumer did not use owner profile digest %+v", cap)
		}
	}
	owner.mu.Unlock()

	msg := pfcp.SessionEstablishmentRequest{
		TransactionRef: "tx-1", BackendOperationRef: "op-1",
		RuntimeInvocationRef: "invocation-1",
		Fence:                world.Fence{WorldRef: "world-1", WorldGeneration: "gen-1"},
		SUPI:                 "imsi-001", PDUSessionID: 10, PFCPResourceRef: "pfcp-1",
	}
	if err := fabric.Send(context.Background(), endpoint.MessageCandidate{SourceRef: "smf", DestinationRef: "upf", Message: msg}); err != nil {
		t.Fatal(err)
	}

	owner.mu.Lock()
	if len(owner.submits) != 1 {
		t.Fatalf("expected one submit, got %d", len(owner.submits))
	}
	spec := owner.submits[0]["spec"].(map[string]any)
	payload := spec["semanticPayload"].(map[string]any)
	if spec["protocolProfileDigest"] != owner.profileDigest ||
		spec["messageKind"] != "PFCP_SESSION_ESTABLISHMENT_REQUEST" ||
		spec["direction"] != "REQUEST" ||
		spec["runtimeInvocationRef"] != "invocation-1" ||
		payload["backendOperationRef"] != "op-1" ||
		payload["supi"] != "imsi-001" ||
		int(payload["pduSessionId"].(float64)) != 10 ||
		payload["pfcpResourceRef"] != "pfcp-1" {
		t.Fatalf("bad C3 submit %+v", spec)
	}
	owner.mu.Unlock()

	if err := fabric.Unbind(context.Background()); err != nil {
		t.Fatal(err)
	}
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if owner.deletes != 2 || len(owner.registrations) != 0 {
		t.Fatalf("unbind did not remove registrations deletes=%d remaining=%d", owner.deletes, len(owner.registrations))
	}
}

func TestHTTPFabricDeliveryConcurrentReplayRunsHandlerOnce(t *testing.T) {
	registry := endpoint.NewRegistry()
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	if err := registry.Register("upf-sim", handlerFunc(func(context.Context, pfcp.Message) error {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return nil
	})); err != nil {
		t.Fatal(err)
	}

	fabric := NewHTTPFabric("http://127.0.0.1:1", nil)
	fabric.mu.Lock()
	fabric.bound = true
	fabric.binding = Context{
		WorldRef: "world-1", WorldGeneration: "gen-1",
		EnvironmentRef: "env-1", EnvironmentGeneration: "gen-1",
		SchedulerBindingRef: "sched-1",
	}
	fabric.registry = registry
	fabric.mu.Unlock()

	raw := readFixture(t, "c3-delivery.valid.json")
	type result struct {
		ack []byte
		err error
	}
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			ack, err := fabric.HandleDelivery(context.Background(), raw)
			results <- result{ack, err}
		}()
	}
	<-started
	close(release)
	a := <-results
	b := <-results
	if a.err != nil || b.err != nil {
		t.Fatalf("delivery errors: %v %v", a.err, b.err)
	}
	if string(a.ack) != string(b.ack) {
		t.Fatalf("replayed ACK changed: %s vs %s", a.ack, b.ack)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler executed %d times", calls.Load())
	}

	mutated := strings.Replace(string(raw), `"messageRef": "msg-1"`, `"messageRef": "msg-other"`, 1)
	if _, err := fabric.HandleDelivery(context.Background(), []byte(mutated)); err == nil {
		t.Fatal("same attemptRef with different message content was accepted")
	}
}
