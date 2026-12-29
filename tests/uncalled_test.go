package tests

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/driver"
)

// check runs alloyc check on a directory or file and returns its errors.
func check(input string) (string, error) {
	var out strings.Builder
	err := driver.Check(driver.Options{Input: input, Stdout: &out, Stderr: &out})
	return out.String(), err
}

// uses is the body of a function that uses a moved value.
const uses = "{\n\ta := []int{1}\n\tb := a\n\treturn len(a) + len(b)\n}\n"

// alloyc check finds the errors of moves and borrows in functions that main
// doesn't need, and in packages without a main.
func TestCheckUncalled(t *testing.T) {
	const moved = `error: use of moved value "a"`
	const program = "package main\n\nfunc main() {}\n\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		input string
		want  []string // the start of each error, in order
	}{
		{"function", map[string]string{"m.alloy": program + "func f() int " + uses}, "", []string{"m.alloy:8:2: " + moved}},
		{"in a file", map[string]string{"m.alloy": program + "func f() int " + uses}, "m.alloy", []string{"m.alloy:8:2: " + moved}},
		{"method", map[string]string{"m.alloy": program + "type T struct{ n int }\n\nfunc (t T) f() int " + uses}, "", []string{"m.alloy:10:2: " + moved}},
		{"called by an uncalled one", map[string]string{"m.alloy": program + "func f() int { return g() }\n\nfunc g() int " + uses}, "", []string{"m.alloy:10:2: " + moved}},
		{"generic, used by an uncalled one", map[string]string{"m.alloy": program + "func f() int { return g(1) }\n\nfunc g[T any](x T) int " + uses}, "", []string{"m.alloy:10:2: " + moved}},
		{"interface parameter", map[string]string{"m.alloy": program + "type I interface { n() int }\n\ntype T struct{}\n\nfunc (t T) n() int { return 1 }\n\nfunc f() int { return g(T{}) }\n\nfunc g(x I) int " + uses}, "", []string{"m.alloy:16:2: " + moved}},
		{"closure", map[string]string{"m.alloy": program + "func f() {\n\tg := func() int " + uses + "\t_ = g()\n}\n"}, "", []string{"m.alloy:9:2: " + moved}},
		{"task", map[string]string{"m.alloy": program + "func f() {\n\txs := []int{1}\n\tt := go func() { xs.append(2) }()\n\txs.append(3)\n\tt.wait()\n}\n"}, "", []string{`m.alloy:8:4: error: cannot change "xs"`, `m.alloy:8:11: error: cannot change "xs"`}},
		{"two errors", map[string]string{"m.alloy": program + "func f() int " + uses + "\nfunc g() int " + uses}, "", []string{"m.alloy:8:2: " + moved, "m.alloy:14:2: " + moved}},
		{"imported", map[string]string{
			"m.alloy":     "package main\n\nimport \"./geo\"\n\nfunc main() { geo.One() }\n",
			"geo/g.alloy": "package geo\n\nfunc One() {}\n\nfunc Two() int " + uses,
		}, "", []string{"geo/g.alloy:8:2: " + moved}},
		{"library", map[string]string{"l.alloy": "package lib\n\nfunc Exported() int " + uses + "\nfunc private() int " + uses}, "",
			[]string{"l.alloy:6:2: " + moved, "l.alloy:12:2: " + moved}},
		{"library in a file", map[string]string{"l.alloy": "package lib\n\nfunc F() int " + uses}, "l.alloy", []string{"l.alloy:6:2: " + moved}},
		{"library, dangling", map[string]string{"l.alloy": "package lib\n\nfunc F() &string {\n\ts := \"x\".clone()\n\treturn s\n}\n"}, "",
			[]string{`l.alloy:5:2: error: cannot return a reference to local variable "s"`}},
		{"library, stale", map[string]string{"l.alloy": "package lib\n\ntype Buf struct{ text string }\n\nfunc (b mut Buf) Cut() int {\n\thead := b.text[0:1]\n\tb.text = \"\"\n\treturn len(head)\n}\n"}, "",
			[]string{`l.alloy:7:2: error: cannot change "b.text" while "head" still refers to it`}},
		{"library of two packages", map[string]string{
			"l.alloy":     "package lib\n\nimport \"./sub\"\n\nfunc F() int { return sub.One() }\n",
			"sub/s.alloy": "package sub\n\nfunc One() int { return 1 }\n\nfunc Two() int " + uses,
		}, "", []string{"sub/s.alloy:8:2: " + moved}},
	} {
		dir := t.TempDir()
		writeTree(t, dir, c.files)
		out, err := check(filepath.Join(dir, c.input))
		var got []string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, ": error: ") {
				got = append(got, filepath.ToSlash(strings.TrimPrefix(l, dir+string(filepath.Separator))))
			}
		}
		ok := err == driver.ErrDiagnostics && len(got) == len(c.want)
		for i := 0; ok && i < len(got); i++ {
			ok = strings.HasPrefix(got[i], c.want[i])
		}
		if !ok {
			t.Errorf("%s: got %v, %q, want %q\n%s", c.name, err, got, c.want, out)
		}
	}
}

