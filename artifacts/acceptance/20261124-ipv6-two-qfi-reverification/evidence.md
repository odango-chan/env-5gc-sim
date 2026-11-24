# IPv6 Two-QFI Setup Response vector re-verification

**Date:** 2026-11-24
**Vector:** `000fe020010db80000000000000000000000021020304004070fc0`
**Parameters:** IPv6 `2001:db8::2`, TEID `0x10203040`, QFI `7` and `63`
**Code under test:** `internal/mockamf/n2transfer` (`EncodeSetupResponseTransfer`,
`DecodeSetupResponseTransfer`)

## 1. Why this record exists

The 2026-11-24 Free5GC codec audit recorded that this stored Mock AMF golden
vector was rejected by **both** free5gc/ngap and pycrate, and concluded that the
vector or its generation was wrong. That conclusion could not be reproduced.
This directory keeps the reproduction so the claim is settled with evidence
rather than by editing an expectation.

## 2. Result

The vector is **valid**, and both the vector and the encoder are correct. Three
independent implementations agree:

| Implementation | Version / pin | Decode | Independent encode |
| --- | --- | --- | --- |
| OpenAMSM asn1c APER encoder (C) | `env-openamsm@594dec78`, NGAP R19.2.0 | n/a (encoder) | produces exactly this vector |
| free5gc/ngap generated APER codec (Go) | `ngap v1.2.0` | `2001:db8::2/128`, TEID `0x10203040`, QFI `[7 63]`, 210 of 216 bits consumed, re-encode byte-identical | re-encode byte-identical |
| pycrate (Python ASN.1) | `0.8.1` | same values | `to_aper()` byte-identical |

Details:

- `asn1c-oracle-vectors.txt` - the pinned asn1c encoder rebuilt from
  `upstream/openamsm/lib/asn1c/{common,ngap}` and driven by `oracle-driver.c`;
  the `ipv6 2001:db8::2 270544960 7,63` row is byte-identical to the stored
  golden vector.
- `free5gc-decode.txt` - `ie.PDUSessionResourceSetupResponseTransfer` decodes
  the address, TEID and both QFIs, consumes 210 of 216 bits (only the six APER
  pad bits remain) and re-encodes byte-identically.
- `pycrate-decode.txt` - the same fields, plus an independent encode that
  reproduces the stored bytes exactly.

## 3. Negative controls

Accepting the vector is only meaningful if the same decoders reject malformed
variants derived from it. Both do:

| Input | free5gc/ngap v1.2.0 | pycrate 0.8.1 |
| --- | --- | --- |
| address short by one octet (`...0000001020304004070fc0`) | rejected (getBits out of range) | rejected (`bitlen overflow`) |
| truncated final octet | rejected (read past end) | rejected (`bitlen overflow`) |
| well-formed vector + one trailing octet | rejected by this probe's strict-consumption check (114 of 128 bits); the transfer decoder alone tolerates trailing octets | accepted - pycrate tolerates trailing bytes |

The last row is the reason `DecodeSetupResponseTransfer` and the free5gc probe
enforce strict consumption themselves: neither upstream decoder reports
unconsumed trailing bytes.

## 4. Boundary coverage added with this record

`internal/mockamf/n2transfer/n2transfer_test.go` now pins asn1c oracle output
for (all rows also in `asn1c-oracle-vectors.txt`):

| Case | Vector |
| --- | --- |
| IPv6, QFI `1,63` (both edges) | `000fe020010db80000000000000000000000021020304004010fc0` |
| IPv6, TEID `0xffffffff` | `000fe020010db8000000000000000000000001ffffffff04010080` |
| IPv4, `255.255.255.255`, TEID 1, QFI 63 | `0003e0ffffffff00000001003f` |
| IPv4, QFI `1,63` | `0003e00a0a0008000003e904010fc0` |
| IPv6, all 63 distinct QFIs | `000fe020010db800000000000000000000000210203040f8010080...0f03d0f83f0` |

`TestSetupResponseMultiQFIBoundaries` asserts the constrained
`AssociatedQosFlowList` count field (`count-1 = 62` for 63 flows), that
`QFI 1` and `QFI 63` stay distinct, and that a multi-flow response is decoded as
a list instead of being collapsed to a single flow. A 64-entry list cannot be
built from distinct accepted QFIs (this endpoint rejects QFI `0`), so the largest
distinct list is 63 entries; a 64-entry list is only reachable by repeating a
QFI, which the encoder rejects.

## 5. Reproduce

```bash
# WSL2/Linux, Go 1.26, gcc, python3 with pycrate installed
cd artifacts/acceptance/20261124-ipv6-two-qfi-reverification
bash collect.sh          # writes the three log files in this directory
GOFLAGS=-mod=mod go test ./internal/mockamf/n2transfer/  # from the repo root
```

## 6. Consequences

- No encoder change is required; the pre-existing test expectation stays.
- The multi-flow path is exercised beyond a single flow (two and 63 flows).
- The audit note `docs/evidence/free5gc-openamsm-vectors-20261124.md` in
  `ca-client-tools` and its NGAP coverage matrix are corrected by the same work.
