/*
 * Encoder-only differential oracle for the pinned OpenAMSM asn1c NGAP APER
 * codec. It is evidence tooling, not part of the repository build.
 *
 * Reasons for a local copy of the generated sources:
 *   - OpenAMSM patches lib/asn1c/common/asn_internal.h to use ogs_malloc and
 *     includes "proto/ogs-proto.h"; the copy used here flips that block back to
 *     libc allocators so the codec can be compiled without the Open5GS core.
 *   - The build links a static archive because the full object list exceeds the
 *     Windows command line limit.
 *
 * Build (from a checkout of env-openamsm@594dec78):
 *   1. copy upstream/openamsm/lib/asn1c/{common,ngap} to a scratch tree;
 *   2. in common/asn_internal.h replace
 *        #if 0 / * modified by acetcom * /
 *      with
 *        #if 1 / * patched for standalone oracle * /
 *   3. compile this file with the same gcc flags and link against the archive
 *      built from the transitive closure of the generated .c files.
 *
 * Usage: oracle encode <ipv4|ipv6> <address> <teid> <qfi[,qfi...]>
 */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "NGAP_PDUSessionResourceSetupResponseTransfer.h"
#include "NGAP_QosFlowPerTNLInformation.h"
#include "NGAP_UPTransportLayerInformation.h"
#include "NGAP_GTPTunnel.h"
#include "NGAP_AssociatedQosFlowList.h"
#include "NGAP_AssociatedQosFlowItem.h"
#include "NGAP_TransportLayerAddress.h"

static int parse_address(const char *text, unsigned char *buf, int *bits)
{
    unsigned a, b, c, d;
    if (sscanf(text, "%u.%u.%u.%u", &a, &b, &c, &d) == 4 &&
        a < 256 && b < 256 && c < 256 && d < 256) {
        buf[0] = (unsigned char)a; buf[1] = (unsigned char)b;
        buf[2] = (unsigned char)c; buf[3] = (unsigned char)d;
        *bits = 32;
        return 0;
    }
    unsigned short groups[8];
    int count = 0, gap = -1;
    const char *p = text;
    while (*p) {
        if (*p == ':') {
            if (*(p + 1) == ':') {
                if (gap >= 0) return -1;
                gap = count;
                p += 2;
            } else {
                p++;
            }
            continue;
        }
        char *end = NULL;
        unsigned long v = strtoul(p, &end, 16);
        if (end == p || v > 0xffff || count >= 8) return -1;
        groups[count++] = (unsigned short)v;
        p = end;
    }
    if (count == 0 && gap < 0) return -1;
    unsigned short full[8] = {0};
    if (gap < 0) {
        if (count != 8) return -1;
        memcpy(full, groups, sizeof(full));
    } else {
        int tail = count - gap;
        for (int i = 0; i < gap; i++) full[i] = groups[i];
        for (int i = 0; i < tail; i++) full[8 - tail + i] = groups[gap + i];
    }
    for (int i = 0; i < 8; i++) {
        buf[i * 2] = (unsigned char)(full[i] >> 8);
        buf[i * 2 + 1] = (unsigned char)(full[i] & 0xff);
    }
    *bits = 128;
    return 0;
}

static void print_hex(const void *data, size_t len)
{
    const unsigned char *p = data;
    for (size_t i = 0; i < len; i++) printf("%02x", p[i]);
    printf("\n");
}

int main(int argc, char **argv)
{
    if (argc < 6 || strcmp(argv[1], "encode") != 0) {
        fprintf(stderr, "usage: oracle encode <ipv4|ipv6> <address> <teid> <qfi[,qfi...]>\n");
        return 2;
    }
    const char *family = argv[2];
    const char *address = argv[3];
    unsigned long teid = strtoul(argv[4], NULL, 0);
    int v6 = strcmp(family, "ipv6") == 0;

    NGAP_PDUSessionResourceSetupResponseTransfer_t msg;
    memset(&msg, 0, sizeof(msg));
    NGAP_QosFlowPerTNLInformation_t *perTNL = calloc(1, sizeof(*perTNL));
    NGAP_UPTransportLayerInformation_t *upTNL = calloc(1, sizeof(*upTNL));
    NGAP_GTPTunnel_t *tunnel = calloc(1, sizeof(*tunnel));
    NGAP_AssociatedQosFlowList_t *flows = calloc(1, sizeof(*flows));
    if (!perTNL || !upTNL || !tunnel || !flows) return 1;

    msg.dLQosFlowPerTNLInformation = perTNL;
    perTNL->uPTransportLayerInformation = upTNL;
    upTNL->present = NGAP_UPTransportLayerInformation_PR_gTPTunnel;
    upTNL->choice.gTPTunnel = tunnel;

    unsigned char addr[16];
    int bits = 0;
    if (parse_address(address, addr, &bits) != 0) return 1;
    if ((v6 && bits != 128) || (!v6 && bits != 32)) return 1;
    tunnel->transportLayerAddress.buf = malloc((size_t)bits / 8);
    if (!tunnel->transportLayerAddress.buf) return 1;
    memcpy(tunnel->transportLayerAddress.buf, addr, (size_t)bits / 8);
    tunnel->transportLayerAddress.size = (size_t)bits / 8;
    tunnel->transportLayerAddress.bits_unused = 0;

    tunnel->gTP_TEID.buf = malloc(4);
    if (!tunnel->gTP_TEID.buf) return 1;
    tunnel->gTP_TEID.size = 4;
    tunnel->gTP_TEID.buf[0] = (teid >> 24) & 0xff;
    tunnel->gTP_TEID.buf[1] = (teid >> 16) & 0xff;
    tunnel->gTP_TEID.buf[2] = (teid >> 8) & 0xff;
    tunnel->gTP_TEID.buf[3] = teid & 0xff;

    perTNL->associatedQosFlowList = flows;
    char *list = strdup(argv[5]);
    char *save = NULL;
    for (char *tok = strtok_r(list, ",", &save); tok; tok = strtok_r(NULL, ",", &save)) {
        NGAP_AssociatedQosFlowItem_t *item = calloc(1, sizeof(*item));
        if (!item) return 1;
        item->qosFlowIdentifier = (long)strtol(tok, NULL, 10);
        if (ASN_SEQUENCE_ADD(&flows->list, item) != 0) return 1;
    }
    free(list);

    void *buffer = NULL;
    ssize_t len = aper_encode_to_new_buffer(
        &asn_DEF_NGAP_PDUSessionResourceSetupResponseTransfer, NULL, &msg, &buffer);
    if (len < 0 || !buffer) {
        fprintf(stderr, "encode failed\n");
        return 1;
    }
    print_hex(buffer, (size_t)len);
    free(buffer);
    return 0;
}
