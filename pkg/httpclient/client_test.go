package httpclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPostTextDirect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("X-Test"); got != "yes" {
			t.Errorf("X-Test = %q, want yes", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "body" {
			t.Errorf("body = %q, want body", string(body))
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	got, err := PostText(context.Background(), Request{
		URL:         srv.URL,
		Headers:     map[string]string{"X-Test": "yes"},
		Body:        []byte("body"),
		ContentType: "application/json",
		Timeout:     2 * time.Second,
	})
	if err != nil {
		t.Fatalf("PostText error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("PostText = %q, want ok", got)
	}
}

func TestProxyUsedWhenSet(t *testing.T) {
	var targetBody string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		targetBody = string(b)
		_, _ = io.WriteString(w, "via-proxy")
	}))
	defer target.Close()

	var mu sync.Mutex
	proxyHits := 0
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxyHits++
		mu.Unlock()

		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, target.URL+r.URL.Path, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vals := range resp.Header {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxy.Close()

	got, err := PostText(context.Background(), Request{
		URL:       target.URL,
		Body:      []byte("body"),
		Proxy:     proxy.URL,
		LocalIPv6: "invalid-ipv6-should-be-ignored",
		Timeout:   2 * time.Second,
	})
	if err != nil {
		t.Fatalf("PostText error: %v", err)
	}
	if got != "via-proxy" {
		t.Fatalf("PostText = %q, want via-proxy", got)
	}
	mu.Lock()
	hits := proxyHits
	mu.Unlock()
	if hits == 0 {
		t.Fatal("proxy was not used")
	}
	if targetBody != "body" {
		t.Fatalf("target body = %q, want body", targetBody)
	}
}

func TestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
	}))
	defer func() {
		close(block)
		srv.Close()
	}()

	_, err := PostText(context.Background(), Request{
		URL:     srv.URL,
		Body:    []byte("body"),
		Timeout: 50 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !strings.Contains(err.Error(), "请求超时") {
		t.Fatalf("error = %q, want it to contain 请求超时", err.Error())
	}
}
