#!/usr/bin/env python3
from __future__ import annotations
import argparse, copy, hashlib, json, os, re, sys
from pathlib import Path
from urllib.parse import urldefrag, urljoin

try:
    import yaml
    from yaml.tokens import AnchorToken, AliasToken
    from jsonschema import Draft202012Validator
    from referencing import Registry, Resource
except Exception as exc:
    raise SystemExit(f"contract gate dependency missing: {exc}; requires PyYAML, jsonschema, referencing")

PROFILE = "connectionagent.io/v1alpha1"
ALGORITHM = "ca-schema-profile-sha256/v1"
REPO_ROOT = Path(__file__).resolve().parents[1]
SCHEMA_DIR = REPO_ROOT / "schemas" / "v1alpha1"
LOCK_PATH = SCHEMA_DIR / "schema.lock.json"
FIXTURE_DIR = SCHEMA_DIR / "fixtures"
PUBLIC_DOCS_PATH = REPO_ROOT / "docs" / "public-docs.yaml"

class StrictLoader(yaml.SafeLoader):
    pass

def construct_mapping(loader, node, deep=False):
    mapping = {}
    for key_node, value_node in node.value:
        key = loader.construct_object(key_node, deep=deep)
        if not isinstance(key, str):
            raise ValueError("YAML mapping key must be a string")
        if key == "<<":
            raise ValueError("YAML merge keys are not allowed")
        if key in mapping:
            raise ValueError(f"duplicate YAML mapping key {key!r}")
        mapping[key] = loader.construct_object(value_node, deep=deep)
    return mapping
StrictLoader.add_constructor(yaml.resolver.BaseResolver.DEFAULT_MAPPING_TAG, construct_mapping)

def strict_yaml(path: Path):
    raw = path.read_text(encoding="utf-8")
    docs = list(yaml.scan(raw))
    for tok in docs:
        if isinstance(tok, (AnchorToken, AliasToken)):
            raise ValueError(f"{path}: YAML anchors/aliases are not allowed")
    values = list(yaml.load_all(raw, Loader=StrictLoader))
    if len(values) != 1:
        raise ValueError(f"{path}: exactly one YAML document is required")
    return values[0]

def no_dupes(pairs):
    out = {}
    for k, v in pairs:
        if k in out:
            raise ValueError(f"duplicate JSON object key {k!r}")
        out[k] = v
    return out

def strict_json(path: Path):
    raw = path.read_text(encoding="utf-8")
    decoder = json.JSONDecoder(object_pairs_hook=no_dupes, parse_constant=lambda x: (_ for _ in ()).throw(ValueError(f"non-finite JSON number {x}")))
    obj, idx = decoder.raw_decode(raw)
    if raw[idx:].strip():
        raise ValueError(f"{path}: trailing JSON data")
    return obj

def canonical_json(value) -> bytes:
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")

def digest_bytes(data: bytes) -> str:
    return "sha256:" + hashlib.sha256(data).hexdigest()

def walk_refs(value):
    if isinstance(value, dict):
        for k, v in value.items():
            if k == "$ref" and isinstance(v, str):
                yield v
            yield from walk_refs(v)
    elif isinstance(value, list):
        for v in value:
            yield from walk_refs(v)

def pointer_resolves(doc, fragment: str) -> bool:
    if not fragment:
        return True
    if fragment.startswith("/"):
        cur = doc
        for raw in fragment[1:].split("/"):
            part = raw.replace("~1", "/").replace("~0", "~")
            if not isinstance(cur, dict) or part not in cur:
                return False
            cur = cur[part]
        return True
    return False

def load_schemas():
    schemas = {}
    by_id = {}
    for path in sorted(SCHEMA_DIR.glob("*.schema.yaml")):
        doc = strict_yaml(path)
        if not isinstance(doc, dict):
            raise ValueError(f"{path}: schema root must be object")
        sid = doc.get("$id")
        if not isinstance(sid, str) or not sid:
            raise ValueError(f"{path}: missing $id")
        if sid in by_id:
            raise ValueError(f"duplicate $id {sid}")
        if doc.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
            raise ValueError(f"{path}: expected Draft 2020-12")
        schemas[path.name] = doc
        by_id[sid] = (path.name, doc)
    if not schemas:
        raise ValueError("no canonical schemas found")
    return schemas, by_id

