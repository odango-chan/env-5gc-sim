package identitymcp

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/odango-chan/ca-5gc-sim/internal/identity"
)

func connect(t *testing.T, handlerURL string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "identity-mcp-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(
		context.Background(),
		&mcp.StreamableClientTransport{Endpoint: handlerURL},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func toolNames(t *testing.T, session *mcp.ClientSession) map[string]bool {
	t.Helper()
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, tool := range listed.Tools {
		out[tool.Name] = true
	}
	return out
}

func TestProviderAndControlToolCatalogsArePhysicallySeparated(t *testing.T) {
	directory, _ := identity.NewDirectory("identity-empty")
	providerHTTP := httptest.NewServer(NewProviderHandler(directory))
	t.Cleanup(providerHTTP.Close)
	controlHTTP := httptest.NewServer(NewControlHandler(directory))
	t.Cleanup(controlHTTP.Close)

	provider := connect(t, providerHTTP.URL)
	control := connect(t, controlHTTP.URL)

	providerTools := toolNames(t, provider)
	if !providerTools[LookupToolName] || providerTools[ConfigureToolName] {
		t.Fatalf("unexpected provider tool catalog: %#v", providerTools)
	}
	controlTools := toolNames(t, control)
	if !controlTools[ConfigureToolName] || controlTools[LookupToolName] {
		t.Fatalf("unexpected control tool catalog: %#v", controlTools)
	}
}

func TestControlMCPRemapIsObservedByProviderMCP(t *testing.T) {
	directory, _ := identity.NewDirectory("identity-empty")
	providerHTTP := httptest.NewServer(NewProviderHandler(directory))
	t.Cleanup(providerHTTP.Close)
	controlHTTP := httptest.NewServer(NewControlHandler(directory))
	t.Cleanup(controlHTTP.Close)

	provider := connect(t, providerHTTP.URL)
	control := connect(t, controlHTTP.URL)

	configure := func(expected, revision, imsi string) {
		t.Helper()
		result, err := control.CallTool(context.Background(), &mcp.CallToolParams{
			Name: ConfigureToolName,
			Arguments: map[string]any{
				"expectedRevision": expected,
				"mappingRevision":  revision,
				"entries": []any{
					map[string]any{
						"subjectRef": "ue-a",
						"name":       "Alice",
						"imsi":       imsi,
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError {
			t.Fatalf("configure tool returned error: %#v", result)
		}
	}

	lookup := func() identity.LookupResult {
		t.Helper()
		result, err := provider.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      LookupToolName,
			Arguments: map[string]any{"reference": "Alice"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError {
			t.Fatalf("lookup tool returned error: %#v", result)
		}
		res, err := directory.Lookup("Alice")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	configure("identity-empty", "rev-1", "001010000000001")
	before := lookup()
	configure("rev-1", "rev-2", "001010000000099")
	after := lookup()

	if before.CanonicalName != "Alice" || after.CanonicalName != "Alice" ||
		before.IMSI != "001010000000001" || after.IMSI != "001010000000099" ||
		before.MappingRevision != "rev-1" || after.MappingRevision != "rev-2" {
		t.Fatalf("unexpected remap: before=%#v after=%#v", before, after)
	}
}
