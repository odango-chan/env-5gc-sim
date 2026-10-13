package testkit

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProductionCoreHasNoWallClockAuthority(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	internal := filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
	packages := []string{"world", "fact", "operation", "smf", "upf", "pfcp", "endpoint", "scheduler"}
	forbidden := []string{"time.Now(", "time.Sleep(", "time.After(", "time.NewTimer("}
	for _, pkg := range packages {
		entries, err := os.ReadDir(filepath.Join(internal, pkg))
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(internal, pkg, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			text := string(b)
			for _, token := range forbidden {
				if strings.Contains(text, token) {
					t.Errorf("%s/%s uses forbidden authoritative wall-clock API %s", pkg, entry.Name(), token)
				}
			}
		}
	}
}

func TestProductionCodeDoesNotImportTestkit(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	for _, root := range []string{"internal", "cmd"} {
		base := filepath.Join(repoRoot, root)
		err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			contents, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(contents), "github.com/odango-chan/env-5gc-sim/internal/testkit") {
				t.Errorf("production source imports internal/testkit: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
