package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// MCP is reserved for Toro's remote MCP server (SPEC.md §3.5): a
// Streamable HTTP endpoint at /mcp, mounted on the same binary behind
// bearer-token auth using github.com/modelcontextprotocol/go-sdk.
//
// It registers no routes yet. The MCP ticket mounts the SDK handler here
// (via route.Handle or a bare group) once the coaching tools land, wrapped
// in apitokens.Middleware() so /mcp requires the same bearer token as
// /api/*; until then /mcp answers 404 like any other unmatched bare path.
func MCP(route *routing.Router, cfg *config.Config) {
}
