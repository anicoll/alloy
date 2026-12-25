package parser

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/anicoll/alloy/lang/ast"
)

type kind uint8

const (
	tEOF kind = iota
	tOp       // operators, punctuation and keywords
	tIdent
	tInt
	tFloat
	tString
	tRune
)

type token struct {
	kind      kind
	text      string // source text; ";" for inserted semicolons
	str       string // decoded string
	r         rune   // decoded rune
	line, col int
	auto      bool // semicolon inserted at a newline or EOF
}

var keywords = map[string]bool{}

func init() {
	for _, k := range strings.Fields("break case chan const continue default defer else enum extern for func go if import interface map match mut own package range return scope select struct switch type var") {
		keywords[k] = true
	}
}

// operators, longest first
var operators = strings.Fields(`&^= <<= >>= ... && || <- ++ -- == != <= >= := => .. += -= *= /= %= &= |= ^= << >> &^
+ - * / % & | ^ < > = ! ( ) [ ] { } , ; . : ?`)

type lexer struct {
	src       []byte
	off       int
	line      int
	lineStart int
	toks      []token
	semi      bool // a newline here inserts a semicolon
	errf      func(line, col int, format string, args ...any)
}

func (l *lexer) col() int { return l.off - l.lineStart + 1 }

func (l *lexer) peek(n int) byte {
	if l.off+n < len(l.src) {
		return l.src[l.off+n]
	}
	return 0
}

func (l *lexer) newline() { l.line++; l.lineStart = l.off + 1 }

func (l *lexer) emit(t token) {
	l.toks = append(l.toks, t)
	switch t.kind {
	case tIdent, tInt, tFloat, tString, tRune:
		l.semi = true
	case tOp:
		switch t.text {
		case "break", "continue", "return", "++", "--", ")", "]", "}", "?":
			l.semi = true
		default:
			l.semi = false
		}
	}
}

// dotContinues reports whether the next thing after offset i, skipping blanks and
// comments, is ".name", which continues the expression of the previous line.
func (l *lexer) dotContinues(i int) bool {
	s := l.src
	for i < len(s) {
		switch {
		case s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n':
			i++
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case s[i] == '/' && i+1 < len(s) && s[i+1] == '*':
			end := bytes.Index(s[i+2:], []byte("*/"))
			if end < 0 {
				return false
			}
			i += end + 4
		case s[i] == '.':
			r, _ := utf8.DecodeRune(s[i+1:])
			return isLetter(r)
		default:
			return false
		}
	}
	return false
}

// atNewline is called at a line break that starts at offset l.off.
func (l *lexer) atNewline() {
	if l.semi && !l.dotContinues(l.off) {
		l.emit(token{kind: tOp, text: ";", line: l.line, col: l.col(), auto: true})
	}
}

