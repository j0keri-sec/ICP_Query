package runner

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/ipv6pool"
	"github.com/j0keri-sec/ICP_Query/pkg/logcollector"
	"github.com/j0keri-sec/ICP_Query/pkg/proxypool"
)

func TestParseArgs(t *testing.T) {
	cases := []struct {
		args []string
		mode RunMode
		help bool
	}{
		{nil, ModeAPI, false},
		{[]string{"--mcp"}, ModeMCPStdio, false},
		{[]string{"--mcp-http"}, ModeMCPHTTP, false},
		{[]string{"--unknown"}, ModeAPI, false},
		{[]string{"--mcp", "-h"}, ModeMCPStdio, true},
		{[]string{"--help"}, ModeAPI, true},
	}
	for _, tc := range cases {
		mode, help := ParseArgs(tc.args)
		if mode != tc.mode || help != tc.help {
			t.Fatalf("ParseArgs(%v) = (%v, %v), want (%v, %v)", tc.args, mode, help, tc.mode, tc.help)
		}
	}
}

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := fn()
	_ = w.Close()
	os.Stdout = old
	data, readErr := io.ReadAll(r)
	_ = r.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(data), runErr
}

func TestHelp(t *testing.T) {
	out, err := captureStdout(t, func() error {
		return Run([]string{"--help"})
	})
	if err != nil {
		t.Fatalf("Run(--help) error = %v", err)
	}
	if !strings.Contains(out, "ymicp --mcp") {
		t.Fatalf("help output = %q, want ymicp --mcp", out)
	}
}

func TestBannerIdentifiesGoBuild(t *testing.T) {
	out, err := captureStdout(t, func() error {
		printBanner()
		return nil
	})
	if err != nil {
		t.Fatalf("printBanner error = %v", err)
	}
	if !strings.Contains(out, "ICP_Query Go 版 v"+Version) {
		t.Fatalf("banner = %q, want ICP_Query Go 版 v%s", out, Version)
	}
	if strings.Contains(out, "Rust 版") {
		t.Fatalf("banner = %q, must not label the Go build as Rust", out)
	}
}

func TestBuildStateIPv6Wins(t *testing.T) {
	t.Chdir(t.TempDir())

	oldInit := initIPv6Pool
	oldStart := startProxyPool
	defer func() {
		initIPv6Pool = oldInit
		startProxyPool = oldStart
	}()

	ipv6Calls := 0
	proxyCalls := 0
	initIPv6Pool = func(_ context.Context, handle *config.Handle) *ipv6pool.Pool {
		ipv6Calls++
		return ipv6pool.New(handle)
	}
	startProxyPool = func(_ context.Context, _ *proxypool.Pool) {
		proxyCalls++
	}

	cfg := config.Default()
	cfg.Proxy.LocalIPv6Pool.Enable = true
	extraURL := "http://example.com/proxies"
	cfg.Proxy.ExtraAPI.URL = &extraURL
	cfg.Proxy.ExtraAPI.AutoMaintenace = true

	st, ipv6Pool, proxyPool, tasks, err := buildState(
		context.Background(),
		&cfg,
		"config.yml",
		logcollector.New(1000),
		nil,
	)
	if err != nil {
		t.Fatalf("buildState error = %v", err)
	}
	if ipv6Calls != 1 {
		t.Fatalf("IPv6 init calls = %d, want 1", ipv6Calls)
	}
	if proxyCalls != 0 {
		t.Fatalf("proxy start calls = %d, want 0", proxyCalls)
	}
	if ipv6Pool == nil || st.IPv6Pool != ipv6Pool {
		t.Fatalf("IPv6 pool was not installed on state")
	}
	if proxyPool != nil || st.ProxyPool != nil {
		t.Fatalf("ProxyPool = %v, want nil when IPv6 pool wins", proxyPool)
	}
	if st.DB == nil || st.Logs == nil || st.Querier == nil || st.Config == nil || st.Tasks == nil {
		t.Fatal("buildState left a required State field nil")
	}
	if st.ConfigPath != "config.yml" {
		t.Fatalf("ConfigPath = %q, want config.yml", st.ConfigPath)
	}
	if tasks == nil || st.Tasks != tasks {
		t.Fatal("task manager was not installed on state")
	}
}

