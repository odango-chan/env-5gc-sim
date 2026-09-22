#!/usr/bin/env python3
"""Classify S7 hidden consumers across sibling ConnectionAgent repositories."""

from __future__ import annotations

import argparse
import json
import subprocess
from pathlib import Path

PATTERNS = {
    "legacy_simulator_import": "github.com/odango-chan/ca-sandbox/simulator",
    "unknown_disposition": "UnknownDisposition",
    "response_suppressed": "ResponseSuppressed",
    "response_suppressed_lower": "responseSuppressed",
    "pending_mutation": "pendingMutation",
    "observe_predicates": "ObservePredicates",
    "ground_truth": "GroundTruth",
    "ground_truth_lower": "groundtruth",
    "sandbox_mcp": "sandbox-mcp",
    "provider_listen": "provider-listen",
    "legacy_formal_judge": "judgeFormalRuntimeCase",
    "legacy_formal_executor": "executeLegacyFormalRuntimeSandboxInput",
    "legacy_formal_executor_type": "formalRuntimeSandboxExecutor",
    "legacy_unbound_formal_case_call": "ExecuteFormalRuntimeSandboxCase(context.Background(), set, task)",
    "legacy_unbound_formal_input_call": "ExecuteFormalRuntimeSandboxInput(ctx, set, task)",
}

TEXT_SUFFIXES = {
    ".go", ".py", ".sh", ".js", ".ts", ".tsx", ".vue", ".json", ".yaml", ".yml",
    ".toml", ".md", ".txt", ".mod", ".sum",
}


def parse_args() -> argparse.Namespace:
    here = Path(__file__).resolve().parents[1]
    parent = here.parent
    parser = argparse.ArgumentParser()
    parser.add_argument("--sim-repo", type=Path, default=here)
    parser.add_argument("--sandbox-repo", type=Path, default=parent / "ca-sandbox")
    parser.add_argument("--fabric-repo", type=Path, default=parent / "ca-service-fabric")
    parser.add_argument("--runtime-repo", type=Path, default=parent / "ca-runtime")
    parser.add_argument("--benchmark-engine-repo", type=Path, default=parent / "ca-benchmark-engine")
    parser.add_argument("--lab-repo", type=Path, default=parent / "ca-lab")
    parser.add_argument("--output", type=Path)
    parser.add_argument("--require-clean", action="store_true")
    return parser.parse_args()


def git(repo: Path, *args: str) -> str:
    result = subprocess.run(
        ["git", "-C", str(repo), *args],
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        check=True,
    )
    return result.stdout


LEGACY_ENGINE_FORMAL = {
    "server/v2alpha1/runtime_sandbox_formal.go",
    "server/v2alpha1/formal_judgment.go",
    "server/v2alpha1/runtime_sandbox_integration_test.go",
    "server/v2alpha1/formal_judgment_test.go",
    "server/v2alpha1/runtime_sandbox_remote_test.go",
}

# The scan is for hidden *cross-repository consumers* of the retired Engine
# formal path.  These files are themselves inventory tooling or owner-local /
# compatibility surfaces.  Matching a historical symbol in them is not a
# consumer of the retired path and must not make S7 fail closed.
RETAINED_TOOLING = {
    "scripts/s7-hidden-consumer-scan.py",
    "scripts/s7-remove-engine-legacy-formal.py",
}

RETAINED_OWNER_LOCAL = {
    "ca-sandbox": ("cmd/ca-sandbox/main.go", "internal/legacymcp/", "managed/", "surface/", "simulator/"),
    "ca-lab": (
        "examples/integration/source-baseline.json",
        "internal/server/m2.go",
        "internal/server/m2b.go",
        "scripts/m3-lower-chain-active-cancel.sh",
        "scripts/m3-lower-chain-cancel-restart-case.sh",
        "scripts/m3-public-real-case.sh",
        "scripts/m3-sandbox-lifecycle-case.sh",
    ),
    "ca-runtime": ("adapter/mcpprovider/fault_receipt.go",),
    "ca-service-fabric": ("scripts/live_simulated_acceptance.py",),
    # C8 admits the Sandbox owner's immutable fault-receipt material. Its
    # responseSuppressed field is owner-native evidence, not a consumer of
    # the retired Engine formal path or legacy simulator shortcut.
    "ca-benchmark-engine": ("internal/evidenceclosure/sandbox_material.go",),
}


