package server

// 实时日志读取和清空。
// Rust: src/rust/src/routes/logs.rs
// 路径：GET /logs/realtime
// 环形缓冲在 pkg/logcollector。

import (
	"net/http"
	"strconv"
)

func (s *server) getRealtimeLogs(w http.ResponseWriter, r *http.Request) {
	limit := 500
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	logs := s.st.Logs.List(limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":  200,
		"data":  logs,
		"total": len(logs),
	})
}

func (s *server) clearLogs(w http.ResponseWriter, _ *http.Request) {
	s.st.Logs.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "日志已清空"})
}
