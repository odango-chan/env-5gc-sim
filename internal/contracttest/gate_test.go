package contracttest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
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
	if !bytes.Equal(ac, bc) {
		t.Fatalf("semantic canonicalization differs:\n%s\n%s", ac, bc)
	}
	if contractcodec.SHA256(ac) != contractcodec.SHA256(bc) {
		t.Fatal("semantic digest differs")
	}

	ordered := []string{"a", "b", "c"}
	if !sort.StringsAreSorted(ordered) || strings.Contains(string(ac), "summary") {
		t.Fatal("canonical semantics invariant failed")
	}
}
