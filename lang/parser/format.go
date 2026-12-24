package parser

import (
	"errors"
	"slices"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
)

// Format lays a source file out in the standard way. It keeps the author's line
// breaks and comments, and changes only indentation, spacing and blank lines,
// so it works from the tokens and not from the tree. A result that would not
// scan back to the same tokens is refused.

// item is a token or a comment with the white space in front of it.
type item struct {
	text    string
	comment bool
	op      bool // operator, punctuation or keyword
	lines   int  // newlines in the gap before it
	gap     string
}

// Format returns src laid out, or the file's syntax errors.
func Format(path string, src []byte, d *diag.List) ([]byte, error) {
	before := len(d.Diags)
	ParseFile(path, src, d)
	if len(d.Diags) > before {
		return nil, errors.New("syntax errors")
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(src), "\uFEFF"), "\r\n", "\n")
	toks := scanTokens(path, text)
	out := render(items(text, toks))
	if !sameTokens(toks, scanTokens(path, out)) {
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
func items(text string, toks []token) []item {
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
	for _, t := range toks {
		if t.auto || t.kind == tEOF {
			continue
		}
		at := starts[t.line-1] + t.col - 1
		gap, n := gapUpTo(at)
		out = append(out, item{text: t.text, op: t.kind == tOp, lines: n, gap: gap})
		end = at + len(t.text)
	}
	gapUpTo(len(text))
	return out
}

// open is a bracket not yet closed.
type open struct {
	bracket string
	line    int
	cases   bool // the braces of a switch or select
	inCase  bool // past its first label
	aligned bool // a struct or a group, where manual alignment stays
	indent  int  // of the lines inside
}

var binaryOps = map[string]bool{}
var assignOps = map[string]bool{}
var spacedWords = map[string]bool{}
var blockWords = map[string]bool{}

func init() {
	for _, s := range strings.Fields("if for switch select func struct interface scope else") {
		blockWords[s] = true
	}
	for _, s := range strings.Fields(":= = == != <= >= < > && || => += -= *= /= %= &= |= ^= <<= >>= &^=") {
		assignOps[s] = true
	}
	for _, s := range strings.Fields("+ - * / % & | ^ << >> &^ < > <- == != <= >= && ||") {
		binaryOps[s] = true
	}
	for _, s := range strings.Fields("if for switch return go defer case var type const package import range else select") {
		spacedWords[s] = true
	}
}

func render(its []item) string {
	var b strings.Builder
	var stack []open
	line := 0
	keyword := "" // the last switch, select or struct still waiting for its brace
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
				line++
				b.WriteByte('\n')
				if it.lines > 1 && !closing && prev.text != "{" && prev.text != "(" {
					b.WriteByte('\n')
				}
			}
			indent := 0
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
			b.WriteString(strings.Repeat("\t", max(indent, 0)))
		} else {
			aligned := len(stack) > 0 && stack[len(stack)-1].aligned
			switch {
			case it.text == "{" && !it.comment && opensBlock(its, i):
				b.WriteByte(' ')
			default:
				b.WriteString(space(prev, it, aligned))
			}
		}
		b.WriteString(it.text)
		if !it.comment && it.op {
			switch it.text {
			case "switch", "select", "struct":
				keyword = it.text
			case "(", "[", "{":
				o := open{bracket: it.text, line: line}
				if it.text == "{" && keyword != "" {
					o.cases = keyword != "struct"
					o.aligned = keyword == "struct"
					keyword = ""
				}
				o.aligned = o.aligned || it.text == "(" && i > 0 && (its[i-1].text == "const" || its[i-1].text == "type")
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
	b.WriteByte('\n')
	return b.String()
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
	return prev.op && (binaryOps[prev.text] || prev.text == "=" || prev.text == ":=" || prev.text == ".")
}

// opensBlock reports whether the "{" at i ends a line that starts a block, so
// that a space goes before it. A composite literal keeps what was written.
func opensBlock(its []item, i int) bool {
	if i+1 < len(its) && its[i+1].lines == 0 && !its[i+1].comment {
		return false
	}
	for j := i - 1; j >= 0; j-- {
		if its[j].op && blockWords[its[j].text] || its[j].text == "match" || its[j].text == "enum" {
			return true
		}
		if its[j].lines > 0 {
			break
		}
	}
	return false
}

// space is what goes between two things on one line.
func space(prev, it item, aligned bool) string {
	keep := func() string {
		if it.gap == "" {
			return ""
		}
		if aligned && len(it.gap) > 1 && !strings.ContainsAny(it.gap, "\n") {
			return it.gap
		}
		return " "
	}
	if it.comment {
		if strings.Trim(it.gap, " ") == "" && len(it.gap) > 1 {
			return it.gap // comments lined up by hand stay so
		}
		return " "
	}
	if prev.comment {
		return " "
	}
	t, p := it.text, prev.text
	if it.op {
		switch t {
		case ",", ")", "]":
			return ""
		case ";":
			if p != "for" {
				return ""
			}
			return " "
		case ".":
			if p != "case" && p != "return" {
				return ""
			}
		case ":":
			return ""
		case "++", "--":
			return ""
		case "}":
			if prev.op && p == "{" {
				return ""
			}
		case "{":
			if prev.op && (p == ")" || p == "else") {
				return " "
			}
		case "else":
			return " "
		}
		if assignOps[t] {
			return " "
		}
	}
	if prev.op {
		switch {
		case p == "(" || p == "[" || p == ".":
			return ""
		case p == "," || p == ";" || assignOps[p]:
			return " "
		case spacedWords[p]:
			return " "
		}
	}
	return keep()
}