def ref_target(origin_name, origin_doc, ref, schemas, by_id):
    base, frag = urldefrag(ref)
    if not base:
        target_name, target_doc = origin_name, origin_doc
    elif re.match(r"^[a-zA-Z][a-zA-Z0-9+.-]*://", base):
        if base not in by_id:
            raise ValueError(f"{origin_name}: network/non-local $ref forbidden: {ref}")
        target_name, target_doc = by_id[base]
    else:
        clean = Path(base)
        if clean.is_absolute() or ".." in clean.parts:
            raise ValueError(f"{origin_name}: $ref escapes schema directory: {ref}")
        target_name = clean.name
        if target_name not in schemas:
            raise ValueError(f"{origin_name}: unresolved local $ref {ref}")
        target_doc = schemas[target_name]
    if frag and not pointer_resolves(target_doc, "/" + frag.lstrip("/")):
        raise ValueError(f"{origin_name}: unresolved $ref fragment {ref}")
    return target_name, target_doc

def build_registry(schemas):
    reg = Registry()
    for name, doc in schemas.items():
        reg = reg.with_resource(doc["$id"], Resource.from_contents(doc))
    return reg

def validate_schema_set(schemas, by_id):
    reg = build_registry(schemas)
    for name, doc in schemas.items():
        for ref in walk_refs(doc):
            ref_target(name, doc, ref, schemas, by_id)
        Draft202012Validator.check_schema(doc)
        Draft202012Validator(doc, registry=reg)
    return reg

def resolve_openapi_pointer(root, ref):
    if not ref.startswith("#/"):
        return False
    return pointer_resolves(root, ref[1:])

def validate_openapi(schemas):
    profiles = {
        "provider.openapi.yaml": {"/v1/world", "/v1/facts/read", "/v1/operations"},
        "control.openapi.yaml": {"/management/v1/identity", "/management/v1/healthz", "/management/v1/readyz", "/management/v1/drain", "/management/v1/operations/{operationId}", "/internal/v1/world/reset"},
    }
    methods = {"get", "post", "put", "delete", "patch", "options", "head", "trace"}
    for filename, expected in profiles.items():
        path = SCHEMA_DIR / filename
        doc = strict_yaml(path)
        if not isinstance(doc, dict) or doc.get("openapi") != "3.1.0":
            raise ValueError(f"{filename}: OpenAPI document must declare 3.1.0")
        paths = doc.get("paths")
        if not isinstance(paths, dict) or set(paths) != expected:
            raise ValueError(f"{filename}: routes do not match listener contract: {sorted(paths or {})}")
        seen = {}
        for route, item in paths.items():
            if not isinstance(item, dict):
                raise ValueError(f"{filename}: route {route} must be object")
            for method, op in item.items():
                if method.lower() not in methods:
                    continue
                if not isinstance(op, dict) or not op.get("operationId"):
                    raise ValueError(f"{filename}: {method} {route} missing operationId")
                oid = op["operationId"]
                if oid in seen:
                    raise ValueError(f"{filename}: duplicate operationId {oid}")
                seen[oid] = route
        for ref in walk_refs(doc):
            if ref.startswith("#"):
                if not resolve_openapi_pointer(doc, ref):
                    raise ValueError(f"{filename}: unresolved internal $ref {ref}")
            else:
                base, _ = urldefrag(ref)
                p = Path(base)
                if p.is_absolute() or ".." in p.parts or re.match(r"^[a-zA-Z][a-zA-Z0-9+.-]*://", base):
                    raise ValueError(f"{filename}: non-local OpenAPI $ref {ref}")
                if p.name not in schemas:
                    raise ValueError(f"{filename}: unresolved OpenAPI schema $ref {ref}")
    provider = strict_yaml(SCHEMA_DIR / "provider.openapi.yaml")
    for route, expected_name in {"/v1/facts/read": "fivegc-sim-fact-read-request.schema.yaml", "/v1/operations": "fivegc-sim-operation-request.schema.yaml"}.items():
        schema = provider["paths"][route]["post"]["requestBody"]["content"]["application/json"]["schema"]
        if list(schema.keys()) != ["$ref"] or Path(urldefrag(schema["$ref"])[0]).name != expected_name:
            raise ValueError(f"{route} request payload must reference canonical {expected_name} without inline redefinition")

