package parser

import "github.com/anicoll/alloy/lang/ast"

// TokenKind is the class of a Token.
type TokenKind int

const (
	TokOp TokenKind = iota // operators, punctuation and keywords
	TokIdent
	TokNumber
	TokString
	TokRune
)

// Token is one token of the source, for editor tools. Line and Col count from 1,
// Col in bytes.
type Token struct {
	Kind      TokenKind
	Text      string
	Line, Col int
}

// Scan splits src into tokens, without the semicolons that are inserted and
// without comments. Errors are ignored.
func Scan(src []byte) []Token {
	var out []Token
	for _, t := range lex("", src, func(ast.Pos, string, ...any) {}) {
		if t.auto || t.kind == tEOF {
			continue
		}
		k := TokOp
		switch t.kind {
		case tIdent:
			k = TokIdent
		case tInt, tFloat:
			k = TokNumber
		case tString:
			k = TokString
		case tRune:
			k = TokRune
		}
		out = append(out, Token{k, t.text, t.line, t.col})
	}
	return out
}

// Keywords lists the reserved words.
func Keywords() []string {
	var out []string
	for k := range keywords {
		out = append(out, k)
	}
	return out
}
