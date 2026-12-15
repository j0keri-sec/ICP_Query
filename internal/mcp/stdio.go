// stdio 传输。Rust: mcp.rs run_stdio。
// 由 ymicp --mcp 启动。这个模式不打印启动横幅，日志走 stderr。
//
// The MCP server definition and tool handlers shared by both transports also
// live here; http.go only adds the Streamable HTTP transport.
package mcp

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"

	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	serverName    = "ICP_Query"
	serverVersion = "0.7.6"
)

// allQueryTypes mirrors ALL_TYPES in src/rust/src/mcp.rs.
var allQueryTypes = []string{"web", "app", "mapp", "kapp", "bweb", "bapp", "bmapp", "bkapp"}

type queryError struct {
	Code      int      `json:"code"`
	Message   string   `json:"message"`
	AllowType []string `json:"allow_type,omitempty"`
}

func newServer(st *state.State) *server.MCPServer {
	s := server.NewMCPServer(
		serverName,
		serverVersion,
		server.WithToolCapabilities(false),
		server.WithInstructions("ICP 备案查询。工具: icp_query(type, search, page_num?, page_size?), icp_query_types()"),
	)

	s.AddTool(mcp.NewTool(
		"icp_query_types",
		mcp.WithDescription("返回当前允许的 ICP 查询类型列表（web/app/mapp/kapp 及黑名单类型）。"),
	), func(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return queryTypes(st), nil
	})

	s.AddTool(mcp.NewTool(
		"icp_query",
		mcp.WithDescription("查询中国工信部 ICP 备案信息。type: web/app/mapp/kapp 或黑名单 bweb/bapp/bmapp/bkapp；search 为关键词。"),
		mcp.WithString("type",
			mcp.Required(),
			mcp.Description("查询类型：web/app/mapp/kapp 或 bweb/bapp/bmapp/bkapp"),
		),
		mcp.WithString("search",
			mcp.Required(),
			mcp.Description("域名 / 单位名称 / 备案号 / 应用名等关键词"),
		),
		mcp.WithNumber("page_num", mcp.Description("页码，从 1 开始（黑名单类型忽略）")),
		mcp.WithNumber("page_size", mcp.Description("每页条数（黑名单类型忽略）")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return query(ctx, st, req), nil
	})

	return s
}

// allowedTypes mirrors allowed_types() in src/rust/src/mcp.rs: an empty
// configuration list allows all eight query types.
func allowedTypes(st *state.State) []string {
	if st != nil && st.Config != nil {
		list := st.Config.Snapshot().RiskAvoidance.AllowType
		if len(list) > 0 {
			return append([]string(nil), list...)
		}
	}
	return append([]string(nil), allQueryTypes...)
}

func textResult(v any) *mcp.CallToolResult {
	data, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultText(`{"code":500,"message":"查询失败"}`)
	}
	return mcp.NewToolResultText(string(data))
}

func queryTypes(st *state.State) *mcp.CallToolResult {
	return textResult(map[string]any{"allow_type": allowedTypes(st)})
}

func query(ctx context.Context, st *state.State, req mcp.CallToolRequest) *mcp.CallToolResult {
	qtype := strings.ToLower(strings.TrimSpace(req.GetString("type", "")))
	search := strings.TrimSpace(req.GetString("search", ""))
	if search == "" {
		return textResult(queryError{Code: 101, Message: "search 不能为空"})
	}
	if !slices.Contains(allQueryTypes, qtype) {
		return textResult(queryError{
			Code:      102,
			Message:   "不支持的类型: " + qtype,
			AllowType: append([]string(nil), allQueryTypes...),
		})
	}
	allowed := allowedTypes(st)
	if !slices.Contains(allowed, qtype) {
		return textResult(queryError{
			Code:      102,
			Message:   "类型未被配置允许: " + qtype,
			AllowType: allowed,
		})
	}
	if st == nil || st.Querier == nil {
		return textResult(queryError{Code: 500, Message: "查询失败"})
	}

	pageNum := optionalIntArg(req, "page_num")
	pageSize := optionalIntArg(req, "page_size")
	result := st.Querier.Query(ctx, qtype, search, pageNum, pageSize, "")
	if len(result) == 0 {
		return textResult(queryError{Code: 500, Message: "查询失败"})
	}
	return mcp.NewToolResultText(string(result))
}

// optionalIntArg returns nil when the argument is absent or null, matching
// Rust's Option<i64>.
func optionalIntArg(req mcp.CallToolRequest, key string) any {
	val, ok := req.GetArguments()[key]
	if !ok || val == nil {
		return nil
	}
	return req.GetInt(key, 0)
}

// RunStdio serves MCP over stdin/stdout. Logs go to stderr, never stdout.
func RunStdio(ctx context.Context, st *state.State) error {
	s := server.NewStdioServer(newServer(st))
	return s.Listen(ctx, os.Stdin, os.Stdout)
}
