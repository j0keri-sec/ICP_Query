// Package runner owns process startup.
//
// Same role as nuclei internal/runner: cmd/ymicp only calls Run.
// Rust source is src/rust/src/main.rs (mode, banner, tracing, build state, shutdown).
//
// Import direction:
//
//	cmd/ymicp → internal/runner → internal/server, internal/mcp, internal/state, pkg/...
//
// runner must not be imported by server, mcp, or any pkg.
package runner
