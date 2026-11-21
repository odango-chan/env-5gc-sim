package mockamf

import (
	"net"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

func TestParseModifyRequestN1N2(t *testing.T) {
	peer := NewPeer(Config{MaxBodyBytes: 1 << 20}, nil)
	transfer, err := n2transfer.EncodeModifyRequestTransfer(n2transfer.ModifyRequest{
		ULAddress: net.ParseIP("10.45.0.2"), ULTeid: 4001,
		DLAddress: net.ParseIP("10.10.0.8"), DLTeid: 1001,
	})
	if err != nil {
		t.Fatal(err)
	}
	contentType, body := validN1N2Request(t, testSUPI, 1,
		func(root map[string]any, parts *[]Part) {
			sm := root["n2InfoContainer"].(map[string]any)["smInfo"].(map[string]any)
			sm["n2InfoContent"].(map[string]any)["ngapIeType"] = "PDU_RES_MOD_REQ"
			delete(root, "n1MessageContainer")
			kept := (*parts)[:0]
			for i := range *parts {
				if (*parts)[i].ContentType == mime5GNAS {
					continue
				}
				if (*parts)[i].ContentType == mimeNGAP {
					(*parts)[i].Data = transfer
				}
				kept = append(kept, (*parts)[i])
			}
			*parts = kept
		})
	parsed, rejection := peer.parseN1N2Request(testSUPI, contentType, body)
	if rejection != nil {
		t.Fatalf("parse rejected: %v", rejection)
	}
	if parsed.NGAPIEType != "PDU_RES_MOD_REQ" {
		t.Fatalf("ngapIeType = %q", parsed.NGAPIEType)
	}
	if parsed.N2Modify == nil || parsed.N2Modify.ULTeid != 4001 ||
		parsed.N2Modify.DLTeid != 1001 {
		t.Fatalf("decoded modify request = %+v", parsed.N2Modify)
	}
	if parsed.N1 != nil {
		t.Fatalf("modify request unexpectedly carries N1")
	}
}

func TestParseModifyRequestRejectsWrongType(t *testing.T) {
	peer := NewPeer(Config{MaxBodyBytes: 1 << 20}, nil)
	contentType, body := validN1N2Request(t, testSUPI, 1,
		func(root map[string]any, _ *[]Part) {
			sm := root["n2InfoContainer"].(map[string]any)["smInfo"].(map[string]any)
			sm["n2InfoContent"].(map[string]any)["ngapIeType"] = "PDU_RES_MOD_RSP"
		})
	if _, rejection := peer.parseN1N2Request(testSUPI, contentType, body); rejection == nil {
		t.Fatal("accepted PDU_RES_MOD_RSP as an SMF-initiated request type")
	}
}
