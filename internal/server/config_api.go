package server

// 配置读取、保存、网卡列表和延迟重启。
// Rust: src/rust/src/routes/config_api.rs
// 路径：GET /config POST /config/save
// 配置模型在 pkg/config。重启动作在 pkg/task。

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/j0keri-sec/ICP_Query/pkg/auth"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/task"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
)

func configToMap(cfg config.AppConfig) map[string]any {
	tunnelURL := ""
	if cfg.Proxy.Tunnel.URL != nil {
		tunnelURL = *cfg.Proxy.Tunnel.URL
	}
	extraURL := ""
	if cfg.Proxy.ExtraAPI.URL != nil {
		extraURL = *cfg.Proxy.ExtraAPI.URL
	}
	users := make([]map[string]any, 0, len(cfg.Auth.Users))
	for _, user := range cfg.Auth.Users {
		users = append(users, map[string]any{
			"username": user.Username,
			"password": user.Password,
		})
	}
	return map[string]any{
		"system": map[string]any{
			"host":                cfg.System.Host,
			"port":                cfg.System.Port,
			"http_client_timeout": cfg.System.HTTPClientTimeout,
			"web_ui":              cfg.System.WebUI,
			"detail_concurrency":  cfg.System.DetailConcurrency,
		},
		"captcha": map[string]any{
			"enable":               cfg.Captcha.Enable,
			"save_failed_img":      cfg.Captcha.SaveFailedImg,
			"save_failed_img_path": cfg.Captcha.SaveFailedImgPath,
			"retry_times":          cfg.Captcha.RetryTimes,
		},
		"proxy": map[string]any{
			"local_ipv6_pool": map[string]any{
				"enable":            cfg.Proxy.LocalIPv6Pool.Enable,
				"pool_num":          cfg.Proxy.LocalIPv6Pool.PoolNum,
				"check_interval":    cfg.Proxy.LocalIPv6Pool.CheckInterval,
				"ipv6_network_card": cfg.Proxy.LocalIPv6Pool.IPv6NetworkCard,
			},
			"tunnel": map[string]any{"url": tunnelURL},
			"extra_api": map[string]any{
				"url":             extraURL,
				"extra_interval":  cfg.Proxy.ExtraAPI.ExtraInterval,
				"timeout":         cfg.Proxy.ExtraAPI.Timeout,
				"timeout_drop":    cfg.Proxy.ExtraAPI.TimeoutDrop,
				"check_proxy":     cfg.Proxy.ExtraAPI.CheckProxy,
				"proxy_timeout":   cfg.Proxy.ExtraAPI.ProxyTimeout,
				"check_proxy_num": cfg.Proxy.ExtraAPI.CheckProxyNum,
				"auto_maintenace": cfg.Proxy.ExtraAPI.AutoMaintenace,
				"pool_num":        cfg.Proxy.ExtraAPI.PoolNum,
			},
		},
		"risk_avoidance": map[string]any{
			"allow_type":      cfg.RiskAvoidance.AllowType,
			"prohibit_suffix": cfg.RiskAvoidance.ProhibitSuffix,
		},
		"log": map[string]any{
			"dir":            cfg.Log.Dir,
			"file_head":      cfg.Log.FileHead,
			"backup_count":   cfg.Log.BackupCount,
			"save_log":       cfg.Log.SaveLog,
			"output_console": cfg.Log.OutputConsole,
		},
		"history": map[string]any{
			"save_query_history": cfg.History.SaveQueryHistory,
		},
		"auth": map[string]any{
			"enable":        cfg.Auth.Enable,
			"secret":        cfg.Auth.Secret,
			"session_hours": cfg.Auth.SessionHours,
			"users":         users,
		},
		"mcp": map[string]any{
			"enable": cfg.MCP.Enable,
			"port":   cfg.MCP.Port,
		},
	}
}

func (s *server) getConfig(w http.ResponseWriter, _ *http.Request) {
	cfg := s.st.Config.Snapshot()
	data := configToMap(cfg)
	// Passwords never leave the process; only whether one is set.
	users := make([]map[string]any, 0, len(cfg.Auth.Users))
	for _, user := range cfg.Auth.Users {
		users = append(users, map[string]any{
			"username":     user.Username,
			"password":     "",
			"password_set": user.Password != "",
		})
	}
	authSection := data["auth"].(map[string]any)
	authSection["users"] = users
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": data})
}

type wireConfig struct {
	System        wireSystem        `json:"system"`
	Captcha       wireCaptcha       `json:"captcha"`
	Proxy         wireProxy         `json:"proxy"`
	RiskAvoidance wireRiskAvoidance `json:"risk_avoidance"`
	Log           wireLog           `json:"log"`
	History       wireHistory       `json:"history"`
	Auth          wireAuth          `json:"auth"`
	MCP           wireMCP           `json:"mcp"`
}

type wireSystem struct {
	Host              string `json:"host"`
	Port              uint16 `json:"port"`
	HTTPClientTimeout uint64 `json:"http_client_timeout"`
	WebUI             bool   `json:"web_ui"`
	DetailConcurrency int    `json:"detail_concurrency"`
}

