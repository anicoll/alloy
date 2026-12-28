package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// output runs docCommand and returns what it writes.
func output(t *testing.T, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	read := func(f **os.File) func() string {
		old := *f
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		*f = w
		text := make(chan string)
		go func() {
			b, _ := io.ReadAll(r)
			text <- string(b)
		}()
		return func() string {
			*f = old
			w.Close()
			return <-text
		}
	}
	out, err := read(&os.Stdout), read(&os.Stderr)
	status = docCommand(args)
	return out(), err(), status
}

const lex = `// Package lex cuts text into tokens.
package lex

type Token struct { Text &string }

type Lexer struct {
	src &string
	pos int
	buf string
}

func New(src string) Lexer { return Lexer{src: src} }

// Next returns the next token.
func (l mut Lexer) Next() Token {
	l.pos++
	return Token{Text: l.src[l.pos - 1:l.pos]}
}

func (l mut Lexer) Reset(src string) { l.src = src }
func (l Lexer) Buffer() &string { return l.buf }
func (l Lexer) Pos() int { return l.pos }
func (l Lexer) hidden() &string { return l.src }

func Longer[T any](a []T, b []T) &[]T { if len(a) > len(b) { return a }; return b }
func Last[T any](a []T, times int) &T { return a[len(a) - 1] }
func three() int { return Last([]int{1, 2, 3}, 1).clone() }
`

func TestDocLends(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	write("lex/lex.alloy", lex)
	lib := filepath.Join(dir, "lex")

	text, _, status := output(t, lib)
	for _, want := range []string{
		"func (l mut Lexer) Next() Token\n    (borrows what l borrows)\n    Next returns the next token.\n",
		"func (l mut Lexer) Reset(src string)\n    (l keeps src)\n",
		"func (l Lexer) Pos() int\n\n",
	} {
		if status != 0 || !strings.Contains(text, want) {
			t.Errorf("status %d, no %q in\n%s", status, want, text)
		}
	}

	const want = "Last: borrows a\nLexer.Buffer: borrows l and what it borrows\nLexer.Next: borrows what l borrows\nLexer.Reset: l keeps src\nNew: borrows src\n"
	list, note, status := output(t, "-lends", lib)
	if list != want || status != 0 {
		t.Errorf("status %d, got\n%swant\n%s", status, list, want)
	}
	if !strings.Contains(note, "as the package doesn't use them itself: Longer\n") {
		t.Errorf("no word of Longer: %q", note)
	}

	old := write("lends.txt", strings.ReplaceAll(list, "\n", "\r\n"))
	if diff, _, status := output(t, "-lends", "-against", old, lib); diff != "" || status != 0 {
		t.Errorf("status %d with no difference:\n%s", status, diff)
	}
	write("lex/lex.alloy", strings.Replace(lex, "return Token{Text: l.src[l.pos - 1:l.pos]}", `l.buf = "x"; return Token{Text: l.buf}`, 1))
	diff, _, status := output(t, "-lends", "-against", old, lib)
	if diff != "- Lexer.Next: borrows what l borrows\n+ Lexer.Next: borrows l and what it borrows\n" || status != 1 {
		t.Errorf("status %d with a difference:\n%s", status, diff)
	}

	write("lex/lex.alloy", strings.Replace(lex, "l.pos++", "l.pos = true", 1))
	if text, _, status := output(t, lib); status != 0 || !strings.Contains(text, "func New(src string) Lexer") {
		t.Errorf("status %d for a package with errors:\n%s", status, text)
	}
	if _, note, status := output(t, "-lends", lib); status != 1 || !strings.Contains(note, "lex.alloy:16:10: error:") {
		t.Errorf("status %d, %q for a package with errors", status, note)
	}

	// What another package can reach though its name is private, several
	// functions on a line, and one name for what all types of a generic lend.
	write("lex/lex.alloy", `package lex

type base struct { src &string }
type Outer struct { base }
func (b mut base) Set(s string) { b.src = s }
func (b base) reset() {}

func F(a string) &string { return a }; func G(b string) int { return len(b) }; func H(c string) &string { return c[1:] }
func Pick[T any](a T, b T, n int) &T { if n > 0 { return a }; return b }
func use(s string) int { return len(Pick([]int{1}, []int{2}, 3)) + len(Pick([]Option[&string]{Some(s[:])}, []Option[&string]{}, 1)) }
`)
	list, note, status = output(t, lib, "-lends")
	if status == 0 {
		t.Errorf("-lends taken as a symbol:\n%s", list)
	}
	for range 5 {
		list, note, status = output(t, "-lends", lib)
		if want := "F: borrows a\nH: borrows c\nPick: borrows a and what it borrows, b and what it borrows\nbase.Set: b keeps s\n"; list != want || status != 0 {
			t.Fatalf("status %d, got\n%swant\n%s%s", status, list, want, note)
		}
	}
	if !strings.Contains(note, "for the types that the package uses them with: Pick\n") {
		t.Errorf("no word of the types of Pick: %q", note)
	}
	if diff, _, status := output(t, "-lends", lib, "-against", old); diff == "" || status != 1 {
		t.Errorf("status %d with -against last:\n%s", status, diff)
	}
	// An imported package is not looked at beyond what this one needs.
	write("lex/lex.alloy", "package lex\n\nimport \"./sub\"\n\nfunc F(a string) &string { sub.One(); return a }\n")
	write("lex/sub/sub.alloy", "package sub\n\nfunc One() {}\nfunc Two() int { a := []int{1}; b := a; return len(a) + len(b) }\n")
	if list, note, status := output(t, "-lends", lib); list != "F: borrows a\n" || status != 0 {
		t.Errorf("status %d, %q for a package that imports one with errors:\n%s", status, list, note)
	}
	for _, args := range [][]string{{"-lends", lib, "F"}, {"-lends", "-against"}, {"-lends", "-all", lib}} {
		if _, note, status := output(t, args...); status != 2 || !strings.Contains(note, "usage:") {
			t.Errorf("%q: status %d, %q", args, status, note)
		}
	}
}
