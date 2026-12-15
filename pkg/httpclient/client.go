// Package httpclient sends the MIIT requests.
//
// Rust source: src/rust/src/http_client.rs.
// Two paths exist there and stay split here:
// a normal client for proxy URLs, and a client that binds a local IPv6 address.
// TLS verification matches the Rust client. This package does not pick proxies;
// the caller passes the proxy or the local address.
package httpclient

// Client is the outbound HTTP caller used by pkg/beian.
type Client struct{}
