// Package beian is the MIIT ICP client.
//
// Rust source: src/rust/src/beian.rs (struct Beian).
// It owns the auth token, the captcha round-trip, query by type, and the
// 5-minute blocklist used after a Chuanyu shield challenge.
// Outbound calls go through pkg/httpclient. Slider matching goes through pkg/captcha.
package beian

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/captcha"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/httpclient"
	"github.com/j0keri-sec/ICP_Query/pkg/ipv6pool"
	"github.com/j0keri-sec/ICP_Query/pkg/types"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
)

const FALLBACK_SIGN = "eyJ0eXBlIjozLCJleHREYXRhIjp7InZhZnljb2RlX2ltYWdlX2tleSI6IjUyZWI1ZTcyODViNzRmNWJhM2YwYzBkNTg0YTg3NmVmIn0sImUiOjE3NTY5NzAyNDg4MjN9.Ngpkwn4T7sQoQF9pCk_sQQpH61wQUEKnK2sQ8hDIq-Q"

const UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/101.0.4951.41 Safari/537.36 Edg/101.0.1210.32"

const AUTH_URL = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/auth"
const GET_CHECK_IMAGE = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/image/getCheckImagePoint"
const CHECK_IMAGE = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/image/checkImage"
const QUERY_BY_CONDITION = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/icpAbbreviateInfo/queryByCondition"
const BLACK_QUERY = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/blackListDomain/queryByCondition"
const BLACK_APP_QUERY = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/blackListDomain/queryByCondition_appAndMini"
const DETAIL_URL = "https://hlwicpfwc.miit.gov.cn/icpproject_query/api/icpAbbreviateInfo/queryDetailByAppAndMiniId"

const shieldBlockedText = "当前访问疑似黑客攻击"
const shieldBlockedError = "当前访问已被创宇盾拦截"
const blockedIPDuration = 5 * time.Minute

// postText is replaceable in tests so they never contact hlwicpfwc.miit.gov.cn.
var postText = httpclient.PostText

// getLocalIPv6Addresses is a variable for the same reason the pool exposes
// replaceable system helpers.
var getLocalIPv6Addresses = utils.LocalIPv6Addresses

// Client queries MIIT ICP records for web, app, mini-program, quick-app,
// and the matching blacklist types.
type Client struct {
	cfg *config.Handle

	tokenMu       sync.Mutex
	token         string
	tokenExpireMs int64

	blockedMu  sync.Mutex
	blockedIPs map[string]time.Time

	poolMu   sync.Mutex
	ipv6Pool *ipv6pool.Pool

	localIPv6Mu        sync.Mutex
	localIPv6Addresses []string

	ipv6IndexMu sync.Mutex
	ipv6Index   int

	lastUsedMu   sync.Mutex
	lastUsedIPv6 string
}

var _ Querier = (*Client)(nil)

// New creates a MIIT client backed by cfg.
func New(cfg *config.Handle) *Client {
	if cfg == nil {
		cfg = config.NewHandle(config.Default())
	}
	var addrs []string
	if cfg.Snapshot().Proxy.LocalIPv6Pool.Enable {
		addrs = getLocalIPv6Addresses()
	}
	return &Client{
		cfg:                cfg,
		blockedIPs:         make(map[string]time.Time),
		localIPv6Addresses: addrs,
	}
}

// SetIPv6Pool installs the IPv6 address pool used for outbound requests.
func (c *Client) SetIPv6Pool(pool *ipv6pool.Pool) {
	if c == nil {
		return
	}
	if pool != nil {
		addrs := pool.AllAddresses()
		c.localIPv6Mu.Lock()
		c.localIPv6Addresses = addrs
		c.localIPv6Mu.Unlock()
	}
	c.poolMu.Lock()
	c.ipv6Pool = pool
	c.poolMu.Unlock()
}

func (c *Client) snapshot() config.AppConfig {
	if c == nil || c.cfg == nil {
		return config.Default()
	}
	return c.cfg.Snapshot()
}

