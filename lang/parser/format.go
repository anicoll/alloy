package parser

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
)

// Format lays a source file out in the one standard way. It keeps the author's
// line breaks and comments, and changes only indentation, spacing, alignment
// and blank lines, so it works from the tokens; the parser says what each
// ambiguous token is. A result that would not scan back to the same tokens is
// refused.
//
// The one thing left to the author is the space around an arithmetic operator
// and a slice colon, which may be left out on both sides to show what binds
// tighter, as gofmt does: a*b + c, x[i+1 : n].

// item is a token or a comment with the white space in front of it.
type item struct {
	text    string
	comment bool
	op      bool // operator, punctuation or keyword
	role    role
	lines   int // newlines in the gap before it
	gap     string
}

// Format returns src laid out, or the file's syntax errors.
func Format(path string, src []byte, d *diag.List) ([]byte, error) {
	text := strings.ReplaceAll(strings.TrimPrefix(string(src), "\uFEFF"), "\r\n", "\n")
	before := len(d.Diags)
	p := &parser{path: path, d: d}
	p.toks = lex(path, []byte(text), p.errorf)
	p.roles = make([]role, len(p.toks))
	if p.nerr >= maxErrors {
		p.i = len(p.toks) - 1
	}
	p.file()
	if len(d.Diags) > before {
		return nil, errors.New("syntax errors")
	}
	out := render(items(text, p.toks, p.roles))
	if !sameTokens(p.toks, scanTokens(path, out)) {
		return nil, errors.New("alloyc fmt: internal error: formatting " + path + " would change its meaning")
	}
	return []byte(out), nil
}

func scanTokens(path, text string) []token {
	return lex(path, []byte(text), func(ast.Pos, string, ...any) {})
}

func sameTokens(a, b []token) bool {
	return slices.EqualFunc(a, b, func(x, y token) bool {
		return x.kind == y.kind && x.text == y.text && x.auto == y.auto
	})
}

// items splits the source into tokens and comments.
func items(text string, toks []token, roles []role) []item {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	var out []item
	end := 0
	// gapUpTo takes the comments in text[end:to] and returns the white space
	// left before what follows.
	gapUpTo := func(to int) (string, int) {
		from := end
		for i := end; i < to; {
			var stop int
			switch {
			case strings.HasPrefix(text[i:], "//"):
				if n := strings.IndexByte(text[i:], '\n'); n >= 0 {
					stop = i + n
				} else {
					stop = len(text)
				}
			case strings.HasPrefix(text[i:], "/*"):
				stop = i + 2 + strings.Index(text[i+2:], "*/") + 2
			default:
				i++
				continue
			}
			gap := text[from:i]
			out = append(out, item{text: strings.TrimRight(text[i:stop], " \t"), comment: true, lines: strings.Count(gap, "\n"), gap: gap})
			i, from = stop, stop
		}
		gap := text[from:to]
		return gap, strings.Count(gap, "\n")
	}
	for i, t := range toks {
		if t.auto || t.kind == tEOF {
			continue
		}
		at := starts[t.line-1] + t.col - 1
		gap, n := gapUpTo(at)
		out = append(out, item{text: t.text, op: t.kind == tOp, role: roles[i], lines: n, gap: gap})
		end = at + len(t.text)
	}
	gapUpTo(len(text))
	return out
}

// open is a bracket not yet closed.
type open struct {
	bracket string
	line    int
	cases   bool   // the braces of a switch or select
	inCase  bool   // past its first label
	table   string // "struct", "const" or "lit": lines inside are aligned
	indent  int    // of the lines inside
}

// row is one output line, split where alignment pads it.
type row struct {
	indent int
	cells  []string
}

var blockWords = map[string]bool{}
var spacedOps = map[string]bool{}
var tightOps = map[string]bool{}

func init() {
	for _, s := range strings.Fields("struct enum interface") {
		blockWords[s] = true
	}
	// always a space on both sides
	for _, s := range strings.Fields(":= = == != <= >= < > && || => += -= *= /= %= &= |= ^= <<= >>= &^= <-") {
		spacedOps[s] = true
	}
	// spaced on both sides or on neither, as written
	for _, s := range strings.Fields("+ - * / % & | ^ << >> &^") {
		tightOps[s] = true
	}
}

