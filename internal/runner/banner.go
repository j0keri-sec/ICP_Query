package runner

import "fmt"

// Version matches the Rust crate version in src/rust/Cargo.toml.
const Version = "0.7.6"

// banner follows print_banner in src/rust/src/main.rs, but labels the Go build
// so operators do not mistake the process for the Rust binary.
// MCP stdio mode does not print it.
const banner = `
┏━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
                         🎗️  赞助商                          
┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛

    ☁️  林枫云
    ├─ 企业级业务云、专业高频游戏云提供商
    └─ 🌐 https://www.dkdun.cn

    🚀  ANT PING
    ├─ 一站式网络检测工具
    └─ 🌐 https://antping.com

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
  ICP_Query Go 版 v` + Version + `
`

func printBanner() {
	fmt.Print(banner + "\n")
}