type wireCaptcha struct {
	Enable            bool   `json:"enable"`
	SaveFailedImg     bool   `json:"save_failed_img"`
	SaveFailedImgPath string `json:"save_failed_img_path"`
	RetryTimes        uint32 `json:"retry_times"`
}

type wireProxy struct {
	LocalIPv6Pool wireLocalIPv6Pool `json:"local_ipv6_pool"`
	Tunnel        wireTunnel        `json:"tunnel"`
	ExtraAPI      wireExtraAPI      `json:"extra_api"`
}

type wireLocalIPv6Pool struct {
	Enable          bool   `json:"enable"`
	PoolNum         int    `json:"pool_num"`
	CheckInterval   uint64 `json:"check_interval"`
	IPv6NetworkCard string `json:"ipv6_network_card"`
}

type wireTunnel struct {
	URL *string `json:"url"`
}

type wireExtraAPI struct {
	URL            *string `json:"url"`
	ExtraInterval  uint64  `json:"extra_interval"`
	Timeout        uint64  `json:"timeout"`
	TimeoutDrop    uint64  `json:"timeout_drop"`
	CheckProxy     bool    `json:"check_proxy"`
	ProxyTimeout   float64 `json:"proxy_timeout"`
	CheckProxyNum  int     `json:"check_proxy_num"`
	AutoMaintenace bool    `json:"auto_maintenace"`
	PoolNum        int     `json:"pool_num"`
}

type wireRiskAvoidance struct {
	AllowType      []string `json:"allow_type"`
	ProhibitSuffix []string `json:"prohibit_suffix"`
}

type wireLog struct {
	Dir           string `json:"dir"`
	FileHead      string `json:"file_head"`
	BackupCount   uint32 `json:"backup_count"`
	SaveLog       bool   `json:"save_log"`
	OutputConsole bool   `json:"output_console"`
}

type wireHistory struct {
	SaveQueryHistory bool `json:"save_query_history"`
}

type wireAuth struct {
	Enable       bool       `json:"enable"`
	Secret       string     `json:"secret"`
	SessionHours uint64     `json:"session_hours"`
	Users        []wireUser `json:"users"`
}

type wireUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type wireMCP struct {
	Enable bool   `json:"enable"`
	Port   uint16 `json:"port"`
}

func mergeJSON(base map[string]any, overlay map[string]any) {
	for key, value := range overlay {
		overlayMap, overlayIsMap := value.(map[string]any)
		baseMap, baseIsMap := base[key].(map[string]any)
		if overlayIsMap && baseIsMap {
			mergeJSON(baseMap, overlayMap)
			continue
		}
		base[key] = value
	}
}

func overlayUsers(data map[string]any, old config.AppConfig) ([]config.AuthUser, bool) {
	authMap, ok := data["auth"].(map[string]any)
	if !ok {
		return nil, false
	}
	rawUsers, ok := authMap["users"].([]any)
	if !ok {
		return nil, false
	}
	oldPasswords := make(map[string]string, len(old.Auth.Users))
	for _, user := range old.Auth.Users {
		oldPasswords[user.Username] = user.Password
	}
	merged := make([]config.AuthUser, 0, len(rawUsers))
	for _, raw := range rawUsers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		username, _ := entry["username"].(string)
		username = strings.TrimSpace(username)
		if username == "" {
			continue
		}
		password, _ := entry["password"].(string)
		if password == "" {
			password = oldPasswords[username]
		}
		merged = append(merged, config.AuthUser{Username: username, Password: password})
	}
	return merged, true
}

