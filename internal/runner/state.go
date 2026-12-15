package runner

// 依赖组装对应 src/rust/src/main.rs build_state。
// 组装结果放进 internal/state，再交给 server 和 mcp。
// 这里不定义 State，避免 runner 和 server 互相引用。
