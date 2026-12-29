package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/anicoll/alloy/lsp"
	"github.com/anicoll/alloy/target"
)

func lspCmd(args []string) int {
	// Editors may add --stdio, which is the only way there is.
	targetFlag := ""
	usage := func() int {
		fmt.Fprintln(os.Stderr, "usage: alloyc lsp [-target os[/arch]]\nA language server on standard input and output, for editors.")
		return 2
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--stdio" || a == "-stdio":
		case a == "-target" || a == "--target":
			if i+1 >= len(args) {
				return usage()
			}
			i++
			targetFlag = args[i]
		case strings.HasPrefix(a, "-target="):
			targetFlag = a[len("-target="):]
		case strings.HasPrefix(a, "--target="):
			targetFlag = a[len("--target="):]
		default:
			return usage()
		}
	}
	tgt, err := target.Parse(targetFlag, target.Host())
	if err != nil {
		fmt.Fprintln(os.Stderr, "alloyc lsp:", err)
		return 2
	}
	if err := lsp.ServeFor(os.Stdin, os.Stdout, tgt); err != nil {
		fmt.Fprintln(os.Stderr, "alloyc lsp:", err)
		return 1
	}
	return 0
}
