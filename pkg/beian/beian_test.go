package beian

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/captcha"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/httpclient"
)

func installBeianTestPost(t *testing.T, fn func(context.Context, httpclient.Request) (string, error)) {
	t.Helper()
	old := postText
	postText = fn
	t.Cleanup(func() { postText = old })
}

func beianTestConfig(captchaEnable bool) *config.Handle {
	cfg := config.Default()
	cfg.Captcha.Enable = captchaEnable
	cfg.System.HTTPClientTimeout = 1
	return config.NewHandle(cfg)
}

const beianTestAuthResponse = `{"code":200,"params":{"bussiness":"tok-123","expire":600000}}`

func TestUnknownType(t *testing.T) {
	called := false
	installBeianTestPost(t, func(context.Context, httpclient.Request) (string, error) {
		called = true
		return "", nil
	})

	client := New(beianTestConfig(true))
	raw := client.Query(context.Background(), "nope", "example", "1", "10", "")
	if called {
		t.Fatal("unknown type must not send an HTTP request")
	}

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Query returned invalid JSON %q: %v", raw, err)
	}
	if got["code"] != float64(102) {
		t.Fatalf("code = %#v, want 102", got["code"])
	}
	if got["msg"] != "不是支持的查询类型" {
		t.Fatalf("msg = %#v, want 不是支持的查询类型", got["msg"])
	}
	if _, ok := got["message"]; ok {
		t.Fatalf("unknown type response must use msg, got %s", raw)
	}
}

func TestUpstream500Becomes122(t *testing.T) {
	installBeianTestPost(t, func(_ context.Context, req httpclient.Request) (string, error) {
		switch req.URL {
		case AUTH_URL:
			return beianTestAuthResponse, nil
		case QUERY_BY_CONDITION + "/":
			return `{"code":500}`, nil
		default:
			t.Fatalf("unexpected POST %s", req.URL)
			return "", nil
		}
	})

	client := New(beianTestConfig(false))
	raw := client.Query(context.Background(), "web", "example.com", "1", "10", "")

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Query returned invalid JSON %q: %v", raw, err)
	}
	if got["code"] != float64(122) {
		t.Fatalf("code = %#v, want 122", got["code"])
	}
	if got["message"] != "工信部服务器异常" {
		t.Fatalf("message = %#v, want 工信部服务器异常", got["message"])
	}
}

func TestBlackTypeOmitsPaging(t *testing.T) {
	var queryBody map[string]any
	installBeianTestPost(t, func(_ context.Context, req httpclient.Request) (string, error) {
		switch req.URL {
		case AUTH_URL:
			return beianTestAuthResponse, nil
		case BLACK_QUERY + "/":
			if err := json.Unmarshal(req.Body, &queryBody); err != nil {
				t.Fatalf("decode black query body %q: %v", req.Body, err)
			}
			return `{"code":200,"success":true}`, nil
		default:
			t.Fatalf("unexpected POST %s", req.URL)
			return "", nil
		}
	})

	client := New(beianTestConfig(false))
	raw := client.Query(context.Background(), "bweb", "example.com", "1", "20", "")

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Query returned invalid JSON %q: %v", raw, err)
	}
	if got["code"] != float64(200) {
		t.Fatalf("code = %#v, want 200", got["code"])
	}
	if queryBody == nil {
		t.Fatal("black query request was not sent")
	}
	if _, ok := queryBody["pageNum"]; ok {
		t.Fatalf("black query body contains pageNum: %s", raw)
	}
	if _, ok := queryBody["pageSize"]; ok {
		t.Fatalf("black query body contains pageSize")
	}
	if queryBody["domainName"] != "example.com" {
		t.Fatalf("domainName = %#v, want example.com", queryBody["domainName"])
	}
}

