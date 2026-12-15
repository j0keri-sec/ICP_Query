// Package task tracks background work and the delayed process restart.
//
// Rust source: src/rust/src/task_manager.rs.
// Batch query goroutines register here so shutdown can cancel them.
// The restart helper keeps the Rust behavior: a new console on Windows,
// exec on Unix.
package task

// Manager tracks in-flight background tasks.
type Manager struct{}
