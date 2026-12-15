package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/j0keri-sec/ICP_Query/internal/mcp"
	"github.com/j0keri-sec/ICP_Query/internal/server"
	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/j0keri-sec/ICP_Query/pkg/beian"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/database"
	"github.com/j0keri-sec/ICP_Query/pkg/ipv6pool"
	"github.com/j0keri-sec/ICP_Query/pkg/logcollector"
	"github.com/j0keri-sec/ICP_Query/pkg/proxypool"
	"github.com/j0keri-sec/ICP_Query/pkg/task"
	"github.com/j0keri-sec/ICP_Query/pkg/utils"
)

const usage = `ICP_Query Go v` + Version + `

用法:
  ymicp                 启动 Web/API
  ymicp --mcp           MCP stdio
  ymicp --mcp-http      MCP Streamable HTTP（端口见 config mcp.port）`

// Pool startup and shutdown hooks are variables so tests can replace them
// without touching the host's network interfaces or background goroutines.
var (
	initIPv6Pool        = ipv6pool.Init
	cleanupIPv6Pool     = ipv6pool.Cleanup
	startProxyPool      = func(ctx context.Context, pool *proxypool.Pool) { pool.Start(ctx) }
	signalNotifyContext = signal.NotifyContext
)

// Run starts API, MCP stdio, or MCP HTTP mode,
// following the startup order in src/rust/src/main.rs.
func Run(args []string) error {
	ctx, stop := signalNotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, args)
}

func run(ctx context.Context, args []string) error {
	mode, help := ParseArgs(args)
	if help {
		fmt.Println(usage)
		return nil
	}
	if mode != ModeMCPStdio {
		printBanner()
	}

	configPath := config.FindConfigPath()
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("加载配置文件失败: %w", err)
	}
	cfg.Normalize()

	logs := logcollector.New(1000)
	logger, closeLogger := newProcessLogger(&cfg, logs, mode == ModeMCPStdio)
	defer closeLogger()

	st, ipv6Pool, proxyPool, tasks, err := buildState(ctx, &cfg, configPath, logs, logger)
	if err != nil {
		return err
	}

	var runErr error
	switch mode {
	case ModeMCPStdio:
		runErr = mcp.RunStdio(ctx, st)
	case ModeMCPHTTP:
		runErr = mcp.RunHTTP(ctx, st, cfg.System.Host, cfg.MCP.Port)
	case ModeAPI:
		runErr = runAPI(ctx, st, &cfg, logger)
	default:
		runErr = errors.New("未知运行模式")
	}

	if ctx.Err() != nil {
		logger.warn("收到关闭信号，程序停止")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	tasks.Shutdown(shutdownCtx)
	cancel()

	if ipv6Pool != nil {
		cleanupIPv6Pool(context.Background(), ipv6Pool)
	}
	if proxyPool != nil {
		proxyPool.Stop()
	}

	return runErr
}

func buildState(
	ctx context.Context,
	cfg *config.AppConfig,
	configPath string,
	logs *logcollector.Collector,
	logger *processLogger,
) (*state.State, *ipv6pool.Pool, *proxypool.Pool, *task.Manager, error) {
	handle := config.NewHandle(*cfg)
	db, err := database.Open("icp_history.db")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	client := beian.New(handle)
	projectRoot := utils.FindProjectRoot()
	tasks := task.NewManager()

	var ipv6Pool *ipv6pool.Pool
	var proxyPool *proxypool.Pool

	snapshot := handle.Snapshot()
	if snapshot.Proxy.LocalIPv6Pool.Enable {
		ipv6Pool = initIPv6Pool(ctx, handle)
		client.SetIPv6Pool(ipv6Pool)
	} else if snapshot.Proxy.Tunnel.URL == nil {
		if snapshot.Proxy.ExtraAPI.URL != nil {
			rawURL := *snapshot.Proxy.ExtraAPI.URL
			if utils.IsValidURL(rawURL) {
				if snapshot.Proxy.ExtraAPI.AutoMaintenace {
					logger.info(
						"自动维护本地地址池 提取间隔：%d秒 ，超时时间：%d 秒 ，提前丢弃：%d 秒 ",
						snapshot.Proxy.ExtraAPI.ExtraInterval,
						snapshot.Proxy.ExtraAPI.Timeout,
						snapshot.Proxy.ExtraAPI.TimeoutDrop,
					)
					proxyPool = proxypool.New(handle)
					startProxyPool(ctx, proxyPool)
				}
			} else {
				logger.warn("当前启用了API提取代理，但该地址似乎无效，将不使用该代理")
			}
		}
	}

	st := &state.State{
		Config:      handle,
		ConfigPath:  configPath,
		ProjectRoot: projectRoot,
		DB:          db,
		Querier:     client,
		Logs:        logs,
		ProxyPool:   proxyPool,
		IPv6Pool:    ipv6Pool,
		Tasks:       tasks,
	}
	return st, ipv6Pool, proxyPool, tasks, nil
}

