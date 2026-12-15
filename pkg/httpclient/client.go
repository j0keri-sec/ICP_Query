// Package httpclient sends the MIIT requests.
//
// Rust source: src/rust/src/http_client.rs.
// Two paths exist there and stay split here:
// a normal client for proxy URLs, and a client that binds a local IPv6 address.
// TLS verification matches the Rust client. This package does not pick proxies;
// the caller passes the proxy or the local address.
package httpclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Client is the outbound HTTP caller used by pkg/beian.
type Client struct{}

// Request describes one POST request.
type Request struct {
	URL         string
	Headers     map[string]string
	Body        []byte
	ContentType string
	Proxy       string
	LocalIPv6   string
	Timeout     time.Duration
}

// PostText sends a POST request and returns the response body as text.
// A non-empty Proxy wins over LocalIPv6. TLS certificate verification is
// disabled, matching the Rust client. Timeouts return 请求超时.
func PostText(ctx context.Context, req Request) (string, error) {
	client, err := newHTTPClient(req)
	if err != nil {
		return "", err
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 0
	}
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return "", err
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	if req.ContentType != "" {
		httpReq.Header.Set("Content-Type", req.ContentType)
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return "", formatRequestError(err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", formatRequestError(err)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("响应不是有效的 UTF-8")
	}
	return string(data), nil
}

func newHTTPClient(req Request) (*http.Client, error) {
	transport := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // matches Rust NoCertVerifier
		MaxIdleConnsPerHost: 30,
		ForceAttemptHTTP2:   true,
	}

	switch {
	case req.Proxy != "":
		proxyURL, err := parseProxyURL(req.Proxy)
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	case req.LocalIPv6 != "":
		ip := net.ParseIP(req.LocalIPv6)
		if ip == nil {
			return nil, fmt.Errorf("无效 IPv6 地址 %s", req.LocalIPv6)
		}
		dialer := &net.Dialer{
			Timeout:   req.Timeout,
			KeepAlive: 30 * time.Second,
			LocalAddr: &net.TCPAddr{IP: ip},
		}
		transport.DialContext = dialer.DialContext
	}

	return &http.Client{Transport: transport}, nil
}

func parseProxyURL(proxy string) (*url.URL, error) {
	raw := proxy
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		if err == nil {
			err = errors.New("missing host")
		}
		return nil, fmt.Errorf("代理无效: %w", err)
	}
	return u, nil
}

func formatRequestError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("请求超时")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return errors.New("请求超时")
	}
	return err
}
