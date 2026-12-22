package reuse

import (
	"strings"
	"testing"
)

// A type switch declares its variable with no TypesInfo.Defs entry. The
// text inserted before a continue inside it must not bind to that name.
const typeSwitchProgram = `package main

import "fmt"

type E struct{ P *int }

type Rec struct{ P *int }

//go:noinline
func ln() int { return 3 }

func shadowsType(v any) int {
	one, s := 1, 0
	for i := 0; i < 3; i++ {
		r := &Rec{P: &one}
		s += *r.P
		switch Rec := v.(type) {
		case int:
			s += Rec
			continue
		}
	}
	return s
}

func shadowsBuiltin(v any) int {
	one, s := 1, 0
	for i := 0; i < 3; i++ {
		items := make([]E, ln())
		items[0].P = &one
		s += *items[0].P
		switch clear := v.(type) {
		case func([]E):
			_ = clear
			continue
		}
	}
	return s
}

func main() {
	n := 0
	fmt.Println(shadowsType(2))
	fmt.Println(shadowsBuiltin(func([]E) { n += 1000 }), n)
}
`

func TestTypedReuseSeesTypeSwitchVariables(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModern(t, typeSwitchProgram)
	res, _ := typedRewrite(t, dir)
	a, b := runProgram(t, dir, ""), runProgram(t, dir, overlayFor(t, res))
	if a != b {
		t.Errorf("output changed:\noriginal:\n%s\nrewritten:\n%s", a, b)
	}
	if s := typedSite(res, "shadowsBuiltin", "slice"); s != nil && s.Transformed && strings.Contains(a, "3 0") {
		t.Errorf("a shadowed clear must decline the site: %+v", s)
	}
}
