package endpoint

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
)

type Handler interface {
	Handle(context.Context, pfcp.Message) error
}

type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

func NewRegistry() *Registry { return &Registry{handlers: map[string]Handler{}} }
func (r *Registry) Register(ref string, h Handler) error {
	if ref == "" || h == nil {
		return fmt.Errorf("invalid endpoint registration")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.handlers[ref]; ok {
		return fmt.Errorf("endpoint already registered: %s", ref)
	}
	r.handlers[ref] = h
	return nil
}
func (r *Registry) Resolve(ref string) (Handler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[ref]
	return h, ok
}
func (r *Registry) Refs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	refs := make([]string, 0, len(r.handlers))
	for ref := range r.handlers {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	return refs
}

type MessageCandidate struct {
	SourceRef, DestinationRef string
	Message                   pfcp.Message
}
type FabricPort interface {
	Send(context.Context, MessageCandidate) error
}

// MessageTransport is the simulator owner-local dispatch seam. Production
// process traffic uses PFCP over UDP; Service Fabric remains responsible for
// any topology-level mediation outside this process.
type MessageTransport interface {
	Send(context.Context, MessageCandidate) error
}

type OperationWaiter interface {
	WaitOperation(context.Context, string, string) (bool, error)
}

type OperationWaitValidator interface {
	ValidateOperationWait(string) error
}

type ProtocolTransaction struct {
	ProtocolTransactionRef string
	Protocol               string
	MessageKind            string
	Direction              string
	SequenceNumber         uint32
	SourceEndpoint         string
	DestinationEndpoint    string
}

type ProtocolTransactionReporter interface {
	ProtocolTransactions(string) []ProtocolTransaction
}
