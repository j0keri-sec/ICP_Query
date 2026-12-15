// Package task tracks background work and the delayed process restart.
//
// Rust source: src/rust/src/task_manager.rs.
// Batch query goroutines register here so shutdown can cancel them.
// The restart helper keeps the Rust behavior: a new console on Windows,
// exec on Unix.
package task

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// Manager tracks in-flight background tasks by name.
type Manager struct {
	mu    sync.Mutex
	tasks map[string]*managedTask
}

type managedTask struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// NewManager creates an empty task manager.
func NewManager() *Manager {
	return &Manager{tasks: make(map[string]*managedTask)}
}

// Go starts fn in a goroutine under name. A task with the same name is
// cancelled and replaced.
func (m *Manager) Go(name string, fn func(ctx context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	t := &managedTask{
		cancel: cancel,
		done:   make(chan struct{}),
	}

	m.mu.Lock()
	if old, ok := m.tasks[name]; ok {
		old.cancel()
	}
	m.tasks[name] = t
	m.mu.Unlock()

	go func() {
		defer t.cancel()
		defer close(t.done)
		defer func() {
			m.mu.Lock()
			if m.tasks[name] == t {
				delete(m.tasks, name)
			}
			m.mu.Unlock()
		}()
		if fn != nil {
			fn(ctx)
		}
	}()
}

// Cancel stops the task registered under name, if any.
func (m *Manager) Cancel(name string) {
	m.mu.Lock()
	t, ok := m.tasks[name]
	if ok {
		delete(m.tasks, name)
	}
	m.mu.Unlock()
	if ok {
		t.cancel()
	}
}

// Shutdown cancels every tracked task and waits for them to finish or for ctx
// to end.
func (m *Manager) Shutdown(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}

	m.mu.Lock()
	pending := make([]*managedTask, 0, len(m.tasks))
	for name, t := range m.tasks {
		delete(m.tasks, name)
		pending = append(pending, t)
	}
	m.mu.Unlock()

	for _, t := range pending {
		t.cancel()
	}
	for _, t := range pending {
		select {
		case <-t.done:
		case <-ctx.Done():
			return
		}
	}
}

// restartDelay and replaceProcess are variables so tests can observe the
// scheduled restart without replacing the test process.
var (
	restartDelay   = 3 * time.Second
	replaceProcess = replaceProcessImpl
)

// ScheduleRestart schedules replacing the current process after a short
// delay, matching the Rust delayed_restart behavior.
func ScheduleRestart() {
	delay := restartDelay
	replace := replaceProcess
	args := append([]string(nil), os.Args[1:]...)

	go func() {
		time.Sleep(delay)

		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "获取可执行文件路径失败: %v\n", err)
			os.Exit(1)
		}
		if err := replace(exe, args); err != nil {
			fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
			os.Exit(1)
		}
	}()
}

// replaceProcessImpl launches a new copy of the current executable. On Unix
// it replaces the current process via exec; on Windows it starts a new
// console process and then exits.
func replaceProcessImpl(exe string, args []string) error {
	if runtime.GOOS == "windows" {
		cmd := exec.Command(exe, args...)
		attr := &syscall.SysProcAttr{}
		// CreationFlags exists only on Windows; set it through reflection so
		// this single package file still builds on other platforms.
		if field := reflect.ValueOf(attr).Elem().FieldByName("CreationFlags"); field.IsValid() && field.CanSet() && field.Kind() == reflect.Uint32 {
			field.SetUint(0x00000010) // CREATE_NEW_CONSOLE
		}
		cmd.SysProcAttr = attr
		if err := cmd.Start(); err != nil {
			return err
		}
		time.Sleep(time.Second)
		os.Exit(0)
		return nil
	}

	argv := append([]string{exe}, args...)
	if err := syscall.Exec(exe, argv, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "重启失败: %v\n", err)
		os.Exit(1)
	}
	return nil
}
