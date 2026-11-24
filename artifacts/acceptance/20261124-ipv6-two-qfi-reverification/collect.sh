#!/usr/bin/env bash
# Collect the re-verification logs into this evidence directory.
set -uo pipefail

EV=/mnt/c/Users/z00587616/Documents/ConnectionAgent/ca-5gc-sim/artifacts/acceptance/20261124-ipv6-two-qfi-reverification
cd "$EV" || exit 1

VEC="000fe020010db80000000000000000000000021020304004070fc0"
GOLDENS=(
  "0003e00a0a0008000003e90001"
  "0003e0c0a80a010102030404010080"
  "000fe020010db8000000000000000000000001000003eb0001"
  "0003e00a141e28123456780801014090"
  "$VEC"
)
MALFORMED=(
  "000fe020010db800000000000000000000001020304004070fc0"
  "000fe020010db8000000000000000000000002102030400407"
  "0003e0c0a80a010102030404010080ff"
)

{
  echo "# asn1c (OpenAMSM pinned NGAP r19.2.0) APER encoder vectors"
  echo
  echo "source: env-openamsm@594dec78 upstream/openamsm/lib/asn1c/{common,ngap}"
  echo "driver: oracle-driver.c (see asn1c-oracle.sh for the build)"
  echo
  bash asn1c-oracle.sh 2>&1
} > asn1c-oracle-vectors.txt
echo "--- asn1c-oracle-vectors.txt ---"
cat asn1c-oracle-vectors.txt

{
  echo "# Free5GC v1.2.0 decode of the stored vectors"
  echo
  echo "\$ go run . <vectors>"
  cd "$EV/free5gc-probe" || exit 1
  GOFLAGS=-mod=mod GOPROXY=off GOWORK=off go run . "${GOLDENS[@]}" "${MALFORMED[@]}" 2>&1
} > "$EV/free5gc-decode.txt"
echo "--- free5gc-decode.txt ---"
cat "$EV/free5gc-decode.txt"

echo "--- pycrate-decode.txt ---"
"$HOME/pyr-venv/bin/python" "$EV/pycrate-check.py" > "$EV/pycrate-decode.txt" 2>&1
cat "$EV/pycrate-decode.txt"