func TestBuildStatePoolPriority(t *testing.T) {
	cases := []struct {
		name         string
		ipv6         bool
		tunnel       *string
		extra        *string
		auto         bool
		wantIPv6Call int
		wantProxy    int
	}{
		{
			name:         "ipv6 wins over extra api",
			ipv6:         true,
			extra:        strPtr("http://example.com/proxies"),
			auto:         true,
			wantIPv6Call: 1,
			wantProxy:    0,
		},
		{
			name:      "valid extra api starts proxy pool",
			extra:     strPtr("https://example.com/proxies"),
			auto:      true,
			wantProxy: 1,
		},
		{
			name:      "tunnel wins over extra api",
			tunnel:    strPtr("http://tunnel.example.com"),
			extra:     strPtr("http://example.com/proxies"),
			auto:      true,
			wantProxy: 0,
		},
		{
			name:      "invalid extra api is ignored",
			extra:     strPtr("ftp://example.com/proxies"),
			auto:      true,
			wantProxy: 0,
		},
		{
			name:      "auto maintenance off does not start proxy pool",
			extra:     strPtr("http://example.com/proxies"),
			auto:      false,
			wantProxy: 0,
		},
	}

	oldInit := initIPv6Pool
	oldStart := startProxyPool
	defer func() {
		initIPv6Pool = oldInit
		startProxyPool = oldStart
	}()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			ipv6Calls := 0
			proxyCalls := 0
			initIPv6Pool = func(_ context.Context, handle *config.Handle) *ipv6pool.Pool {
				ipv6Calls++
				return ipv6pool.New(handle)
			}
			startProxyPool = func(_ context.Context, _ *proxypool.Pool) {
				proxyCalls++
			}

			cfg := config.Default()
			cfg.Proxy.LocalIPv6Pool.Enable = tc.ipv6
			cfg.Proxy.Tunnel.URL = tc.tunnel
			cfg.Proxy.ExtraAPI.URL = tc.extra
			cfg.Proxy.ExtraAPI.AutoMaintenace = tc.auto

			st, ipv6Pool, proxyPool, _, err := buildState(
				context.Background(),
				&cfg,
				"config.yml",
				logcollector.New(100),
				nil,
			)
			if err != nil {
				t.Fatalf("buildState error = %v", err)
			}
			if ipv6Calls != tc.wantIPv6Call {
				t.Fatalf("IPv6 init calls = %d, want %d", ipv6Calls, tc.wantIPv6Call)
			}
			if proxyCalls != tc.wantProxy {
				t.Fatalf("proxy start calls = %d, want %d", proxyCalls, tc.wantProxy)
			}
			if tc.wantProxy > 0 {
				if st.ProxyPool == nil || proxyPool == nil {
					t.Fatal("proxy pool was not installed on state")
				}
			} else if st.ProxyPool != nil || proxyPool != nil {
				t.Fatal("proxy pool should be nil")
			}
			if tc.wantIPv6Call > 0 {
				if st.IPv6Pool == nil || ipv6Pool == nil {
					t.Fatal("IPv6 pool was not installed on state")
				}
			} else if st.IPv6Pool != nil || ipv6Pool != nil {
				t.Fatal("IPv6 pool should be nil")
			}
		})
	}
}

func TestListen(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()

	dir := t.TempDir()
	configText := fmt.Sprintf(`system:
  host: 127.0.0.1
  port: %d
  web_ui: false
log:
  save_log: false
  output_console: false
mcp:
  enable: false
`, port)
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(configText), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	runCtx, cancel := context.WithCancel(context.Background())
	oldNotify := signalNotifyContext
	signalNotifyContext = func(context.Context, ...os.Signal) (context.Context, context.CancelFunc) {
		return runCtx, func() {}
	}
	defer func() {
		signalNotifyContext = oldNotify
	}()

	errCh := make(chan error, 1)
	go func() {
		errCh <- Run(nil)
	}()

	client := &http.Client{Timeout: time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/nope", port)
	var resp *http.Response
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case runErr := <-errCh:
			t.Fatalf("Run exited early: %v", runErr)
		default:
		}
		resp, err = client.Get(url)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /nope status = %d, want 404", resp.StatusCode)
	}
	if got := resp.Header.Get("Server"); got != "are you ok?" {
		t.Fatalf("Server header = %q, want %q", got, "are you ok?")
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "查询请访问服务根路径") {
		t.Fatalf("GET /nope body = %q", string(body))
	}

	cancel()
	select {
	case runErr := <-errCh:
		if runErr != nil {
			t.Fatalf("Run returned error after cancel: %v", runErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

func TestSaveLogCreatesDailyFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Log.SaveLog = true
	cfg.Log.OutputConsole = false
	cfg.Log.Dir = filepath.Join(dir, "logs")
	cfg.Log.FileHead = "ymicp-test"

	logger, closeLogger := newProcessLogger(&cfg, logcollector.New(10), false)
	logger.info("hello log file")
	closeLogger()

	entries, err := os.ReadDir(cfg.Log.Dir)
	if err != nil {
		t.Fatalf("read log dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("log dir entries = %d, want 1", len(entries))
	}
	name := entries[0].Name()
	if !strings.HasPrefix(name, "ymicp-test") {
		t.Fatalf("log file name = %q, want prefix ymicp-test", name)
	}
	content, err := os.ReadFile(filepath.Join(cfg.Log.Dir, name))
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if !strings.Contains(string(content), "hello log file") {
		t.Fatalf("log file content = %q", string(content))
	}
}

func strPtr(s string) *string {
	return &s
}
