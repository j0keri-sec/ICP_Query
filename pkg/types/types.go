// Package types holds the small enums shared by the client, the HTTP routes, and MCP.
//
// Rust lists these as strings in mcp.rs ALL_TYPES and config.rs default_allow_types.
package types

// QueryType is one ICP query category. The value is the /query/{path} segment.
type QueryType string

const (
	QueryWeb   QueryType = "web"
	QueryApp   QueryType = "app"
	QueryMapp  QueryType = "mapp"
	QueryKapp  QueryType = "kapp"
	QueryBweb  QueryType = "bweb"
	QueryBapp  QueryType = "bapp"
	QueryBmapp QueryType = "bmapp"
	QueryBkapp QueryType = "bkapp"
)