func encodeBeianTestPNG(t *testing.T, img image.Image) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestCaptchaOffsetIsSent(t *testing.T) {
	const (
		bigW, bigH = 400, 200
		gapX, gapW = 220, 60
		gapY, gapH = 40, 60
	)

	big := image.NewNRGBA(image.Rect(0, 0, bigW, bigH))
	var state uint32 = 12345
	next := func() uint8 {
		state = state*1664525 + 1013904223
		return uint8(state >> 24)
	}
	for y := 0; y < bigH; y++ {
		for x := 0; x < bigW; x++ {
			r := next() % 100
			g := next() % 100
			b := next() % 100
			if x >= gapX && x < gapX+gapW && y >= gapY && y < gapY+gapH {
				r, g, b = 200, 200, 200
			}
			big.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	small := image.NewNRGBA(image.Rect(0, 0, 80, 160))
	bigB64 := encodeBeianTestPNG(t, big)
	smallB64 := encodeBeianTestPNG(t, small)

	wantOffset, err := captcha.MatchSliderOffset(smallB64, bigB64)
	if err != nil {
		t.Fatalf("MatchSliderOffset: %v", err)
	}

	var checkReq httpclient.Request
	var queryReq httpclient.Request
	installBeianTestPost(t, func(_ context.Context, req httpclient.Request) (string, error) {
		switch req.URL {
		case AUTH_URL:
			return beianTestAuthResponse, nil
		case GET_CHECK_IMAGE:
			payload, err := json.Marshal(map[string]any{
				"code": 200,
				"params": map[string]any{
					"uuid":       "uuid-1",
					"bigImage":   bigB64,
					"smallImage": smallB64,
				},
			})
			if err != nil {
				t.Fatalf("marshal captcha response: %v", err)
			}
			return string(payload), nil
		case CHECK_IMAGE:
			checkReq = req
			return `{"success":true,"params":"sign-abc"}`, nil
		case QUERY_BY_CONDITION:
			queryReq = req
			return `{"code":200,"success":true,"params":{}}`, nil
		default:
			t.Fatalf("unexpected POST %s", req.URL)
			return "", nil
		}
	})

	client := New(beianTestConfig(true))
	raw := client.Query(context.Background(), "web", "example.com", "1", "10", "")

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Query returned invalid JSON %q: %v", raw, err)
	}
	if got["code"] != float64(200) {
		t.Fatalf("code = %#v, want 200", got["code"])
	}
	if checkReq.URL != CHECK_IMAGE {
		t.Fatalf("checkImage request not sent, URL = %q", checkReq.URL)
	}
	var checkBody map[string]any
	if err := json.Unmarshal(checkReq.Body, &checkBody); err != nil {
		t.Fatalf("decode checkImage body %q: %v", checkReq.Body, err)
	}
	if checkBody["key"] != "uuid-1" {
		t.Fatalf("checkImage key = %#v, want uuid-1", checkBody["key"])
	}
	if checkBody["value"] != strconv.Itoa(wantOffset) {
		t.Fatalf("checkImage value = %#v, want %d", checkBody["value"], wantOffset)
	}
	if queryReq.URL != QUERY_BY_CONDITION {
		t.Fatalf("query URL = %q, want %q", queryReq.URL, QUERY_BY_CONDITION)
	}
	if queryReq.Headers["uuid"] != "uuid-1" {
		t.Fatalf("query uuid header = %q, want uuid-1", queryReq.Headers["uuid"])
	}
	if queryReq.Headers["sign"] != "sign-abc" {
		t.Fatalf("query sign header = %q, want sign-abc", queryReq.Headers["sign"])
	}
	if queryReq.Headers["token"] != "tok-123" {
		t.Fatalf("query token header = %q, want tok-123", queryReq.Headers["token"])
	}
	var queryBody map[string]any
	if err := json.Unmarshal(queryReq.Body, &queryBody); err != nil {
		t.Fatalf("decode query body %q: %v", queryReq.Body, err)
	}
	if queryBody["serviceType"] != float64(1) {
		t.Fatalf("serviceType = %#v, want 1", queryBody["serviceType"])
	}
	if queryBody["unitName"] != "example.com" {
		t.Fatalf("unitName = %#v, want example.com", queryBody["unitName"])
	}
	if _, ok := queryBody["pageNum"]; !ok {
		t.Fatal("normal query body missing pageNum")
	}
	if !strings.Contains(queryReq.URL, "/icpAbbreviateInfo/queryByCondition") {
		t.Fatalf("unexpected query URL %q", queryReq.URL)
	}
}

func TestShieldBlocklistsIPForFiveMinutes(t *testing.T) {
	const ip = "2400:3200:1:2::9"
	oldGet := getLocalIPv6Addresses
	getLocalIPv6Addresses = func() []string { return []string{ip} }
	t.Cleanup(func() { getLocalIPv6Addresses = oldGet })

	cfg := config.Default()
	cfg.Captcha.Enable = false
	cfg.Proxy.LocalIPv6Pool.Enable = true
	cfg.System.HTTPClientTimeout = 1

	var authLocalIP, queryLocalIP string
	installBeianTestPost(t, func(_ context.Context, req httpclient.Request) (string, error) {
		switch req.URL {
		case AUTH_URL:
			authLocalIP = req.LocalIPv6
			return beianTestAuthResponse, nil
		case QUERY_BY_CONDITION + "/":
			queryLocalIP = req.LocalIPv6
			return "<html>当前访问疑似黑客攻击</html>", nil
		default:
			t.Fatalf("unexpected POST %s", req.URL)
			return "", nil
		}
	})

	client := New(config.NewHandle(cfg))
	raw := client.Query(context.Background(), "web", "example.com", "1", "10", "")

	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("Query returned invalid JSON %q: %v", raw, err)
	}
	if got["code"] != float64(500) {
		t.Fatalf("code = %#v, want 500", got["code"])
	}
	if got["message"] != "当前访问已被创宇盾拦截" {
		t.Fatalf("message = %#v, want 当前访问已被创宇盾拦截", got["message"])
	}
	if authLocalIP != ip || queryLocalIP != ip {
		t.Fatalf("local IPv6 used = auth %q query %q, want %q", authLocalIP, queryLocalIP, ip)
	}

	client.blockedMu.Lock()
	until, blocked := client.blockedIPs[ip]
	client.blockedMu.Unlock()
	if !blocked {
		t.Fatalf("blocked IP %s was not recorded", ip)
	}
	remaining := time.Until(until)
	if remaining <= 4*time.Minute || remaining > 5*time.Minute+time.Second {
		t.Fatalf("blocked IP expires in %v, want about 5 minutes", remaining)
	}
	if !client.isIPBlocked(ip) {
		t.Fatal("isIPBlocked() = false, want true")
	}
}
