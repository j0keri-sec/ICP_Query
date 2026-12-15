package runner

// Version matches the Rust crate version in src/rust/Cargo.toml.
const Version = "0.7.6"

// 启动横幅在 Go 移植时从 src/rust/src/main.rs print_banner 搬过来。
// MCP stdio 模式不打印横幅。
