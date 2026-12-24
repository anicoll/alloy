package main

import (
	"fmt"
	"os"

	"github.com/anicoll/alloy/lang/lsp"
)

func lspCmd(args []string) int {
	// Editors may add --stdio, which is the only way there is.
	if len(args) > 0 && args[0] != "--stdio" && args[0] != "-stdio" {
		fmt.Fprintln(os.Stderr, "usage: alloyc lsp\nA language server on standard input and output, for editors.")
		return 2
	}
	if err := lsp.Serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "alloyc lsp:", err)
		return 1
	}
	return 0
}
