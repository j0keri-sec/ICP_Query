// Package server is the HTTP API and Web UI.
//
// Same role as nuclei internal/server: the process entry stays in runner,
// and this package only serves HTTP.
// Rust source: src/rust/src/routes. Each file here matches one route module.
//
// server imports internal/state and pkg. It does not import internal/runner.
package server
