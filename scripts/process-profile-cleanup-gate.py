#!/usr/bin/env python3
"""Fail if the retired process profile leaks beyond rejection/history evidence."""
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
TERMS = (
    "serve-standalone",
    "FiveGCSimStandaloneConfig",
    "standalone-deterministic-simulator",
    "integrated-reference-simulation",
    "StandaloneLocalFabric",
    "StandaloneLocalScheduler",
    "standalone-local-scheduler",
    "standalone-local-environment",
)
SCOPES = ("cmd", "internal", "examples", "README.md", "docs", "schemas")
ALLOWED = {
    Path("cmd/ca-5gc-sim/main_test.go"),
    Path("internal/app/process_local_test.go"),
    Path("internal/config/config_test.go"),
    Path("docs/migration/phase-acceptance.md"),
    Path("docs/WORK.md"),
}
failures = []
for scope in SCOPES:
    path = ROOT / scope
    files = [path] if path.is_file() else path.rglob("*") if path.exists() else []
    for file in files:
        if not file.is_file() or ".git" in file.parts:
            continue
        try:
            content = file.read_text()
        except UnicodeDecodeError:
            continue
        found = [term for term in TERMS if term in content]
        if found and file.relative_to(ROOT) not in ALLOWED:
            failures.append(f"{file.relative_to(ROOT)}: {', '.join(found)}")
if failures:
    print("retired process profile reference(s) outside rejection tests / superseded P1 history / current removal status:")
    print("\n".join(failures))
    sys.exit(1)
print("process profile cleanup gate PASS: retired names occur only in rejection assertions, superseded P1 history, and current removal status")
