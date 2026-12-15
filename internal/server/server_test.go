package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/j0keri-sec/ICP_Query/internal/server"
	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/database"
	"github.com/j0keri-sec/ICP_Query/pkg/logcollector"
	"github.com/j0keri-sec/ICP_Query/pkg/task"
)

type fakeQuerier struct {
	mu       sync.Mutex
	calls    int
	response json.RawMessage
}

func (f *fakeQuerier) Query(ctx context.Context, qtype, name string, pageNum, pageSize any, proxy string) json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.response != nil {
		return f.response
	}
	return json.RawMessage(`{"code":200,"params":{"list":[]}}`)
}

func (f *fakeQuerier) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func newTestState(t *testing.T, mutate func(*config.AppConfig)) (*state.State, *fakeQuerier) {
	t.Helper()
	cfg := config.Default()
	cfg.Captcha.RetryTimes = 1
	if mutate != nil {
		mutate(&cfg)
	}
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "icp_history.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	fq := &fakeQuerier{}
	st := &state.State{
		Config:      config.NewHandle(cfg),
		ConfigPath:  filepath.Join(dir, "config.yml"),
		ProjectRoot: "../..",
		DB:          db,
		Querier:     fq,
		Logs:        logcollector.New(500),
		Tasks:       task.NewManager(),
	}
	return st, fq
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return out
}

func TestAuthDisabledAllowsQuery(t *testing.T) {
	st, fq := newTestState(t, func(cfg *config.AppConfig) {
		cfg.Auth.Enable = false
	})
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/query/web?search=example.com", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if fq.Calls() != 1 {
		t.Fatalf("querier calls = %d, want 1", fq.Calls())
	}
	out := decodeBody(t, rec)
	if got := out["code"]; got != float64(200) {
		t.Fatalf("code = %v, want 200", got)
	}
}

func TestAuthRequired(t *testing.T) {
	st, fq := newTestState(t, func(cfg *config.AppConfig) {
		cfg.Auth.Enable = true
		cfg.Auth.Users = []config.AuthUser{{Username: "admin", Password: "admin123"}}
	})
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/history", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	out := decodeBody(t, rec)
	if out["code"] != float64(401) || out["message"] != "未登录或会话已过期" {
		t.Fatalf("body = %v", out)
	}
	status := doJSON(t, h, http.MethodGet, "/api/auth/status", nil, nil)
	if status.Code != http.StatusOK {
		t.Fatalf("status endpoint = %d, want 200", status.Code)
	}
	if fq.Calls() != 0 {
		t.Fatalf("querier calls = %d, want 0", fq.Calls())
	}
}

func TestEmptySearch(t *testing.T) {
	st, _ := newTestState(t, nil)
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/query/web", nil, nil)
	out := decodeBody(t, rec)
	if out["code"] != float64(101) {
		t.Fatalf("code = %v, want 101", out["code"])
	}
	if _, ok := out["message"]; ok {
		t.Fatalf("unexpected message key: %v", out)
	}
	if out["msg"] != "参数错误,请指定search参数" {
		t.Fatalf("msg = %v", out["msg"])
	}
}

func TestProhibitSuffix(t *testing.T) {
	st, fq := newTestState(t, func(cfg *config.AppConfig) {
		cfg.RiskAvoidance.ProhibitSuffix = []string{".gov.cn"}
	})
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/query/web?search=example.gov.cn", nil, nil)
	out := decodeBody(t, rec)
	if out["code"] != float64(405) || out["message"] != "不允许的查询内容" {
		t.Fatalf("body = %v", out)
	}
	if _, ok := out["msg"]; ok {
		t.Fatalf("unexpected msg key: %v", out)
	}
	if fq.Calls() != 0 {
		t.Fatalf("querier calls = %d, want 0", fq.Calls())
	}
}

func TestChuanyuShieldStopsRetry(t *testing.T) {
	st, fq := newTestState(t, func(cfg *config.AppConfig) {
		cfg.Captcha.RetryTimes = 3
	})
	fq.response = json.RawMessage(`{"code":500,"message":"当前访问已被创宇盾拦截"}`)
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/query/web?search=example.com", nil, nil)
	if fq.Calls() != 1 {
		t.Fatalf("querier calls = %d, want 1", fq.Calls())
	}
	out := decodeBody(t, rec)
	if out["message"] != "当前访问已被创宇盾拦截" {
		t.Fatalf("body = %v", out)
	}
}