def validate_semantic_enum_alignment(schemas):
    pairs = [
        ("fivegc-sim-operation-request.schema.yaml", "fivegc-sim-operation-result.schema.yaml", "fivegc-sim-operation-error.schema.yaml", "operationSemantic"),
        ("fivegc-sim-fact-read-request.schema.yaml", "fivegc-sim-fact-read-result.schema.yaml", "fivegc-sim-fact-read-error.schema.yaml", "factSemantic"),
    ]
    for request_name, result_name, error_name, field in pairs:
        enum_sets = []
        for name in (request_name, result_name, error_name):
            try:
                enum = schemas[name]["properties"]["spec"]["properties"][field]["enum"]
            except (KeyError, TypeError) as exc:
                raise ValueError(f"{name}: missing canonical {field} enum") from exc
            if not isinstance(enum, list) or not enum or len(enum) != len(set(enum)):
                raise ValueError(f"{name}: invalid or duplicate {field} enum")
            enum_sets.append(set(enum))
        if enum_sets[0] != enum_sets[1] or enum_sets[0] != enum_sets[2]:
            raise ValueError(f"{field} enums are not aligned across request/result/error schemas")
        if field == "operationSemantic":
            for name in (result_name,):
                local = schemas[name].get("$defs", {}).get("ownerLocalSemantics", {}).get("enum", [])
                if not isinstance(local, list) or not local or len(local) != len(set(local)):
                    raise ValueError(f"{name}: invalid ownerLocalSemantics enum")
                if not set(local) <= enum_sets[0]:
                    raise ValueError(f"{name}: ownerLocalSemantics contains an unknown operation semantic")

def collect_closure(name, schemas, by_id, out):
    if name in out:
        return
    out.add(name)
    doc = schemas[name]
    for ref in walk_refs(doc):
        target, _ = ref_target(name, doc, ref, schemas, by_id)
        if target != name:
            collect_closure(target, schemas, by_id, out)

def generate_lock(schemas, by_id):
    roots = []
    for name, doc in schemas.items():
        closure = set()
        collect_closure(name, schemas, by_id, closure)
        entries = []
        for cname in closure:
            cdoc = schemas[cname]
            entries.append((cdoc["$id"], digest_bytes(canonical_json(cdoc))))
        entries.sort()
        manifest = "".join(f"{sid}\n{dg}\n" for sid, dg in entries).encode()
        roots.append({"id": doc["$id"], "path": name, "digest": digest_bytes(manifest)})
    roots.sort(key=lambda x: x["id"])
    return {"algorithm": ALGORITHM, "profile": PROFILE, "roots": roots}

def lock_text(lock):
    return json.dumps(lock, indent=2, ensure_ascii=False) + "\n"

def schema_for_fixture(entry):
    return Path(entry["schema"]).name

def load_manifest():
    path = FIXTURE_DIR / "manifest.yaml"
    doc = strict_yaml(path)
    if not isinstance(doc, dict) or not isinstance(doc.get("fixtures"), list):
        raise ValueError("fixture manifest must contain fixtures list")
    ids, files = set(), set()
    for entry in doc["fixtures"]:
        if not isinstance(entry, dict):
            raise ValueError("manifest entry must be object")
        for key in ("id", "file", "schema", "expect", "cases"):
            if key not in entry:
                raise ValueError(f"manifest entry missing {key}")
        if entry["id"] in ids:
            raise ValueError(f"duplicate fixture id {entry['id']}")
        if entry["file"] in files:
            raise ValueError(f"duplicate fixture file {entry['file']}")
        ids.add(entry["id"])
        files.add(entry["file"])
    actual = {p.relative_to(FIXTURE_DIR).as_posix() for p in FIXTURE_DIR.rglob("*.json")}
    if files != actual:
        raise ValueError(f"fixture manifest/file mismatch: missing={sorted(actual-files)} stale={sorted(files-actual)}")
    return doc

