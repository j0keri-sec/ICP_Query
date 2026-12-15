package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/types"
)

func TestDefaultMatchesRust(t *testing.T) {
	cfg := config.Default()
	if cfg.System.Host != "0.0.0.0" {
		t.Fatalf("System.Host = %q, want %q", cfg.System.Host, "0.0.0.0")
	}
	if cfg.System.Port != 16181 {
		t.Fatalf("System.Port = %d, want 16181", cfg.System.Port)
	}
	if cfg.MCP.Port != 16182 {
		t.Fatalf("MCP.Port = %d, want 16182", cfg.MCP.Port)
	}
	if cfg.Auth.Secret != "change-me" {
		t.Fatalf("Auth.Secret = %q, want %q", cfg.Auth.Secret, "change-me")
	}
	if cfg.Auth.SessionHours != 72 {
		t.Fatalf("Auth.SessionHours = %d, want 72", cfg.Auth.SessionHours)
	}
	if cfg.Proxy.LocalIPv6Pool.PoolNum != 88 {
		t.Fatalf("LocalIPv6Pool.PoolNum = %d, want 88", cfg.Proxy.LocalIPv6Pool.PoolNum)
	}
	if cfg.Captcha.SaveFailedImgPath != "faile_captcha" {
		t.Fatalf("Captcha.SaveFailedImgPath = %q, want %q", cfg.Captcha.SaveFailedImgPath, "faile_captcha")
	}
	if !cfg.Proxy.ExtraAPI.AutoMaintenace {
		t.Fatal("Proxy.ExtraAPI.AutoMaintenace = false, want true")
	}
	if len(cfg.Auth.Users) != 1 || cfg.Auth.Users[0].Username != "admin" {
		t.Fatalf("Auth.Users = %+v, want single default user admin", cfg.Auth.Users)
	}
}

func TestNormalizeClearsBlankURL(t *testing.T) {
	cfg := config.Default()
	tunnel := "  "
	extra := "  "
	cfg.Proxy.Tunnel.URL = &tunnel
	cfg.Proxy.ExtraAPI.URL = &extra
	cfg.Normalize()
	if cfg.Proxy.Tunnel.URL != nil {
		t.Fatalf("Tunnel.URL = %q, want nil", *cfg.Proxy.Tunnel.URL)
	}
	if cfg.Proxy.ExtraAPI.URL != nil {
		t.Fatalf("ExtraAPI.URL = %q, want nil", *cfg.Proxy.ExtraAPI.URL)
	}
}

func TestLoadRepoConfig(t *testing.T) {
	cfg, err := config.Load(filepath.Join("..", "..", "config.yml"))
	if err != nil {
		t.Fatalf("Load repo config: %v", err)
	}
	if cfg.System.Port != 16181 {
		t.Fatalf("System.Port = %d, want 16181", cfg.System.Port)
	}
	if cfg.MCP.Port != 16182 {
		t.Fatalf("MCP.Port = %d, want 16182", cfg.MCP.Port)
	}
	found := false
	for _, allow := range cfg.RiskAvoidance.AllowType {
		if allow == "bkapp" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("RiskAvoidance.AllowType = %v, want bkapp", cfg.RiskAvoidance.AllowType)
	}
}

func TestPartialYAMLUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("system:\n  port: 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load partial config: %v", err)
	}
	if cfg.System.Port != 9 {
		t.Fatalf("System.Port = %d, want 9", cfg.System.Port)
	}
	if cfg.System.Host != "0.0.0.0" {
		t.Fatalf("System.Host = %q, want %q", cfg.System.Host, "0.0.0.0")
	}
	if !cfg.Captcha.Enable {
		t.Fatal("Captcha.Enable = false, want true")
	}
}

func TestRoundTripSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	cfg := config.Default()
	cfg.System.Port = 23456
	cfg.RiskAvoidance.AllowType = []string{"web", "bkapp"}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.System.Port != 23456 {
		t.Fatalf("System.Port = %d, want 23456", got.System.Port)
	}
	if len(got.RiskAvoidance.AllowType) != 2 || got.RiskAvoidance.AllowType[0] != "web" || got.RiskAvoidance.AllowType[1] != "bkapp" {
		t.Fatalf("RiskAvoidance.AllowType = %v, want [web bkapp]", got.RiskAvoidance.AllowType)
	}
}

func TestServiceType(t *testing.T) {
	cases := []struct {
		qtype types.QueryType
		want  int
		ok    bool
	}{
		{types.QueryWeb, 0, true},
		{types.QueryApp, 1, true},
		{types.QueryMapp, 2, true},
		{types.QueryKapp, 3, true},
		{types.QueryBapp, 1, true},
		{types.QueryType("nope"), 0, false},
	}
	for _, tc := range cases {
		got, ok := tc.qtype.ServiceType()
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s.ServiceType() = (%d, %v), want (%d, %v)", tc.qtype, got, ok, tc.want, tc.ok)
		}
	}
	if !types.QueryWeb.IsNormal() {
		t.Fatal("web.IsNormal() = false, want true")
	}
	if !types.QueryBweb.IsBlack() {
		t.Fatal("bweb.IsBlack() = false, want true")
	}
}
