#!/usr/bin/env python3
"""Check the internal embed copies against canonical schema assets."""
from pathlib import Path
import sys

root = Path(__file__).resolve().parent.parent
assets = ("schema.lock.json", "provider.openapi.yaml", "control.openapi.yaml")
canonical = root / "schemas/v1alpha1"
embedded = root / "internal/contractschema/assets"
missing = [name for name in assets if not (canonical / name).is_file() or not (embedded / name).is_file()]
different = [name for name in assets if name not in missing and (canonical / name).read_bytes() != (embedded / name).read_bytes()]
if missing or different:
    print(f"missing={missing} different={different}", file=sys.stderr)
    sys.exit(1)
print("Embedded contract asset equality PASS")