func TestPartialConfigSaveKeepsOmittedFields(t *testing.T) {
	st, _ := newTestState(t, func(cfg *config.AppConfig) {
		cfg.System.Port = 16181
		cfg.Log.SaveLog = false
	})
	if err := st.Config.Snapshot().Save(st.ConfigPath); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodPost, "/config/save", map[string]any{
		"log": map[string]any{"save_log": true},
	}, nil)
	out := decodeBody(t, rec)
	if out["code"] != float64(200) || out["message"] != "配置保存成功，重启服务后生效" {
		t.Fatalf("body = %v", out)
	}
	got := st.Config.Snapshot()
	if got.System.Port != 16181 {
		t.Fatalf("port = %d, want 16181", got.System.Port)
	}
	if !got.Log.SaveLog {
		t.Fatal("save_log = false, want true")
	}
}

func TestNotFoundEnvelope(t *testing.T) {
	st, _ := newTestState(t, nil)
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/nope", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	out := decodeBody(t, rec)
	if out["code"] != float64(404) || out["msg"] != "查询请访问服务根路径" {
		t.Fatalf("body = %v", out)
	}
	if _, ok := out["message"]; ok {
		t.Fatalf("unexpected message key: %v", out)
	}
}

func TestServerHeader(t *testing.T) {
	st, _ := newTestState(t, nil)
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/api/auth/status", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Server"); got != "are you ok?" {
		t.Fatalf("Server header = %q, want %q", got, "are you ok?")
	}
}

func TestHeadRoutesMatchGet(t *testing.T) {
	st, fq := newTestState(t, nil)
	h := server.Handler(st)

	cases := []struct {
		name string
		path string
		want int
	}{
		{"root", "/", http.StatusOK},
		{"query", "/query/web?search=example.com", http.StatusOK},
		{"config", "/config", http.StatusOK},
		{"static", "/static/css/bootstrap.min.css", http.StatusOK},
		{"not found", "/nope", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doJSON(t, h, http.MethodHead, tc.path, nil, nil)
			if rec.Code != tc.want {
				t.Fatalf("HEAD %s status = %d, want %d", tc.path, rec.Code, tc.want)
			}
		})
	}
	if fq.Calls() != 1 {
		t.Fatalf("querier calls = %d, want 1", fq.Calls())
	}

	options := doJSON(t, h, http.MethodOptions, "/", nil, nil)
	if got := options.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "HEAD") {
		t.Fatalf("Access-Control-Allow-Methods = %q, want HEAD", got)
	}
}

func TestHeadRequiresAuth(t *testing.T) {
	st, _ := newTestState(t, func(cfg *config.AppConfig) {
		cfg.Auth.Enable = true
		cfg.Auth.Users = []config.AuthUser{{Username: "admin", Password: "admin123"}}
	})
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodHead, "/history", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("HEAD /history status = %d, want 401", rec.Code)
	}
}