func render(its []item) string {
	var rows []row
	var cur strings.Builder
	var cells []string
	indent := 0
	var stack []open
	line := 0
	keyword := ""  // the last switch, select or struct still waiting for its brace
	split := false // a cell of this row ends before the next thing
	plain := true  // nothing on this row spans lines
	lineStart := 0 // index of the first item of this row
	flush := func() {
		cells = append(cells, cur.String())
		if !plain {
			cells = []string{strings.Join(cells, " ")}
		}
		rows = append(rows, row{indent, cells})
		cur.Reset()
		cells, plain, split = nil, true, false
	}
	prev := item{}
	for i, it := range its {
		closing := !it.comment && (it.text == ")" || it.text == "]" || it.text == "}")
		newline := i == 0 || it.lines > 0
		var popped open
		if closing && len(stack) > 0 {
			popped = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
		if newline {
			if i > 0 {
				flush()
				line++
				if it.lines > 1 && !closing && prev.text != "{" && prev.text != "(" {
					rows = append(rows, row{})
				}
			}
			lineStart = i
			indent = 0
			if n := len(stack); n > 0 {
				top := &stack[n-1]
				indent = top.indent
				label := !it.comment && (it.text == "case" || it.text == "default")
				switch {
				case top.cases && label:
					top.inCase = true
					indent--
				case top.cases && !top.inCase:
					indent--
				case top.cases && it.comment && nextIsLabel(its[i:]):
					indent--
				}
			}
			if closing {
				// The closer lines up with the line that opened it.
				indent = popped.indent - 1
			} else if i > 0 && continues(prev, it) {
				indent++
			} else if isLabel(its[i:]) {
				indent--
			}
			indent = max(indent, 0)
		} else {
			table := ""
			if n := len(stack); n > 0 {
				table = stack[n-1].table
			}
			switch {
			case it.comment && (i+1 == len(its) || its[i+1].lines > 0):
				cells = append(cells, cur.String())
				cur.Reset()
			case split, table == "const" && it.text == "=" && it.op:
				cells = append(cells, cur.String())
				cur.Reset()
			case table == "struct" && !it.comment && prev.text != "," && it.text != "," && onlyNames(its[lineStart:i]):
				cells = append(cells, cur.String())
				cur.Reset()
			default:
				cur.WriteString(space(its, i))
			}
			split = false
			if table == "lit" && it.op && it.text == ":" && i == lineStart+1 && i+1 < len(its) && its[i+1].lines == 0 {
				split = true
			}
		}
		cur.WriteString(it.text)
		if strings.Contains(it.text, "\n") {
			plain = false
		}
		if !it.comment && it.op {
			switch it.text {
			case "switch", "select", "struct":
				keyword = it.text
			case "const":
				if i+1 < len(its) && its[i+1].text == "(" {
					keyword = it.text
				}
			case "(", "[", "{":
				o := open{bracket: it.text, line: line}
				if it.text == "{" && keyword != "" {
					o.cases = keyword != "struct"
					if keyword == "struct" {
						o.table = "struct"
					}
					keyword = ""
				}
				if it.text == "(" && keyword == "const" {
					o.table, keyword = "const", ""
				}
				if it.text == "{" && it.role == roleLit {
					o.table = "lit"
				}
				// One more level per line that opens, however many brackets
				// it opens.
				base := 0
				same := false
				if n := len(stack); n > 0 {
					top := stack[n-1]
					base = top.indent
					same = top.line == line
					if top.cases && !top.inCase {
						base--
					}
				}
				o.indent = base
				if !same {
					o.indent = base + 1
				}
				stack = append(stack, o)
			}
		}
		prev = it
	}
	flush()
	return layout(rows)
}

// layout pads the cells of neighbouring rows into columns and joins them.
func layout(rows []row) string {
	widths := make([][]int, len(rows))
	for i := range rows {
		widths[i] = make([]int, len(rows[i].cells))
	}
	for col := 0; ; col++ {
		any := false
		for i := 0; i < len(rows); {
			if len(rows[i].cells) <= col+1 {
				i++
				continue
			}
			any = true
			j, w := i, 0
			for j < len(rows) && len(rows[j].cells) > col+1 && rows[j].indent == rows[i].indent {
				w = max(w, utf8.RuneCountInString(rows[j].cells[col]))
				j++
			}
			for ; i < j; i++ {
				widths[i][col] = w
			}
		}
		if !any {
			break
		}
	}
	var b strings.Builder
	for i, r := range rows {
		if len(r.cells) > 1 || len(r.cells) == 1 && r.cells[0] != "" {
			for range r.indent {
				b.WriteByte('\t')
			}
		}
		for c, s := range r.cells {
			b.WriteString(s)
			if c+1 < len(r.cells) {
				b.WriteString(strings.Repeat(" ", widths[i][c]-utf8.RuneCountInString(s)+1))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// onlyNames reports whether a line so far is "a" or "a, b".
func onlyNames(its []item) bool {
	for i, it := range its {
		if it.comment || (i%2 == 0) == it.op || i%2 == 1 && it.text != "," {
			return false
		}
	}
	return len(its)%2 == 1
}

func nextIsLabel(rest []item) bool {
	for _, it := range rest {
		if !it.comment {
			return it.text == "case" || it.text == "default"
		}
	}
	return false
}

// isLabel reports whether rest starts with "name:" alone on its line.
func isLabel(rest []item) bool {
	return len(rest) > 2 && !rest[0].op && !rest[0].comment && rest[1].text == ":" && rest[1].lines == 0 && rest[2].lines > 0
}

// continues reports whether a line carries on the expression of the one before.
func continues(prev, it item) bool {
	if it.comment || prev.comment {
		return false
	}
	if it.op && it.text == "." {
		return true
	}
	if !prev.op || prev.role == roleUnary {
		return false
	}
	return tightOps[prev.text] || spacedOps[prev.text] && prev.text != "=>" || prev.text == "."
}

// space is what goes between its[i-1] and its[i] on one line.
func space(its []item, i int) string {
	prev, it := its[i-1], its[i]
	if it.comment || prev.comment {
		return " "
	}
	s := spacing(its, i)
	// Two operators must not run together into another one: "- -x".
	if s == "" && it.op && prev.op && !splits(prev.text, it.text) {
		return " "
	}
	return s
}

// splits reports whether a and b written together scan as a and then b.
func splits(a, b string) bool {
	t := scanTokens("", a+b)
	return len(t) >= 2 && t[0].text == a && t[1].text == b
}

func spacing(its []item, i int) string {
	prev, it := its[i-1], its[i]
	t, p := it.text, prev.text
	op := func(x item, s string) bool { return x.op && x.text == s }

	// What the token on the left decides.
	if prev.op {
		switch {
		case prev.role == roleUnary, prev.role == roleTypeClose && t != "=" && t != ")":
			return ""
		case p == "(" || p == "[" || p == ".":
			return ""
		case p == "{":
			if it.op && t == "}" || prev.role == roleLit {
				return ""
			}
			return " "
		case prev.role == roleSlice:
			return tight(its, i-1)
		case p == ":":
			return " "
		}
	}
	// What the token on the right decides.
	if it.op {
		switch {
		case t == "," || t == ")" || t == "]" || t == "?" || t == "++" || t == "--" || t == ".":
			// "case .x" doesn't exist; a keyword before "." is a field name.
			return ""
		case t == ";":
			if op(prev, "for") || op(prev, ";") {
				return " "
			}
			return ""
		case it.role == roleSlice:
			return tight(its, i)
		case t == ":" || it.role == rolePostfix:
			return ""
		case t == "}":
			if it.role == roleLit {
				return ""
			}
			return " "
		case t == "{":
			switch {
			case it.role == roleLit:
				return ""
			// "struct{}" and "struct{ x int }" on one line
			case prev.op && blockWords[p] && i+1 < len(its) && its[i+1].lines == 0:
				return ""
			}
			return " "
		case t == "(" && it.role == roleAttach:
			return ""
		case t == "[" && it.role == roleAttach:
			if op(prev, "func") {
				return " "
			}
			return ""
		}
	}
	if prev.op {
		if prev.role == rolePattern || spacedOps[p] || p == "," || p == ";" {
			return " "
		}
		if tightOps[p] && prev.role != rolePostfix {
			return tight(its, i-1)
		}
		if p == "]" && it.op && t == "[" {
			return ""
		}
	}
	if it.op {
		if it.role == rolePattern || spacedOps[t] {
			return " "
		}
		if tightOps[t] && it.role != roleUnary {
			return tight(its, i)
		}
	}
	return " "
}

// tight is the space around the arithmetic operator or slice colon at i: none
// if it was written with none on either side.
func tight(its []item, i int) string {
	if its[i].gap == "" && (i+1 >= len(its) || its[i+1].gap == "") {
		return ""
	}
	return " "
}