func nowMs() int64 {
	return time.Now().UnixMilli()
}

func (c *Client) purgeBlocked() {
	now := time.Now()
	c.blockedMu.Lock()
	for ip, until := range c.blockedIPs {
		if !until.After(now) {
			delete(c.blockedIPs, ip)
		}
	}
	c.blockedMu.Unlock()
}

func (c *Client) isIPBlocked(ip string) bool {
	now := time.Now()
	c.blockedMu.Lock()
	defer c.blockedMu.Unlock()
	until, ok := c.blockedIPs[ip]
	if !ok {
		return false
	}
	if !until.After(now) {
		delete(c.blockedIPs, ip)
		return false
	}
	return true
}

func (c *Client) addBlockedIP(ip string) {
	if ip == "" {
		return
	}
	c.blockedMu.Lock()
	c.blockedIPs[ip] = time.Now().Add(blockedIPDuration)
	c.blockedMu.Unlock()
}

func (c *Client) blockedSnapshot() map[string]time.Time {
	now := time.Now()
	c.blockedMu.Lock()
	defer c.blockedMu.Unlock()
	out := make(map[string]time.Time, len(c.blockedIPs))
	for ip, until := range c.blockedIPs {
		if until.After(now) {
			out[ip] = until
		}
	}
	return out
}

func (c *Client) ipv6Enabled() bool {
	return c.snapshot().Proxy.LocalIPv6Pool.Enable
}

func (c *Client) resolveTransport(proxy string) (string, string) {
	if proxy != "" {
		return proxy, ""
	}
	if c.ipv6Enabled() {
		return "", c.getNextIPv6()
	}
	return "", ""
}

func (c *Client) getNextIPv6() string {
	c.purgeBlocked()

	c.poolMu.Lock()
	pool := c.ipv6Pool
	c.poolMu.Unlock()
	if pool != nil {
		addrs := pool.AllAddresses()
		c.localIPv6Mu.Lock()
		c.localIPv6Addresses = addrs
		c.localIPv6Mu.Unlock()

		blocked := c.blockedSnapshot()
		if addr, ok := pool.NextUnblocked(context.Background(), blocked); ok {
			c.setLastUsedIPv6(addr)
			return addr
		}
		return ""
	}

	c.localIPv6Mu.Lock()
	addrs := append([]string(nil), c.localIPv6Addresses...)
	c.localIPv6Mu.Unlock()
	if len(addrs) == 0 {
		return ""
	}

	c.ipv6IndexMu.Lock()
	defer c.ipv6IndexMu.Unlock()
	maxAttempts := len(addrs) * 2
	for i := 0; i < maxAttempts; i++ {
		current := addrs[c.ipv6Index%len(addrs)]
		c.ipv6Index = (c.ipv6Index + 1) % len(addrs)
		if !c.isIPBlocked(current) {
			c.setLastUsedIPv6(current)
			return current
		}
	}
	return ""
}

func (c *Client) setLastUsedIPv6(ip string) {
	c.lastUsedMu.Lock()
	c.lastUsedIPv6 = ip
	c.lastUsedMu.Unlock()
}

func (c *Client) getLastUsedIPv6() string {
	c.lastUsedMu.Lock()
	defer c.lastUsedMu.Unlock()
	return c.lastUsedIPv6
}

func (c *Client) post(ctx context.Context, url string, headers map[string]string, body []byte, contentType, proxy string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	proxyURL, localIP := c.resolveTransport(proxy)

	timeoutSec := c.snapshot().System.HTTPClientTimeout
	if timeoutSec < 1 {
		timeoutSec = 1
	}
	text, err := postText(ctx, httpclient.Request{
		URL:         url,
		Headers:     headers,
		Body:        body,
		ContentType: contentType,
		Proxy:       proxyURL,
		LocalIPv6:   localIP,
		Timeout:     time.Duration(timeoutSec) * time.Second,
	})
	if err != nil {
		return "", err
	}
	if strings.Contains(text, shieldBlockedText) {
		ip := localIP
		if ip == "" {
			ip = c.getLastUsedIPv6()
		}
		if ip != "" {
			c.addBlockedIP(ip)
		}
		return "", errors.New(shieldBlockedError)
	}
	return text, nil
}

