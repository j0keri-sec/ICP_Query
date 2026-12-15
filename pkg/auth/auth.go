// Package auth hashes passwords and signs session tokens.
//
// Rust source: src/rust/src/auth.rs, except the HTTP middleware.
// The middleware stays in internal/server and calls this package.
// Password check stays constant-time, as in the Rust verify_password path.
package auth
