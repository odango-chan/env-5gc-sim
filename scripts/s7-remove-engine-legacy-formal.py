#!/usr/bin/env python3
"""Apply the S7 Benchmark Engine legacy-formal removal after fresh cutover evidence.

This script is intentionally destructive but fail-closed:
- requires a PASS precutover run-manifest,
- requires exact repository refs to match that manifest,
- requires clean worktrees,
- removes only the migrated Engine formal legacy unit,
- disables the no-binding fallback,
- runs Engine gates and the full postremoval S7 orchestrator,
- never commits changes automatically.
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
from pathlib import Path
from typing import Any


LEGACY_ENGINE_FILES = (
    "server/v2alpha1/runtime_sandbox_formal.go",
    "server/v2alpha1/formal_judgment.go",
    "server/v2alpha1/runtime_sandbox_integration_test.go",
    "server/v2alpha1/runtime_sandbox_remote_test.go",
    "server/v2alpha1/formal_judgment_test.go",
)


def parse_args() -> argparse.Namespace:
    here = Path(__file__).resolve().parents[1]
    parent = here.parent
    parser = argparse.ArgumentParser()
    parser.add_argument("--precutover-evidence", type=Path, required=True)
    parser.add_argument("--sim-repo", type=Path, default=here)
    parser.add_argument("--lab-repo", type=Path, default=parent / "ca-lab")
    parser.add_argument("--sandbox-repo", type=Path, default=parent / "ca-sandbox")
    parser.add_argument("--fabric-repo", type=Path, default=parent / "ca-service-fabric")
    parser.add_argument("--runtime-repo", type=Path, default=parent / "ca-runtime")
    parser.add_argument("--benchmark-engine-repo", type=Path, default=parent / "ca-benchmark-engine")
    parser.add_argument("--postremoval-evidence", type=Path)
    return parser.parse_args()


def run(cmd: list[str], *, cwd: Path) -> subprocess.CompletedProcess[str]:
    result = subprocess.run(
        cmd,
        cwd=cwd,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    if result.returncode != 0:
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(cmd)}\n{result.stdout or ''}")
    return result


def git(repo: Path, *args: str) -> str:
    return run(["git", "-C", str(repo), *args], cwd=repo).stdout.strip()


def load_manifest(root: Path) -> dict[str, Any]:
    path = root.resolve() / "run-manifest.json"
    if not path.is_file():
        raise RuntimeError(f"precutover run-manifest is missing: {path}")
    value = json.loads(path.read_text(encoding="utf-8"))
    if value.get("schemaVersion") != "ca-5gc-sim.acceptance-run/v1":
        raise RuntimeError("precutover manifest schemaVersion is unsupported")
    if value.get("phase") != "precutover":
        raise RuntimeError("removal requires phase=precutover evidence")
    case_results = {item.get("caseId"): item.get("result") for item in value.get("cases", [])}
    if case_results.get("S7-01") != "PASS" or case_results.get("S7-02") != "PASS":
        raise RuntimeError(f"precutover S7-01/S7-02 are not PASS: {case_results}")
    if value.get("labCleanup") != "PASS" or value.get("crossRepoCleanup") != "PASS":
        raise RuntimeError("precutover cleanup evidence is not PASS")
    return value


def require_exact_clean_refs(repos: dict[str, Path], manifest: dict[str, Any]) -> None:
    expected = dict(manifest.get("dependencyRefs", {}))
    expected["ca-5gc-sim"] = manifest.get("simulatorCommit")
    for name, repo in repos.items():
        if not (repo / ".git").exists():
            raise RuntimeError(f"{name}: missing git checkout: {repo}")
        dirty = git(repo, "status", "--porcelain")
        if dirty:
            raise RuntimeError(f"{name}: removal requires a clean worktree:\n{dirty}")
        actual = git(repo, "rev-parse", "HEAD")
        if expected.get(name) != actual:
            raise RuntimeError(
                f"{name}: HEAD {actual} differs from precutover evidence ref {expected.get(name)}"
            )


def require_unbound_fallback_killed(engine: Path) -> None:
    path = engine / "server" / "v2alpha1" / "formal_runtime_entry.go"
    text = path.read_text(encoding="utf-8")
    if "executeLegacyFormalRuntimeSandboxInput" in text:
        raise RuntimeError("formal product routing still references the legacy executor")
    if "FORMAL_OWNER_STACK_BINDING_REQUIRED" not in text:
        raise RuntimeError("formal product routing is not fail-closed without ownerStack binding")

def remove_legacy_engine_unit(engine: Path) -> None:
    for rel in LEGACY_ENGINE_FILES:
        path = engine / rel
        if not path.is_file():
            raise RuntimeError(f"expected legacy file is missing before removal: {rel}")
        path.unlink()


def rename_bound_server_executor(engine: Path) -> None:
    path = engine / "cmd" / "benchmark-server" / "main.go"
    text = path.read_text(encoding="utf-8")
    legacy = "formalRuntimeSandboxExecutor"
    replacement = "formalOwnerStackExecutor"
    if legacy not in text:
        raise RuntimeError(
            "benchmark-server no longer has the expected legacy executor helper name"
        )
    path.write_text(text.replace(legacy, replacement), encoding="utf-8")


def main() -> int:
    args = parse_args()
    repos = {
        "ca-5gc-sim": args.sim_repo.resolve(),
        "ca-lab": args.lab_repo.resolve(),
        "ca-sandbox": args.sandbox_repo.resolve(),
        "ca-service-fabric": args.fabric_repo.resolve(),
        "ca-runtime": args.runtime_repo.resolve(),
        "ca-benchmark-engine": args.benchmark_engine_repo.resolve(),
    }
    manifest = load_manifest(args.precutover_evidence)
    require_exact_clean_refs(repos, manifest)

    engine = repos["ca-benchmark-engine"]
    require_unbound_fallback_killed(engine)
    remove_legacy_engine_unit(engine)
    rename_bound_server_executor(engine)

    run(
        [
            "gofmt",
            "-w",
            "server/v2alpha1/formal_runtime_entry.go",
            "cmd/benchmark-server/main.go",
        ],
        cwd=engine,
    )
    run(["go", "test", "./..."], cwd=engine)
    run(["go", "vet", "./..."], cwd=engine)
    run(["go", "test", "-race", "./server/v2alpha1", "./internal/intervention"], cwd=engine)
    run(["git", "diff", "--check"], cwd=engine)

    post = (
        args.postremoval_evidence.resolve()
        if args.postremoval_evidence
        else repos["ca-5gc-sim"].parent / ".ca-acceptance" /
        (Path(args.precutover_evidence).resolve().name + "-postremoval")
    )
    run(
        [
            sys.executable,
            str(repos["ca-5gc-sim"] / "scripts" / "s7-cutover.py"),
            "postremoval",
            "--sim-repo", str(repos["ca-5gc-sim"]),
            "--lab-repo", str(repos["ca-lab"]),
            "--sandbox-repo", str(repos["ca-sandbox"]),
            "--fabric-repo", str(repos["ca-service-fabric"]),
            "--runtime-repo", str(repos["ca-runtime"]),
            "--benchmark-engine-repo", str(repos["ca-benchmark-engine"]),
            "--evidence-root", str(post),
            "--allow-dirty-engine",
        ],
        cwd=repos["ca-5gc-sim"],
    )

    print("S7 legacy formal removal passed local postremoval gates.")
    print(f"Engine working tree contains the reviewed deletion patch: {engine}")
    print(f"Postremoval evidence: {post}")
    print("Review and commit the Engine deletion only after inspecting the evidence.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
