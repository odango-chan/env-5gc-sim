package endpoint

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/odango-chan/ca-5gc-sim/internal/pfcp"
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
type MessageTransport interface {
	Send(context.Context, MessageCandidate) error
}

// OperationWaiter is implemented by transports whose response deadline uses
// wall-clock time. Deterministic component transports continue to use the
// injected logical scheduler.
type OperationWaiter interface {
	WaitOperation(context.Context, string, string) (bool, error)
}

// ProtocolTransaction is protocol-native identity emitted by a real transport.
// It deliberately excludes simulator-only correlation metadata.
type ProtocolTransaction struct {
	ProtocolTransactionRef string
	Protocol               string
	MessageKind            string
	Direction              string
	SequenceNumber         uint32
	SourceEndpoint         string
	DestinationEndpoint    string
}

// ProtocolTransactionReporter exposes the wire identity associated with one
// dispatched backend operation, including operations whose response expired.
type ProtocolTransactionReporter interface {
	ProtocolTransactions(string) []ProtocolTransaction
}
