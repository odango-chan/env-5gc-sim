package mockamf

import (
	"net/http"
	"testing"
)

func TestTwoSessionsDoNotCrossDeliver(t *testing.T) {
	p, _, closePeer := startPeerForTest(t, Config{
		AMFApiRoot: "http://127.0.0.1:0", NsmfApiRoot: "http://127.0.0.1:1", Routing: RoutingLocationFollow,
	})
	defer closePeer()
	if _, err := p.BindCreate("run", "imsi-999700000000001", 1, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/one"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BindCreate("run", "imsi-999700000000002", 2, http.StatusCreated,
		"http://smf/nsmf-pdusession/v1/sm-contexts/two"); err != nil {
		t.Fatal(err)
	}
	if err := p.acceptN1N2("imsi-999700000000001", 1, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 1001, QosFlowIDs: []uint8{1}}); err != nil {
		t.Fatal(err)
	}
	if err := p.acceptN1N2("imsi-999700000000002", 2, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ", UPFTeid: 2002, QosFlowIDs: []uint8{2}}); err != nil {
		t.Fatal(err)
	}
	a, _ := p.Session("imsi-999700000000001", 1)
	b, _ := p.Session("imsi-999700000000002", 2)
	if a.N1N2 == nil || a.N1N2.UPFTeid != 1001 || a.N1N2.QosFlowIDs[0] != 1 {
		t.Fatalf("session A got %+v", a.N1N2)
	}
	if b.N1N2 == nil || b.N1N2.UPFTeid != 2002 || b.N1N2.QosFlowIDs[0] != 2 {
		t.Fatalf("session B got %+v", b.N1N2)
	}
	// A callback with an unknown PSI must not fall back to "latest UE".
	if err := p.acceptN1N2("imsi-999700000000001", 9, &N1N2Event{NGAPIEType: "PDU_RES_SETUP_REQ"}); err != nil {
		t.Fatalf("unmatched callback should be buffered, got %v", err)
	}
	if a.N1N2.UPFTeid != 1001 {
		t.Fatal("unknown PSI mutated session A")
	}
}
