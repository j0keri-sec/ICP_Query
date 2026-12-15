package beian

import (
	"context"
	"encoding/json"
)

// Querier is the query surface consumed by HTTP handlers and MCP tools.
// Implementations return the raw JSON response, including business errors.
type Querier interface {
	Query(ctx context.Context, qtype, name string, pageNum, pageSize any, proxy string) json.RawMessage
}
