package testkit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func RecordEvidence(t *testing.T, caseID string, payload any) {
	t.Helper()
	root := os.Getenv("CA_ACCEPTANCE_DIR")
	if root == "" {
		return
	}
	dir := filepath.Join(root, caseID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	if err := os.WriteFile(filepath.Join(dir, "evidence.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
