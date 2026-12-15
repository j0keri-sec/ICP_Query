// Package ipv6pool keeps the local IPv6 address pool.
//
// Rust source: src/rust/src/ipv6_pool.rs.
// Startup adds addresses on the configured NIC. Shutdown removes the ones
// this process added. Enumeration helpers live in pkg/utils.
package ipv6pool

// Pool is the set of local IPv6 addresses used as outbound bind addresses.
type Pool struct{}
