package coverage_test

import (
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
)

// The slice behind variadic arguments has its site at the closing parenthesis
// and its samples at the opening one (#188).
func TestVariadicSliceIsCostedAtTheOpeningParenthesis(t *testing.T) {
	const src = `package main

var kept [][]byte

//go:noinline
func keep(bs ...[]byte) { kept = bs }

func store(b []byte) {
	keep(
		b,
		b,
	)
}

func main() { store(nil) }
`
	prof := writeProfile(t, []sampleSpec{{function: "main.store", file: "main.go", line: 9, objects: 10, bytes: 480}})
	rep, err := coverage.BuildWithOptions(loadSource(t, src), "test", coverage.Options{ProfilePath: prof})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.SiteAttributions) != 1 || rep.SiteAttributions[0].ProfileLine != 9 || rep.SiteAttributions[0].Bytes != 480 {
		t.Errorf("sites %+v, want one with 480 bytes from line 9", rep.SiteAttributions)
	}
}
