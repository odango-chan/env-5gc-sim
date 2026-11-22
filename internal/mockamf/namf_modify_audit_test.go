package mockamf

import (
	"encoding/json"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/mockamf/n2transfer"
)

// TestNamfModifyAuditProjectsTheModifyTransaction proves a valid
// PDU_RES_MOD_REQ transfer is projected from N2Modify (type, QFIs, UL TEID),
// not from the setup decoder. This was the projection bug that made a correct
// Scheme C modify transfer look like PDU_RES_SETUP_REQ in the ledger.
func TestNamfModifyAuditProjectsTheModifyTransaction(t *testing.T) {
	n2, err := n2transfer.EncodeQoSModifyRequestTransfer(1)
	if err != nil {
		t.Fatal(err)
	}
	root := map[string]any{
		"pduSessionId": 6,
		"n1MessageContainer": map[string]any{
			"n1MessageClass":   "SM",
			"n1MessageContent": map[string]any{"contentId": contentID5GNAS},
		},
		"n2InfoContainer": map[string]any{
			"n2InformationClass": "SM",
			"smInfo": map[string]any{
				"pduSessionId": 6,
				"n2InfoContent": map[string]any{
					"ngapIeType": "PDU_RES_MOD_REQ",
					"ngapData":   map[string]any{"contentId": contentIDNGAP},
				},
			},
		},
	}
	rootJSON, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	ct, body, err := BuildMultipartRelated([]Part{
		{ContentID: "root", ContentType: mimeJSON, Data: rootJSON},
		{ContentID: contentID5GNAS, ContentType: mime5GNAS,
			Data: mustDecodeHex(t, "2e0601cb79001a01604501010902030100c8030301019004030101f405030103e8")},
		{ContentID: contentIDNGAP, ContentType: mimeNGAP, Data: n2},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &Peer{cfg: Config{MaxBodyBytes: 1 << 20}}
	req, rej := p.parseN1N2Request("imsi-999700000000001", ct, body)
	if rej != nil {
		t.Fatalf("rejected: %s: %s", rej.Cause, rej.Detail)
	}
	if req.NGAPIEType != ngapIeTypeModifyRequest {
		t.Fatalf("type = %s", req.NGAPIEType)
	}
	detail := req.auditDetail()
	if detail["ngapIeType"] != ngapIeTypeModifyRequest {
		t.Fatalf("audit ngapIeType = %v", detail["ngapIeType"])
	}
	if got, ok := detail["qosFlowIds"].([]uint8); !ok || len(got) != 1 || got[0] != 1 {
		t.Fatalf("audit qosFlowIds = %v", detail["qosFlowIds"])
	}
}
