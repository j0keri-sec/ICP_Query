// Package config loads config.yml.
//
// Rust source: src/rust/src/config.rs.
// Public types stay here so server, mcp, and the pools share one model,
// the way nuclei keeps shared options out of internal/runner.
package config

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// AppConfig is the root of config.yml.
// Nested sections match the Rust structs: system, captcha, proxy,
// risk_avoidance, log, history, auth, mcp.
type AppConfig struct {
	System        SystemConfig        `yaml:"system"`
	Captcha       CaptchaConfig       `yaml:"captcha"`
	Proxy         ProxyConfig         `yaml:"proxy"`
	RiskAvoidance RiskAvoidanceConfig `yaml:"risk_avoidance"`
	Log           LogConfig           `yaml:"log"`
	History       HistoryConfig       `yaml:"history"`
	Auth          AuthConfig          `yaml:"auth"`
	MCP           McpConfig           `yaml:"mcp"`
}

type SystemConfig struct {
	Host              string `yaml:"host"`
	Port              uint16 `yaml:"port"`
	HTTPClientTimeout uint64 `yaml:"http_client_timeout"`
	WebUI             bool   `yaml:"web_ui"`
	DetailConcurrency int    `yaml:"detail_concurrency"`
}

type CaptchaConfig struct {
	Enable            bool   `yaml:"enable"`
	SaveFailedImg     bool   `yaml:"save_failed_img"`
	SaveFailedImgPath string `yaml:"save_failed_img_path"`
	RetryTimes        uint32 `yaml:"retry_times"`
}

type ProxyConfig struct {
	LocalIPv6Pool LocalIpv6PoolConfig `yaml:"local_ipv6_pool"`
	Tunnel        TunnelConfig        `yaml:"tunnel"`
	ExtraAPI      ExtraAPIConfig      `yaml:"extra_api"`
}

type LocalIpv6PoolConfig struct {
	Enable          bool   `yaml:"enable"`
	PoolNum         int    `yaml:"pool_num"`
	CheckInterval   uint64 `yaml:"check_interval"`
	IPv6NetworkCard string `yaml:"ipv6_network_card"`
}

type TunnelConfig struct {
	URL *string `yaml:"url"`
}

type ExtraAPIConfig struct {
	URL            *string `yaml:"url"`
	ExtraInterval  uint64  `yaml:"extra_interval"`
	Timeout        uint64  `yaml:"timeout"`
	TimeoutDrop    uint64  `yaml:"timeout_drop"`
	CheckProxy     bool    `yaml:"check_proxy"`
	ProxyTimeout   float64 `yaml:"proxy_timeout"`
	CheckProxyNum  int     `yaml:"check_proxy_num"`
	AutoMaintenace bool    `yaml:"auto_maintenace"`
	PoolNum        int     `yaml:"pool_num"`
}

type RiskAvoidanceConfig struct {
	AllowType      []string `yaml:"allow_type"`
	ProhibitSuffix []string `yaml:"prohibit_suffix"`
}

type LogConfig struct {
	Dir           string `yaml:"dir"`
	FileHead      string `yaml:"file_head"`
	BackupCount   uint32 `yaml:"backup_count"`
	SaveLog       bool   `yaml:"save_log"`
	OutputConsole bool   `yaml:"output_console"`
}

type HistoryConfig struct {
	SaveQueryHistory bool `yaml:"save_query_history"`
}

type AuthConfig struct {
	Enable       bool       `yaml:"enable"`
	Secret       string     `yaml:"secret"`
	SessionHours uint64     `yaml:"session_hours"`
	Users        []AuthUser `yaml:"users"`
}

type AuthUser struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type McpConfig struct {
	Enable bool   `yaml:"enable"`
	Port   uint16 `yaml:"port"`
}

// Handle is a concurrency-safe holder for the active configuration.
type Handle struct {
	mu  sync.RWMutex
	cfg AppConfig
}

// NewHandle wraps cfg in a Handle.
func NewHandle(cfg AppConfig) *Handle {
	return &Handle{cfg: cloneConfig(cfg)}
}

