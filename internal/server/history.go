package server

// 查询历史的列表、详情、删除和清空。
// Rust: src/rust/src/routes/history.rs
// 存储在 pkg/database。

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (s *server) getHistory(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	limit := int64(50)
	if raw := values.Get("limit"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			limit = parsed
		}
	}
	offset := int64(0)
	if raw := values.Get("offset"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			offset = parsed
		}
	}
	searchType := values.Get("type")
	rows, err := s.st.DB.GetHistory(limit, offset, searchType)
	if err != nil || rows == nil {
		rows = []json.RawMessage{}
	}
	total, err := s.st.DB.HistoryCount(searchType)
	if err != nil {
		total = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":   200,
		"data":   rows,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *server) getHistoryDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(chi.URLParam(r, "history_id"))
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "历史记录不存在"})
		return
	}
	detail, found, err := s.st.DB.GetHistoryDetail(id)
	if err != nil || !found {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "历史记录不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": detail})
}

func (s *server) deleteHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(chi.URLParam(r, "history_id"))
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "删除失败"})
		return
	}
	deleted, err := s.st.DB.DeleteHistory(id)
	if err != nil || !deleted {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "删除失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "删除成功"})
}

func (s *server) clearHistory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SearchType string `json:"type"`
	}
	raw, err := io.ReadAll(r.Body)
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &body)
	}
	if err := s.st.DB.ClearHistory(body.SearchType); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "清空失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "清空成功"})
}