func TestLoginCookie(t *testing.T) {
	st, _ := newTestState(t, func(cfg *config.AppConfig) {
		cfg.Auth.Enable = true
		cfg.Auth.Users = []config.AuthUser{{Username: "admin", Password: "admin123"}}
	})
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodPost, "/api/auth/login", map[string]any{
		"username": "admin",
		"password": "admin123",
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	cookie := strings.Join(rec.Header().Values("Set-Cookie"), "\n")
	if !strings.Contains(cookie, "ymicp_session=") || !strings.Contains(cookie, "HttpOnly") {
		t.Fatalf("Set-Cookie = %q", cookie)
	}
	out := decodeBody(t, rec)
	if out["code"] != float64(200) || out["message"] != "登录成功" {
		t.Fatalf("body = %v", out)
	}
}

func TestHistoryFlow(t *testing.T) {
	st, fq := newTestState(t, func(cfg *config.AppConfig) {
		cfg.History.SaveQueryHistory = true
	})
	fq.response = json.RawMessage(`{"code":200,"params":{"list":[{"domain":"a.com"},{"domain":"b.com"}]}}`)
	h := server.Handler(st)
	doJSON(t, h, http.MethodGet, "/query/web?search=a", nil, nil)
	rec := doJSON(t, h, http.MethodGet, "/history", nil, nil)
	out := decodeBody(t, rec)
	if out["total"] != float64(1) || out["limit"] != float64(50) {
		t.Fatalf("history envelope = %v", out)
	}
	rows, ok := out["data"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("history data = %v", out["data"])
	}
	row := rows[0].(map[string]any)
	if row["result_count"] != float64(2) || row["search_keyword"] != "a" {
		t.Fatalf("history row = %v", row)
	}
	id := int64(row["id"].(float64))
	detail := decodeBody(t, doJSON(t, h, http.MethodGet, "/history/"+strconv.FormatInt(id, 10), nil, nil))
	if detail["code"] != float64(200) {
		t.Fatalf("detail = %v", detail)
	}
	clear := decodeBody(t, doJSON(t, h, http.MethodPost, "/history/clear", map[string]any{}, nil))
	if clear["code"] != float64(200) {
		t.Fatalf("clear = %v", clear)
	}
	after := decodeBody(t, doJSON(t, h, http.MethodGet, "/history", nil, nil))
	if after["total"] != float64(0) {
		t.Fatalf("history after clear = %v", after)
	}
}

func TestConfigGetMasksPasswords(t *testing.T) {
	st, _ := newTestState(t, nil)
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/config", nil, nil)
	out := decodeBody(t, rec)
	data := out["data"].(map[string]any)
	authSection := data["auth"].(map[string]any)
	users := authSection["users"].([]any)
	user := users[0].(map[string]any)
	if user["password"] != "" || user["password_set"] != true {
		t.Fatalf("user = %v", user)
	}
	system := data["system"].(map[string]any)
	if system["port"] != float64(16181) {
		t.Fatalf("system = %v", system)
	}
}

func TestConfigSaveHashesPasswordAndBackup(t *testing.T) {
	st, _ := newTestState(t, nil)
	if err := st.Config.Snapshot().Save(st.ConfigPath); err != nil {
		t.Fatalf("write initial config: %v", err)
	}
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodPost, "/config/save", map[string]any{
		"auth": map[string]any{
			"users": []any{map[string]any{"username": "admin", "password": "secret"}},
		},
	}, nil)
	if decodeBody(t, rec)["code"] != float64(200) {
		t.Fatalf("save = %s", rec.Body.String())
	}
	users := st.Config.Snapshot().Auth.Users
	if len(users) != 1 || !strings.HasPrefix(users[0].Password, "sha256$") {
		t.Fatalf("users = %v", users)
	}
	if _, err := os.Stat(st.ConfigPath + ".backup"); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	// Empty password keeps the stored hash.
	rec = doJSON(t, h, http.MethodPost, "/config/save", map[string]any{
		"auth": map[string]any{
			"users": []any{map[string]any{"username": "admin", "password": ""}},
		},
	}, nil)
	if decodeBody(t, rec)["code"] != float64(200) {
		t.Fatalf("second save = %s", rec.Body.String())
	}
	if got := st.Config.Snapshot().Auth.Users[0].Password; got != users[0].Password {
		t.Fatalf("password hash changed: %q -> %q", users[0].Password, got)
	}
}

func TestLogsFlow(t *testing.T) {
	st, _ := newTestState(t, nil)
	st.Logs.Add("one", "INFO")
	st.Logs.Add("two", "WARNING")
	st.Logs.Add("three", "INFO")
	h := server.Handler(st)
	rec := doJSON(t, h, http.MethodGet, "/logs/realtime?limit=2", nil, nil)
	out := decodeBody(t, rec)
	if out["code"] != float64(200) || out["total"] != float64(2) {
		t.Fatalf("logs = %v", out)
	}
	clear := decodeBody(t, doJSON(t, h, http.MethodPost, "/logs/clear", nil, nil))
	if clear["message"] != "日志已清空" {
		t.Fatalf("clear = %v", clear)
	}
	after := decodeBody(t, doJSON(t, h, http.MethodGet, "/logs/realtime", nil, nil))
	if after["total"] != float64(0) {
		t.Fatalf("after clear = %v", after)
	}
}
