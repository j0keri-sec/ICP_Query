package runner

import (
	"errors"
	"fmt"
)

const usage = `ICP_Query Go v` + Version + `

用法:
  ymicp                 启动 Web/API
  ymicp --mcp           MCP stdio
  ymicp --mcp-http      MCP Streamable HTTP（端口见 config mcp.port）`

// Run starts API, MCP stdio, or MCP HTTP mode.
// The service body is not ported yet. Flags match the Rust binary.
func Run(args []string) error {
	mode, help := ParseArgs(args)
	if help {
		fmt.Println(usage)
		return nil
	}
	switch mode {
	case ModeAPI, ModeMCPStdio, ModeMCPHTTP:
		return errors.New("Go 版尚未实现，当前只有 nuclei 风格的代码骨架")
	default:
		return errors.New("未知运行模式")
	}
}
