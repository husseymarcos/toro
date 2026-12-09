package routes

import (
	"context"
	"net/http"
	"runtime/debug"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/services/apitokens"
)

// MCP mounts Toro's remote MCP server (SPEC.md §3.5): a Streamable HTTP
// endpoint at /mcp on the same binary, behind the same bearer-token auth
// as /api/*. It is registered on the bare router, so it runs before
// sessions or CSRF and needs no browser machinery; the bearer middleware
// is the only gate. Missing or invalid tokens get the API contract's 401
// shape (apitokens.Unauthorized).
func MCP(route *routing.Router, _ *config.Config) {
	server := newServer()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return server
	}, nil)

	route.Middleware(apitokens.Middleware()).Handle("/mcp", handler)
}

// newServer builds the MCP server named "toro" with every tool registered.
// Later tickets (#48 read tools, #50 write tools, #52 feedback tools) add
// their tools here through addTool, each with typed input/output structs.
func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "toro",
		Version: serverVersion(),
	}, nil)

	addTool(server, "ping", "Replies pong. Proves the MCP wiring end to end.", ping)

	return server
}

// addTool registers a tool with typed input and output structs. The SDK
// infers the input/output JSON schemas from the structs, validates input
// before the handler runs, and packs the output as structured content.
func addTool[In, Out any](server *mcp.Server, name, description string, handler mcp.ToolHandlerFor[In, Out]) {
	mcp.AddTool(server, &mcp.Tool{Name: name, Description: description}, handler)
}

type pingInput struct{}

type pingOutput struct {
	Message string `json:"message" jsonschema:"the pong reply"`
}

func ping(_ context.Context, _ *mcp.CallToolRequest, _ pingInput) (*mcp.CallToolResult, pingOutput, error) {
	return nil, pingOutput{Message: "pong"}, nil
}

// serverVersion returns the version stamped into the binary at build time:
// the main module version when the binary was built from a versioned
// module, else the short VCS revision, else "dev" for local builds.
func serverVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if version := info.Main.Version; version != "" && version != "(devel)" {
		return version
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			revision := setting.Value
			if len(revision) > 12 {
				revision = revision[:12]
			}
			return "dev+" + revision
		}
	}

	return "dev"
}
