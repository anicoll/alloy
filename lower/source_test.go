package lower_test

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/lower"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/std"
)

// fromSource parses, checks, lowers and verifies one program. It skips while
// the front end rejects it: that is the front end's to test.
func fromSource(t *testing.T, name string, src []byte) {
	d := &diag.List{}
	in := &check.Input{Std: map[string][]*ast.File{}, User: map[string][]*ast.File{}}
	err := fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".alloy") || strings.HasSuffix(p, "_test.alloy") {
			return err
		}
		b, err := fs.ReadFile(std.FS, p)
		if dir := path.Dir(p); dir == "prelude" {
			in.Prelude = append(in.Prelude, parser.ParseFile("std/"+p, b, d))
		} else {
			in.Std[dir] = append(in.Std[dir], parser.ParseFile("std/"+p, b, d))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	in.User[""] = []*ast.File{parser.ParseFile(name, src, d)}
	if d.HasErrors() {
		t.Skip("does not parse: " + d.Diags[0].Msg)
	}
	p := check.Check(in, d)
	if d.HasErrors() {
		t.Skip("does not check: " + d.Diags[0].Msg)
	}
	out := lower.LowerDiag(p, d)
	// Some programs under tests/fail are refused here, by what their first
	// line says.
	if line, _, _ := strings.Cut(string(src), "\n"); d.HasErrors() {
		if want, ok := strings.CutPrefix(line, "// error: "); ok && strings.Contains(d.Diags[0].Msg, want) {
			return
		}
	}
	for _, x := range d.Diags {
		t.Errorf("%s: %s", x.Pos, x.Msg)
	}
	if err := mir.Verify(out); err != nil {
		t.Error(err)
	}
	var a, b strings.Builder
	mir.Dump(out, &a)
	mir.Dump(lower.Lower(p), &b)
	if a.String() != b.String() {
		t.Error("lowering the same program twice gives different MIR")
	}
}

func TestSource(t *testing.T) {
	var files []string
	for _, pat := range []string{"../examples/*.alloy", "../tests/*.alloy", "../tests/*/*.alloy"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	for _, f := range files {
		t.Run(strings.TrimPrefix(f, "../"), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			fromSource(t, f, src)
		})
	}
	t.Run("features", func(t *testing.T) { fromSource(t, "features.alloy", []byte(features)) })
}

const features = `package main

import "fmt"

type Shape enum {
	Circle(float64)
	Named(string, *Shape)
	Empty
}

func worker(id int, xs []int, out chan string) int {
	out <- fmt.Sprintf("%d:%v", id, xs)
	return len(xs)
}

func take(s own string) {}

func label(s Shape) string {
	return match s {
		Circle(r) if r > 1.0 => "big"
		Named(n, _) => n.clone()
		_ => "other"
	}
}

func run() Result[void] {
	xs := []int{1, 2, 3}
	ch := make(chan string, 8)
	defer fmt.Println("done", len(xs))
	if len(xs) > 1 {
		name := "cond"
		defer fmt.Println(name)
	}
	for i := range 3 {
		s := fmt.Sprintf("%d", i)
		defer fmt.Println(s)
	}
	scope {
		t := go worker(1, xs, ch.clone())
		go func() {
			ch <- "lit"
		}()
		fmt.Println(t.wait())
	}
	close(ch)
	for v := range ch {
		fmt.Println(v)
	}
	total := 0
	add := func(n int) { total += n }
	for i, x := range xs {
		add(x * i / (i + 1))
	}
	k := 3
	mul := own func(x int) int { return x * k }
	m := map[string]int{"a": 1}
	m["b"] += mul(total)
	for key, val := range m {
		fmt.Println(key, val)
	}
	sh := Shape.Named("x", box(Shape.Circle(2.0)))
	fmt.Println(label(sh), xs[1:], sh)
	match move(sh) {
		Named(n, inner) => take(n)
		_ => {}
	}
	switch {
	case total > 2:
		return Err(errorf("too much: %d", total))
	}
	return Ok()
}

func main() Result[void] {
	run()?
	return Ok()
}
`
