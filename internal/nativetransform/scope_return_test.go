package nativetransform

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// A function-scope release must precede a trailing return, or the
// instrumented function has no terminating statement and does not compile.
func TestScopeReleaseStaysBeforeTrailingReturn(t *testing.T) {
	src := `package main

func build(n int) [][]byte {
	words := [][]byte{[]byte("a")}
	out := make([][]byte, n)
	for i := range out {
		out[i] = words[0]
	}
	return out
}

func main() { _ = build(2) }
`
	o := DefaultOptions()
	o.Filename = "main.go"
	r := Transform([]byte(src), o)
	code := string(r.Code)
	if _, err := parser.ParseFile(token.NewFileSet(), "x.go", code, 0); err != nil {
		t.Fatal(err)
	}
	body := code[strings.Index(code, "func build"):]
	body = body[:strings.Index(body, "func main")]
	rel, ret := strings.LastIndex(body, "ReleaseValue(words"), strings.LastIndex(body, "return out")
	if rel < 0 || ret < 0 || rel > ret {
		t.Fatalf("release of words must come before the trailing return:\n%s", body)
	}
	if strings.HasSuffix(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), "}")), ")") {
		t.Fatalf("function must end with its return:\n%s", body)
	}
}
