// Package beian is the MIIT ICP client.
//
// Rust source: src/rust/src/beian.rs (struct Beian).
// It owns the auth token, the captcha round-trip, query by type, and the
// 5-minute blocklist used after a Chuanyu shield challenge.
// Outbound calls go through pkg/httpclient. Slider matching goes through pkg/captcha.
package beian

// Client queries MIIT ICP records for web, app, mini-program, quick-app,
// and the matching blacklist types.
type Client struct{}
