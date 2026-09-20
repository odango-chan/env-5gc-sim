package contracttest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

type fixtureCase struct {
	ID        string
	File      string
	Schema    string
	Expect    string
	Invariant string
	Cases     []string
}

func TestS0_02FixtureManifestGate(t *testing.T) {
	root := repoRoot(t)
	fixtureDir := filepath.Join(root, "schemas", "v1alpha1", "fixtures")
	set := loadSchemas(t)
	lock := loadSchemaLock(t, root)
	cases := loadFixtureManifest(t, fixtureDir)

	listed := map[string]struct{}{}
	for _, tc := range cases {
		if _, exists := listed[tc.File]; exists {
			t.Fatalf("fixture %s is listed more than once", tc.File)
		}
		listed[tc.File] = struct{}{}
		t.Run(tc.ID, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(fixtureDir, filepath.FromSlash(tc.File)))
			if err != nil {
				t.Fatal(err)
			}
			value, parseErr := contractcodec.ParseJSON(raw)
			if parseErr != nil {
				if tc.Expect == "INVALID_SCHEMA" {
					return
				}
				t.Fatalf("strict parse failed: %v", parseErr)
			}
			schemaErr := set.Validate(filepath.Base(tc.Schema), value)
			switch tc.Expect {
			case "VALID":
				if schemaErr != nil {
					t.Fatalf("valid fixture rejected by schema: %v", schemaErr)
				}
				if err := validateDeclaredInvariant(tc.Invariant, value, lock); err != nil {
					t.Fatalf("valid fixture rejected by invariant: %v", err)
				}
			case "INVALID_SCHEMA":
				if schemaErr == nil {
					t.Fatal("INVALID_SCHEMA fixture unexpectedly passed schema validation")
				}
			case "INVALID_INVARIANT":
				if schemaErr != nil {
					t.Fatalf("INVALID_INVARIANT must remain schema-valid, got: %v", schemaErr)
				}
				if tc.Invariant == "" {
					t.Fatal("INVALID_INVARIANT fixture must declare invariant family")
				}
				if err := validateDeclaredInvariant(tc.Invariant, value, lock); err == nil {
					t.Fatal("INVALID_INVARIANT fixture unexpectedly passed invariant validation")
				}
			default:
				t.Fatalf("unknown fixture expectation %q", tc.Expect)
			}
		})
	}

	var actual []string
	if err := filepath.WalkDir(fixtureDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		rel, err := filepath.Rel(fixtureDir, path)
		if err != nil {
			return err
		}
		actual = append(actual, filepath.ToSlash(rel))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(actual)
	for _, file := range actual {
		if _, exists := listed[file]; !exists {
			t.Errorf("fixture %s exists but is not registered in manifest.yaml", file)
		}
	}
	for file := range listed {
		if _, err := os.Stat(filepath.Join(fixtureDir, filepath.FromSlash(file))); err != nil {
			t.Errorf("manifest fixture %s is missing: %v", file, err)
		}
	}
}

func loadSchemaLock(t *testing.T, root string) *contractcodec.SchemaLock {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lock contractcodec.SchemaLock
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	return &lock
}

func validateDeclaredInvariant(family string, value any, lock *contractcodec.SchemaLock) error {
	switch family {
	case "":
		return nil
	case "C2":
		return ValidateC2(value, lock)
	case "C6":
		return ValidateC6(value)
	default:
		return fmt.Errorf("unknown invariant family %q", family)
	}
}

func loadFixtureManifest(t *testing.T, fixtureDir string) []fixtureCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtureDir, "manifest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := contractcodec.ParseYAML(raw)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := value.(map[string]any)
	if !ok {
		t.Fatal("fixture manifest root must be object")
	}
	if fmt.Sprint(root["version"]) != "1" {
		t.Fatalf("unsupported fixture manifest version %v", root["version"])
	}
	rawFixtures, ok := root["fixtures"].([]any)
	if !ok || len(rawFixtures) == 0 {
		t.Fatal("fixture manifest must contain fixtures")
	}
	out := make([]fixtureCase, 0, len(rawFixtures))
	ids := map[string]struct{}{}
	for i, rawFixture := range rawFixtures {
		m, ok := rawFixture.(map[string]any)
		if !ok {
			t.Fatalf("fixture manifest item %d must be object", i)
		}
		tc := fixtureCase{
			ID:        fmt.Sprint(m["id"]),
			File:      fmt.Sprint(m["file"]),
			Schema:    fmt.Sprint(m["schema"]),
			Expect:    fmt.Sprint(m["expect"]),
			Invariant: stringValue(m["invariant"]),
		}
		if tc.ID == "" || tc.File == "" || tc.Schema == "" || tc.Expect == "" {
			t.Fatalf("fixture manifest item %d is incomplete", i)
		}
		if _, exists := ids[tc.ID]; exists {
			t.Fatalf("duplicate fixture id %q", tc.ID)
		}
		ids[tc.ID] = struct{}{}
		if values, ok := m["cases"].([]any); ok {
			for _, v := range values {
				tc.Cases = append(tc.Cases, fmt.Sprint(v))
			}
		}
		if len(tc.Cases) == 0 {
			t.Fatalf("fixture %s has no acceptance case", tc.ID)
		}
		out = append(out, tc)
	}
	return out
}

func stringValue(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
