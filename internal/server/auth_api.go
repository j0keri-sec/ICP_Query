package server

// 登录、注销、当前用户、认证状态。
// Rust: src/rust/src/routes/auth_api.rs
// 路径：/api/auth/status /api/auth/login /api/auth/logout /api/auth/me

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/auth"
)

func (s *server) authStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Config.Snapshot()
	if !cfg.Auth.Enable {
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 200,
			"data": map[string]any{"enable": false, "authenticated": true, "username": nil},
		})
		return
	}
	username, ok := s.currentUser(r)
	var user any
	if ok {
		user = username
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{"enable": true, "authenticated": ok, "username": user},
	})
}

func (s *server) currentUser(r *http.Request) (string, bool) {
	cfg := s.st.Config.Snapshot()
	token := auth.ExtractToken(r.Header.Get("Authorization"), r.Header.Get("Cookie"))
	if token == "" {
		return "", false
	}
	return auth.VerifyToken(cfg, token, time.Now())
}

func (s *server) authLogin(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Config.Snapshot()
	if !cfg.Auth.Enable {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":    200,
			"message": "认证未启用",
			"data":    map[string]any{"enable": false},
		})
		return
	}
	var body struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	decoder := json.NewDecoder(r.Body)
	_ = decoder.Decode(&body)
	var username, password string
	if body.Username != nil {
		username = strings.TrimSpace(*body.Username)
	}
	if body.Password != nil {
		password = *body.Password
	}
	if username == "" || password == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "message": "请输入用户名和密码"})
		return
	}
	if !auth.Authenticate(cfg, username, password) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 401, "message": "用户名或密码错误"})
		return
	}
	token := auth.CreateToken(cfg, username, time.Now())
	maxAge := uint64(3600)
	if cfg.Auth.SessionHours > (^uint64(0))/3600 {
		maxAge = ^uint64(0)
	} else {
		maxAge = cfg.Auth.SessionHours * 3600
		if maxAge < 3600 {
			maxAge = 3600
		}
	}
	cookie := auth.CookieName + "=" + token + "; Path=/; Max-Age=" +
		strconv.FormatUint(maxAge, 10) + "; HttpOnly; SameSite=Lax"
	w.Header().Add("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    200,
		"message": "登录成功",
		"data":    map[string]any{"username": username, "token": token},
	})
}

func (s *server) authLogout(w http.ResponseWriter, _ *http.Request) {
	cookie := auth.CookieName + "=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax"
	w.Header().Add("Set-Cookie", cookie)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "已退出"})
}

func (s *server) authMe(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Config.Snapshot()
	if !cfg.Auth.Enable {
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 200,
			"data": map[string]any{"enable": false, "username": nil},
		})
		return
	}
	username, ok := s.currentUser(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 401, "message": "未登录"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{"enable": true, "username": username},
	})
}
