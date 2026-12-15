package proxypool

import (
	"context"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
)

func testHandle(url string) *config.Handle {
	cfg := config.Default()
	cfg.Proxy.ExtraAPI.URL = &url
	cfg.Proxy.ExtraAPI.ExtraInterval = 3600
	cfg.Proxy.ExtraAPI.PoolNum = 10
	return config.NewHandle(cfg)
}

func stubFetch(t *testing.T, proxies []string) *int {
	t.Helper()
	calls := new(int)
	old := fetchProxyList
	fetchProxyList = func(ctx context.Context, url string, timeout time.Duration) ([]string, error) {
		*calls++
		return append([]string(nil), proxies...), nil
	}
	t.Cleanup(func() { fetchProxyList = old })
	return calls
}

func stubAlive(t *testing.T, alive bool) {
	t.Helper()
	old := checkProxyAlive
	checkProxyAlive = func(ctx context.Context, address string, timeout time.Duration) bool {
		return alive
	}
	t.Cleanup(func() { checkProxyAlive = old })
}

func TestGetProxyReturnsExtracted(t *testing.T) {
	stubFetch(t, []string{"1.2.3.4:8080"})
	stubAlive(t, true)
	cfg := testHandle("http://api.invalid/proxies")
	cfg.Replace(func() config.AppConfig {
		c := cfg.Snapshot()
		c.Proxy.ExtraAPI.CheckProxy = true
		return c
	}())

	p := New(cfg)
	p.Start(context.Background())
	defer p.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got, err := p.GetProxy(ctx)
	if err != nil {
		t.Fatalf("GetProxy() error = %v", err)
	}
	if got != "http://1.2.3.4:8080" {
		t.Fatalf("GetProxy() = %q, want %q", got, "http://1.2.3.4:8080")
	}
}

func TestRemoveThenEmpty(t *testing.T) {
	stubFetch(t, []string{"1.2.3.4:8080"})
	stubAlive(t, true)
	cfg := testHandle("http://api.invalid/proxies")
	cfg.Replace(func() config.AppConfig {
		c := cfg.Snapshot()
		c.Proxy.ExtraAPI.CheckProxy = true
		return c
	}())

	p := New(cfg)
	p.Start(context.Background())
	defer p.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := p.GetProxy(ctx); err != nil {
		t.Fatalf("initial GetProxy() error = %v", err)
	}

	p.Remove("http://1.2.3.4:8080")

	ctx2, cancel2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel2()
	if got, err := p.GetProxy(ctx2); err == nil {
		t.Fatalf("GetProxy() after Remove = %q, want error", got)
	}
}

func TestDropsExpired(t *testing.T) {
	stubFetch(t, []string{"1.2.3.4:8080"})
	stubAlive(t, true)
	cfg := testHandle("http://api.invalid/proxies")
	cfg.Replace(func() config.AppConfig {
		c := cfg.Snapshot()
		c.Proxy.ExtraAPI.CheckProxy = false
		c.Proxy.ExtraAPI.Timeout = 3
		c.Proxy.ExtraAPI.TimeoutDrop = 2
		return c
	}())

	p := New(cfg)
	p.Start(context.Background())
	defer p.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := p.GetProxy(ctx); err != nil {
		t.Fatalf("initial GetProxy() error = %v", err)
	}

	time.Sleep(1100 * time.Millisecond)

	ctx2, cancel2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel2()
	if got, err := p.GetProxy(ctx2); err == nil {
		t.Fatalf("GetProxy() after expiry = %q, want error", got)
	}
}

func TestStopMakesGetProxyFail(t *testing.T) {
	stubFetch(t, []string{"1.2.3.4:8080"})
	stubAlive(t, true)
	cfg := testHandle("http://api.invalid/proxies")
	cfg.Replace(func() config.AppConfig {
		c := cfg.Snapshot()
		c.Proxy.ExtraAPI.CheckProxy = false
		return c
	}())

	p := New(cfg)
	p.Start(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := p.GetProxy(ctx); err != nil {
		t.Fatalf("initial GetProxy() error = %v", err)
	}

	p.Stop()

	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if got, err := p.GetProxy(ctx2); err == nil {
		t.Fatalf("GetProxy() after Stop = %q, want error", got)
	}
}

func TestPoolRespectsPoolNum(t *testing.T) {
	stubFetch(t, []string{"1.1.1.1:80", "2.2.2.2:80", "3.3.3.3:80", "4.4.4.4:80"})
	stubAlive(t, true)
	cfg := testHandle("http://api.invalid/proxies")
	cfg.Replace(func() config.AppConfig {
		c := cfg.Snapshot()
		c.Proxy.ExtraAPI.CheckProxy = false
		c.Proxy.ExtraAPI.PoolNum = 2
		return c
	}())

	p := New(cfg)
	p.Start(context.Background())
	defer p.Stop()

	deadline := time.Now().Add(time.Second)
	for p.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := p.count(); got != 2 {
		t.Fatalf("pool size = %d, want 2", got)
	}
}
