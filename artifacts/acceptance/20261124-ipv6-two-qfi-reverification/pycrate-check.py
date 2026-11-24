#!/usr/bin/env python3
"""Independent pycrate decode/encode check (ephemeral oracle, not product code).

Decodes the stored Mock AMF PDUSessionResourceSetupResponseTransfer vectors,
encodes the IPv6 two-QFI parameters from scratch, and shows which malformed
variants pycrate rejects.
"""
import pycrate_asn1dir.NGAP as NGAP

try:
    from importlib.metadata import version as _dist_version

    VERSION = _dist_version("pycrate")
except Exception:  # noqa: BLE001 - older installs do not expose metadata
    VERSION = "unknown"


def find(name):
    for mod in (
        NGAP.NGAP_PDU_Contents,
        NGAP.NGAP_IEs,
        NGAP.NGAP_Containers,
        NGAP.NGAP_PDU_Descriptions,
        NGAP.NGAP_CommonDataTypes,
    ):
        if hasattr(mod, name):
            return getattr(mod, name)
    raise LookupError(name)


TYPE = find("PDUSessionResourceSetupResponseTransfer")

GOLDEN = "000fe020010db80000000000000000000000021020304004070fc0"


def show(name, hexstr):
    data = bytes.fromhex(hexstr)
    try:
        TYPE.from_aper(data)
    except Exception as exc:  # noqa: BLE001 - report the decoder's own message
        print(f"{name:34s} REJECTED: {type(exc).__name__}: {exc}")
        return None
    val = TYPE.get_val()
    qos = val["dLQosFlowPerTNLInformation"]
    tun = qos["uPTransportLayerInformation"][1]
    addr, bits = tun["transportLayerAddress"]
    teid = tun["gTP-TEID"]
    qfis = [i["qosFlowIdentifier"] for i in qos["associatedQosFlowList"]]
    if bits == 128:
        groups = [(addr >> (112 - 16 * i)) & 0xFFFF for i in range(8)]
        ip = ":".join(f"{g:x}" for g in groups)
    else:
        ip = ".".join(str((addr >> s) & 0xFF) for s in (24, 16, 8, 0))
    print(f"{name:34s} OK addr={ip}/{bits} teid=0x{int.from_bytes(teid, 'big'):08x} qfis={qfis}")
    return val


print(f"pycrate version: {VERSION}")
print()
print("== decode stored goldens ==")
show("ipv4 one", "0003e00a0a0008000003e90001")
show("ipv4 two", "0003e0c0a80a010102030404010080")
show("ipv6 one", "000fe020010db8000000000000000000000001000003eb0001")
show("ipv4 three", "0003e00a141e28123456780801014090")
golden = show("ipv6 two (audit claim)", GOLDEN)
show("ipv6 max teid", "000fe020010db8000000000000000000000001ffffffff04010080")
show("ipv4 max address qfi 63", "0003e0ffffffff00000001003f")

print()
print("== malformed variants ==")
show("address short by one octet", "000fe020010db800000000000000000000001020304004070fc0")
show("truncated last octet", "000fe020010db8000000000000000000000002102030400407")
show("extra trailing octet", "0003e0c0a80a010102030404010080ff")

print()
print("== independent encode from the same parameters ==")
TYPE.set_val(golden)
enc = TYPE.to_aper().hex()
print(f"pycrate encode ipv6 two : {enc}")
print(f"stored golden           : {GOLDEN}")
print(f"byte-identical          : {enc == GOLDEN}")
