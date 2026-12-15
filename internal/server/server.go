package server

// 路由总装。Rust: src/rust/src/routes/mod.rs router。
// 中间件顺序保持 Rust 的行为：路由合并之后挂认证，再挂 CORS 与 Server 头。
// 认证中间件用 pkg/auth，不在这里重写令牌逻辑。
