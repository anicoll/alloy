// Package doc finds what is written about a declaration: its signature and the
// comment above it. alloyc doc and the language server use it.
package doc

import (
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/parser"
)

// Signature is a declaration without its body, as source.
func Signature(d ast.Decl) string {
	switch x := d.(type) {
	case *ast.FuncDecl:
		c := *x
		c.Body = nil
		d = &c
	}
	s := parser.Print(&ast.File{Decls: []ast.Decl{d}})
	return strings.TrimSpace(strings.TrimPrefix(s, "package \n"))
}

// Comment is the block of // lines right above line (counting from 1), without
// the slashes. With none above, it is the comment at the end of the line.
func Comment(src []byte, line int) string {
	return CommentLines(strings.Split(string(src), "\n"), line)
}

// CommentLines is Comment for a source already split into lines.
func CommentLines(lines []string, line int) string {
	if line < 1 || line > len(lines) {
		return ""
	}
	first := line - 1
	for first > 0 && strings.HasPrefix(strings.TrimSpace(lines[first-1]), "//") {
		first--
	}
	var out []string
	for _, l := range lines[first : line-1] {
		l = strings.TrimPrefix(strings.TrimSpace(l), "//")
		out = append(out, strings.TrimRight(strings.TrimPrefix(l, " "), " \r"))
	}
	if len(out) == 0 {
		// A trailing comment, unless the "//" is inside a string.
		if i := strings.LastIndex(lines[line-1], "//"); i > 0 && strings.Count(lines[line-1][:i], `"`)%2 == 0 {
			return strings.TrimSpace(lines[line-1][i+2:])
		}
	}
	return strings.Join(out, "\n")
}
