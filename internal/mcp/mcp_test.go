package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/mark3labs/mcp-go/mcp"
)

var allTypes = []string{"web", "app", "mapp", "kapp", "bweb", "bapp", "bmapp", "bkapp"}

type fakeQuerier struct {
	calls    int
	gotType  string
	gotName  string
	pageNum  any
	pageSize any
	proxy    string
	result   json.RawMessage
}

func (f *fakeQuerier) Query(_ context.Context, qtype, name string, pageNum, pageSize any, proxy string) json.RawMessage {
	f.calls++
	f.gotType = qtype
	f.gotName = name
	f.pageNum = pageNum
	f.pageSize = pageSize
	f.proxy = proxy
	return f.result
}

func testState(allowType []string) (*state.State, *fakeQuerier) {
	cfg := config.Default()
	cfg.RiskAvoidance.AllowType = allowType
	q := &fakeQuerier{result: json.RawMessage(`{"code":200,"params":{"list":[]}}`)}
	return &state.State{Config: config.NewHandle(cfg), Querier: q}, q
}

func callArgs(args map[string]any) mcp.CallToolRequest {
	return mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}
}

func decodeResult(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	if res == nil {
		t.Fatal("nil tool result")
	}
	if res.IsError {
		t.Fatalf("tool result is an error: %+v", res)
	}
	if len(res.Content) != 1 {
		t.Fatalf("content count = %d, want 1", len(res.Content))
	}
	text, ok := res.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("content type = %T, want mcp.TextContent", res.Content[0])
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text.Text), &out); err != nil {
		t.Fatalf("result is not JSON: %v (%q)", err, text.Text)
	}
	return out
}

func decodeAllowType(t *testing.T, v any) []string {
	t.Helper()
	list, ok := v.([]any)
	if !ok {
		t.Fatalf("allow_type type = %T, want array", v)
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("allow_type item type = %T, want string", item)
		}
		out = append(out, s)
	}
	return out
}

func TestQueryTypesDefault(t *testing.T) {
	st, _ := testState(nil)
	got := decodeAllowType(t, decodeResult(t, queryTypes(st))["allow_type"])
	if len(got) != len(allTypes) {
		t.Fatalf("allow_type = %v, want all %d types", got, len(allTypes))
	}
	for i := range allTypes {
		if got[i] != allTypes[i] {
			t.Fatalf("allow_type = %v, want %v", got, allTypes)
		}
	}
}

func TestRejectsBlankSearch(t *testing.T) {
	st, q := testState(nil)
	got := decodeResult(t, query(context.Background(), st, callArgs(map[string]any{"type": "web", "search": "   "})))
	if code := got["code"]; code != float64(101) {
		t.Fatalf("code = %v, want 101", code)
	}
	if msg := got["message"]; msg != "search 不能为空" {
		t.Fatalf("message = %v, want search 不能为空", msg)
	}
	if q.calls != 0 {
		t.Fatalf("querier calls = %d, want 0", q.calls)
	}
}

func TestRejectsUnknownType(t *testing.T) {
	st, q := testState(nil)
	got := decodeResult(t, query(context.Background(), st, callArgs(map[string]any{"type": "nope", "search": "example.com"})))
	if code := got["code"]; code != float64(102) {
		t.Fatalf("code = %v, want 102", code)
	}
	msg, _ := got["message"].(string)
	if !strings.Contains(msg, "不支持的类型: nope") {
		t.Fatalf("message = %q, want prefix 不支持的类型: nope", msg)
	}
	if allow := decodeAllowType(t, got["allow_type"]); len(allow) != len(allTypes) {
		t.Fatalf("allow_type = %v, want all %d types", allow, len(allTypes))
	}
	if q.calls != 0 {
		t.Fatalf("querier calls = %d, want 0", q.calls)
	}
}

func TestRejectsTypeNotConfigured(t *testing.T) {
	st, q := testState([]string{"web"})
	got := decodeResult(t, query(context.Background(), st, callArgs(map[string]any{"type": "app", "search": "example.com"})))
	if code := got["code"]; code != float64(102) {
		t.Fatalf("code = %v, want 102", code)
	}
	msg, _ := got["message"].(string)
	if !strings.HasPrefix(msg, "类型未被配置允许: ") {
		t.Fatalf("message = %q, want prefix 类型未被配置允许: ", msg)
	}
	if allow := decodeAllowType(t, got["allow_type"]); len(allow) != 1 || allow[0] != "web" {
		t.Fatalf("allow_type = %v, want [web]", allow)
	}
	if q.calls != 0 {
		t.Fatalf("querier calls = %d, want 0", q.calls)
	}
}

func TestQueryUsesQuerier(t *testing.T) {
	st, q := testState(nil)
	got := decodeResult(t, query(context.Background(), st, callArgs(map[string]any{
		"type":      " WEB ",
		"search":    " example.com ",
		"page_num":  2,
		"page_size": 20,
	})))
	if q.calls != 1 {
		t.Fatalf("querier calls = %d, want 1", q.calls)
	}
	if q.gotType != "web" || q.gotName != "example.com" {
		t.Fatalf("querier got type=%q name=%q, want web/example.com", q.gotType, q.gotName)
	}
	if q.pageNum != 2 || q.pageSize != 20 {
		t.Fatalf("querier got pageNum=%v pageSize=%v, want 2/20", q.pageNum, q.pageSize)
	}
	if code := got["code"]; code != float64(200) {
		t.Fatalf("result code = %v, want passthrough 200", code)
	}
}

func TestHTTPPath(t *testing.T) {
	st, _ := testState(nil)
	ts := httptest.NewServer(newHTTPHandler(st))
	defer ts.Close()

	client := &http.Client{Timeout: 2 * time.Second}

	resp, err := client.Get(ts.URL + "/mcp")
	if err != nil {
		t.Fatalf("GET /mcp: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		t.Fatalf("GET /mcp = 404, want the MCP endpoint registered at /mcp")
	}

	resp, err = client.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET / = %d, want 404", resp.StatusCode)
	}
}
