package contracttest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"

	"github.com/odango-chan/env-5gc-sim/internal/contractcodec"
)

type fixtureCase struct {
	ID        string
	File      string
	Schema    string
	Expect    string
	Invariant string
	Cases     []string
}

// TestS0_02FixtureManifestGate is the Go-side manifest/coverage/invariant gate.
//
// Schema validity itself remains owned by scripts/contract_gate.py
// (TestS0_01). This test must not grow a second Go schema validator;
// it checks manifest completeness, strict JSON parsing, and the
// declared C2/C6 invariant families using the local invariant helpers.
func TestS0_02FixtureManifestGate(t *testing.T) {
	root := repoRoot(t)
	fixtureDir := filepath.Join(root, "schemas", "v1alpha1", "fixtures")
	lock := loadLock(t)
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
			// JSON parses strictly. Schema verdicts are owned by the
			// python contract gate (TestS0_01); here we only enforce
			// the invariant families declared by the manifest.
			switch tc.Expect {
			case "VALID":
				if err := validateDeclaredInvariant(tc.Invariant, value, lock); err != nil {
					t.Fatalf("valid fixture rejected by invariant: %v", err)
				}
			case "INVALID_SCHEMA":
				// Schema-invalid but JSON-wellformed fixtures are
				// adjudicated by scripts/contract_gate.py; nothing
				// further to assert in Go without duplicating the
				// Draft 2020-12 validator.
				return
			case "INVALID_INVARIANT":
				family := tc.Invariant
				if family == "" {
					family = invariantFamilyForCases(tc.Cases)
				}
				if family == "" {
					t.Fatal("INVALID_INVARIANT fixture must declare invariant family")
				}
				if err := validateDeclaredInvariant(family, value, lock); err == nil {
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

func invariantFamilyForCases(cases []string) string {
	for _, c := range cases {
		switch c {
		case "S0-03":
			return "C2"
		case "S0-04":
			return "C6"
		}
	}
	return ""
}

func validateDeclaredInvariant(family string, value any, lock LockLookup) error {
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
	manifestPath := filepath.Join(fixtureDir, "manifest.yaml")
	// go.mod has no YAML dependency by design; reuse the python
	// YAML loader already required by scripts/contract_gate.py to
	// project the manifest into JSON for Go-side assertions.
	script := "import json,sys\n" +
		"import yaml\n" +
		"doc=yaml.safe_load(open(sys.argv[1],encoding='utf-8'))\n" +
		"print(json.dumps(doc))"
	cmd := exec.Command("python3", "-c", script, manifestPath)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		t.Fatalf("parse fixture manifest via python yaml: %v: %s", err, cmd.Stderr.(*bytes.Buffer).String())
	}
	var doc struct {
		Version  int `json:"version"`
		Fixtures []struct {
			ID        string   `json:"id"`
			File      string   `json:"file"`
			Schema    string   `json:"schema"`
			Expect    string   `json:"expect"`
			Invariant string   `json:"invariant"`
			Cases     []string `json:"cases"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != 1 {
		t.Fatalf("unsupported fixture manifest version %v", doc.Version)
	}
	if len(doc.Fixtures) == 0 {
		t.Fatal("fixture manifest must contain fixtures")
	}
	out2 := make([]fixtureCase, 0, len(doc.Fixtures))
	ids := map[string]struct{}{}
	for i, m := range doc.Fixtures {
		tc := fixtureCase{
			ID:        m.ID,
			File:      m.File,
			Schema:    m.Schema,
			Expect:    m.Expect,
			Invariant: m.Invariant,
			Cases:     m.Cases,
		}
		if tc.ID == "" || tc.File == "" || tc.Schema == "" || tc.Expect == "" {
			t.Fatalf("fixture manifest item %d is incomplete", i)
		}
		if _, exists := ids[tc.ID]; exists {
			t.Fatalf("duplicate fixture id %q", tc.ID)
		}
		ids[tc.ID] = struct{}{}
		if len(tc.Cases) == 0 {
			t.Fatalf("fixture %s has no acceptance case", tc.ID)
		}
		out2 = append(out2, tc)
	}
	return out2
}

func stringValue(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