func buildConfigFromJSON(data map[string]any, old config.AppConfig) (config.AppConfig, error) {
	base := configToMap(old)
	mergeJSON(base, data)
	encoded, err := json.Marshal(base)
	if err != nil {
		return config.AppConfig{}, err
	}
	var wire wireConfig
	if err := json.Unmarshal(encoded, &wire); err != nil {
		return config.AppConfig{}, err
	}
	cfg := config.AppConfig{
		System: config.SystemConfig{
			Host:              wire.System.Host,
			Port:              wire.System.Port,
			HTTPClientTimeout: wire.System.HTTPClientTimeout,
			WebUI:             wire.System.WebUI,
			DetailConcurrency: wire.System.DetailConcurrency,
		},
		Captcha: config.CaptchaConfig{
			Enable:            wire.Captcha.Enable,
			SaveFailedImg:     wire.Captcha.SaveFailedImg,
			SaveFailedImgPath: wire.Captcha.SaveFailedImgPath,
			RetryTimes:        wire.Captcha.RetryTimes,
		},
		Proxy: config.ProxyConfig{
			LocalIPv6Pool: config.LocalIpv6PoolConfig{
				Enable:          wire.Proxy.LocalIPv6Pool.Enable,
				PoolNum:         wire.Proxy.LocalIPv6Pool.PoolNum,
				CheckInterval:   wire.Proxy.LocalIPv6Pool.CheckInterval,
				IPv6NetworkCard: wire.Proxy.LocalIPv6Pool.IPv6NetworkCard,
			},
			Tunnel: config.TunnelConfig{URL: wire.Proxy.Tunnel.URL},
			ExtraAPI: config.ExtraAPIConfig{
				URL:            wire.Proxy.ExtraAPI.URL,
				ExtraInterval:  wire.Proxy.ExtraAPI.ExtraInterval,
				Timeout:        wire.Proxy.ExtraAPI.Timeout,
				TimeoutDrop:    wire.Proxy.ExtraAPI.TimeoutDrop,
				CheckProxy:     wire.Proxy.ExtraAPI.CheckProxy,
				ProxyTimeout:   wire.Proxy.ExtraAPI.ProxyTimeout,
				CheckProxyNum:  wire.Proxy.ExtraAPI.CheckProxyNum,
				AutoMaintenace: wire.Proxy.ExtraAPI.AutoMaintenace,
				PoolNum:        wire.Proxy.ExtraAPI.PoolNum,
			},
		},
		RiskAvoidance: config.RiskAvoidanceConfig{
			AllowType:      wire.RiskAvoidance.AllowType,
			ProhibitSuffix: wire.RiskAvoidance.ProhibitSuffix,
		},
		Log: config.LogConfig{
			Dir:           wire.Log.Dir,
			FileHead:      wire.Log.FileHead,
			BackupCount:   wire.Log.BackupCount,
			SaveLog:       wire.Log.SaveLog,
			OutputConsole: wire.Log.OutputConsole,
		},
		History: config.HistoryConfig{SaveQueryHistory: wire.History.SaveQueryHistory},
		Auth: config.AuthConfig{
			Enable:       wire.Auth.Enable,
			Secret:       wire.Auth.Secret,
			SessionHours: wire.Auth.SessionHours,
		},
		MCP: config.McpConfig{Enable: wire.MCP.Enable, Port: wire.MCP.Port},
	}
	for _, user := range wire.Auth.Users {
		cfg.Auth.Users = append(cfg.Auth.Users, config.AuthUser{
			Username: user.Username,
			Password: user.Password,
		})
	}
	if proxyMap, ok := data["proxy"].(map[string]any); ok {
		if tunnelMap, ok := proxyMap["tunnel"].(map[string]any); ok {
			if raw, ok := tunnelMap["url"].(string); ok {
				if raw == "" {
					cfg.Proxy.Tunnel.URL = nil
				} else {
					value := raw
					cfg.Proxy.Tunnel.URL = &value
				}
			}
		}
		if extraMap, ok := proxyMap["extra_api"].(map[string]any); ok {
			if raw, ok := extraMap["url"].(string); ok {
				if raw == "" {
					cfg.Proxy.ExtraAPI.URL = nil
				} else {
					value := raw
					cfg.Proxy.ExtraAPI.URL = &value
				}
			}
		}
	}
	if merged, present := overlayUsers(data, old); present {
		if len(merged) > 0 {
			cfg.Auth.Users = merged
		} else {
			cfg.Auth.Users = append([]config.AuthUser(nil), old.Auth.Users...)
		}
	}
	cfg.Normalize()
	return cfg, nil
}

func (s *server) saveConfig(w http.ResponseWriter, r *http.Request) {
	var data map[string]any
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&data); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":    500,
			"message": "保存配置失败: " + err.Error(),
		})
		return
	}
	old := s.st.Config.Snapshot()
	newCfg, err := buildConfigFromJSON(data, old)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":    500,
			"message": "保存配置失败: " + err.Error(),
		})
		return
	}
	newCfg.Normalize()
	auth.HashUsersInPlace(newCfg.Auth.Users)
	path := s.configPath()
	backup := backupPath(path)
	if _, err := os.Stat(path); err == nil {
		if content, err := os.ReadFile(path); err == nil {
			_ = os.WriteFile(backup, content, 0o644)
		}
	}
	if err := newCfg.Save(path); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":    500,
			"message": "保存配置失败: " + err.Error(),
		})
		return
	}
	s.st.Config.Replace(newCfg)
	if s.st.Logs != nil {
		s.st.Logs.Add("配置文件已更新，需要重启服务生效", "INFO")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    200,
		"message": "配置保存成功，重启服务后生效",
	})
}

func backupPath(path string) string {
	ext := filepath.Ext(path)
	if ext == "" {
		return path + ".yml.backup"
	}
	return strings.TrimSuffix(path, ext) + ".yml.backup"
}

func (s *server) networkInterfaces(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": utils.NetworkInterfaces(),
	})
}

func (s *server) restartService(w http.ResponseWriter, _ *http.Request) {
	if s.st.Logs != nil {
		s.st.Logs.Add("收到重启服务请求，将在3秒后重启...", "WARNING")
	}
	task.ScheduleRestart()
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    200,
		"message": "服务将在3秒后重启",
	})
}