func baseHeaders() map[string]string {
	return map[string]string{
		"User-Agent": UA,
		"Origin":     "https://beian.miit.gov.cn",
		"Referer":    "https://beian.miit.gov.cn/",
		"Cookie":     "__jsluid_s=" + newUUIDv4Hex(),
		"Accept":     "application/json, text/plain, */*",
	}
}

func cloneHeaders(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+3)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *Client) getToken(ctx context.Context, proxy string) (string, map[string]string, error) {
	headers := baseHeaders()
	c.tokenMu.Lock()
	cachedToken := c.token
	expireMs := c.tokenExpireMs
	c.tokenMu.Unlock()
	if expireMs > nowMs() && cachedToken != "" {
		return cachedToken, headers, nil
	}

	timeStamp := nowMs()
	authSecret := "testtest" + strconv.FormatInt(timeStamp, 10)
	sum := md5.Sum([]byte(authSecret))
	authKey := hex.EncodeToString(sum[:])
	body := fmt.Sprintf("authKey=%s&timeStamp=%d", authKey, timeStamp)

	text, err := c.post(ctx, AUTH_URL, headers, []byte(body), "application/x-www-form-urlencoded", proxy)
	if err != nil {
		return "", nil, err
	}

	var t map[string]any
	if err := decodeJSON(text, &t); err != nil {
		return "", nil, err
	}
	params, _ := t["params"].(map[string]any)
	token, ok := params["bussiness"].(string)
	if !ok {
		return "", nil, errors.New("token 响应缺少 bussiness")
	}
	expireAdd := asUint64(params["expire"])

	c.tokenMu.Lock()
	c.token = token
	c.tokenExpireMs = nowMs() + int64(expireAdd)
	c.tokenMu.Unlock()

	return token, headers, nil
}

func getClientUID() string {
	const hexChars = "0123456789abcdef"
	uniqueID := randomHexChars(36)
	uniqueID[14] = '4'
	idx19 := int(uniqueID[19])
	if idx19 >= 'a' {
		idx19 = idx19 - 'a' + 10
	} else {
		idx19 = idx19 - '0'
	}
	uniqueID[19] = hexChars[(3&idx19)|8]
	uniqueID[8] = '-'
	uniqueID[13] = '-'
	uniqueID[18] = '-'
	uniqueID[23] = '-'
	payload, _ := json.Marshal(struct {
		ClientUID string `json:"clientUid"`
	}{ClientUID: "point-" + string(uniqueID)})
	return string(payload)
}

func randomHexChars(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		state := uint64(time.Now().UnixNano())
		for i := range buf {
			state = state*6364136223846793005 + 1442695040888963407
			buf[i] = byte(state >> 33)
		}
	}
	const hexChars = "0123456789abcdef"
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = hexChars[int(b&0x0f)]
	}
	return out
}

func newUUIDv4Hex() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		state := uint64(time.Now().UnixNano())
		for i := range b {
			state = state*6364136223846793005 + 1442695040888963407
			b[i] = byte(state >> 33)
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b)
}

