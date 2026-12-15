// Package config loads config.yml.
//
// Rust source: src/rust/src/config.rs.
// Public types stay here so server, mcp, and the pools share one model,
// the way nuclei keeps shared options out of internal/runner.
package config

// AppConfig is the root of config.yml.
// Nested sections match the Rust structs: system, captcha, proxy,
// risk_avoidance, log, history, auth, mcp. Fields are filled in during the port.
type AppConfig struct{}
