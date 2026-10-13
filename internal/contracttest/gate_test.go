package contracttest

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/odango-chan/ca-5gc-sim/internal/contractcodec"
)

type schemaLock struct {
	Roots []struct{ Path, Digest string } `json:"roots"`
}

func (l schemaLock) DigestForPath(path string) (string, bool) {
	base := filepath.Base(path)
	for _, r := range l.Roots {
		if filepath.Base(r.Path) == base {
			return r.Digest, true
		}
	}
	return "", false
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine repository root")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}
func parseFixture(t *testing.T, rel string) any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "fixtures", rel))
	if err != nil {
		t.Fatal(err)
	}
	v, err := contractcodec.ParseJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func loadLock(t *testing.T) schemaLock {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "schemas", "v1alpha1", "schema.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l schemaLock
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestS0_01SchemaOpenAPIAndFixtureGate(t *testing.T) {
	cmd := exec.Command("python3", filepath.Join(repoRoot(t), "scripts", "contract_gate.py"))
	cmd.Dir = repoRoot(t)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("contract gate failed: %v\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("PASS")) {
		t.Fatalf("contract gate did not report PASS: %s", out)
	}
}

func TestS0_02StrictJSONFailClosed(t *testing.T) {
	for name, raw := range map[string]string{"duplicate-key": `{"a":1,"a":2}`, "trailing": `{"a":1} {"b":2}`} {
		if _, err := contractcodec.ParseJSON([]byte(raw)); err == nil {
			t.Errorf("%s unexpectedly parsed", name)
		}
	}
}

func TestS0_03C2CrossRecordInvariants(t *testing.T) {
	lock := loadLock(t)
	good := []string{"c2-registration-found.result.json", "c2-registration-evaluator.result.json", "c2-registration-context-found.result.json", "c2-registration-context-inconsistent.result.json", "c2-pdu-absent.result.json", "c2-pdu-established-qos.result.json", "c2-user-plane-available.result.json", "c2-user-plane-unavailable.result.json", "c2-user-plane-absent.result.json", "c2-pfcp-one.result.json", "c2-pfcp-two.result.json", "c2-historical-unavailable.result.json", "c2-pdu-session-activity-video.result.json", "c2-pdu-session-activity-inactive.result.json", "c2-pdu-session-activity-absent.result.json"}
	for _, f := range good {
		if err := ValidateC2(parseFixture(t, f), lock); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	bad := []string{"c2-world-mismatch.result.json", "c2-generation-mismatch.result.json", "c2-revision-mismatch.result.json", "c2-subject-mismatch.result.json", "c2-resolution-mismatch.result.json", "c2-pfcp-count-mismatch.result.json", "c2-pfcp-order.result.json", "c2-pfcp-duplicate.result.json", "c2-schema-digest-mismatch.result.json", "c2-content-digest-mismatch.result.json", "c2-correlation-order.result.json", "c2-pdu-session-activity-wrong-family.result.json", "c2-pdu-session-activity-wrong-type.result.json"}
	for _, f := range bad {
		if err := ValidateC2(parseFixture(t, filepath.Join("invalid", f)), lock); err == nil {
			t.Errorf("%s unexpectedly passed", f)
		}
	}
}

func TestS0_04C6CrossRecordInvariants(t *testing.T) {
	good := []string{"c6-response-loss.result.json", "c6-cleanup-already-absent.result.json", "c6-create-completed.result.json", "c6-endpoint-rejected.result.json", "c6-invalid-prestate.result.json", "c6-cleanup-existing.result.json"}
	for _, f := range good {
		if err := ValidateC6(parseFixture(t, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	bad := []string{"c6-revision-regression.result.json", "c6-already-absent-revision-change.result.json", "c6-sourcefactrefs-order.result.json", "c6-correlation-order.result.json", "c6-protocol-transaction-unreferenced.result.json"}
	for _, f := range bad {
		if err := ValidateC6(parseFixture(t, filepath.Join("invalid", f))); err == nil {
			t.Errorf("%s unexpectedly passed", f)
		}
	}
}

func TestS0_05CanonicalizationAndSemanticEquality(t *testing.T) {
	a := map[string]any{"summary": "one", "spec": map[string]any{"correlationRefs": []any{map[string]any{"authority": "z", "type": "run", "ref": "2"}, map[string]any{"authority": "a", "type": "run", "ref": "1"}}, "sourceFactRefs": []any{"fact-b", "fact-a"}}}
	b := map[string]any{"summary": "two", "spec": map[string]any{"sourceFactRefs": []any{"fact-a", "fact-b"}, "correlationRefs": []any{map[string]any{"authority": "a", "type": "run", "ref": "1"}, map[string]any{"authority": "z", "type": "run", "ref": "2"}}}}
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
	if strings.Contains(string(ac), "summary") {
		t.Fatal("presentation field leaked into semantic identity")
	}
	sf := parseFixture(t, "c2-registration-found.result.json").(map[string]any)["spec"].(map[string]any)["sourceFact"]
	got := sf.(map[string]any)["spec"].(map[string]any)["contentDigest"].(string)
	want, err := contractcodec.SourceFactContentDigest(sf)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("sourceFact content digest mismatch got=%s want=%s", got, want)
	}
	withMaterial := sf.(map[string]any)
	withMaterialSpec := withMaterial["spec"].(map[string]any)
	withMaterialSpec["materialRef"] = "retained:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	withMaterialDigest, err := contractcodec.SourceFactContentDigest(withMaterial)
	if err != nil {
		t.Fatal(err)
	}
	if withMaterialDigest != want {
		t.Fatalf("retention locator changed source content identity: got=%s want=%s", withMaterialDigest, want)
	}
}
