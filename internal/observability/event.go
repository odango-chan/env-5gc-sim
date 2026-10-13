package observability

import (
	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
	"time"
)

type Level uint8

const (
	Info Level = iota
	Debug
)

type Layer string
type Direction string

const (
	LayerAPI Layer = "API"
	LayerOP  Layer = "OP"
	LayerN4  Layer = "N4"
	LayerSIM Layer = "SIM"

	Ingress Direction = "<-"
	Egress  Direction = "->"
	Notice  Direction = "!"
	Ready   Direction = "✓"
)

type Field struct{ Key, Value string }

type Subject struct {
	SUPI          string
	SUPIs         []string
	SenderSUPI    string
	ReceiverSUPIs []string
	TransferID    string
	GroupID       string
	System        bool
	Resolver      AliasResolver
}

type AliasResolver interface{ AliasForSUPI(string) (string, bool) }
type AliasResolverFunc func(string) (string, bool)

func (f AliasResolverFunc) AliasForSUPI(s string) (string, bool) { return f(s) }

type Event struct {
	Time      time.Time
	Level     Level
	Subject   Subject
	Layer     Layer
	Direction Direction
	Name      string
	Fields    []Field
}

type Logger interface{ Emit(Event) }
type NopLogger struct{}

func (NopLogger) Emit(Event) {}

func Fields(values ...string) []Field {
	if len(values)%2 != 0 {
		return nil
	}
	out := make([]Field, 0, len(values)/2)
	for i := 0; i < len(values); i += 2 {
		out = append(out, Field{Key: values[i], Value: values[i+1]})
	}
	return out
}

func ForSubject(s contract.SubjectRef) Subject {
	if s.SUPI != "" {
		return Subject{SUPI: s.SUPI}
	}
	if s.SenderSUPI != "" || len(s.ReceiverSUPIs) != 0 {
		return Subject{SenderSUPI: s.SenderSUPI, ReceiverSUPIs: append([]string(nil), s.ReceiverSUPIs...)}
	}
	if s.TransferID != "" {
		return Subject{TransferID: s.TransferID}
	}
	if s.GroupID != "" {
		return Subject{GroupID: s.GroupID}
	}
	return Subject{System: true}
}

func ForOperation(req contract.OperationRequest) Subject {
	if req.Spec.Params != nil && (req.Spec.Params.SenderSUPI != "" || len(req.Spec.Params.ReceiverSUPIs) > 0) {
		return Subject{SenderSUPI: req.Spec.Params.SenderSUPI, ReceiverSUPIs: append([]string(nil), req.Spec.Params.ReceiverSUPIs...)}
	}
	return ForSubject(req.Spec.SubjectRef)
}

func PFCPEvent(logger Logger, msg pfcp.Message, direction Direction, route string) {
	if logger == nil {
		return
	}
	name, supi, pdu, tx, resource, accepted, reason := PFCPDetails(msg)
	fields := []Field{{Key: "route", Value: route}}
	if pdu > 0 {
		fields = append(fields, Field{Key: "pdu", Value: itoa(pdu)})
	}
	if tx != "" {
		fields = append(fields, Field{Key: "tx", Value: tx})
	}
	if resource != "" {
		fields = append(fields, Field{Key: "pfcp", Value: resource})
	}
	if accepted != nil {
		fields = append(fields, Field{Key: "accepted", Value: boolstr(*accepted)})
	}
	if reason != "" {
		fields = append(fields, Field{Key: "reason", Value: reason})
	}
	logger.Emit(Event{Level: Info, Subject: Subject{SUPI: supi}, Layer: LayerN4, Direction: direction, Name: "PFCP " + name, Fields: fields})
}

func PFCPDetails(msg pfcp.Message) (name, supi string, pdu int, tx, resource string, accepted *bool, reason string) {
	switch m := msg.(type) {
	case pfcp.SessionEstablishmentRequest:
		return "SessionEstablishmentRequest", m.SUPI, m.PDUSessionID, m.TransactionRef, m.PFCPResourceRef, nil, ""
	case pfcp.SessionEstablishmentResponse:
		return "SessionEstablishmentResponse", m.SUPI, m.PDUSessionID, m.TransactionRef, m.PFCPResourceRef, boolptr(m.Accepted), m.ReasonCode
	case pfcp.SessionDeletionRequest:
		return "SessionDeletionRequest", m.SUPI, m.PDUSessionID, m.TransactionRef, m.PFCPResourceRef, nil, ""
	case pfcp.SessionDeletionResponse:
		return "SessionDeletionResponse", m.SUPI, m.PDUSessionID, m.TransactionRef, m.PFCPResourceRef, boolptr(m.Accepted), m.ReasonCode
	default:
		return "UnknownMessage", "", 0, "", "", nil, "UNSUPPORTED_MESSAGE"
	}
}

func boolptr(v bool) *bool { return &v }
func boolstr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var b [24]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
