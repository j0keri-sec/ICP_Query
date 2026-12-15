// Streamable HTTP 传输。Rust: mcp.rs run_http 与 spawn_http。
// 由 ymicp --mcp-http 独占启动，或在 API 模式下按 mcp.enable 附带启动。
// 监听端口来自配置 mcp.port。
package mcp

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/mark3labs/mcp-go/server"
)

// newHTTPHandler mounts the Streamable HTTP transport at /mcp.
func newHTTPHandler(st *state.State) http.Handler {
	streamable := server.NewStreamableHTTPServer(newServer(st), server.WithEndpointPath("/mcp"))
	mux := http.NewServeMux()
	mux.Handle("/mcp", streamable)
	return mux
}

// RunHTTP serves MCP Streamable HTTP at /mcp until ctx is cancelled.
func RunHTTP(ctx context.Context, st *state.State, host string, port uint16) error {
	addr := net.JoinHostPort(host, strconv.Itoa(int(port)))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	srv := &http.Server{Handler: newHTTPHandler(st)}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// SpawnHTTP starts the MCP HTTP server in the background, like Rust's
// spawn_http in API mode.
func SpawnHTTP(st *state.State, host string, port uint16) {
	go func() {
		if err := RunHTTP(context.Background(), st, host, port); err != nil {
			log.Printf("MCP HTTP 退出: %v", err)
		}
	}()
}
