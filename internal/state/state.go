package state

import (
	"encoding/json"
	"sync"
	"sync/atomic"

	"github.com/j0keri-sec/ICP_Query/pkg/beian"
	"github.com/j0keri-sec/ICP_Query/pkg/config"
	"github.com/j0keri-sec/ICP_Query/pkg/database"
	"github.com/j0keri-sec/ICP_Query/pkg/ipv6pool"
	"github.com/j0keri-sec/ICP_Query/pkg/logcollector"
	"github.com/j0keri-sec/ICP_Query/pkg/proxypool"
	"github.com/j0keri-sec/ICP_Query/pkg/task"
)

// State is the running process graph.
// Rust: src/rust/src/state.rs AppState.
type State struct {
	Config      *config.Handle
	ConfigPath  string
	ProjectRoot string
	DB          *database.DB
	Querier     beian.Querier
	Logs        *logcollector.Collector
	ProxyPool   *proxypool.Pool
	IPv6Pool    *ipv6pool.Pool
	Tasks       *task.Manager

	batchMu sync.RWMutex
	batches map[string]*BatchTask
}

// BatchTask is one in-memory bulk query.
// Rust: src/rust/src/state.rs BatchTask.
type BatchTask struct {
	Name      string
	Type      string
	Total     int
	Current   atomic.Int64
	Keywords  []string
	Results   []json.RawMessage
	Cancelled atomic.Bool
	Completed atomic.Bool
}

// ProgressPct returns the completion percentage, truncating like Rust's cast to i32.
func (b *BatchTask) ProgressPct() int {
	if b.Total == 0 {
		return 0
	}
	return int(float64(b.Current.Load()) / float64(b.Total) * 100.0)
}

// PutBatch registers or replaces an in-memory batch task by name.
func (s *State) PutBatch(name string, task *BatchTask) {
	s.batchMu.Lock()
	defer s.batchMu.Unlock()
	if s.batches == nil {
		s.batches = make(map[string]*BatchTask)
	}
	s.batches[name] = task
}

// Batch looks up an in-memory batch task by name.
func (s *State) Batch(name string) (*BatchTask, bool) {
	s.batchMu.RLock()
	defer s.batchMu.RUnlock()
	task, ok := s.batches[name]
	return task, ok
}

// DeleteBatch removes an in-memory batch task by name.
func (s *State) DeleteBatch(name string) {
	s.batchMu.Lock()
	defer s.batchMu.Unlock()
	delete(s.batches, name)
}
