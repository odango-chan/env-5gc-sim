# Post-merge `main` verification (2026-11-23)

Verifies the merged `main` of the three repositories after the Scheme C
release/conformance chain. Each repository was checked out from its remote
`main` into a detached worktree; nothing was rebuilt from a feature branch.

| Repo | Verified `main` commit | Result |
| --- | --- | --- |
| `odango-chan/env-openamsm` | `3201202b579eb86068904599de6031c82376095c` (merge of #21; #14 `c441ef9` is the base) | build PASS, identity `93fcace…`, `tests/run_unit_tests.sh` rc=0 |
| `odango-chan/ca-5gc-sim` | `c09fe43f374fdcd18a92ad03596f2cec15527538` (merge of #79) | `go test ./...`, `go test -race ./internal/...`, `go vet ./...`, `gofmt -l cmd internal` (empty), `git diff --check` PASS |
| `odango-chan/ca-skills` | `a1ed951b1e677f824c644541a26f08be4dc4847f` (merge of #83) | `make verify` PASS; MAS lifecycle unittest PASS |

## Commands and logs

| Gate | Command | Log |
| --- | --- | --- |
| Owner build + identity | `./bin/env-openamsm build` | `logs/owner-build.log` (tail prints `build patch identity: 93fcace…`) |
| Owner unit suite | `./tests/run_unit_tests.sh` | `logs/owner-unit.log` |
| Peer tests | `go test ./... -count=1` | `logs/peer-gotest-run1.log`, `logs/peer-gotest-run2.log` (both rc=0) |
| Peer races | `go test -race ./internal/...` | `logs/peer-race.log` |
| Peer vet / format / diff | `go vet ./...`, `gofmt -l cmd internal`, `git diff --check` | `logs/peer-vet.log`, `logs/peer-gofmt.txt`, `logs/peer-diffcheck.log` |
| CA-SL source hygiene | `make verify` | `logs/skills-verify.log` |
| CA-SL lifecycle unittest | `python3 -m unittest discover -s tests -p test_mas_lifecycle_procedures.py` | `logs/skills-mas.log` |

The peer tests need the contract-gate venv (`PyYAML`, `jsonschema`,
`referencing`) on `PATH`; without it `TestS0_01SchemaOpenAPIAndFixtureGate`
reports `contract gate dependency missing`.

## Flake disclosure (pre-existing, not caused by the merge)

The first full peer run failed at
`cmd/mock-amf TestProcessRunFailureNotificationScenario`:
`imsi-999700000000001/1 has N1N2 disposition CONSUMED, not PENDING_ASYNC`
(`logs/peer-gotest-first-fail.log`). The test is timing-sensitive in the
process-level peer harness. Characterization: the single test passed 2/3 runs
(`logs/peer-flake-3.log` is the failing one); the full suite then passed twice
in a row on the same `main` tree (`peer-gotest-run1/2.log`). No Go source was
changed by the merge of #14/#21/#79/#83; the flake reproduces on the pre-merge
feature head as well. It is tracked separately and is not a Scheme C release
gate.

## Scope

This evidence covers post-merge verification only. The Scheme C protocol
determination and real `ac` E2E remain in
`artifacts/acceptance/20261123-scheme-c-release-conformance/` and
`artifacts/acceptance/20261123-scheme-c-reconcile/`. No tag, release, or
Network-requested ReleaseSMContext / CA Agent E2E was performed.
