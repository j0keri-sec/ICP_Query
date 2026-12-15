// Package logcollector keeps a fixed-size buffer of recent log lines.
//
// Rust source: src/rust/src/log_collector.rs.
// The HTTP log API reads this buffer. File rotation and stderr output stay
// in internal/runner, next to process startup, as they are in main.rs init_tracing.
package logcollector

// Collector is the in-memory ring of recent log lines.
type Collector struct{}