func newUUIDv4String() string {
	h := newUUIDv4Hex()
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func (c *Client) checkImg(ctx context.Context, proxy string) (string, string, string, map[string]string, error) {
	token, baseHeader, err := c.getToken(ctx, proxy)
	if err != nil {
		return "", "", "", nil, err
	}
	data := getClientUID()
	baseHeader["token"] = token

	text, err := c.post(ctx, GET_CHECK_IMAGE, baseHeader, []byte(data), "application/json", proxy)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("请求验证码时失败：%w", err)
	}

	var res map[string]any
	if err := decodeJSON(text, &res); err != nil {
		return "", "", "", nil, fmt.Errorf("请求验证码时失败：%w", err)
	}
	params, _ := res["params"].(map[string]any)
	pUUID, ok := params["uuid"].(string)
	if !ok {
		return "", "", "", nil, errors.New("验证码响应缺少 uuid")
	}
	bigImage, ok := params["bigImage"].(string)
	if !ok {
		return "", "", "", nil, errors.New("验证码响应缺少 bigImage")
	}
	smallImage, ok := params["smallImage"].(string)
	if !ok {
		return "", "", "", nil, errors.New("验证码响应缺少 smallImage")
	}

	offsetX, err := captcha.MatchSliderOffset(smallImage, bigImage)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("滑块匹配失败：%w", err)
	}

	var checkData []byte
	checkData, err = json.Marshal(struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}{Key: pUUID, Value: strconv.Itoa(offsetX)})
	if err != nil {
		return "", "", "", nil, err
	}

	text, err = c.post(ctx, CHECK_IMAGE, baseHeader, checkData, "application/json", proxy)
	if err != nil {
		return "", "", "", nil, err
	}
	var checkResp map[string]any
	if err := decodeJSON(text, &checkResp); err != nil {
		return "", "", "", nil, err
	}
	if !asBool(checkResp["success"]) {
		if cfg := c.snapshot(); cfg.Captcha.SaveFailedImg {
			saveFailedCaptchaImages(cfg.Captcha.SaveFailedImgPath, smallImage, bigImage)
		}
		return "", "", "", nil, errors.New("验证码识别失败")
	}

	sign := extractSign(checkResp["params"])
	return pUUID, token, sign, baseHeader, nil
}

func saveFailedCaptchaImages(savePath, smallImage, bigImage string) {
	if savePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Join(savePath, "ibig"), 0o755)
	_ = os.MkdirAll(filepath.Join(savePath, "isma"), 0o755)
	filename := newUUIDv4String() + ".jpg"
	if bytes, err := base64.StdEncoding.DecodeString(smallImage); err == nil {
		_ = os.WriteFile(filepath.Join(savePath, "isma", filename), bytes, 0o644)
	}
	if bytes, err := base64.StdEncoding.DecodeString(bigImage); err == nil {
		_ = os.WriteFile(filepath.Join(savePath, "ibig", filename), bytes, 0o644)
	}
}

func extractSign(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return strings.Trim(string(raw), "\"")
}

func serviceTypeForSP(sp int) int {
	switch sp {
	case 1:
		return 6
	case 2:
		return 7
	case 3:
		return 8
	default:
		return 1
	}
}

