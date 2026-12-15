// Package proxypool extracts and checks HTTP proxies from extra_api.
//
// Rust source: src/rust/src/proxy_pool.rs.
// It runs only when the local IPv6 pool is off and no tunnel URL is set,
// which is the same priority as src/rust/src/main.rs build_state.
package proxypool

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/config"
)

// Pool is the maintained set of extracted proxies.
type Pool struct {
	cfg *config.Handle

	mu      sync.Mutex
	entries map[string]time.Time

	updateMu sync.Mutex

	stateMu sync.Mutex
	running bool
	stopped bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// fetchProxyList and checkProxyAlive are variables so tests can replace the
// HTTP extraction and liveness probes without touching the network.
var (
	fetchProxyList  = fetchProxyListHTTP
	checkProxyAlive = checkProxyAliveHTTP
)

// New creates an empty proxy pool backed by cfg.
func New(cfg *config.Handle) *Pool {
	if cfg == nil {
		cfg = config.NewHandle(config.Default())
	}
	return &Pool{
		cfg:     cfg,
		entries: make(map[string]time.Time),
	}
}

// Start begins the periodic proxy extraction loop. Calling Start while the
// loop is already running is a no-op.
func (p *Pool) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	p.stateMu.Lock()
	if p.running {
		p.stateMu.Unlock()
		return
	}
	p.running = true
	p.stopped = false
	runCtx, cancel := context.WithCancel(ctx)
	p.cancel = cancel
	done := make(chan struct{})
	p.done = done
	p.stateMu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		p.cronUpdate(runCtx)
	}()
}

// Stop stops the maintenance loop and makes subsequent GetProxy calls fail.
func (p *Pool) Stop() {
	p.stateMu.Lock()
	p.running = false
	p.stopped = true
	cancel := p.cancel
	p.cancel = nil
	done := p.done
	p.done = nil
	p.stateMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Remove deletes address from the pool. The http:// prefix is optional,
// matching the Rust remove method.
func (p *Pool) Remove(address string) {
	key := strings.TrimPrefix(address, "http://")
	p.mu.Lock()
	delete(p.entries, key)
	p.mu.Unlock()
}

// GetProxy returns a random live proxy as an http:// URL. It waits up to 30
// seconds for an entry to become available, or until ctx is cancelled.
func (p *Pool) GetProxy(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	start := time.Now()
	for {
		if p.isStopped() {
			return "", errors.New("代理池已停止")
		}

		p.purgeExpired()
		if address, ok := p.randomAddress(); ok {
			return "http://" + address, nil
		}

		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if time.Since(start) > 30*time.Second {
			return "", errors.New("等待代理超时")
		}

		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *Pool) cronUpdate(ctx context.Context) {
	cfg := p.cfg.Snapshot()
	interval := cfg.Proxy.ExtraAPI.ExtraInterval
	if interval < 1 {
		interval = 1
	}
	period := time.Duration(interval) * time.Second

	for {
		if !p.isRunning() || ctx.Err() != nil {
			return
		}
		p.update(ctx)

		timer := time.NewTimer(period)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *Pool) update(ctx context.Context) {
	p.updateMu.Lock()
	defer p.updateMu.Unlock()

	if ctx.Err() != nil {
		return
	}

	cfg := p.cfg.Snapshot()
	extra := cfg.Proxy.ExtraAPI
	if extra.URL == nil || strings.TrimSpace(*extra.URL) == "" {
		return
	}
	rawURL := *extra.URL
	poolNum := extra.PoolNum

	p.purgeExpired()
	if p.count() >= poolNum {
		return
	}

	httpTimeout := time.Duration(maxUint64(cfg.System.HTTPClientTimeout, 1)) * time.Second
	proxyList, err := fetchProxyList(ctx, rawURL, httpTimeout)
	if err != nil || len(proxyList) == 0 {
		return
	}

	if extra.CheckProxy {
		timeoutSeconds := extra.ProxyTimeout
		if math.IsNaN(timeoutSeconds) || timeoutSeconds < 0.1 {
			timeoutSeconds = 0.1
		}
		aliveTimeout := time.Duration(timeoutSeconds * float64(time.Second))
		p.checkAndAdd(ctx, proxyList, poolNum, extra.CheckProxyNum, aliveTimeout)
		return
	}

	now := time.Now()
	p.mu.Lock()
	for _, address := range proxyList {
		if len(p.entries) >= poolNum {
			break
		}
		p.entries[address] = now
	}
	p.mu.Unlock()
}

func (p *Pool) checkAndAdd(ctx context.Context, proxyList []string, poolNum, checkNum int, timeout time.Duration) {
	if checkNum < 1 {
		checkNum = 1
	}

	sem := make(chan struct{}, checkNum)
	var wg sync.WaitGroup
	for _, address := range proxyList {
		if ctx.Err() != nil {
			break
		}

		wg.Add(1)
		go func(addr string) {
			defer wg.Done()

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			if p.count() >= poolNum {
				return
			}
			if !checkProxyAlive(ctx, addr, timeout) {
				return
			}

			p.mu.Lock()
			if len(p.entries) < poolNum {
				p.entries[addr] = time.Now()
			}
			p.mu.Unlock()
		}(address)
	}
	wg.Wait()
}

func (p *Pool) ttl() time.Duration {
	cfg := p.cfg.Snapshot()
	timeout := cfg.Proxy.ExtraAPI.Timeout
	timeoutDrop := cfg.Proxy.ExtraAPI.TimeoutDrop

	var seconds uint64
	if timeout > timeoutDrop {
		seconds = timeout - timeoutDrop
	}
	if seconds < 1 {
		seconds = 1
	}
	return time.Duration(seconds) * time.Second
}

func (p *Pool) purgeExpired() {
	ttl := p.ttl()
	now := time.Now()

	p.mu.Lock()
	defer p.mu.Unlock()
	for address, addedAt := range p.entries {
		if now.Sub(addedAt) >= ttl {
			delete(p.entries, address)
		}
	}
}

func (p *Pool) randomAddress() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.entries) == 0 {
		return "", false
	}

	keys := make([]string, 0, len(p.entries))
	for key := range p.entries {
		keys = append(keys, key)
	}
	return keys[rand.IntN(len(keys))], true
}

func (p *Pool) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.entries)
}

func (p *Pool) isRunning() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.running
}

func (p *Pool) isStopped() bool {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	return p.stopped
}

func fetchProxyListHTTP(ctx context.Context, rawURL string, timeout time.Duration) ([]string, error) {
	transport := insecureTransport()
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(body)), nil
}

func checkProxyAliveHTTP(ctx context.Context, address string, timeout time.Duration) bool {
	proxyURL, err := url.Parse("http://" + address)
	if err != nil || proxyURL.Host == "" {
		return false
	}

	transport := insecureTransport()
	transport.Proxy = http.ProxyURL(proxyURL)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ifconfig.me/ip", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	_, err = io.Copy(io.Discard, resp.Body)
	return err == nil
}

func insecureTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // matches Rust danger_accept_invalid_certs
	return transport
}

func maxUint64(value, minimum uint64) uint64 {
	if value < minimum {
		return minimum
	}
	return value
}
