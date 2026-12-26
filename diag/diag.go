// Package diag collects compiler errors and warnings. Warnings (for example
// use of a deprecated function) are reported but never fail a build.
package diag

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/anicoll/alloy/ast"
)

type Diag struct {
	Pos  ast.Pos
	Msg  string
	Help string
}

type List struct {
	Diags    []Diag
	Warnings []Diag
	// Source gives the text of a file, so that the line in error can be shown.
	Source func(file string) ([]byte, bool)
}

func (l *List) Errorf(pos ast.Pos, format string, args ...any) *Diag {
	l.Diags = append(l.Diags, Diag{Pos: pos, Msg: fmt.Sprintf(format, args...)})
	return &l.Diags[len(l.Diags)-1]
}

// Warnf records a warning. Identical warnings at the same position are kept
// once: a generic function is checked once per instantiation.
func (l *List) Warnf(pos ast.Pos, format string, args ...any) {
	w := Diag{Pos: pos, Msg: fmt.Sprintf(format, args...)}
	for _, d := range l.Warnings {
		if d.Pos == w.Pos && d.Msg == w.Msg {
			return
		}
	}
	l.Warnings = append(l.Warnings, w)
}

func (l *List) HasErrors() bool   { return len(l.Diags) > 0 }
func (l *List) HasWarnings() bool { return len(l.Warnings) > 0 }

// Print writes the errors in source order without duplicates.
func (l *List) Print(w io.Writer) { l.print(w, l.Diags, "error:") }

// PrintWarnings writes the warnings in source order without duplicates.
func (l *List) PrintWarnings(w io.Writer) { l.print(w, l.Warnings, "warning:") }

func (l *List) print(w io.Writer, diags []Diag, kind string) {
	ds := append([]Diag(nil), diags...)
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i].Pos, ds[j].Pos
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	var last string
	c := colours(w)
	for _, d := range ds {
		s := fmt.Sprintf("%s%s:%s %s%s%s %s\n", c.bold, Escape(d.Pos.String()), c.off, c.red, kind, c.off, Escape(d.Msg))
		s += l.excerpt(d.Pos, c)
		if d.Help != "" {
			s += "    " + c.cyan + "help:" + c.off + " " + Escape(d.Help) + "\n"
		}
		if s != last {
			io.WriteString(w, s)
		}
		last = s
	}
}

type palette struct{ bold, red, cyan, off string }

// colours is empty unless w is a terminal and NO_COLOR is unset.
func colours(w io.Writer) palette {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return palette{}
	}
	if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return palette{}
	}
	return palette{"\x1b[1m", "\x1b[1;31m", "\x1b[36m", "\x1b[0m"}
}

// excerpt is the source line of pos with a caret under its column.
func (l *List) excerpt(pos ast.Pos, c palette) string {
	if l.Source == nil {
		return ""
	}
	src, ok := l.Source(pos.File)
	if !ok {
		return ""
	}
	lines := strings.Split(string(src), "\n")
	if pos.Line < 1 || pos.Line > len(lines) {
		return ""
	}
	line := strings.TrimRight(lines[pos.Line-1], "\r")
	at := min(max(pos.Col-1, 0), len(line))
	// The padding keeps the tabs, so that the caret lines up.
	pad := strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return ' '
	}, Escape(line[:at]))
	return fmt.Sprintf("    %s\n    %s%s^%s\n", Escape(line), pad, c.red, c.off)
}

// Escape writes control characters, and those that reorder a line on screen, as
// \x1b or \u202e, so that a source file can't drive the terminal that shows it.
// Tabs and line breaks stay.
func Escape(s string) string {
	hidden := func(r rune) bool {
		return r != '\t' && r != '\n' && (unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069)
	}
	if utf8.ValidString(s) && strings.IndexFunc(s, hidden) < 0 {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		bad := r == utf8.RuneError && n == 1 // a stray byte
		if bad {
			r = rune(s[0])
		}
		s = s[n:]
		switch {
		case !bad && !hidden(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
