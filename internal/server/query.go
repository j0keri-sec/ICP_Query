package server

// 单次备案查询。
// Rust: src/rust/src/routes/query.rs
// 路径：GET/POST /query/{web|app|mapp|kapp|bweb|bapp|bmapp|bkapp}
// 代理选择顺序与 Rust 一致：指定代理、本机 IPv6 池、隧道、提取 API。

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
	"github.com/go-chi/chi/v5"
)

type queryInput struct {
	search   string
	pageNum  any
	pageSize any
	proxy    *string
}

func (s *server) queryGet(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	input := queryInput{
		search: values.Get("search"),
	}
	if raw, ok := values["pageNum"]; ok && len(raw) > 0 {
		input.pageNum = numberOrString(raw[0])
	}
	if raw, ok := values["pageSize"]; ok && len(raw) > 0 {
		input.pageSize = numberOrString(raw[0])
	}
	if raw, ok := values["proxy"]; ok && len(raw) > 0 {
		proxy := raw[0]
		input.proxy = &proxy
	}
	s.answerQuery(w, r, chi.URLParam(r, "path"), input)
}

func (s *server) queryPost(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Search   *string `json:"search"`
		PageNum  any     `json:"pageNum"`
		PageSize any     `json:"pageSize"`
		Proxy    *string `json:"proxy"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	_ = decoder.Decode(&body)
	input := queryInput{
		pageNum:  body.PageNum,
		pageSize: body.PageSize,
		proxy:    body.Proxy,
	}
	if body.Search != nil {
		input.search = *body.Search
	}
	s.answerQuery(w, r, chi.URLParam(r, "path"), input)
}

func numberOrString(raw string) any {
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return n
	}
	return raw
}

func (s *server) answerQuery(w http.ResponseWriter, r *http.Request, qtype string, input queryInput) {
	writeRaw(w, s.doQuery(r.Context(), qtype, input))
}

func (s *server) doQuery(ctx context.Context, qtype string, input queryInput) []byte {
	cfg := s.st.Config.Snapshot()
	if !isNormalType(qtype) && !isBlackType(qtype) {
		return mustJSON(map[string]any{"code": 102, "msg": "不是支持的查询类型"})
	}
	if !containsType(cfg.RiskAvoidance.AllowType, qtype) {
		return mustJSON(map[string]any{"code": 102, "msg": "不是支持的查询类型"})
	}
	if hasProhibitedSuffix(input.search, cfg.RiskAvoidance.ProhibitSuffix) {
		return mustJSON(map[string]any{"code": 405, "message": "不允许的查询内容"})
	}
	if input.search == "" {
		return mustJSON(map[string]any{"code": 101, "msg": "参数错误,请指定search参数"})
	}

	retry := cfg.Captcha.RetryTimes
	if retry < 1 {
		retry = 1
	}
	last := json.RawMessage(`{"code":500,"message":"查询失败"}`)
	for i := uint32(0); i < retry; i++ {
		proxy, proxyErr := s.resolveProxy(ctx, input.proxy)
		if proxyErr != nil {
			return mustJSON(proxyErr)
		}
		data := s.st.Querier.Query(ctx, qtype, input.search, input.pageNum, input.pageSize, proxy)
		if !json.Valid(data) {
			data = json.RawMessage(`{"code":500,"message":"查询失败"}`)
		}
		var result map[string]any
		_ = json.Unmarshal(data, &result)
		if asInt64(result["code"]) == 200 {
			if cfg.History.SaveQueryHistory {
				s.saveHistory(qtype, input.search, data, result)
			}
			return data
		}
		if message, ok := result["message"].(string); ok && message == "当前访问已被创宇盾拦截" {
			return data
		}
		last = data
	}
	return last
}

func (s *server) saveHistory(qtype, search string, data json.RawMessage, result map[string]any) {
	var count int
	if isNormalType(qtype) {
		if params, ok := result["params"].(map[string]any); ok {
			if list, ok := params["list"].([]any); ok {
				count = len(list)
			}
		}
	} else if params, ok := result["params"].([]any); ok {
		count = len(params)
	}
	_, _ = s.st.DB.AddHistory(qtype, search, int64(count), data)
}

// resolveProxy follows query.rs: specified proxy, local IPv6 pool, tunnel URL,
// then the extra API pool. An empty string tells the querier to use the local
// IPv6 pool, exactly like the Rust Some(String::new()).
func (s *server) resolveProxy(ctx context.Context, specified *string) (string, map[string]any) {
	if specified != nil {
		return "http://" + *specified, nil
	}
	cfg := s.st.Config.Snapshot()
	if cfg.Proxy.LocalIPv6Pool.Enable {
		return "", nil
	}
	if cfg.Proxy.Tunnel.URL != nil {
		tunnel := *cfg.Proxy.Tunnel.URL
		if utils.IsValidURL(tunnel) {
			return tunnel, nil
		}
		return "", map[string]any{"code": 500, "message": "当前启用隧道代理，但代理地址无效"}
	}
	if cfg.Proxy.ExtraAPI.URL != nil {
		apiURL := *cfg.Proxy.ExtraAPI.URL
		if !utils.IsValidURL(apiURL) {
			return "", map[string]any{"code": 500, "message": "当前启用API提取代理，但API地址无效"}
		}
		if cfg.Proxy.ExtraAPI.AutoMaintenace {
			if s.st.ProxyPool != nil {
				proxy, err := s.st.ProxyPool.GetProxy(ctx)
				if err != nil {
					return "", map[string]any{"code": 500, "message": err.Error()}
				}
				return proxy, nil
			}
		} else {
			proxy, err := extractProxy(ctx, apiURL, cfg)
			if err != nil {
				return "", map[string]any{"code": 500, "message": err.Error()}
			}
			return proxy, nil
		}
	}
	return "", nil
}

// resolveProxyForBatch is the infallible variant used by batch tasks.
func (s *server) resolveProxyForBatch(ctx context.Context) string {
	cfg := s.st.Config.Snapshot()
	if cfg.Proxy.LocalIPv6Pool.Enable {
		return ""
	}
	if cfg.Proxy.Tunnel.URL != nil {
		tunnel := *cfg.Proxy.Tunnel.URL
		if utils.IsValidURL(tunnel) {
			return tunnel
		}
	}
	if cfg.Proxy.ExtraAPI.URL != nil {
		apiURL := *cfg.Proxy.ExtraAPI.URL
		if utils.IsValidURL(apiURL) {
			if cfg.Proxy.ExtraAPI.AutoMaintenace {
				if s.st.ProxyPool != nil {
					if proxy, err := s.st.ProxyPool.GetProxy(ctx); err == nil {
						return proxy
					}
				}
			} else if proxy, err := extractProxy(ctx, apiURL, cfg); err == nil {
				return proxy
			}
		}
	}
	return ""
}

func extractProxy(ctx context.Context, apiURL string, cfg config.AppConfig) (string, error) {
	timeout := cfg.System.HTTPClientTimeout
	if timeout < 1 {
		timeout = 1
	}
	client := &http.Client{
		Timeout: time.Duration(timeout) * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if fields := strings.Fields(string(body)); len(fields) > 0 {
		return "http://" + strings.TrimSpace(fields[0]), nil
	}
	return "", nil
}

func mustJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(`{"code":500,"message":"查询失败"}`)
	}
	return raw
}

func asInt64(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}
