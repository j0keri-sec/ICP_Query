package server

// 单次备案查询。
// Rust: src/rust/src/routes/query.rs
// 路径：GET/POST /query/{web|app|mapp|kapp|bweb|bapp|bmapp|bkapp}
// 代理选择顺序与 Rust 一致：指定代理、本机 IPv6 池、隧道、提取 API。
