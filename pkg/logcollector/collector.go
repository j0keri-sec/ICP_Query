// Package logcollector keeps a fixed-size buffer of recent log lines.
//
// Rust source: src/rust/src/log_collector.rs.
// The HTTP log API reads this buffer. File rotation and stderr output stay
// in internal/runner, next to process startup, as they are in main.rs init_tracing.
package logcollector

import (
	"sync"
	"time"
)

const timeFormat = "2006-01-02 15:04:05"

// Entry is a single collected log line.
type Entry struct {
	Time    string `json:"time"`
	Message string `json:"message"`
	Level   string `json:"level"`
}

// Collector is the in-memory ring of recent log lines.
type Collector struct {
	mu      sync.Mutex
	entries []Entry
	maxlen  int
}

// New creates a Collector holding at most maxlen entries.
func New(maxlen int) *Collector {
	capacity := maxlen
	if capacity < 0 {
		capacity = 0
	}
	if capacity > 1000 {
		capacity = 1000
	}
	return &Collector{
		entries: make([]Entry, 0, capacity),
		maxlen:  maxlen,
	}
}

// Add appends a log entry, dropping the oldest entry when the buffer is full.
func (c *Collector) Add(message, level string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.maxlen <= 0 {
		return
	}
	if len(c.entries) >= c.maxlen {
		copy(c.entries, c.entries[1:])
		c.entries = c.entries[:len(c.entries)-1]
	}
	c.entries = append(c.entries, Entry{
		Time:    time.Now().Format(timeFormat),
		Message: message,
		Level:   level,
	})
}

// List returns the newest limit entries, ordered oldest first.
func (c *Collector) List(limit int) []Entry {
	c.mu.Lock()
	defer c.mu.Unlock()

	if limit <= 0 || len(c.entries) == 0 {
		return []Entry{}
	}
	start := 0
	if len(c.entries) > limit {
		start = len(c.entries) - limit
	}
	out := make([]Entry, len(c.entries)-start)
	copy(out, c.entries[start:])
	return out
}

// Clear removes all stored entries.
func (c *Collector) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = c.entries[:0]
}
