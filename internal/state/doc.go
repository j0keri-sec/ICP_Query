// Package state is the object graph shared by the HTTP server and MCP.
//
// Rust source: src/rust/src/state.rs (AppState, BatchTask).
// runner builds a State. server and mcp only consume it.
// This package imports pkg libraries and must not import internal/runner,
// internal/server, or internal/mcp.
package state
