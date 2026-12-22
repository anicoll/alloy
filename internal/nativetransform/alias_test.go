package nativetransform

import (
	"strings"
	"testing"
)

// An alias made by `var x = y` or in a statement header is followed like
// `x := y`; missing it reported a use after release as clean (#121).
func TestDeclAndHeaderAliasesAreObserved(t *testing.T) {
	src := []byte(`package main

var sink byte

func main() {
	b := make([]byte, 8)
	var x = b
	sink = x[0]
	if d := b; len(d) > 0 {
		sink = d[0]
	} else if e := b[1:]; len(e) > 0 {
		sink = e[0]
	}
	switch f := b; len(f) {
	default:
	}
	for g, i := b, 0; i < 1; i++ {
		sink = g[0]
	}
}
`)
	res := Transform(src, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	for _, name := range []string{"x", "d", "e", "g"} {
		if !strings.Contains(code, "LoadValue("+name+",") {
			t.Errorf("accesses through %s are not observed:\n%s", name, code)
		}
	}
}