func (c *Client) getAppDetail(ctx context.Context, dataID any, serviceType int, pUUID, token, sign string, baseHeader map[string]string, proxy string, captchaEnable bool) (map[string]any, error) {
	payload, err := json.Marshal(map[string]any{
		"dataId":      dataID,
		"serviceType": serviceType,
	})
	if err != nil {
		return nil, err
	}

	detailHeader := cloneHeaders(baseHeader)
	detailHeader["uuid"] = pUUID
	detailHeader["token"] = token
	detailHeader["sign"] = sign
	if !captchaEnable {
		delete(detailHeader, "uuid")
	}

	text, err := c.post(ctx, DETAIL_URL, detailHeader, payload, "application/json", proxy)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := decodeJSON(text, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) getbeian(ctx context.Context, name string, sp int, pageNum, pageSize any, proxy string) (map[string]any, error) {
	serviceType := serviceTypeForSP(sp)
	pageNumValue := pageNum
	if pageNumValue == nil {
		pageNumValue = ""
	}
	pageSizeValue := pageSize
	if pageSizeValue == nil {
		pageSizeValue = ""
	}
	info := map[string]any{
		"pageNum":     pageNumValue,
		"pageSize":    pageSizeValue,
		"unitName":    name,
		"serviceType": serviceType,
	}
	payload, err := json.Marshal(info)
	if err != nil {
		return nil, err
	}

	captchaEnable := c.snapshot().Captcha.Enable
	var pUUID, token, sign string
	var baseHeader map[string]string
	if captchaEnable {
		pUUID, token, sign, baseHeader, err = c.checkImg(ctx, proxy)
		if err != nil {
			return nil, err
		}
	} else {
		token, baseHeader, err = c.getToken(ctx, proxy)
		if err != nil {
			return nil, err
		}
		baseHeader["sign"] = FALLBACK_SIGN
		baseHeader["token"] = token
		pUUID = ""
		sign = FALLBACK_SIGN
	}

	headers := cloneHeaders(baseHeader)
	headers["token"] = token
	headers["sign"] = sign
	if captchaEnable {
		headers["uuid"] = pUUID
	}

	url := QUERY_BY_CONDITION
	if !captchaEnable {
		url = QUERY_BY_CONDITION + "/"
	}

	text, err := c.post(ctx, url, headers, payload, "application/json", proxy)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := decodeJSON(text, &result); err != nil {
		return nil, err
	}

	if (sp == 1 || sp == 2 || sp == 3) && asBool(result["success"]) {
		params, _ := result["params"].(map[string]any)
		if params != nil {
			if items, ok := params["list"].([]any); ok && len(items) > 0 {
				cfg := c.snapshot()
				maxConcurrency := cfg.System.DetailConcurrency
				if maxConcurrency > len(items) {
					maxConcurrency = len(items)
				}
				if maxConcurrency > 20 {
					maxConcurrency = 20
				}
				if maxConcurrency < 1 {
					maxConcurrency = 1
				}
				detailServiceType := 6
				switch sp {
				case 1:
					detailServiceType = 6
				case 2:
					detailServiceType = 7
				default:
					detailServiceType = 8
				}
				signUse := FALLBACK_SIGN
				if captchaEnable {
					signUse = sign
				}

				detailed := make([]any, 0, len(items))
				for start := 0; start < len(items); start += maxConcurrency {
					end := start + maxConcurrency
					if end > len(items) {
						end = len(items)
					}
					chunk := items[start:end]
					chunkOut := make([]any, len(chunk))
					var wg sync.WaitGroup
					for i, item := range chunk {
						var dataID any
						if itemMap, ok := item.(map[string]any); ok {
							dataID = itemMap["dataId"]
						}
						if dataID == nil {
							chunkOut[i] = item
							continue
						}
						if s, ok := dataID.(string); ok && s == "" {
							chunkOut[i] = item
							continue
						}
						wg.Add(1)
						go func(index int, original, id any) {
							defer wg.Done()
							detail, detailErr := c.getAppDetail(ctx, id, detailServiceType, pUUID, token, signUse, baseHeader, proxy, captchaEnable)
							if detailErr != nil {
								chunkOut[index] = original
								return
							}
							if asBool(detail["success"]) {
								chunkOut[index] = detail["params"]
							} else {
								chunkOut[index] = original
							}
						}(i, item, dataID)
					}
					wg.Wait()
					detailed = append(detailed, chunkOut...)
				}
				params["list"] = detailed
			}
		}
	}

	return result, nil
}

func (c *Client) getblackbeian(ctx context.Context, name string, sp int, proxy string) (map[string]any, error) {
	var info map[string]any
	if sp == 0 {
		info = map[string]any{"domainName": name}
	} else {
		serviceType := 6
		switch sp {
		case 1:
			serviceType = 6
		case 2:
			serviceType = 7
		case 3:
			serviceType = 8
		}
		info = map[string]any{"serviceName": name, "serviceType": serviceType}
	}
	payload, err := json.Marshal(info)
	if err != nil {
		return nil, err
	}

	captchaEnable := c.snapshot().Captcha.Enable
	var pUUID, token, sign string
	var baseHeader map[string]string
	if captchaEnable {
		pUUID, token, sign, baseHeader, err = c.checkImg(ctx, proxy)
		if err != nil {
			return nil, err
		}
	} else {
		token, baseHeader, err = c.getToken(ctx, proxy)
		if err != nil {
			return nil, err
		}
		baseHeader["sign"] = FALLBACK_SIGN
		baseHeader["token"] = token
		pUUID = ""
		sign = FALLBACK_SIGN
	}

	headers := cloneHeaders(baseHeader)
	headers["token"] = token
	headers["sign"] = sign
	if captchaEnable {
		headers["uuid"] = pUUID
	}

	var url string
	if sp == 0 {
		if captchaEnable {
			url = BLACK_QUERY
		} else {
			url = BLACK_QUERY + "/"
		}
	} else {
		if captchaEnable {
			url = BLACK_APP_QUERY
		} else {
			url = BLACK_APP_QUERY + "/"
		}
	}

	text, err := c.post(ctx, url, headers, payload, "application/json", proxy)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := decodeJSON(text, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (c *Client) autoget(ctx context.Context, name string, sp int, pageNum, pageSize any, proxy string, normal bool) map[string]any {
	c.purgeBlocked()
	var result map[string]any
	var err error
	if normal {
		result, err = c.getbeian(ctx, name, sp, pageNum, pageSize, proxy)
	} else {
		result, err = c.getblackbeian(ctx, name, sp, proxy)
	}
	if err != nil {
		return map[string]any{"code": 500, "message": err.Error()}
	}
	if codeEquals(result["code"], 500) {
		return map[string]any{"code": 122, "message": "工信部服务器异常"}
	}
	return result
}

// Query returns the raw MIIT JSON response. Business failures are returned as
// JSON too, never as a Go error.
func (c *Client) Query(ctx context.Context, qtype, name string, pageNum, pageSize any, proxy string) json.RawMessage {
	if ctx == nil {
		ctx = context.Background()
	}
	var result map[string]any
	switch types.QueryType(qtype) {
	case types.QueryWeb:
		result = c.autoget(ctx, name, 0, pageNum, pageSize, proxy, true)
	case types.QueryApp:
		result = c.autoget(ctx, name, 1, pageNum, pageSize, proxy, true)
	case types.QueryMapp:
		result = c.autoget(ctx, name, 2, pageNum, pageSize, proxy, true)
	case types.QueryKapp:
		result = c.autoget(ctx, name, 3, pageNum, pageSize, proxy, true)
	case types.QueryBweb:
		result = c.autoget(ctx, name, 0, nil, nil, proxy, false)
	case types.QueryBapp:
		result = c.autoget(ctx, name, 1, nil, nil, proxy, false)
	case types.QueryBmapp:
		result = c.autoget(ctx, name, 2, nil, nil, proxy, false)
	case types.QueryBkapp:
		result = c.autoget(ctx, name, 3, nil, nil, proxy, false)
	default:
		result = map[string]any{"code": 102, "msg": "不是支持的查询类型"}
	}

	data, err := json.Marshal(result)
	if err != nil {
		return json.RawMessage(`{"code":500,"message":"响应序列化失败"}`)
	}
	return json.RawMessage(data)
}

func decodeJSON(text string, out any) error {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func codeEquals(v any, want int64) bool {
	switch n := v.(type) {
	case float64:
		return n == float64(want)
	case float32:
		return float64(n) == float64(want)
	case int:
		return int64(n) == want
	case int64:
		return n == want
	case json.Number:
		i, err := n.Int64()
		return err == nil && i == want
	default:
		return false
	}
}

func asUint64(v any) uint64 {
	switch n := v.(type) {
	case float64:
		if n >= 0 && n == math.Trunc(n) && n <= float64(math.MaxInt64) {
			return uint64(n)
		}
	case int:
		if n >= 0 {
			return uint64(n)
		}
	case int64:
		if n >= 0 {
			return uint64(n)
		}
	case uint64:
		return n
	case json.Number:
		i, err := n.Int64()
		if err == nil && i >= 0 {
			return uint64(i)
		}
	}
	return 0
}
