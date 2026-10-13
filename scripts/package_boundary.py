#!/usr/bin/env python3
"""Reject accidental public Go packages outside executable composition."""
import json
import os
import subprocess
import sys

env = dict(os.environ, GOWORK="off")

def stream_json_objects(raw):
    decoder = json.JSONDecoder()
    values = []
    offset = 0
    while offset < len(raw):
        while offset < len(raw) and raw[offset].isspace():
            offset += 1
        if offset == len(raw):
            break
        value, offset = decoder.raw_decode(raw, offset)
        values.append(value)
    return values

packages = stream_json_objects(subprocess.check_output(["go", "list", "-json", "./..."], text=True, env=env))
module = subprocess.check_output(["go", "list", "-m", "-f", "{{.Path}}"], text=True, env=env).strip()
violations = []
for package in packages:
    import_path = package.get("ImportPath", "")
    if import_path == module:
        violations.append(".")
        continue
    if not import_path.startswith(module + "/"):
        continue
    rel = import_path[len(module) + 1:]
    if rel.startswith(("cmd/", "internal/")):
        continue
    violations.append(rel)
if violations:
    print("unexpected public Go packages:", *sorted(violations), sep="\n  ", file=sys.stderr)
    sys.exit(1)
print("Go package boundary PASS")