def validate_fixtures(schemas, reg):
    manifest = load_manifest()
    for entry in manifest["fixtures"]:
        path = FIXTURE_DIR / entry["file"]
        expect = entry["expect"]
        schema_name = schema_for_fixture(entry)
        if schema_name not in schemas:
            raise ValueError(f"{entry['id']}: unknown schema {schema_name}")
        parse_error = None
        try:
            instance = strict_json(path)
        except Exception as exc:
            parse_error = exc
            instance = None
        if expect == "INVALID_SCHEMA" and parse_error is not None:
            continue
        if parse_error is not None:
            raise ValueError(f"{entry['id']}: unexpected JSON parse failure: {parse_error}")
        errors = list(Draft202012Validator(schemas[schema_name], registry=reg).iter_errors(instance))
        if expect == "VALID" and errors:
            raise ValueError(f"{entry['id']}: expected VALID, got: {errors[0].message}")
        if expect == "INVALID_SCHEMA" and not errors:
            raise ValueError(f"{entry['id']}: expected schema failure")
        if expect == "INVALID_INVARIANT" and errors:
            raise ValueError(f"{entry['id']}: invariant fixture must remain schema-valid: {errors[0].message}")

def validate_public_docs_manifest(schemas):
    doc = strict_yaml(PUBLIC_DOCS_PATH)
    if not isinstance(doc, dict):
        raise ValueError("public-docs manifest root must be object")
    required_root = {"apiVersion", "kind", "component", "sources", "releases"}
    missing = required_root - set(doc)
    if missing:
        raise ValueError(f"public-docs manifest missing keys: {sorted(missing)}")
    allowed_root = required_root | {"title"}
    extra = set(doc) - allowed_root
    if extra:
        raise ValueError(f"public-docs manifest has unknown keys: {sorted(extra)}")
    if doc["apiVersion"] != "connectionagent.io/v1alpha2":
        raise ValueError("public-docs manifest apiVersion must be connectionagent.io/v1alpha2")
    if doc["kind"] != "PublicDocsManifest":
        raise ValueError("public-docs manifest kind must be PublicDocsManifest")
    if doc["component"] != "env-5gc-sim":
        raise ValueError("public-docs manifest component must be env-5gc-sim")

    title = doc.get("title")
    if title is not None:
        if not isinstance(title, dict) or set(title) - {"zh", "en"}:
            raise ValueError("public-docs manifest title must contain only zh/en")
        for lang, value in title.items():
            if not isinstance(value, str) or not value.strip():
                raise ValueError(f"public-docs manifest title.{lang} must be non-empty")

    sources = doc["sources"]
    if not isinstance(sources, list) or not sources:
        raise ValueError("public-docs manifest sources must be a non-empty list")
    if not isinstance(doc["releases"], list):
        raise ValueError("public-docs manifest releases must be a list")

    allowed_kinds = {"openapi", "json-schema", "markdown", "implementation-check"}
    allowed_publish = {
        "metadata", "operations", "fields", "enums", "examples",
        "body", "implementation-summary", "raw",
    }
    declared_paths = set()
    roles = {}
    schema_sources = set()

    for index, source in enumerate(sources):
        if not isinstance(source, dict):
            raise ValueError(f"public-docs source[{index}] must be object")
        required = {"kind", "path", "publish"}
        missing = required - set(source)
        if missing:
            raise ValueError(f"public-docs source[{index}] missing keys: {sorted(missing)}")
        allowed = required | {"role", "language", "extractor"}
        extra = set(source) - allowed
        if extra:
            raise ValueError(f"public-docs source[{index}] has unknown keys: {sorted(extra)}")

        kind = source["kind"]
        rel = source["path"]
        publish = source["publish"]
        role = source.get("role")

        if kind not in allowed_kinds:
            raise ValueError(f"public-docs source[{index}] has unknown kind {kind!r}")
        if not isinstance(rel, str) or not rel:
            raise ValueError(f"public-docs source[{index}] path must be non-empty string")
        rel_path = Path(rel)
        if rel_path.is_absolute() or ".." in rel_path.parts:
            raise ValueError(f"public-docs source[{index}] path escapes repository: {rel}")
        if rel in declared_paths:
            raise ValueError(f"public-docs duplicate source path: {rel}")
        declared_paths.add(rel)

        full = REPO_ROOT / rel_path
        if not full.is_file():
            raise ValueError(f"public-docs source path missing: {rel}")

        if not isinstance(publish, list) or not publish or len(publish) != len(set(publish)):
            raise ValueError(f"public-docs source[{index}] publish must be non-empty and unique")
        unknown_publish = set(publish) - allowed_publish
        if unknown_publish:
            raise ValueError(
                f"public-docs source[{index}] has unknown publish values: {sorted(unknown_publish)}"
            )

        if kind == "implementation-check" and not set(publish) <= {"metadata", "implementation-summary"}:
            raise ValueError("implementation-check may publish only metadata/implementation-summary")
        if kind == "implementation-check" and source.get("extractor") != "go-http-routes":
            raise ValueError("implementation-check must declare extractor go-http-routes")
        if kind != "implementation-check" and source.get("extractor") is not None:
            raise ValueError("extractor is only allowed for implementation-check")
        if kind == "markdown" and not set(publish) <= {"metadata", "body"}:
            raise ValueError("markdown may publish only metadata/body")
        if kind == "openapi" and not set(publish) <= {"metadata", "operations", "fields", "enums", "examples", "raw"}:
            raise ValueError("openapi has unsupported publish value")
        if kind == "json-schema" and not set(publish) <= {"metadata", "fields", "enums", "examples", "raw"}:
            raise ValueError("json-schema has unsupported publish value")

        if role is not None:
            if not isinstance(role, str) or not role:
                raise ValueError(f"public-docs source[{index}] role must be non-empty string")
            if role in roles:
                raise ValueError(f"public-docs duplicate role {role!r}")
            roles[role] = rel

        if kind == "json-schema":
            if rel_path.name not in schemas:
                raise ValueError(f"public-docs json-schema source is not canonical schema: {rel}")
            schema_sources.add(rel_path.name)
        elif kind == "openapi":
            openapi = strict_yaml(full)
            if not isinstance(openapi, dict) or openapi.get("openapi") != "3.1.0":
                raise ValueError(f"public-docs openapi source is not OpenAPI 3.1: {rel}")

    required_roles = {
        "owner-provider-http-api": "schemas/v1alpha1/provider.openapi.yaml",
        "owner-control-http-api": "schemas/v1alpha1/control.openapi.yaml",
        "fact-inventory": "schemas/v1alpha1/fivegc-sim-fact-read-request.schema.yaml",
        "operation-inventory": "schemas/v1alpha1/fivegc-sim-operation-request.schema.yaml",
        "http-route-registration": "internal/httpapi/server.go",
    }
    for role, expected_path in required_roles.items():
        if roles.get(role) != expected_path:
            raise ValueError(
                f"public-docs role {role!r} must point to {expected_path!r}, got {roles.get(role)!r}"
            )

    # Public field summaries may only follow schema refs that the owner explicitly
    # listed in this manifest. This keeps private -> public disclosure closed by default.
    for name in sorted(schema_sources):
        for ref in walk_refs(schemas[name]):
            base, _ = urldefrag(ref)
            if not base or re.match(r"^[a-zA-Z][a-zA-Z0-9+.-]*://", base):
                continue
            target = Path(base).name
            if target not in schema_sources:
                raise ValueError(
                    f"public-docs schema {name} references undeclared public schema {target}"
                )

    for role in ("owner-provider-http-api", "owner-control-http-api"):
        openapi = strict_yaml(REPO_ROOT / roles[role])
        for ref in walk_refs(openapi):
            if ref.startswith("#"):
                continue
            base, _ = urldefrag(ref)
            target = Path(base).name
            if target not in schema_sources:
                raise ValueError(f"public-docs OpenAPI references undeclared public schema {target}")

def run(write_lock=False):
    schemas, by_id = load_schemas()
    reg = validate_schema_set(schemas, by_id)
    validate_openapi(schemas)
    validate_semantic_enum_alignment(schemas)
    validate_public_docs_manifest(schemas)
    lock = generate_lock(schemas, by_id)
    if write_lock:
        LOCK_PATH.write_text(lock_text(lock), encoding="utf-8")
    else:
        if not LOCK_PATH.exists():
            raise ValueError("schema.lock.json missing")
        current = LOCK_PATH.read_text(encoding="utf-8")
        if current != lock_text(lock):
            raise ValueError("schema.lock.json is stale; run scripts/contract_gate.py --write-lock")
    validate_fixtures(schemas, reg)
    print(f"S0 schema/openapi/fixture/public-docs gate PASS: {len(schemas)} schemas")

if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--write-lock", action="store_true")
    args = ap.parse_args()
    try:
        run(write_lock=args.write_lock)
    except Exception as exc:
        print(f"contract gate FAIL: {exc}", file=sys.stderr)
        raise SystemExit(1)