// What is right in a program stays right when nothing calls it.
func TestCheckUncalledSound(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"l.alloy": `package lib

import "fmt"

type Shape interface { Area() int }
type Square struct { side int }
type File struct { name string; open bool }
type Token struct { text &string }
type Lexer struct { src &string; pos int }

func (s Square) Area() int { return s.side * s.side }
func (f mut File) drop() { f.open = false }
func (f own File) Close() {}

func New(src string) Lexer { return Lexer{src: src} }

func (l mut Lexer) Next() Option[Token] {
	if l.pos >= len(l.src) { return None }
	l.pos++
	return Some(Token{text: l.src[l.pos - 1:l.pos]})
}

func Max[T ordered](a T, b T) T { if a > b { return a.clone() }; return b.clone() }

func Total(shapes []Shape) int {
	n := 0
	for _, s := range shapes { n += s.Area() }
	return n
}

func Counter() func() int {
	n := 0
	return own func() int { n++; return n }
}

func Words(src string) []string {
	out := []string{}
	l := New(src)
	for {
		match l.Next() {
			Some(t) => out.append(t.text.clone())
			None => return out
		}
	}
}

func Swap(a mut []int, b mut []int) {
	t := replace(a, []int{})
	a.append(b[0])
	b.append(Max(t[0], 1))
}

func Print(names own []string) {
	ch := make(chan string, 1)
	t := go func() { for s := range ch { fmt.Println(s) } }()
	for _, s := range move(names) { ch <- s }
	close(ch)
	t.wait()
}
`})
	if out, err := check(dir); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// A module's own packages are checked in full, however they are imported. What
// it requires is checked where that is developed.
func TestCheckUncalledModules(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"app/alloy.mod":    "module example.com/ann/app\n\nrequire example.com/bob/tables v1.0.0\n\nreplace example.com/bob/tables => ../tables\n",
		"app/main.alloy":   "package main\n\nimport (\n\t\"example.com/ann/app/geo\"\n\t\"example.com/bob/tables\"\n)\n\nfunc main() { geo.One(); tables.One() }\n",
		"app/geo/g.alloy":  "package geo\n\nfunc One() {}\n",
		"tables/alloy.mod": "module example.com/bob/tables\n",
		"tables/t.alloy":   "package tables\n\nfunc One() {}\n\nfunc Two() int " + uses,
	})
	app, tables := filepath.Join(dir, "app"), filepath.Join(dir, "tables")
	if out, err := check(app); err != nil {
		t.Errorf("a function of a dependency that isn't used: %v\n%s", err, out)
	}
	if out, err := check(tables); err == nil || !strings.Contains(out, "t.alloy:8:2: error: use of moved value") {
		t.Errorf("the dependency itself: %v\n%s", err, out)
	}
	writeTree(t, dir, map[string]string{"app/geo/g.alloy": "package geo\n\nfunc One() {}\n\nfunc Two() int " + uses})
	if out, err := check(app); err == nil || !strings.Contains(out, "g.alloy:8:2: error: use of moved value") {
		t.Errorf("another package of the module: %v\n%s", err, out)
	}
	writeTree(t, dir, map[string]string{
		"app/geo/g.alloy": "package geo\n\nfunc One() {}\n",
		"tables/t.alloy":  "package tables\n\nfunc One() int " + uses,
		"app/main.alloy":  "package main\n\nimport \"example.com/bob/tables\"\n\nfunc main() {}\n\nfunc f() int { return tables.One() }\n",
	})
	if out, err := check(app); err == nil || !strings.Contains(out, "t.alloy:6:2: error: use of moved value") {
		t.Errorf("a function of a dependency that is used: %v\n%s", err, out)
	}
}
