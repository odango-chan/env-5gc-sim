#!/usr/bin/env bash
# Rebuild the pinned OpenAMSM asn1c NGAP APER encoder and emit the
# PDUSessionResourceSetupResponseTransfer vectors used as golden vectors.
#
# This is evidence tooling, not part of any product build.
#
# Prerequisites: env-openamsm@594dec78 checked out under $HOME, gcc, python3.
#   common/asn_internal.h is patched back to the libc allocator because the
#   Open5GS core is not built here.
set -euo pipefail

SRC="${OPENAMSM_ASN1C:-$HOME/env-openamsm/upstream/openamsm/lib/asn1c}"
STAGE="${STAGE:-$HOME/codec-oracle/asn1c}"
DRIVER="$(cd "$(dirname "$0")" && pwd)/oracle-driver.c"

rm -rf "$STAGE"
mkdir -p "$STAGE"
cp -r "$SRC/common" "$SRC/ngap" "$STAGE"/
cp "$DRIVER" "$STAGE/oracle-driver.c"

python3 - "$STAGE/common/asn_internal.h" <<'PY'
import re, sys
path = sys.argv[1]
text = open(path, encoding='utf-8', errors='replace').read()
new, n = re.subn(r'#if 0(\s*/\*\s*modified by acetcom\s*\*/)', r'#if 1\1', text, count=1)
if n != 1:
    raise SystemExit('allocator block not found in asn_internal.h')
open(path, 'w', encoding='utf-8').write(new)
print('patched: common/asn_internal.h allocator block -> libc')
PY

cd "$STAGE"
find common ngap -name '*.c' | sort > sources.txt
echo "generated sources: $(wc -l < sources.txt)"
mkdir -p obj
xargs -a sources.txt -P "$(nproc)" -I{} sh -c '
  out="obj/$(echo "{}" | tr "/" "_").o"
  gcc -c -O1 -w -D__STDC_NO_THREADS__=1 -Icommon -Ingap "{}" -o "$out"
'
ar rcs liboracle.a obj/*.o
gcc -O1 -w -D__STDC_NO_THREADS__=1 -Icommon -Ingap oracle-driver.c liboracle.a -o oracle
echo "built: $STAGE/oracle"

echo
echo "== vectors =="
QFIS63="$(seq -s, 1 63)"
run() {
  printf '%-46s ' "$*"
  "$STAGE/oracle" "$@"
}
run encode ipv4 10.10.0.8 1001 1
run encode ipv4 10.10.0.9 1002 1
run encode ipv4 192.168.10.1 16909060 1,2
run encode ipv6 2001:db8::1 1003 1
run encode ipv4 10.20.30.40 305419896 1,5,9
run encode ipv6 2001:db8::2 270544960 7,63
run encode ipv6 2001:db8::2 270544960 1,63
run encode ipv6 2001:db8::1 4294967295 1,2
run encode ipv4 255.255.255.255 1 63
run encode ipv4 10.10.0.8 1001 1,63
run encode ipv6 2001:db8::2 270544960 "$QFIS63"
