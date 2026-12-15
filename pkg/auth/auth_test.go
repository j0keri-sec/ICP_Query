package auth

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
)

func TestHashPrefix(t *testing.T) {
	h := HashPassword("admin123")
	if !strings.HasPrefix(h, HashPrefix) {
		t.Fatalf("HashPassword() = %q, want prefix %q", h, HashPrefix)
	}
	digest := strings.TrimPrefix(h, HashPrefix)
	if len(digest) != 64 {
		t.Fatalf("digest length = %d, want 64", len(digest))
	}
	if _, err := hex.DecodeString(digest); err != nil {
		t.Fatalf("digest is not hex: %v", err)
	}
}

func TestVerifyPlainAndHash(t *testing.T) {
	if !VerifyPassword("admin123", "admin123") {
		t.Fatal("plain password should verify")
	}
	if VerifyPassword("admin123", "wrong") {
		t.Fatal("wrong plain password should fail")
	}

	hashed := HashPassword("admin123")
	if !VerifyPassword(hashed, "admin123") {
		t.Fatal("hashed password should verify")
	}
	if VerifyPassword(hashed, "wrong") {
		t.Fatal("wrong password against hash should fail")
	}
	if VerifyPassword(hashed, "admin1234") {
		t.Fatal("different length password should fail")
	}
	if VerifyPassword("admin123", "admin1234") {
		t.Fatal("different length plain password should fail")
	}
}

func TestTokenRoundTrip(t *testing.T) {
	cfg := config.Default()
	cfg.Auth.Secret = "test-secret"
	cfg.Auth.SessionHours = 2
	cfg.Auth.Users = []config.AuthUser{{Username: "admin", Password: "admin123"}}

	now := time.Unix(1_700_000_000, 0).UTC()
	token := CreateToken(cfg, "admin", now)

	username, ok := VerifyToken(cfg, token, now)
	if !ok || username != "admin" {
		t.Fatalf("VerifyToken() = (%q, %v), want (admin, true)", username, ok)
	}

	expiry := time.Duration(cfg.Auth.SessionHours)*time.Hour + time.Second
	if _, ok := VerifyToken(cfg, token, now.Add(expiry)); ok {
		t.Fatal("token should expire after session hours")
	}

	tampered := token[:len(token)-1]
	if token[len(token)-1] == '0' {
		tampered += "1"
	} else {
		tampered += "0"
	}
	if _, ok := VerifyToken(cfg, tampered, now); ok {
		t.Fatal("tampered signature should fail")
	}

	removed := cfg
	removed.Auth.Users = []config.AuthUser{{Username: "other", Password: "x"}}
	if _, ok := VerifyToken(removed, token, now); ok {
		t.Fatal("token for removed user should fail")
	}

	zeroHours := cfg
	zeroHours.Auth.SessionHours = 0
	zeroToken := CreateToken(zeroHours, "admin", now)
	if _, ok := VerifyToken(zeroHours, zeroToken, now.Add(time.Hour-time.Second)); !ok {
		t.Fatal("session_hours 0 should still be valid for at least one hour")
	}
	if _, ok := VerifyToken(zeroHours, zeroToken, now.Add(time.Hour+time.Second)); ok {
		t.Fatal("session_hours 0 token should expire after one hour")
	}
}

func TestExtractToken(t *testing.T) {
	if got := ExtractToken("Bearer abc", ""); got != "abc" {
		t.Fatalf("ExtractToken Bearer = %q, want abc", got)
	}
	if got := ExtractToken("bearer abc", ""); got != "abc" {
		t.Fatalf("ExtractToken bearer = %q, want abc", got)
	}
	if got := ExtractToken("", "ymicp_session=abc; other=1"); got != "abc" {
		t.Fatalf("ExtractToken cookie = %q, want abc", got)
	}
	if got := ExtractToken("", ""); got != "" {
		t.Fatalf("ExtractToken empty = %q, want empty", got)
	}
}

func TestPublicPaths(t *testing.T) {
	tests := []struct {
		path   string
		method string
		want   bool
	}{
		{"/", "GET", true},
		{"/static/app.js", "GET", true},
		{"/api/auth/login", "POST", true},
		{"/api/auth/status", "GET", true},
		{"/", "POST", false},
		{"/query/web", "GET", false},
		{"/api/auth/me", "GET", false},
	}
	for _, tc := range tests {
		if got := IsPublicPath(tc.path, tc.method); got != tc.want {
			t.Errorf("IsPublicPath(%q, %q) = %v, want %v", tc.path, tc.method, got, tc.want)
		}
	}
}

func TestHashUsersInPlace(t *testing.T) {
	users := []config.AuthUser{
		{Username: "empty", Password: ""},
		{Username: "hashed", Password: HashPrefix + "deadbeef"},
		{Username: "plain", Password: "secret"},
	}
	original := append([]config.AuthUser(nil), users...)

	HashUsersInPlace(users)

	if users[0].Password != original[0].Password {
		t.Fatalf("empty password changed to %q", users[0].Password)
	}
	if users[1].Password != original[1].Password {
		t.Fatalf("hashed password changed to %q", users[1].Password)
	}
	if users[2].Password == original[2].Password {
		t.Fatal("plain password was not hashed")
	}
	if !VerifyPassword(users[2].Password, "secret") {
		t.Fatalf("plain password hash does not verify: %q", users[2].Password)
	}
}
