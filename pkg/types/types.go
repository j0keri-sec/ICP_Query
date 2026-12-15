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

// IsNormal reports whether q is one of the four primary query types.
func (q QueryType) IsNormal() bool {
	switch q {
	case QueryWeb, QueryApp, QueryMapp, QueryKapp:
		return true
	default:
		return false
	}
}

// IsBlack reports whether q is one of the four blacklist query types.
func (q QueryType) IsBlack() bool {
	switch q {
	case QueryBweb, QueryBapp, QueryBmapp, QueryBkapp:
		return true
	default:
		return false
	}
}

// ServiceType maps the query type to the MIIT service type number.
// Blacklist types use the same mapping as their primary counterparts.
func (q QueryType) ServiceType() (int, bool) {
	switch q {
	case QueryWeb, QueryBweb:
		return 0, true
	case QueryApp, QueryBapp:
		return 1, true
	case QueryMapp, QueryBmapp:
		return 2, true
	case QueryKapp, QueryBkapp:
		return 3, true
	default:
		return 0, false
	}
}

// All returns the supported query types in default_allow_types order.
func All() []QueryType {
	return []QueryType{
		QueryWeb, QueryApp, QueryMapp, QueryKapp,
		QueryBweb, QueryBapp, QueryBmapp, QueryBkapp,
	}
}
