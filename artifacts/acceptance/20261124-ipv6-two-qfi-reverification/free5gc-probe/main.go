// Independent Free5GC decode check for the stored Mock AMF
// PDUSessionResourceSetupResponseTransfer vectors (evidence tooling only).
//
// It decodes with the pinned free5gc/ngap v1.2.0 generated code, prints the
// decoded address, TEID and QFI list, checks strict consumption (only the <= 7
// APER pad bits of the final octet may remain), and re-encodes to compare bytes.
package main

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"

	"github.com/free5gc/ngap/aper"
	"github.com/free5gc/ngap/ie"
)

type result struct {
	address           string
	bits              int
	teid              uint32
	qfis              []uint8
	consumed          int
	reencodeIdentical bool
}

func probe(raw []byte) (result, error) {
	var out result
	pd := aper.NewPerBitData(raw)
	t := &ie.PDUSessionResourceSetupResponseTransfer{}
	if err := t.Read(pd); err != nil {
		return out, err
	}
	out.consumed = int(pd.ByteOffset())*8 + int(pd.BitOffset())
	if len(raw)*8-out.consumed >= 8 {
		return out, fmt.Errorf("trailing data: consumed %d of %d bits", out.consumed, len(raw)*8)
	}
	if t.DLQosFlowPerTNLInformation == nil || t.DLQosFlowPerTNLInformation.UPTransportLayerInformation == nil {
		return out, fmt.Errorf("missing DL QoS flow per TNL information")
	}
	up := t.DLQosFlowPerTNLInformation.UPTransportLayerInformation
	cfg, ok := up.Choice.(*ie.GTPTunnel)
	if !ok {
		return out, fmt.Errorf("unexpected UP transport choice %T", up.Choice)
	}
	if cfg.TransportLayerAddress == nil || cfg.GTPTEID == nil {
		return out, fmt.Errorf("incomplete GTP tunnel")
	}
	bs := cfg.TransportLayerAddress.Value
	out.bits = int(bs.BitLength)
	out.address = net.IP(bs.Bytes).String()
	teid := cfg.GTPTEID.Value
	if len(teid) != 4 {
		return out, fmt.Errorf("GTP-TEID length %d", len(teid))
	}
	out.teid = uint32(teid[0])<<24 | uint32(teid[1])<<16 | uint32(teid[2])<<8 | uint32(teid[3])
	for _, item := range t.DLQosFlowPerTNLInformation.AssociatedQosFlowList.List {
		if item.QosFlowIdentifier == nil {
			return out, fmt.Errorf("missing QFI")
		}
		out.qfis = append(out.qfis, uint8(item.QosFlowIdentifier.Value))
	}

	// Re-encode check.
	pd2 := aper.NewPerBitData(nil)
	if err := t.Write(pd2); err != nil {
		return out, fmt.Errorf("re-encode: %w", err)
	}
	out.reencodeIdentical = string(pd2.Bytes()) == string(raw)
	return out, nil
}

func main() {
	fmt.Printf("free5gc/ngap module: %s\n", "v1.2.0")
	fmt.Printf("type: ie.PDUSessionResourceSetupResponseTransfer\n\n")
	for _, arg := range os.Args[1:] {
		raw, err := hex.DecodeString(arg)
		if err != nil {
			fmt.Printf("%-58s bad hex\n", arg)
			continue
		}
		res, err := probe(raw)
		if err != nil {
			fmt.Printf("%-58s REJECTED: %v\n", arg, err)
			continue
		}
		fmt.Printf("%-58s OK addr=%s/%d teid=0x%08x qfis=%v consumed=%d/%d bits reencode-identical=%t\n",
			arg, res.address, res.bits, res.teid, res.qfis, res.consumed, len(raw)*8, res.reencodeIdentical)
	}
}