def classification(repo_name: str, rel: str, pattern: str, line_text: str) -> str:
    path = rel.replace("\\", "/")
    suffix = Path(path).suffix.lower()
    stripped = line_text.lstrip()

    if path in RETAINED_TOOLING:
        return "RETAIN_TOOLING"
    if any(path == prefix or path.startswith(prefix) for prefix in RETAINED_OWNER_LOCAL.get(repo_name, ())):
        return "RETAIN_OWNER_LOCAL_OR_COMPAT"
    if path.startswith(("docs/", "artifacts/")) or suffix == ".md":
        return "RETAIN_NONPRODUCTION"
    if stripped.startswith(("//", "#", "/*", "*")):
        return "RETAIN_COMMENT"
    if repo_name == "ca-benchmark-engine" and path in LEGACY_ENGINE_FORMAL:
        return "REQUIRED_CONSUMER"
    if path.endswith("_test.go") or "/testdata/" in f"/{path}/":
        return "RETAIN_TEST_OR_CHARACTERIZATION"
    if repo_name == "ca-sandbox" and path.startswith("simulator/"):
        return "LEGACY_OWNER_SOURCE"
    if (
        repo_name == "ca-benchmark-engine"
        and pattern in {"ground_truth", "ground_truth_lower"}
    ):
        return "RETAIN_EVALUATOR_GROUNDTRUTH"
    return "REQUIRED_CONSUMER"


def main() -> int:
    args = parse_args()
    repos = {
        "ca-5gc-sim": args.sim_repo.resolve(),
        "ca-sandbox": args.sandbox_repo.resolve(),
        "ca-service-fabric": args.fabric_repo.resolve(),
        "ca-runtime": args.runtime_repo.resolve(),
        "ca-benchmark-engine": args.benchmark_engine_repo.resolve(),
        "ca-lab": args.lab_repo.resolve(),
    }

    findings: list[dict[str, object]] = []
    repo_refs: dict[str, str] = {}
    dirty: dict[str, list[str]] = {}

    for name, repo in repos.items():
        if not (repo / ".git").exists():
            raise RuntimeError(f"missing git checkout: {repo}")
        repo_refs[name] = git(repo, "rev-parse", "HEAD").strip()
        status = [line for line in git(repo, "status", "--porcelain", "--untracked-files=no").splitlines() if line.strip()]
        if status:
            dirty[name] = status
        files = [line for line in git(repo, "ls-files").splitlines() if line.strip()]
        for rel in files:
            path = repo / rel
            if not path.is_file() or (path.suffix.lower() not in TEXT_SUFFIXES and path.name not in {"go.mod", "go.sum"}):
                continue
            try:
                text = path.read_text(encoding="utf-8")
            except UnicodeDecodeError:
                continue
            for key, needle in PATTERNS.items():
                start = 0
                while True:
                    index = text.find(needle, start)
                    if index < 0:
                        break
                    line = text.count("\n", 0, index) + 1
                    line_start = text.rfind("\n", 0, index) + 1
                    line_end = text.find("\n", index)
                    if line_end < 0:
                        line_end = len(text)
                    line_text = text[line_start:line_end]
                    findings.append({
                        "repository": name,
                        "path": rel,
                        "line": line,
                        "pattern": key,
                        "needle": needle,
                        "classification": classification(name, rel, key, line_text),
                    })
                    start = index + len(needle)

    required = [x for x in findings if x["classification"] == "REQUIRED_CONSUMER"]
    retained = [x for x in findings if str(x["classification"]).startswith("RETAIN_")]
    result = {
        "schemaVersion": "ca-5gc-sim.s7-hidden-consumer-scan/v1",
        "repositoryRefs": repo_refs,
        "dirtyWorktrees": dirty,
        "patterns": PATTERNS,
        "findingCount": len(findings),
        "requiredConsumerCount": len(required),
        "retainedFindingCount": len(retained),
        "findings": findings,
    }

    encoded = json.dumps(result, indent=2, sort_keys=True) + "\n"
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(encoded, encoding="utf-8")
    else:
        print(encoded, end="")

    if args.require_clean and (dirty or required):
        if dirty:
            print("S7 scan refused: dirty worktree(s): " + ", ".join(sorted(dirty)), flush=True)
        if required:
            print(f"S7 scan refused: {len(required)} REQUIRED_CONSUMER finding(s)", flush=True)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
