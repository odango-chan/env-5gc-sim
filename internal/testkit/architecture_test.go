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
