// Package proxypool extracts and checks HTTP proxies from extra_api.
//
// Rust source: src/rust/src/proxy_pool.rs.
// It runs only when the local IPv6 pool is off and no tunnel URL is set,
// which is the same priority as src/rust/src/main.rs build_state.
package proxypool

// Pool is the maintained set of extracted proxies.
type Pool struct{}