// Snapshot returns a deep copy of the current configuration.
func (h *Handle) Snapshot() AppConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return cloneConfig(h.cfg)
}

// Replace atomically swaps the whole configuration.
func (h *Handle) Replace(cfg AppConfig) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cfg = cloneConfig(cfg)
}

func cloneConfig(c AppConfig) AppConfig {
	out := c
	out.Proxy.Tunnel.URL = cloneStringPtr(c.Proxy.Tunnel.URL)
	out.Proxy.ExtraAPI.URL = cloneStringPtr(c.Proxy.ExtraAPI.URL)
	out.RiskAvoidance.AllowType = append([]string(nil), c.RiskAvoidance.AllowType...)
	out.RiskAvoidance.ProhibitSuffix = append([]string(nil), c.RiskAvoidance.ProhibitSuffix...)
	out.Auth.Users = append([]AuthUser(nil), c.Auth.Users...)
	return out
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Default returns the configuration defaults from src/rust/src/config.rs.
func Default() AppConfig {
	return AppConfig{
		System: SystemConfig{
			Host:              "0.0.0.0",
			Port:              16181,
			HTTPClientTimeout: 30,
			WebUI:             true,
			DetailConcurrency: 5,
		},
		Captcha: CaptchaConfig{
			Enable:            true,
			SaveFailedImg:     false,
			SaveFailedImgPath: "faile_captcha",
			RetryTimes:        10,
		},
		Proxy: ProxyConfig{
			LocalIPv6Pool: LocalIpv6PoolConfig{
				Enable:          false,
				PoolNum:         88,
				CheckInterval:   1,
				IPv6NetworkCard: "eth0",
			},
			Tunnel: TunnelConfig{URL: nil},
			ExtraAPI: ExtraAPIConfig{
				URL:            nil,
				ExtraInterval:  3,
				Timeout:        100,
				TimeoutDrop:    8,
				CheckProxy:     true,
				ProxyTimeout:   0.5,
				CheckProxyNum:  20,
				AutoMaintenace: true,
				PoolNum:        100,
			},
		},
		RiskAvoidance: RiskAvoidanceConfig{
			AllowType: []string{
				"web", "app", "mapp", "kapp", "bweb", "bapp", "bmapp", "bkapp",
			},
			ProhibitSuffix: []string{},
		},
		Log: LogConfig{
			Dir:           "logs",
			FileHead:      "ymicp",
			BackupCount:   7,
			SaveLog:       false,
			OutputConsole: true,
		},
		History: HistoryConfig{
			SaveQueryHistory: false,
		},
		Auth: AuthConfig{
			Enable:       false,
			Secret:       "change-me",
			SessionHours: 72,
			Users: []AuthUser{
				{Username: "admin", Password: "admin123"},
			},
		},
		MCP: McpConfig{
			Enable: false,
			Port:   16182,
		},
	}
}

// Load reads path, applying Default for missing sections and fields.
func Load(path string) (AppConfig, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return AppConfig{}, fmt.Errorf("无法读取配置文件: %s: %w", path, err)
	}
	cfg := Default()
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return AppConfig{}, fmt.Errorf("解析 config.yml 失败: %w", err)
	}
	return cfg, nil
}

// Save writes cfg to path as YAML.
func (c AppConfig) Save(path string) error {
	content, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("写入配置文件失败: %s: %w", path, err)
	}
	return nil
}

// Normalize turns blank optional URLs into nil.
func (c *AppConfig) Normalize() {
	if c.Proxy.Tunnel.URL != nil && strings.TrimSpace(*c.Proxy.Tunnel.URL) == "" {
		c.Proxy.Tunnel.URL = nil
	}
	if c.Proxy.ExtraAPI.URL != nil && strings.TrimSpace(*c.Proxy.ExtraAPI.URL) == "" {
		c.Proxy.ExtraAPI.URL = nil
	}
}

// FindConfigPath checks the working directory, then project-root candidates.
func FindConfigPath() string {
	candidates := []string{"config.yml", "../../config.yml", "../config.yml"}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "config.yml"
}
