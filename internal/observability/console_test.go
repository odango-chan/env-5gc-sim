package observability

import (
	"strings"
	"testing"
	"time"

	"github.com/odango-chan/env-5gc-sim/internal/contract"
	"github.com/odango-chan/env-5gc-sim/internal/pfcp"
)

func TestConsoleFormatSubjectOrderFieldsAndSingleLine(t *testing.T) {
	e := Event{Time: time.Date(2026, 1, 2, 16, 20, 31, 104000000, time.UTC), Subject: Subject{SUPI: "001010000000002"}, Layer: LayerAPI, Direction: Ingress, Name: "PDU_SESSION_CREATE", Fields: Fields("pdu", "10", "dnn", "internet\nother")}
	want := "16:20:31.104 001010000000002 API <- PDU_SESSION_CREATE pdu=10 dnn=internet_other"
	if got := Format(e); got != want {
		t.Fatalf("Format()=%q want %q", got, want)
	}
	if strings.ContainsAny(Format(e), "\r\n") {
		t.Fatal("formatter emitted more than one line")
	}
}

func TestSubjectAliasFallbackMultiUEAndSystem(t *testing.T) {
	resolver := AliasResolverFunc(func(s string) (string, bool) {
		if s == "supi-b" {
			return "UE-B", true
		}
		return "", false
	})
	cases := []struct {
		name    string
		subject Subject
		want    string
	}{
		{"fallback", Subject{SUPI: "supi-a", Resolver: resolver}, "supi-a"},
		{"alias", Subject{SUPI: "supi-b", Resolver: resolver}, "UE-B"},
		{"multi", Subject{SUPIs: []string{"supi-a", "supi-b"}, Resolver: resolver}, "supi-a→UE-B"},
		{"multi receiver", Subject{SenderSUPI: "supi-a", ReceiverSUPIs: []string{"supi-b", "supi-c"}, Resolver: AliasResolverFunc(func(s string) (string, bool) {
			if s == "supi-a" {
				return "UE-A", true
			}
			if s == "supi-b" {
				return "UE-B", true
			}
			if s == "supi-c" {
				return "UE-C", true
			}
			return "", false
		})}, "UE-A→[UE-B,UE-C]"},
		{"system", Subject{System: true}, "SYSTEM"},
		{"transfer", Subject{TransferID: "t-01"}, "TRANSFER:t-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatSubject(tc.subject); got != tc.want {
				t.Fatalf("subject=%q want %q", got, tc.want)
			}
		})
	}
}

func TestOperationSubjectUsesExplicitParticipantMetadata(t *testing.T) {
	req := contract.OperationRequest{Spec: contract.OperationRequestSpec{SubjectRef: contract.SubjectRef{Kind: "TRANSFER", TransferID: "t-01"}, Params: &contract.OperationParams{SenderSUPI: "supi-b", ReceiverSUPIs: []string{"supi-a", "supi-c"}}}}
	if got := FormatSubject(ForOperation(req)); got != "supi-b→[supi-a,supi-c]" {
		t.Fatalf("multi-UE operation subject=%q", got)
	}
}

func TestPFCPNaming(t *testing.T) {
	cases := []struct {
		msg  pfcp.Message
		want string
	}{
		{pfcp.SessionEstablishmentRequest{}, "SessionEstablishmentRequest"},
		{pfcp.SessionEstablishmentResponse{}, "SessionEstablishmentResponse"},
		{pfcp.SessionDeletionRequest{}, "SessionDeletionRequest"},
		{pfcp.SessionDeletionResponse{TransactionRef: "tx-1", SUPI: "supi-1", PDUSessionID: 10, PFCPResourceRef: "pfcp-1", Accepted: true}, "SessionDeletionResponse"},
	}
	for _, tc := range cases {
		name, _, _, _, _, _, _ := PFCPDetails(tc.msg)
		if name != tc.want {
			t.Fatalf("PFCP name=%q want %q", name, tc.want)
		}
	}
	_, supi, pdu, tx, resource, accepted, _ := PFCPDetails(cases[3].msg)
	if supi != "supi-1" || pdu != 10 || tx != "tx-1" || resource != "pfcp-1" || accepted == nil || !*accepted {
		t.Fatalf("PFCP details: %q %d %q %q %v", supi, pdu, tx, resource, accepted)
	}
}

func TestInfoPolicySuppressesDebug(t *testing.T) {
	var b strings.Builder
	c := NewConsole(&b, Info)
	c.Emit(Event{Level: Debug, Subject: Subject{System: true}, Layer: LayerAPI, Direction: Ingress, Name: "GET /healthz"})
	c.Emit(Event{Level: Info, Subject: Subject{System: true}, Layer: LayerAPI, Direction: Ingress, Name: "POST /v1/operations"})
	if got := strings.Count(strings.TrimSpace(b.String()), "\n") + 1; got != 1 {
		t.Fatalf("INFO output lines=%d: %q", got, b.String())
	}
}
