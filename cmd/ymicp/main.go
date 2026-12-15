// Command ymicp is the ICP query process.
//
// It follows the nuclei entry: this file only parses nothing and calls the runner.
// Modes match the Rust binary in src/rust/src/main.rs: Web/API, --mcp, --mcp-http.
package main

import (
	"fmt"
	"os"

	"github.com/HG-ha/ICP_Query/internal/runner"
)

func main() {
	if err := runner.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "ymicp: %v\n", err)
		os.Exit(1)
	}
}
