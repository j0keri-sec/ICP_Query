// Package auth hashes passwords and signs session tokens.
//
// Rust source: src/rust/src/auth.rs, except the HTTP middleware.
// The middleware stays in internal/server and calls this package.
// Password check stays constant-time, as in the Rust verify_password path.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
)

const (
	CookieName = "ymicp_session"
	HashPrefix = "sha256$"
)

func HashPassword(plain string) string {
	digest := sha256.Sum256([]byte(plain))
	return HashPrefix + hex.EncodeToString(digest[:])
}

func VerifyPassword(stored, plain string) bool {
	if strings.HasPrefix(stored, HashPrefix) {
		return constantEqual(stored, HashPassword(plain))
	}
	return constantEqual(stored, plain)
}

func constantEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func Authenticate(cfg config.AppConfig, username, password string) bool {
	for _, user := range cfg.Auth.Users {
		if user.Username == username && VerifyPassword(user.Password, password) {
			return true
		}
	}
	return false
}

type tokenPayload struct {
	User string `json:"u"`
	Exp  uint64 `json:"e"`
}

const maxUint64 = ^uint64(0)

func CreateToken(cfg config.AppConfig, username string, now time.Time) string {
	payload := tokenPayload{
		User: username,
		Exp:  expirySeconds(cfg.Auth.SessionHours, now),
	}
	raw, _ := json.Marshal(payload)
	body := base64.RawURLEncoding.EncodeToString(raw)
	sig := sign([]byte(cfg.Auth.Secret), []byte(body))
	return body + "." + sig
}

func expirySeconds(sessionHours uint64, now time.Time) uint64 {
	hours := sessionHours
	if hours < 1 {
		hours = 1
	}
	var nowUnix uint64
	if secs := now.Unix(); secs > 0 {
		nowUnix = uint64(secs)
	}
	if hours > (maxUint64-nowUnix)/3600 {
		return maxUint64
	}
	return nowUnix + hours*3600
}

func VerifyToken(cfg config.AppConfig, token string, now time.Time) (username string, ok bool) {
	dot := strings.LastIndexByte(token, '.')
	if dot < 0 {
		return "", false
	}
	body, sig := token[:dot], token[dot+1:]
	expected := sign([]byte(cfg.Auth.Secret), []byte(body))
	if !constantEqual(expected, sig) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", false
	}
	var payload struct {
		User *string `json:"u"`
		Exp  *uint64 `json:"e"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", false
	}
	if payload.User == nil || payload.Exp == nil {
		return "", false
	}
	nowUnix := now.Unix()
	if nowUnix >= 0 && *payload.Exp < uint64(nowUnix) {
		return "", false
	}
	for _, user := range cfg.Auth.Users {
		if user.Username == *payload.User {
			return *payload.User, true
		}
	}
	return "", false
}

func sign(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func ExtractToken(authorization, cookieHeader string) string {
	if strings.HasPrefix(authorization, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	}
	if strings.HasPrefix(authorization, "bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authorization, "bearer "))
	}
	for _, part := range strings.Split(cookieHeader, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, CookieName+"=") {
			return strings.TrimPrefix(part, CookieName+"=")
		}
	}
	return ""
}

func IsPublicPath(path, method string) bool {
	if strings.HasPrefix(path, "/static/") {
		return true
	}
	if path == "/api/auth/login" || path == "/api/auth/status" {
		return true
	}
	if (path == "/" || path == "") && strings.EqualFold(method, "GET") {
		return true
	}
	return false
}

func HashUsersInPlace(users []config.AuthUser) {
	for i := range users {
		if users[i].Password != "" && !strings.HasPrefix(users[i].Password, HashPrefix) {
			users[i].Password = HashPassword(users[i].Password)
		}
	}
}
