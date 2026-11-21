#!/usr/bin/env python3
"""Flip the lab SMF into Scheme C (agent_step + agent Relay) without touching
anything outside the rendered smf.yaml `mas:` block.

Line-based on purpose: the rendered file is the runtime's input and is not ours
to reformat. The mas block is regrouped by its indent-4 keys so an existing
orchestration block is replaced instead of being duplicated, and every other
mas subsection (for example context_query) is preserved verbatim.
"""
import os
import sys

PATH = sys.argv[1]
TOKEN = os.environ.get("OPENAMSM_ORCH_TOKEN", "<lab-orch-token>")
RELAY = "http://127.0.0.1:18091"
PUBLIC = "http://10.30.20.4:7777"
REPLACED = ("mas_orchestration", "orchestration")

with open(PATH, "r", encoding="utf-8") as fh:
    lines = fh.read().splitlines()

try:
    start = next(i for i, l in enumerate(lines) if l.rstrip() == "  mas:")
except StopIteration:
    sys.exit("smf.mas block not found")

end = len(lines)
for j in range(start + 1, len(lines)):
    if lines[j].strip() and not lines[j].startswith("   "):
        end = j
        break

block = lines[start + 1:end]
groups = []  # list of (key, [lines])
for line in block:
    if line.startswith("    ") and not line.startswith("     "):
        key = line.strip().split(":", 1)[0]
        groups.append((key, [line]))
        continue
    if not groups:
        groups.append(("", [line]))
        continue
    groups[-1][1].append(line)

out = []
for key, body in groups:
    if key in REPLACED:
        continue
    if key == "plan_provider":
        out.append("    plan_provider: agent_step")
        out.extend([
            "    mas_orchestration:",
            "      enabled: true",
            "      allow_tokens:",
            f"      - {TOKEN}",
            f"      agent_relay_url: {RELAY}",
            "      namf_peer: agent_relay",
            f"      sbi_public_base: {PUBLIC}",
        ])
        continue
    out.extend(body)

new_lines = lines[:start + 1] + out + lines[end:]
with open(PATH, "w", encoding="utf-8") as fh:
    fh.write("\n".join(new_lines) + "\n")

text = "\n".join(new_lines)
assert text.count("    plan_provider: agent_step") == 1, "plan_provider not set exactly once"
assert text.count("    mas_orchestration:") == 1, "orchestration block not unique"
assert text.count("    context_query:") == 1, "context_query lost"
assert f"      agent_relay_url: {RELAY}" in text
assert "      namf_peer: agent_relay" in text
assert text.count("      enabled: true") == 2, "expected orchestration+context_query enabled flags"
print("patched:", PATH)
print("plan_provider=agent_step relay=%s public=%s token=%s" % (RELAY, PUBLIC, TOKEN))
