package lsp

import (
	"strings"
	"testing"
)

const usesProgram = `package main

import "os"

// Load reads a whole file.
func Load(path string) Result[string] { return os.ReadTextFile(path) }

func main() { _ = Load("x") }
`

func TestHoverUses(t *testing.T) {
	c := start(t)
	uri := open(t, c, "main.alloy", usesProgram)
	if d := c.diagnostics(uri); d != "" {
		t.Fatalf("diagnostics of a good program:\n%s", d)
	}
	r, e := c.call("textDocument/hover", params(uri, where(usesProgram, "Load(\"x\")", 1, 0)))
	if e != nil {
		t.Fatal(e)
	}
	if s := js(r); !strings.Contains(s, "Uses (found): files, through os.ReadTextFile") {
		t.Errorf("hover has no Uses line: %s", s)
	}
}
