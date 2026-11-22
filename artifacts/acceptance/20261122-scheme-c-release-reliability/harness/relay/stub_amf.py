#!/usr/bin/env python3
"""Deterministic Namf failure-injection stub for the Scheme C relay P0 run.

The real NW-Agent relay forwards N1N2MessageTransfer to OPENAMSM_AMF_BASE.
Pointing that base at this stub lets a run keep the *establishment* transfer
real (forwarded to the Mock AMF) while making the *Modify* transfer reject or
stall. It never fabricates anything else: every other path is forwarded
byte-for-byte.

Modes:
  forward             forward every transfer
  reject-transfer N   forward transfers 1..N-1, reject N+ with
                      200 {"cause":"N1_MSG_NOT_TRANSFERRED"}
  hang-transfer N     forward transfers 1..N-1, sleep then 504 for N+
"""

from __future__ import annotations

import argparse
import itertools
import json
import sys
import time
from typing import Dict, Tuple

sys.path.insert(0, "/Users/xiaotuanzi/ConnectionAgent/env-openamsm-qdelta/build/openamsm-source/tools/nw-agent")

from h2_client import h2_request  # noqa: E402
from h2_server import H2Server  # noqa: E402

TRANSFER_SUFFIX = "/n1-n2-messages"


class Stub:
    def __init__(self, upstream: str, mode: str, index: int, hang_seconds: float):
        self.upstream = upstream.rstrip("/")
        self.mode = mode
        self.index = index
        self.hang_seconds = hang_seconds
        self.counter = itertools.count(1)
        self.log = []

    def record(self, **fields) -> None:
        self.log.append(fields)
        print(json.dumps(fields, sort_keys=True), flush=True)

    def __call__(
        self, method: str, path: str, headers: Dict[str, str], body: bytes
    ) -> Tuple[int, Dict[str, str], bytes]:
        ctype = headers.get("Content-Type") or headers.get("content-type") or "application/json"
        transfer = path.endswith(TRANSFER_SUFFIX)
        n = next(self.counter) if transfer else 0
        if transfer and self.mode != "forward" and n >= self.index:
            self.record(event="stub.inject", transfer=n, mode=self.mode, path=path)
            if self.mode == "reject-transfer":
                payload = json.dumps({"cause": "N1_MSG_NOT_TRANSFERRED"}).encode()
                return (
                    200,
                    {"content-type": "application/json"},
                    payload,
                )
            # hang-transfer: keep the Owner's Namf transaction open. The SMF
            # SBI client-wait timer (10 s) must fail the delta closed first;
            # this late response is then a duplicate/late answer.
            time.sleep(self.hang_seconds)
            payload = json.dumps({"cause": "N1_N2_TRANSFER_INITIATED"}).encode()
            return (200, {"content-type": "application/json"}, payload)

        url = self.upstream + path
        status, out, out_headers = h2_request(
            method, url, body=body, headers={"Content-Type": ctype}, timeout=30.0
        )
        self.record(event="stub.forward", transfer=n, path=path, status=status)
        hdrs = {}
        for k, v in out_headers.items():
            if k.lower() == "content-type":
                hdrs["content-type"] = v
        return status, hdrs or {"content-type": ctype}, out


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--listen", required=True)
    ap.add_argument("--upstream", required=True)
    ap.add_argument("--mode", default="forward")
    ap.add_argument("--index", type=int, default=2)
    ap.add_argument("--hang-seconds", type=float, default=40.0)
    args = ap.parse_args()
    host, port = args.listen.rsplit(":", 1)
    stub = Stub(args.upstream, args.mode, args.index, args.hang_seconds)
    server = H2Server(host, int(port), stub)
    server.bind()
    print(f"STUB_READY {host}:{port} mode={args.mode} upstream={args.upstream}", flush=True)
    server.serve_forever()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
