#!/usr/bin/env python3
"""Add MAS tracing and debug logging to the already-Scheme-C rendered smf.yaml."""
import sys

PATH = sys.argv[1]
if len(sys.argv) > 2:
    TRACE = sys.argv[2]
else:
    TRACE = "/home/z00587616/d3-run/attempt-5/mas-trace.jsonl"

with open(PATH, "r", encoding="utf-8") as fh:
    lines = fh.read().splitlines()

out = []
seen_logger = False
seen_trace = False
for line in lines:
    out.append(line)
    if line.rstrip() == "logger:":
        out.append("  level: debug")
        seen_logger = True
    if line.strip() == "plan_provider: agent_step" and not seen_trace:
        out.append("    trace: true")
        out.append(f"    trace_path: {TRACE}")
        seen_trace = True

assert seen_logger, "logger block not found"
assert seen_trace, "plan_provider: agent_step not found"

with open(PATH, "w", encoding="utf-8") as fh:
    fh.write("\n".join(out) + "\n")

text = "\n".join(out)
assert text.count("  level: debug") == 1
assert text.count("    trace: true") == 1
print("patched trace+debug:", PATH, TRACE)
