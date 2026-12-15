package server

// 路由总装。Rust: src/rust/src/routes/mod.rs router。
// 中间件顺序保持 Rust 的行为：路由合并之后挂认证，再挂 CORS 与 Server 头。
// 认证中间件用 pkg/auth，不在这里重写令牌逻辑。

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/j0keri-sec/ICP_Query/pkg/auth"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
)

// server carries the process graph shared by every route module.
type server struct {
	st *state.State

	batchesMu sync.Mutex
	batches   map[string]*batchRuntime
}

// batchRuntime guards the mutable keyword and result slices of one batch
// task. internal/state keeps the task itself; the lock stays here because
// state.BatchTask is shared with the MCP side and must not change shape.
type batchRuntime struct {
	mu sync.Mutex
}

func (s *server) batchRuntimeFor(name string) *batchRuntime {
	s.batchesMu.Lock()
	defer s.batchesMu.Unlock()
	if s.batches == nil {
		s.batches = make(map[string]*batchRuntime)
	}
	rt, ok := s.batches[name]
	if !ok {
		rt = &batchRuntime{}
		s.batches[name] = rt
	}
	return rt
}

func (s *server) dropBatchRuntime(name string) {
	s.batchesMu.Lock()
	defer s.batchesMu.Unlock()
	delete(s.batches, name)
}

// Handler builds the complete HTTP API: every Rust route, auth middleware,
// CORS, the fixed Server header, and the JSON 404 envelope.
func Handler(st *state.State) http.Handler {
	s := &server{st: st}
	r := chi.NewRouter()
	r.Use(s.authenticate)

	// get registers the same handler for GET and HEAD. chi only matches the
	// methods registered on a route, and net/http drops the body for HEAD, so
	// this gives HEAD parity with GET for probes and curl -I.
	get := func(pattern string, h http.HandlerFunc) {
		r.Get(pattern, h)
		r.MethodFunc(http.MethodHead, pattern, h)
	}

	get("/query/{path}", s.queryGet)
	r.Post("/query/{path}", s.queryPost)

	r.Post("/create/task", s.createTask)
	get("/query/task", s.queryTask)
	r.Post("/delete/task", s.deleteTask)
	get("/batch/tasks", s.listBatchTasks)
	get("/batch/task/{task_name}", s.batchTaskDetail)
	get("/batch/task/delete/{task_name}", s.deleteBatchTask)
	r.Post("/batch/task/delete/{task_name}", s.deleteBatchTask)
	r.Delete("/batch/task/delete/{task_name}", s.deleteBatchTask)

	get("/history", s.getHistory)
	get("/history/{history_id}", s.getHistoryDetail)
	get("/history/delete/{history_id}", s.deleteHistory)
	r.Post("/history/delete/{history_id}", s.deleteHistory)
	r.Delete("/history/delete/{history_id}", s.deleteHistory)
	r.Post("/history/clear", s.clearHistory)

	get("/config", s.getConfig)
	r.Post("/config/save", s.saveConfig)
	get("/config/network-interfaces", s.networkInterfaces)
	r.Post("/config/restart", s.restartService)

	get("/logs/realtime", s.getRealtimeLogs)
	get("/logs/clear", s.clearLogs)
	r.Post("/logs/clear", s.clearLogs)

	get("/api/auth/status", s.authStatus)
	r.Post("/api/auth/login", s.authLogin)
	r.Post("/api/auth/logout", s.authLogout)
	get("/api/auth/me", s.authMe)

	get("/", s.index)
	staticDir := filepath.Join(s.projectRoot(), "static")
	fileServer := http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir)))
	r.Handle("/static/*", fileServer)

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"code": 404,
			"msg":  "查询请访问服务根路径",
		})
	})

	return s.serverHeader(s.cors(r))
}

func (s *server) projectRoot() string {
	if s.st.ProjectRoot != "" {
		return s.st.ProjectRoot
	}
	return utils.FindProjectRoot()
}

func (s *server) configPath() string {
	if s.st.ConfigPath != "" {
		return s.st.ConfigPath
	}
	return "config.yml"
}

// authenticate is the Rust auth_middleware equivalent.
func (s *server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		cfg := s.st.Config.Snapshot()
		if !cfg.Auth.Enable {
			next.ServeHTTP(w, r)
			return
		}
		if auth.IsPublicPath(r.URL.Path, r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		token := auth.ExtractToken(r.Header.Get("Authorization"), r.Header.Get("Cookie"))
		if token == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    401,
				"message": "未登录或会话已过期",
			})
			return
		}
		if _, ok := auth.VerifyToken(cfg, token, time.Now()); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"code":    401,
				"message": "未登录或会话已过期",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// cors mirrors CorsLayer::new().allow_origin(Any)
// .allow_methods([GET, POST, OPTIONS, DELETE]).allow_headers(Any).
func (s *server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS, DELETE")
		if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
			header.Set("Access-Control-Allow-Headers", requested)
		} else {
			header.Set("Access-Control-Allow-Headers", "*")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) serverHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "are you ok?")
		next.ServeHTTP(w, r)
	})
}

// writeJSON writes one JSON value without a trailing newline, as axum's Json
// response does, and always with 200 unless callers pass another status.
func writeJSON(w http.ResponseWriter, status int, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		raw = []byte(`{"code":500,"message":"响应序列化失败"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// writeRaw forwards a querier response untouched, preserving every key and
// every error message produced upstream.
func writeRaw(w http.ResponseWriter, raw []byte) {
	if !json.Valid(raw) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "查询失败"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func isNormalType(qtype string) bool {
	switch qtype {
	case "web", "app", "mapp", "kapp":
		return true
	}
	return false
}

func isBlackType(qtype string) bool {
	switch qtype {
	case "bweb", "bapp", "bmapp", "bkapp":
		return true
	}
	return false
}

func pathID(raw string) (int64, bool) {
	var id int64
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		id = id*10 + int64(c-'0')
	}
	return id, raw != ""
}

func containsType(types []string, qtype string) bool {
	for _, t := range types {
		if t == qtype {
			return true
		}
	}
	return false
}

func hasProhibitedSuffix(search string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(search, suffix) {
			return true
		}
	}
	return false
}
