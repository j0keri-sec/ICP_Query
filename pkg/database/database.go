// Package database stores query history and batch-task history in SQLite.
//
// Rust source: src/rust/src/database.rs.
// The file name stays icp_history.db. Tables stay search_history and
// batch_task_history so existing files still open.
package database

// DB is the SQLite store.
type DB struct{}
