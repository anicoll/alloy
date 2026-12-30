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

// TestHoverUsesTerminalNotDuplicated: hovering a std function whose own
// comment carries a "Uses:" line shows that line only, not a found copy.
func TestHoverUsesTerminalNotDuplicated(t *testing.T) {
	c := start(t)
	uri := open(t, c, "main.alloy", usesProgram)
	if d := c.diagnostics(uri); d != "" {
		t.Fatalf("diagnostics of a good program:\n%s", d)
	}
	r, e := c.call("textDocument/hover", params(uri, where(usesProgram, "ReadTextFile(path)", 1, 0)))
	if e != nil {
		t.Fatal(e)
	}
	s := js(r)
	if !strings.Contains(s, "Uses: files") {
		t.Errorf("hover has no Uses line: %s", s)
	}
	if strings.Contains(s, "Uses (found)") {
		t.Errorf("hover duplicates the Uses line: %s", s)
	}
}

// TestHoverUsesUncheckedGeneric: a generic function nothing instantiates
// shows its uses as unknown.
func TestHoverUsesUncheckedGeneric(t *testing.T) {
	src := `package main

// Count counts.
func Count[T any](xs []T) int { return len(xs) }

func main() {}
`
	c := start(t)
	uri := open(t, c, "main.alloy", src)
	if d := c.diagnostics(uri); d != "" {
		t.Fatalf("diagnostics of a good program:\n%s", d)
	}
	r, e := c.call("textDocument/hover", params(uri, where(src, "func Count", 1, 5)))
	if e != nil {
		t.Fatal(e)
	}
	if s := js(r); !strings.Contains(s, "Uses: unknown — generic function nothing here uses") {
		t.Errorf("hover has no unknown Uses line: %s", s)
	}
	if s := js(r); strings.Contains(s, "Uses (found): unknown") {
		t.Errorf("hover claims a found Uses for an unchecked generic: %s", s)
	}
}

// TestHoverUsesOwnLine: a "Uses:" line in a comment of the program's own is not
// checked, so it doesn't hide what was found.
func TestHoverUsesOwnLine(t *testing.T) {
	src := strings.Replace(usesProgram, "// Load reads a whole file.", "// Uses: nothing", 1)
	c := start(t)
	uri := open(t, c, "main.alloy", src)
	r, e := c.call("textDocument/hover", params(uri, where(src, "Load(\"x\")", 1, 0)))
	if e != nil {
		t.Fatal(e)
	}
	if s := js(r); !strings.Contains(s, "Uses (found): files, through os.ReadTextFile") {
		t.Errorf("hover has no found Uses line: %s", s)
	}
}