func isLetter(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

func (l *lexer) run() {
	l.line = 1
	if strings.HasPrefix(string(l.src), "\uFEFF") {
		l.off, l.lineStart = 3, 3
	}
	for l.off < len(l.src) {
		c := l.src[l.off]
		switch {
		case c == '\n':
			l.atNewline()
			l.newline()
			l.off++
		case c == ' ' || c == '\t' || c == '\r':
			l.off++
		case c == '/' && l.peek(1) == '/':
			for l.off < len(l.src) && l.src[l.off] != '\n' {
				l.off++
			}
		case c == '/' && l.peek(1) == '*':
			l.blockComment()
		case isDigit(c) || c == '.' && isDigit(l.peek(1)):
			l.number()
		case c == '"' || c == '\'':
			l.quoted(c)
		case c == '`':
			l.raw()
		default:
			r, n := utf8.DecodeRune(l.src[l.off:])
			if isLetter(r) {
				l.ident()
				continue
			}
			l.operator(r, n)
		}
	}
	l.atNewline()
	l.emit(token{kind: tEOF, line: l.line, col: l.col()})
}

func (l *lexer) blockComment() {
	end := bytes.Index(l.src[l.off+2:], []byte("*/"))
	stop := len(l.src)
	if end >= 0 {
		stop = l.off + 2 + end + 2
	} else {
		l.errf(l.line, l.col(), "comment is not closed")
	}
	broke := false
	for ; l.off < stop; l.off++ {
		if l.src[l.off] == '\n' {
			if !broke {
				// like a newline at the comment
				if l.semi && !l.dotContinues(stop) {
					l.emit(token{kind: tOp, text: ";", line: l.line, col: l.col(), auto: true})
				}
				broke = true
			}
			l.newline()
		}
	}
}

func (l *lexer) ident() {
	start, col := l.off, l.col()
	for l.off < len(l.src) {
		r, n := utf8.DecodeRune(l.src[l.off:])
		if !isLetter(r) && !unicode.IsDigit(r) {
			break
		}
		l.off += n
	}
	s := string(l.src[start:l.off])
	k := tIdent
	if keywords[s] {
		k = tOp
	}
	l.emit(token{kind: k, text: s, line: l.line, col: col})
}

func (l *lexer) operator(r rune, n int) {
	for _, op := range operators {
		if op[0] == byte(r) && l.off+len(op) <= len(l.src) && string(l.src[l.off:l.off+len(op)]) == op {
			l.emit(token{kind: tOp, text: op, line: l.line, col: l.col()})
			l.off += len(op)
			return
		}
	}
	if r == utf8.RuneError && n == 1 {
		l.errf(l.line, l.col(), "source is not valid UTF-8")
	} else {
		l.errf(l.line, l.col(), "unexpected character %q", r)
	}
	l.off += n
}

// afterOperand reports whether a ".5" here is a tuple index and not a float.
func (l *lexer) afterOperand() bool {
	if len(l.toks) == 0 {
		return false
	}
	t := l.toks[len(l.toks)-1]
	switch t.kind {
	case tIdent:
		return true
	case tInt:
		return len(l.toks) > 1 && l.toks[len(l.toks)-2].text == "."
	case tOp:
		return t.text == ")" || t.text == "]" || t.text == "}" || t.text == "?"
	}
	return false
}

func (l *lexer) number() {
	start, col := l.off, l.col()
	if l.src[l.off] == '.' && l.afterOperand() {
		l.operator('.', 1)
		return
	}
	digits := func() {
		for l.off < len(l.src) && (isDigit(l.src[l.off]) || l.src[l.off] == '_') {
			l.off++
		}
	}
	if n := len(l.toks); n > 0 && l.toks[n-1].kind == tOp && l.toks[n-1].text == "." {
		digits()
		l.emit(token{kind: tInt, text: string(l.src[start:l.off]), line: l.line, col: col})
		return
	}
	isFloat := false
	hex := l.src[l.off] == '0' && (l.peek(1)|0x20) == 'x'
	for l.off < len(l.src) {
		c := l.src[l.off]
		switch {
		case (c|0x20) == 'e' && !hex || (c|0x20) == 'p' && hex:
			isFloat = true
			l.off++
			if s := l.peek(0); s == '+' || s == '-' {
				l.off++
			}
		case c == '.' && l.peek(1) != '.' && !isFloat:
			isFloat = true
			l.off++
		case c == '_' || isDigit(c) || (c|0x20) >= 'a' && (c|0x20) <= 'z':
			l.off++
		default:
			goto done
		}
	}
done:
	s := string(l.src[start:l.off])
	k := tInt
	var err error
	if isFloat {
		k = tFloat
		clean := strings.ReplaceAll(s, "_", "")
		if strings.Contains(s, "__") || strings.HasSuffix(s, "_") {
			err = strconv.ErrSyntax
		} else {
			_, err = strconv.ParseFloat(clean, 64)
		}
	} else {
		_, err = strconv.ParseUint(s, 0, 64)
	}
	if errors.Is(err, strconv.ErrSyntax) {
		if _, err := strconv.ParseFloat(strings.TrimSuffix(s, "i"), 64); err == nil && strings.HasSuffix(s, "i") {
			l.errf(l.line, col, "there are no complex numbers, so %q has no meaning", s)
		} else {
			l.errf(l.line, col, "malformed number %q", s)
		}
	}
	l.emit(token{kind: k, text: s, line: l.line, col: col})
}

func (l *lexer) quoted(q byte) {
	start, col := l.off, l.col()
	l.off++
	var sb strings.Builder
	n := 0
	var first rune
	closed := false
	for l.off < len(l.src) && l.src[l.off] != '\n' {
		if l.src[l.off] == q {
			l.off++
			closed = true
			break
		}
		// an escape is at most 10 bytes long
		end := min(l.off+12, len(l.src))
		rest := string(l.src[l.off:end])
		r, multi, tail, err := strconv.UnquoteChar(rest, q)
		size := len(rest) - len(tail)
		if err != nil {
			l.errf(l.line, l.col(), "invalid escape sequence")
			r, multi, size = '?', false, 1
			if l.src[l.off] == '\\' && l.off+1 < len(l.src) && l.src[l.off+1] != '\n' {
				size = 2
			}
		} else if r == utf8.RuneError && size == 1 {
			l.errf(l.line, l.col(), "source is not valid UTF-8")
		}
		l.off += size
		if n == 0 {
			first = r
		}
		n++
		if r < utf8.RuneSelf || !multi {
			sb.WriteByte(byte(r))
		} else {
			sb.WriteRune(r)
		}
	}
	t := token{kind: tString, text: string(l.src[start:l.off]), line: l.line, col: col}
	switch {
	case !closed && q == '"':
		l.errf(l.line, col, "string is not closed")
		t.text += `"`
	case !closed:
		l.errf(l.line, col, "rune literal is not closed")
		t.text += "'"
	case q == '\'' && n != 1:
		l.errf(l.line, col, "rune literal must hold exactly one character")
	}
	if q == '\'' {
		t.kind, t.r = tRune, first
	} else {
		t.str = sb.String()
	}
	l.emit(t)
}

func (l *lexer) raw() {
	start, col, line := l.off, l.col(), l.line
	for l.off++; l.off < len(l.src) && l.src[l.off] != '`'; l.off++ {
		if l.src[l.off] == '\n' {
			l.newline()
		}
	}
	body := string(l.src[start+1 : l.off])
	if l.off < len(l.src) {
		l.off++
	} else {
		l.errf(line, col, "raw string is not closed")
	}
	l.emit(token{kind: tString, text: "`" + body + "`", str: strings.ReplaceAll(body, "\r", ""), line: line, col: col})
}

func lex(path string, src []byte, errf func(ast.Pos, string, ...any)) []token {
	l := &lexer{src: src, errf: func(line, col int, format string, args ...any) {
		errf(ast.Pos{File: path, Line: line, Col: col}, format, args...)
	}}
	l.run()
	return l.toks
}
