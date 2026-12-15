package server

// Web UI。关闭 system.web_ui 时不提供页面。
// Rust: src/rust/src/routes/ui.rs
// 页面和静态文件仍用仓库根目录的 templates/ 与 static/。

import (
	"net/http"
	"os"
	"path/filepath"
)

func (s *server) index(w http.ResponseWriter, _ *http.Request) {
	cfg := s.st.Config.Snapshot()
	if !cfg.System.WebUI {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"code": 404,
			"msg":  "Web UI 未启用",
		})
		return
	}
	templatePath := filepath.Join(s.projectRoot(), "templates", "index.html")
	content, err := os.ReadFile(templatePath)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("无法读取模板: " + templatePath))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}
