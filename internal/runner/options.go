package runner

// RunMode is how this process serves.
// Rust: main.rs RunMode.
type RunMode int

const (
	// ModeAPI is the Web UI and HTTP API. Default.
	ModeAPI RunMode = iota
	// ModeMCPStdio serves MCP on stdin/stdout.
	ModeMCPStdio
	// ModeMCPHTTP serves MCP Streamable HTTP. Port comes from config mcp.port.
	ModeMCPHTTP
)

// ParseArgs reads the Rust-compatible flags.
// --help reports true. Unknown arguments are ignored, as in the Rust binary.
func ParseArgs(args []string) (RunMode, bool) {
	mode := ModeAPI
	for _, arg := range args {
		switch arg {
		case "--mcp":
			mode = ModeMCPStdio
		case "--mcp-http":
			mode = ModeMCPHTTP
		case "-h", "--help":
			return mode, true
		}
	}
	return mode, false
}
