package identitymcp

import (
	"context"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/odango-chan/ca-5gc-sim/internal/identity"
)

const (
	ProviderServerName = "ca-5gc-sim-identity-provider"
	ControlServerName  = "ca-5gc-sim-identity-control"

	LookupToolName    = "lookup_ue_identity"
	ConfigureToolName = "configure_ue_identity"
)

type lookupInput struct {
	Reference string `json:"reference" jsonschema:"User-visible UE name or alias to resolve"`
}

type configureInput struct {
	ExpectedRevision string           `json:"expectedRevision,omitempty" jsonschema:"Optional current revision fence"`
	MappingRevision  string           `json:"mappingRevision" jsonschema:"New immutable mapping revision for this Environment/Trial"`
	Entries          []identity.Entry `json:"entries" jsonschema:"Complete replacement identity mapping"`
}

func NewProviderHandler(directory *identity.Directory) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    ProviderServerName,
		Version: "1.0.0",
	}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        LookupToolName,
		Description: "Resolve a user-visible UE name or alias to the current canonical IMSI from the active Environment identity mapping.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, input lookupInput) (*mcp.CallToolResult, identity.LookupResult, error) {
		result, err := directory.Lookup(input.Reference)
		return nil, result, err
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
}

func NewControlHandler(directory *identity.Directory) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    ControlServerName,
		Version: "1.0.0",
	}, nil)
	destructive := true
	mcp.AddTool(server, &mcp.Tool{
		Name:        ConfigureToolName,
		Description: "Atomically replace the trusted Environment UE identity mapping and advance mappingRevision. This control Tool is not Agent-visible.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &destructive},
	}, func(_ context.Context, _ *mcp.CallToolRequest, input configureInput) (*mcp.CallToolResult, identity.ConfigureResult, error) {
		result, err := directory.Configure(identity.ConfigureRequest{
			ExpectedRevision: input.ExpectedRevision,
			MappingRevision:  input.MappingRevision,
			Entries:          input.Entries,
		})
		return nil, result, err
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
}