func runAPI(ctx context.Context, st *state.State, cfg *config.AppConfig, logger *processLogger) error {
	host := cfg.System.Host
	port := cfg.System.Port

	if cfg.MCP.Enable {
		mcp.SpawnHTTP(st, host, cfg.MCP.Port)
		logger.info("MCP HTTP: 启用 (端口 %d)", cfg.MCP.Port)
	}

	if cfg.System.WebUI {
		displayHost := host
		if displayHost == "0.0.0.0" {
			displayHost = "127.0.0.1"
		}
		fmt.Printf("\nweb ui: http://%s:%d\n\n按两次 Ctrl + C 可以退出程序\n\n", displayHost, port)
	}

	logger.info("服务启动 - 监听地址: %s:%d", host, port)
	logger.info("验证码识别: %s", enabledLabel(cfg.Captcha.Enable))
	logger.info("账号认证: %s", enabledLabel(cfg.Auth.Enable))

	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: server.Handler(st)}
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

func enabledLabel(on bool) string {
	if on {
		return "启用"
	}
	return "禁用"
}

type processLogger struct {
	logs     *logcollector.Collector
	console  io.Writer
	saveLog  bool
	dir      string
	fileHead string

	mu       sync.Mutex
	file     *os.File
	fileDate string
}

func newProcessLogger(cfg *config.AppConfig, logs *logcollector.Collector, stderrOnly bool) (*processLogger, func()) {
	l := &processLogger{
		logs:     logs,
		saveLog:  cfg.Log.SaveLog,
		dir:      cfg.Log.Dir,
		fileHead: cfg.Log.FileHead,
	}
	if stderrOnly {
		l.console = os.Stderr
	} else if cfg.Log.OutputConsole {
		l.console = os.Stdout
	}
	if l.saveLog {
		_ = os.MkdirAll(l.dir, 0o755)
		l.mu.Lock()
		_ = l.rotateLocked(time.Now())
		l.mu.Unlock()
	}
	return l, l.close
}

func (l *processLogger) rotateLocked(now time.Time) error {
	date := now.Format("2006-01-02")
	if l.file != nil && l.fileDate == date {
		return nil
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	name := l.fileHead + "." + date
	f, err := os.OpenFile(filepath.Join(l.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	l.file = f
	l.fileDate = date
	return nil
}

func (l *processLogger) logf(level, format string, args ...any) {
	if l == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	now := time.Now()
	if l.logs != nil {
		l.logs.Add(fmt.Sprintf("[%s] %s - %s", now.Format("2006-01-02 15:04:05"), level, msg), level)
	}
	line := fmt.Sprintf("%s %-5s %s\n", now.Format("2006-01-02 15:04:05"), level, msg)

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.console != nil {
		_, _ = io.WriteString(l.console, line)
	}
	if l.saveLog {
		if l.file != nil && l.fileDate != now.Format("2006-01-02") {
			_ = l.rotateLocked(now)
		}
		if l.file != nil {
			_, _ = io.WriteString(l.file, line)
		}
	}
}

func (l *processLogger) info(format string, args ...any) {
	l.logf("INFO", format, args...)
}

func (l *processLogger) warn(format string, args ...any) {
	l.logf("WARNING", format, args...)
}

func (l *processLogger) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}
