package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// writeProgram writes a one-package module holding files.
func writeProgram(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module r\n\ngo 1.26\n"
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Aliases made by `var x = y` or in a statement header are not instrumented:
// doing so from names alone broke builds and invented violations. They are
// gaps, and these correct programs must still build and report none (#121).
func TestDeclAndHeaderAliasesAreGapsOnly(t *testing.T) {
	bin := buildGolife(t)
	for name, src := range map[string]string{
		"hdr_later": `package main

func main() {
	b := make([]byte, 8)
	if d := b; len(d) > 0 {
		println(d[0])
	}
	for _, d := range []int{1} {
		println(d)
	}
	{
		d := 3
		println(d)
	}
}
`,
		"hdr_pkgshadow": `package main

import "strings"

func main() {
	b := make([]byte, 8)
	if strings := b; len(strings) > 0 {
		println(strings[0])
	}
	println(strings.ToUpper("x"))
}
`,
		"var_block_type": `package main

func main() {
	b := make([]byte, 8)
	{
		var x = b
		println(x[0])
	}
	type x []int
	var y x
	y = x{1}
	println(len(y))
}
`,
		"sw_min": `package main

func main() {
	b := make([]byte, 8)
	switch e := b; len(e) {
	case 8:
		println(e[0])
	}
}
`,
		"sw_nobody": `package main

func main() {
	b := make([]byte, 8)
	switch e := b; {
	case len(e) > 0:
		println(1)
	}
	switch e := b; e[0] {
	default:
	}
}
`,
		"generic": `package main

func f[T ~[]byte](b T) byte {
	var x = b
	if d := x; len(d) > 0 {
		return d[0]
	}
	switch e := b[:1]; len(e) {
	case 1:
		return e[0]
	}
	return 0
}

func main() {
	b := make([]byte, 8)
	println(f(b))
}
`,
		"var_block": `package main

func main() {
	b := make([]byte, 8)
	{
		var x = b
		println(x[0])
	}
	{
		const x = 2
		var y int
		y = x
		println(y)
	}
}
`,
		"funclit": `package main

func main() {
	b := make([]byte, 8)
	f := func() {
		var x = b
		println(x[0])
	}
	f()
	x := "s"
	println(x)
}
`,
		"if_elseif": `package main

func main() {
	b := make([]byte, 8)
	if len(b) == 0 {
	} else if e := b; len(e) > 0 {
		println(e[0])
	}
	e := 5
	println(e)
}
`,
		"for_hdr": `package main

func main() {
	b := make([]byte, 8)
	for g := b; len(g) > 6; g = g[1:] {
		println(g[0])
	}
	g := 1
	println(g)
}
`,
		"nilalias": `package main

func main() {
	b := make([]byte, 8)
	var x = b
	println(x[0])
	x = nil
	println(b[0], x == nil)
}
`,
		"nilalias_hdr": `package main

func main() {
	b := make([]byte, 8)
	for x := b; x != nil; {
		println(x[0])
		x = nil
	}
	println(b[0])
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := writeProgram(t, map[string]string{"main.go": src})
			b, _ := testexec.Command(bin, "run", "-shadow=native", "-dir", dir, ".").CombinedOutput()
			out := string(b)
			if strings.Contains(out, "build failed") || strings.Contains(out, "VIOLATION") {
				t.Fatalf("a correct program must build and report no violation:\n%s", out)
			}
			if !strings.Contains(out, storedRefGap) || !strings.Contains(out, "Analysis incomplete") {
				t.Errorf("want a stored-reference gap:\n%s", out)
			}
		})
	}
}

// Instrumentation must not change what a program does through its directives.
func TestInstrumentedDirectivesKeepBehaviour(t *testing.T) {
	bin := buildGolife(t)
	run := func(t *testing.T, files map[string]string) string {
		b, _ := testexec.Command(bin, "run", "-shadow=native", "-dir", writeProgram(t, files), ".").CombinedOutput()
		return string(b)
	}
	t.Run("build_version", func(t *testing.T) {
		// go1.21 shares one loop variable between iterations.
		out := run(t, map[string]string{"main.go": `//go:build go1.21

package main

func main() {
	b := make([]byte, 8)
	var fs []func() int
	for i := 0; i < 3; i++ {
		fs = append(fs, func() int { return i })
	}
	for _, f := range fs {
		println(f(), b[0])
	}
}
`})
		if !strings.Contains(out, "3 0\n3 0\n3 0\n") {
			t.Error(out)
		}
	})
	t.Run("embed", func(t *testing.T) {
		out := run(t, map[string]string{"data.txt": "HELLO", "main.go": `package main

import _ "embed"

//go:embed data.txt

var s string

func main() {
	b := make([]byte, 8)
	println("s=[" + s + "]", b[0])
}
`})
		if !strings.Contains(out, "build failed") || strings.Contains(out, "s=[]") {
			t.Errorf("an embed that cannot be honoured must fail the build:\n%s", out)
		}
	})
}
