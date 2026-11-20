# Mock AMF conformance evidence (2026-11-20)

Owner-local evidence for the second Mock AMF implementation round (#66). It
records what was executed on this machine and what is deliberately not claimed.
The canonical case definitions are §16.2 of
[`docs/design/mock-amf-sbi-peer.md`](../../../docs/design/mock-amf-sbi-peer.md).

## 1. Identity

| Item | Value |
| --- | --- |
| Repository | `env-5gc-sim` (GitHub `odango-chan/env-5gc-sim`) |
| Branch | `work/mock-amf-conformance-20261120` → PR #71 |
| Base | `fix/mock-amf-namf-diagnostics-20261120` head `171c8f2` on `main` `83c06e8` |
| Tracking | #66 (peer), #72 (docs UTF-8 repair), #73 (CI billing blocker) |
| Host | Windows 11 native, `go1.26.6 windows/amd64` |
| External reference | `env-openamsm@594dec78` (pinned OpenAPI + asn1c APER codec), `ca-client-tools@0001c61` (`protocol/nas5gsm`) |

## 2. Executed gates

All commands ran with `GOWORK=off` and a workspace-local `GOCACHE`; each log in
this directory ends with its own `EXIT=` line.

| Gate | Command | Result | Log |
| --- | --- | --- | --- |
| Unit/integration | `go test ./...` | PASS | `go-test.log` |
| Race | `go test -race ./internal/...` | PASS | `go-test-race-internal.log` |
| Vet | `go vet ./...` | PASS | `go-vet.log` |
| gofmt | `gofmt -l` on LF-normalized copies of `cmd/**`, `internal/**` | PASS (empty) | `gofmt.log` |
| Native build | `go build -o … ./cmd/mock-amf`, `./cmd/env-5gc-sim` | PASS | `go-build-mock-amf.log`, `go-build-env-5gc-sim.log` |
| Contract gate | `python scripts/contract_gate.py` | PASS (15 schemas) | `contract-gate.log` |
| Package boundary | `python scripts/package_boundary.py` | PASS | `package-boundary.log` |
| Embedded assets | `python scripts/embedded_contract_assets.py` | PASS | `embedded-contract-assets.log` |
| Whitespace | `git diff --check` | PASS | `git-diff-check.txt` |
| Mock AMF tests | `go test -v ./internal/mockamf/...` | 51 top-level PASS, 0 FAIL | `mockamf-verbose-tests.log` |
| Process tests | `go test -v ./cmd/mock-amf` | 5 PASS, 0 FAIL | `mockamf-process-verbose-tests.log` |
| Windows native process | same process tests, real `mock-amf.exe` child processes | PASS | `windows-native-process.log` |
| N2 encoder oracle | asn1c APER codec from `env-openamsm@594dec78`, rebuilt and driven by `oracle-driver.c` | PASS, 6 vectors byte-compared | `asn1c-oracle-vectors.txt`, `oracle-vectors-raw.txt` |
| Strict JSON tail | `go test ./internal/mockamf/ -run 'TestDecodeStrictJSON|TestNamfRejectsRootJSONWithTrailingValue'` | PASS, 25 + 3 cases | `namf-strict-json-tests.log` |

`go test -race ./internal/...` covers the new state machine, waiters, failure
notification sender and status callback path.

## 3. Environment limitation (not a code failure)

`Owner Verify` and `windows-process-smoke` on PR #71 fail before any step runs:

```
The job was not started because recent account payments have failed or your
spending limit needs to be increased. Please check the 'Billing & plans'
section in your settings
```

Job `136027455989` (run `44657558934`) has `steps: []` and `runner_id: 0`. This is
recorded as `ENVIRONMENT_BLOCKED` in #73. **No CI PASS is claimed for any gate in
this directory.**

## 4. Case → evidence index

| Case | Evidence |
| --- | --- |
| AMF-01 | `mockamf-verbose-tests.log::TestScenarioEstablishSuccess`, `mockamf-process-verbose-tests.log::TestProcessRunEstablishScenarioOverH2C` |
| AMF-02 | `TestScenarioEstablishSuccess` (release step, 204) |
| AMF-03 | `TestSyncRejectionReturnsN1NotTransferred`, `TestAsyncRejectionSendsStandardFailureNotification`, `TestProcessRunFailureNotificationScenario` |
| AMF-05 | `TestDuplicateN1N2IsConflictWithoutSecondConsumption` |
| AMF-06 | `TestTwoUEParallelEstablishment`, `TestTwoSessionsDoNotCrossDeliver` |
| AMF-07 | `TestReleaseRetiresKeyWithoutGuessing`, `TestResetRejectsStaleCallback` |
| AMF-08 | `TestResetRotatesGenerationAndFencesSessions`, `TestSMContextStatusAfterResetIsStale` |
| AMF-09 | `TestNamfRequestValidation` (24 sub-cases), `TestNamfBodyLimit`, `TestNamfMultipartRootMustBeJSONFirst`, `TestNamfRejectsPartWithoutContentID` |
| AMF-13 | `TestRoutingOverrideRetargetsHostKeepsPath`, `TestDocumentedRoutingMismatchIsExplicit` |
| AMF-14 | `TestSMContextStatusReleasedCorrelates`, `TestSMContextStatusDuplicateIsRecordedNotDoubleApplied`, `TestSMContextStatusUnknownContextIsRejected`, `TestSMContextStatusWrongPSIIsRejected`, `TestSMContextStatusRejectsBadBodies`, `TestSMContextStatusBeforeBindIsBuffered`, `TestSMContextStatusUnchangedKeepsSessionUsable` |
| AMF-15 | `TestN1OptionalEPCOIsEncodedIntoCreate` (with/without ePCO) |

Cases with no evidence here: AMF-04, AMF-11, AMF-12 (`NOT_RUN`) and AMF-10
(`BLOCKED` by `ca-agent-demo#220/#215/#216`).

## 5. Protocol facts asserted by the tests

- Success response is `200` + `{"cause":"N1_N2_TRANSFER_INITIATED"}` and no
  `Location`, exactly one JSON property.
- Asynchronous rejection is `202` + `Location` + `{"cause":"ATTEMPTING_TO_REACH_UE"}`.
- `N1N2MsgTxfrFailureNotification` carries exactly `{cause, n1n2MsgDataUri}`; the
  URI equals the 202 `Location`; the fake SMF finds the session by that URI, the
  same rule as `src/smf/namf-handler.c`.
- Duplicate transfer is `409` + `N1N2MessageTransferError` (`error.status=409`).
- Unknown/retired SM Context is `404` + `ProblemDetails`; malformed input is
  `400`; oversized body is `413`; wrong media type is `415`.
- `SmContextStatusNotification` requires `statusInfo.resourceStatus` from the
  TS 29.502 enum; `RELEASED` retires the session, `UNCHANGED` does not.
- N2 response Transfer decoded by an independent decoder yields the configured
  RAN address, nonzero dynamically bound TEID and the exact QFI set; golden
  vectors from the pinned asn1c codec are decoded field by field.

## 6. Explicit non-claims

- No real OpenAMSM SMF consumed any message in this run; D3 stays BLOCKED.
- No CA Agent parity or `FULL_INTERFACE_PARITY_PASS`.
- No user-plane / N3 traffic verification.
- No CI PASS (#73).

## 6.1 PR #71 closing review item — strict JSON tail

`decodeStrictJSON()` used to prove "nothing follows the body" by decoding the
remainder into `struct{}` with `DisallowUnknownFields`. That probe answers a
different question: it only tolerated unknown *properties*, so a second JSON
value or illegal trailing octets made it fail and the function then returned
"no trailing data". A trailing object was rejected only by accident of the
unknown-field rule.

The function now decodes the remainder into `json.RawMessage` and accepts only
`io.EOF`; a second value is reported as a trailing JSON value and every other
decoder error is returned unchanged. `TestDecodeStrictJSONRequiresOneCompleteValue`
pins 25 cases across the accept/reject boundary, and
`TestNamfRejectsRootJSONWithTrailingValue` proves the ingress answers
`400 INVALID_JSON` for a contract-shaped transfer whose root part is followed by
a second object, a second scalar or illegal bytes. Evidence:
`namf-strict-json-tests.log`; all other gates in §2 were re-executed on this
commit (`ab0b052`).

## 7. Independent N2 encoder oracle

The pinned asn1c APER codec (the same generated code the real OpenAMSM SMF uses)
was rebuilt from `env-openamsm@594dec78` and driven as an encoder oracle. Six
vectors — IPv4/IPv6, one to three QoS flows, TEIDs `0x01020304`, `0x12345678`,
`0x10203040`, and QFI 63 — are byte-compared in
`TestEncodeSetupResponseTransferGoldenVectors` and decoded field by field in
`TestDecodeSetupResponseTransferGoldenVectors`. The build recipe, source pin and
raw outputs are in `asn1c-oracle-vectors.txt` / `oracle-vectors-raw.txt`; the
driver is `oracle-driver.c`. This is still not a real-SMF acceptance: it proves
the APER encoding, not that `smf/ngap-handler.c` consumed it.
