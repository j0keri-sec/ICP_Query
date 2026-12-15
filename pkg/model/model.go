// Package model holds the records that cross package boundaries.
//
// Rust keeps most of these as serde_json::Value in database.rs and the route
// handlers. The Go port names them here so handlers and storage do not each
// invent a map. API envelopes stay compatible with the Python and Rust
// responses: code, msg, and the existing field names.
package model
