#!/usr/bin/env python3
"""S7 legacy-cutover acceptance orchestrator.

Phases:
  precutover   prove the new Lab->Engine owner-stack product route
  postremoval  after legacy consumer deletion, rerun S4-S6 and hidden-consumer gates

The script writes evidence only. It never edits WORK.md or promotes PASS by itself.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import subprocess
import sys
import time
from pathlib import Path
from typing import Any


def parse_args() -> argparse.Namespace:
    here = Path(__file__).resolve().parents[1]
    parent = here.parent
    parser = argparse.ArgumentParser()
    parser.add_argument("phase", choices=("precutover", "postremoval"))
    parser.add_argument("--sim-repo", type=Path, default=here)
    parser.add_argument("--lab-repo", type=Path, default=parent / "ca-lab")
    parser.add_argument("--sandbox-repo", type=Path, default=parent / "ca-sandbox")
    parser.add_argument("--fabric-repo", type=Path, default=parent / "ca-service-fabric")
    parser.add_argument("--runtime-repo", type=Path, default=parent / "ca-runtime")
    parser.add_argument("--benchmark-engine-repo", type=Path, default=parent / "ca-benchmark-engine")
    parser.add_argument("--evidence-root", type=Path)
    parser.add_argument("--allow-dirty-engine", action="store_true")
    return parser.parse_args()


def run(cmd: list[str], *, cwd: Path, log: Path | None = None) -> subprocess.CompletedProcess[str]:
    result = subprocess.run(
        cmd,
        cwd=cwd,
        text=True,
        encoding="utf-8",
        errors="replace",
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
    )
    if log:
        log.parent.mkdir(parents=True, exist_ok=True)
        log.write_text(result.stdout or "", encoding="utf-8")
    if result.returncode != 0:
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(cmd)}\n{result.stdout or ''}")
    return result


def git(repo: Path, *args: str) -> str:
    return run(["git", "-C", str(repo), *args], cwd=repo).stdout.strip()


def require_repos(
    repos: dict[str, Path],
    *,
    allow_dirty_engine: bool,
) -> tuple[dict[str, str], dict[str, str]]:
    refs: dict[str, str] = {}
    patch_digests: dict[str, str] = {}
    for name, repo in repos.items():
        if not (repo / "go.mod").is_file() or not (repo / ".git").exists():
            raise RuntimeError(f"{name}: sibling Go checkout missing: {repo}")
        dirty = git(repo, "status", "--porcelain")
        if dirty:
            if not (allow_dirty_engine and name == "ca-benchmark-engine"):
                raise RuntimeError(f"{name}: worktree must be clean before authoritative S7 run:\n{dirty}")
            patch = run(["git", "-C", str(repo), "diff", "--binary"], cwd=repo).stdout
            if not patch.strip():
                raise RuntimeError("ca-benchmark-engine dirty state has no tracked deletion patch")
            patch_digests[name] = "sha256:" + hashlib.sha256(patch.encode()).hexdigest()
        refs[name] = git(repo, "rev-parse", "HEAD")
    return refs, patch_digests


def local_gates(repos: dict[str, Path], evidence: Path) -> None:
    for name in (
        "ca-5gc-sim",
        "ca-lab",
        "ca-benchmark-engine",
        "ca-runtime",
        "ca-service-fabric",
        "ca-sandbox",
    ):
        repo = repos[name]
        run(["go", "test", "./..."], cwd=repo, log=evidence / "gates" / f"{name}-go-test.log")
        run(["go", "vet", "./..."], cwd=repo, log=evidence / "gates" / f"{name}-go-vet.log")

    race_targets = {
        "ca-5gc-sim": ["./internal/..."],
        "ca-lab": ["./internal/server"],
        "ca-benchmark-engine": ["./server/v2alpha1", "./internal/intervention"],
        "ca-runtime": ["./adapter/fivegcsim", "./adapter/servicefabricobservation"],
        "ca-service-fabric": ["./..."],
        "ca-sandbox": ["./..."],
    }
    for name, targets in race_targets.items():
        run(
            ["go", "test", "-race", *targets],
            cwd=repos[name],
            log=evidence / "gates" / f"{name}-go-test-race.log",
        )


def run_lab_s4(repos: dict[str, Path], evidence: Path) -> dict[str, Any]:
    out = evidence / "lab-s4"
    run(
        [
            sys.executable,
            str(repos["ca-lab"] / "scripts" / "s4-simulated-5gc-live.py"),
            "--lab-repo", str(repos["ca-lab"]),
            "--sandbox-repo", str(repos["ca-sandbox"]),
            "--fabric-repo", str(repos["ca-service-fabric"]),
            "--sim-repo", str(repos["ca-5gc-sim"]),
            "--benchmark-engine-repo", str(repos["ca-benchmark-engine"]),
            "--runtime-repo", str(repos["ca-runtime"]),
            "--evidence-root", str(out),
        ],
        cwd=repos["ca-lab"],
        log=evidence / "lab-s4-run.log",
    )
    summary = json.loads((out / "summary.json").read_text(encoding="utf-8"))
    cleanup = json.loads((out / "cleanup.json").read_text(encoding="utf-8"))
    formal = json.loads((out / "s7-01-02-formal-ownerstack-results.json").read_text(encoding="utf-8"))
    if summary.get("status") != "PASS" or summary.get("s7_01_02_formalOwnerStackCutover") != "PASS":
        raise RuntimeError(f"Lab S4/S7 cutover summary refused: {summary!r}")
    if cleanup.get("status") != "PASS":
        raise RuntimeError(f"Lab S4 cleanup refused: {cleanup!r}")
    if set(formal) != {"s7-cutover-e00", "s7-cutover-g05", "s7-cutover-g09"}:
        raise RuntimeError(f"formal cutover evidence set is incomplete: {sorted(formal)}")
    for case_id, result in formal.items():
        if result.get("spec", {}).get("verdict") != "PASS":
            raise RuntimeError(f"{case_id}: formal verdict is not PASS")
    return {"summary": summary, "cleanup": cleanup, "formal": formal}


def run_s3_s6(repos: dict[str, Path], evidence: Path) -> dict[str, Any]:
    out = evidence / "fabric-s3-s6"
    run(
        [
            sys.executable,
            str(repos["ca-service-fabric"] / "scripts" / "live_simulated_acceptance.py"),
            "--fabric-repo", str(repos["ca-service-fabric"]),
            "--sandbox-repo", str(repos["ca-sandbox"]),
            "--sim-repo", str(repos["ca-5gc-sim"]),
            "--benchmark-engine-repo", str(repos["ca-benchmark-engine"]),
            "--runtime-repo", str(repos["ca-runtime"]),
            "--evidence-root", str(out),
        ],
        cwd=repos["ca-service-fabric"],
        log=evidence / "fabric-s3-s6-run.log",
    )
    summary = json.loads((out / "summary.json").read_text(encoding="utf-8"))
    cleanup = json.loads((out / "cleanup.json").read_text(encoding="utf-8"))
    required = (
        "s5_03_runtimeMutation",
        "s5_06_noEvaluatorLeakage",
        "s6_01_happyCreateClosure",
        "s6_02_happyRelease",
        "s6_03_responseLossUnknown",
        "s6_04_noBlindRetry",
        "s6_05_reconcileAdmittedEvidence",
        "s6_06_exactCleanupControlledRetry",
        "s6_07_independentTransaction",
        "f5_08_cleanupEvidence",
    )
    if summary.get("status") != "PASS" or any(summary.get(key) != "PASS" for key in required):
        raise RuntimeError(f"S3-S6 live summary refused: {summary!r}")
    if cleanup.get("status") != "PASS":
        raise RuntimeError(f"S3-S6 cleanup refused: {cleanup!r}")
    return {"summary": summary, "cleanup": cleanup}


def hidden_consumer_scan(repos: dict[str, Path], evidence: Path) -> dict[str, Any]:
    output = evidence / "s7-hidden-consumers.json"
    cmd = [
        sys.executable,
        str(repos["ca-5gc-sim"] / "scripts" / "s7-hidden-consumer-scan.py"),
        "--sim-repo", str(repos["ca-5gc-sim"]),
        "--sandbox-repo", str(repos["ca-sandbox"]),
        "--fabric-repo", str(repos["ca-service-fabric"]),
        "--runtime-repo", str(repos["ca-runtime"]),
        "--benchmark-engine-repo", str(repos["ca-benchmark-engine"]),
        "--lab-repo", str(repos["ca-lab"]),
        "--output", str(output),
    ]
    run(cmd, cwd=repos["ca-5gc-sim"], log=evidence / "s7-hidden-consumer-scan.log")
    return json.loads(output.read_text(encoding="utf-8"))


def write_manifest(
    evidence: Path,
    phase: str,
    refs: dict[str, str],
    lab: dict[str, Any],
    chain: dict[str, Any],
    scan: dict[str, Any],
    patch_digests: dict[str, str],
) -> None:
    cases: list[dict[str, str]] = [
        {"caseId": "S7-01", "acceptanceTier": "CROSS_REPO", "result": "PASS", "evidence": "lab-s4"},
        {"caseId": "S7-02", "acceptanceTier": "CROSS_REPO", "result": "PASS", "evidence": "lab-s4/s7-01-02-formal-ownerstack-results.json"},
    ]
    if phase == "postremoval":
        cases.extend([
            {"caseId": "S7-03", "acceptanceTier": "CONTRACT", "result": "PASS", "evidence": "s7-hidden-consumers.json"},
            {"caseId": "S7-04", "acceptanceTier": "CROSS_REPO", "result": "PASS", "evidence": "lab-s4 + fabric-s3-s6"},
            {"caseId": "S7-05", "acceptanceTier": "CROSS_REPO", "result": "PASS", "evidence": "lab-s4/cleanup.json + fabric-s3-s6/cleanup.json"},
        ])
    manifest = {
        "schemaVersion": "ca-5gc-sim.acceptance-run/v1",
        "runId": evidence.name,
        "phase": phase,
        "simulatorCommit": refs["ca-5gc-sim"],
        "dependencyRefs": {k: v for k, v in refs.items() if k != "ca-5gc-sim"},
        "workingTreePatchDigests": patch_digests,
        "cases": cases,
        "hiddenConsumerRequiredCount": scan.get("requiredConsumerCount"),
        "labCleanup": lab["cleanup"].get("status"),
        "crossRepoCleanup": chain["cleanup"].get("status"),
        "finishedAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        "notes": [
            "Generated only after local Go gates and live owner-stack harnesses pass.",
            "This manifest does not edit WORK.md or promote repository status automatically.",
        ],
    }
    (evidence / "run-manifest.json").write_text(
        json.dumps(manifest, indent=2, sort_keys=True) + "\n",
        encoding="utf-8",
    )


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
    stamp = time.strftime("%Y%m%d-%H%M%S")
    evidence = (
        args.evidence_root.resolve()
        if args.evidence_root
        else repos["ca-5gc-sim"].parent / ".ca-acceptance" / f"{stamp}-s7-{args.phase}"
    )

    status: dict[str, Any] = {"status": "NOT_RUN", "phase": args.phase}
    try:
        allow_dirty_engine = args.phase == "postremoval" and args.allow_dirty_engine
        if args.allow_dirty_engine and args.phase != "postremoval":
            raise RuntimeError("--allow-dirty-engine is valid only for postremoval")
        refs, patch_digests = require_repos(repos, allow_dirty_engine=allow_dirty_engine)
        evidence.mkdir(parents=True, exist_ok=False)
        status["repositoryRefs"] = refs
        status["workingTreePatchDigests"] = patch_digests
        (evidence / "repository-refs.json").write_text(
            json.dumps(refs, indent=2, sort_keys=True) + "\n", encoding="utf-8"
        )

        local_gates(repos, evidence)
        lab = run_lab_s4(repos, evidence)
        chain = run_s3_s6(repos, evidence)
        scan = hidden_consumer_scan(repos, evidence)
        if args.phase == "postremoval" and scan.get("requiredConsumerCount") != 0:
            raise RuntimeError(
                f"postremoval hidden-consumer scan found {scan.get('requiredConsumerCount')} required consumer(s)"
            )
        write_manifest(evidence, args.phase, refs, lab, chain, scan, patch_digests)

        status.update({
            "status": "PASS",
            "s7_01": "PASS",
            "s7_02": "PASS",
            "s7_03": "PASS" if args.phase == "postremoval" else "NOT_RUN",
            "s7_04": "PASS" if args.phase == "postremoval" else "NOT_RUN",
            "s7_05": "PASS" if args.phase == "postremoval" else "NOT_RUN",
            "finishedAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        })
    except Exception as exc:
        status.update({
            "status": "FAIL",
            "error": str(exc),
            "finishedAt": time.strftime("%Y-%m-%dT%H:%M:%S%z"),
        })
        (evidence / "summary.json").write_text(
            json.dumps(status, indent=2, sort_keys=True) + "\n", encoding="utf-8"
        )
        print(f"FAIL: {exc}; evidence={evidence}", file=sys.stderr)
        return 1

    (evidence / "summary.json").write_text(
        json.dumps(status, indent=2, sort_keys=True) + "\n", encoding="utf-8"
    )
    print(f"PASS: S7 {args.phase}; evidence={evidence}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
