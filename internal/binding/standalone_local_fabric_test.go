package binding

import (
	"context"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/endpoint"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
)

type localTestHandler struct {
	called chan struct{}
}

func (h *localTestHandler) Handle(context.Context, pfcp.Message) error {
	h.called <- struct{}{}
	return nil
}

func TestStandaloneLocalFabricRequiresBindingAndDeliversSynchronously(t *testing.T) {
	f := NewStandaloneLocalFabric()
	if f.Ready() {
		t.Fatal("new local fabric reported ready")
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{DestinationRef: "upf"}); err == nil {
		t.Fatal("unbound local fabric accepted delivery")
	}
	registry := endpoint.NewRegistry()
	h := &localTestHandler{called: make(chan struct{}, 1)}
	if err := registry.Register("upf", h); err != nil {
		t.Fatal(err)
	}
	ctx := Context{WorldRef: "world-1", WorldGeneration: "g1", EnvironmentRef: "standalone-local-environment:world-1", EnvironmentGeneration: "g1", SchedulerBindingRef: "standalone-local-scheduler:g1", ConnectionRef: standaloneFabricConnection}
	if err := f.Bind(context.Background(), ctx, registry); err != nil {
		t.Fatal(err)
	}
	if !f.Ready() {
		t.Fatal("local fabric did not become ready after Bind")
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{DestinationRef: "upf"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.called:
	default:
		t.Fatal("Send returned before synchronous handler invocation")
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{DestinationRef: "missing"}); err == nil {
		t.Fatal("unknown endpoint accepted")
	}
	if err := f.Unbind(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.Ready() {
		t.Fatal("Unbind left local fabric ready")
	}
	if err := f.Send(context.Background(), endpoint.MessageCandidate{DestinationRef: "upf"}); err == nil {
		t.Fatal("unbound send did not fail closed")
	}
}

func TestStandaloneLocalFabricRejectsMismatchedBinding(t *testing.T) {
	f := NewStandaloneLocalFabric()
	b := Context{WorldRef: "w", WorldGeneration: "g", EnvironmentRef: "e", EnvironmentGeneration: "g", SchedulerBindingRef: "s", ConnectionRef: "http://fabric"}
	if err := f.Bind(context.Background(), b, endpoint.NewRegistry()); err == nil {
		t.Fatal("network fabric identity accepted by standalone local fabric")
	}
	if f.Ready() {
		t.Fatal("failed Bind marked local fabric ready")
	}
}
