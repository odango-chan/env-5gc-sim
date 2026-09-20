package contracttest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

const profile = "connectionagent.io/v1alpha1"

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine repository root")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func loadSchemas(t *testing.T) *contractcodec.SchemaSet {
	t.Helper()
	set, err := contractcodec.LoadSchemaSet(filepath.Join(repoRoot(t), "schemas", "v1alpha1"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestS0_01SchemaAndOpenAPIGate(t *testing.T) {
	set := loadSchemas(t)
	if err := contractcodec.ValidateOpenAPI(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fivegc-sim.openapi.yaml"), set); err != nil {
		t.Fatal(err)
	}
}

func TestS0_01SchemaLockIsCurrent(t *testing.T) {
	set := loadSchemas(t)
	lock, err := set.GenerateLock(profile)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join(repoRoot(t), "schemas", "v1alpha1", "schema.lock.json")
	want, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Fatalf("schema.lock.json missing; generated content follows:\n%s", got)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Fatalf("schema.lock.json is stale; generated content follows:\n%s", got)
	}
}

func TestS0_02ExistingFixturesValidate(t *testing.T) {
	set := loadSchemas(t)
	cases := map[string]string{
		"c2-pfcp-current.request.json":          "fivegc-sim-fact-read-request.schema.yaml",
		"c2-historical-unavailable.result.json": "fivegc-sim-fact-read-result.schema.yaml",
		"c2-stale-generation.error.json":        "fivegc-sim-fact-read-error.schema.yaml",
		"c6-create.request.json":                "fivegc-sim-operation-request.schema.yaml",
		"c6-response-loss.result.json":           "fivegc-sim-operation-result.schema.yaml",
		"c6-cleanup-already-absent.result.json":  "fivegc-sim-operation-result.schema.yaml",
		"c6-stale-generation.error.json":         "fivegc-sim-operation-error.schema.yaml",
	}
	for file, schema := range cases {
		file, schema := file, schema
		t.Run(file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fixtures", file))
			if err != nil {
				t.Fatal(err)
			}
			v, err := contractcodec.ParseJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := set.Validate(schema, v); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestS0_02FailClosedMutations(t *testing.T) {
	set := loadSchemas(t)
	baseRaw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fixtures", "c6-create.request.json"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := contractcodec.ParseJSON(baseRaw)
	if err != nil {
		t.Fatal(err)
	}
	mutate := func(fn func(map[string]any)) any {
		b, _ := json.Marshal(base)
		v, _ := contractcodec.ParseJSON(b)
		fn(v.(map[string]any))
		return v
	}
	cases := map[string]any{
		"unknown-api-version": mutate(func(m map[string]any) { m["apiVersion"] = "connectionagent.io/v999" }),
		"unknown-kind":        mutate(func(m map[string]any) { m["kind"] = "OtherOperation" }),
		"unknown-contract":    mutate(func(m map[string]any) { m["contractVersion"] = "v999" }),
		"unknown-semantic": mutate(func(m map[string]any) {
			m["spec"].(map[string]any)["operationSemantic"] = "MAGIC"
		}),
		"unknown-extra-field": mutate(func(m map[string]any) { m["extra"] = true }),
		"missing-required": mutate(func(m map[string]any) {
			delete(m["spec"].(map[string]any), "worldRef")
		}),
	}
	for name, value := range cases {
		if err := set.Validate("fivegc-sim-operation-request.schema.yaml", value); err == nil {
			t.Errorf("%s unexpectedly validated", name)
		}
	}
	for name, raw := range map[string]string{
		"duplicate-key": `{"a":1,"a":2}`,
		"trailing":      `{"a":1} {"b":2}`,
	} {
		if _, err := contractcodec.ParseJSON([]byte(raw)); err == nil {
			t.Errorf("%s unexpectedly parsed", name)
		}
	}
}

func TestS0_04C6Invariants(t *testing.T) {
	fixture := func(file string) any {
		raw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fixtures", file))
		if err != nil {
			t.Fatal(err)
		}
		v, err := contractcodec.ParseJSON(raw)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, file := range []string{"c6-response-loss.result.json", "c6-cleanup-already-absent.result.json"} {
		if err := ValidateC6(fixture(file)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}

	base := fixture("c6-response-loss.result.json")
	clone := func() map[string]any {
		b, _ := json.Marshal(base)
		v, _ := contractcodec.ParseJSON(b)
		return v.(map[string]any)
	}
	bad := map[string]map[string]any{}
	m := clone()
	m["spec"].(map[string]any)["endWorldRevision"] = "9"
	bad["revision-regression"] = m
	m = clone()
	m["spec"].(map[string]any)["backendEffectDispatch"] = "NOT_DISPATCHED"
	delete(m["spec"].(map[string]any), "protocolTransactionRefs")
	bad["wait-not-dispatched"] = m
	m = clone()
	m["spec"].(map[string]any)["committed"] = true
	bad["knowledge-leak"] = m
	for name, value := range bad {
		if err := ValidateC6(value); err == nil {
			t.Errorf("%s unexpectedly passed invariant gate", name)
		}
	}
}

func TestS0_05CanonicalizationAndSemanticEquality(t *testing.T) {
	a := map[string]any{
		"summary": "one",
		"spec": map[string]any{
			"correlationRefs": []any{
				map[string]any{"authority": "z", "type": "run", "ref": "2"},
				map[string]any{"authority": "a", "type": "run", "ref": "1"},
			},
			"sourceFactRefs": []any{"fact-b", "fact-a"},
		},
	}
	b := map[string]any{
		"summary": "two",
		"spec": map[string]any{
			"sourceFactRefs": []any{"fact-a", "fact-b"},
			"correlationRefs": []any{
				map[string]any{"authority": "a", "type": "run", "ref": "1"},
				map[string]any{"authority": "z", "type": "run", "ref": "2"},
			},
		},
	}
	ac, err := contractcodec.SemanticCanonicalJSON(a)
	if err != nil {
		t.Fatal(err)
	}
	bc, err := contractcodec.SemanticCanonicalJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	const wantSemantic = `{"spec":{"correlationRefs":[{"authority":"a","ref":"1","type":"run"},{"authority":"z","ref":"2","type":"run"}],"sourceFactRefs":["fact-a","fact-b"]}}`
	if string(ac) != wantSemantic || !bytes.Equal(ac, bc) {
		t.Fatalf("semantic golden mismatch:\ngot:  %s\nwant: %s\npeer: %s", ac, wantSemantic, bc)
	}
	const wantSemanticDigest = "sha256:25a0cbd80d624e7c35b39807ae0dc48c45064524281ce0f6242b76fc44ce905b"
	if got := contractcodec.SHA256(ac); got != wantSemanticDigest {
		t.Fatalf("semantic digest golden mismatch: got %s want %s", got, wantSemanticDigest)
	}

	pfcp := map[string]any{
		"resources": []any{
			map[string]any{"pfcpResourceRef": "z", "lifecycle": "MODIFYING"},
			map[string]any{"pfcpResourceRef": "a", "lifecycle": "ESTABLISHED"},
		},
	}
	pfcpCanonical, err := contractcodec.CanonicalJSON(pfcp)
	if err != nil {
		t.Fatal(err)
	}
	const wantPFCP = `{"resources":[{"lifecycle":"ESTABLISHED","pfcpResourceRef":"a"},{"lifecycle":"MODIFYING","pfcpResourceRef":"z"}]}`
	if string(pfcpCanonical) != wantPFCP {
		t.Fatalf("PFCP canonical golden mismatch: got %s want %s", pfcpCanonical, wantPFCP)
	}
	const wantPFCPDigest = "sha256:4b2948dafd805a52267b3e6bcb6df90f0c852b11dc293d486800276e84522fe4"
	if got := contractcodec.SHA256(pfcpCanonical); got != wantPFCPDigest {
		t.Fatalf("PFCP digest golden mismatch: got %s want %s", got, wantPFCPDigest)
	}

	tx := map[string]any{"protocolTransactionRefs": []any{"tx-b", "tx-a"}}
	txCanonical, err := contractcodec.CanonicalJSON(tx)
	if err != nil {
		t.Fatal(err)
	}
	const wantTx = `{"protocolTransactionRefs":["tx-b","tx-a"]}`
	if string(txCanonical) != wantTx {
		t.Fatalf("protocolTransactionRefs order changed: got %s want %s", txCanonical, wantTx)
	}

	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fixtures", "c2-registration-found.result.json"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := contractcodec.ParseJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	sf := result.(map[string]any)["spec"].(map[string]any)["sourceFact"]
	gotContentDigest, err := contractcodec.SourceFactContentDigest(sf)
	if err != nil {
		t.Fatal(err)
	}
	const wantContentDigest = "sha256:44293c6890db1033ccfa760a7a00cf96beb486ba653386748bf6c249a505d4b0"
	if gotContentDigest != wantContentDigest {
		t.Fatalf("SourceFact content digest golden mismatch: got %s want %s", gotContentDigest, wantContentDigest)
	}

	set := loadSchemas(t)
	lock, err := set.GenerateLock(profile)
	if err != nil {
		t.Fatal(err)
	}
	gotSchemaDigest, ok := lock.DigestForPath("fivegc-sim-source-fact.schema.yaml")
	if !ok {
		t.Fatal("source-fact schema digest missing from generated lock")
	}
	const wantSchemaDigest = "sha256:df00fd1d6aab5004553e5a4cf09a86a3c9f06e6367675eb2a93731f3757b1435"
	if gotSchemaDigest != wantSchemaDigest {
		t.Fatalf("schema digest golden mismatch: got %s want %s", gotSchemaDigest, wantSchemaDigest)
	}
}

