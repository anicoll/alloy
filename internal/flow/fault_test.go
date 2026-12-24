package flow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
)

func TestParseFault(t *testing.T) {
	for _, s := range []string{"drop_alias=main.go:7", "drop_summary=keep", "drop_summary=(*m.T).keep", ""} {
		if f, err := ParseFault(s); err != nil || (f == Fault{}) != (s == "") {
			t.Errorf("%q: %+v, %v", s, f, err)
		}
	}
	for _, s := range []string{"drop_alias", "drop_alias=main.go", "drop_alias=main.go:0", "drop_alias=main.go:x", "drop_alias=:3", "drop_alias=a/main.go:3", "drop_summary", "drop_summary=", "no_zero", "drop=x"} {
		if f, err := ParseFault(s); err == nil {
			t.Errorf("%q is read as %+v", s, f)
		}
	}
}

const faultSrc = `package main

var kept []byte

func keep(b []byte) { kept = b }

func part(b []byte) {
	p := b[1:]
	kept = p
}

func callKeep(b []byte) { keep(b) }
func callPart(b []byte) { part(b) }

func main() {
	callKeep(make([]byte, 4))
	callPart(make([]byte, 4))
}
`

// Each fault hides its own fact and no other, and a graph without a fault, which
// is what every command builds by default, hides none.
func TestSeededAnalysisFaults(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": faultSrc} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		fault   string
		hidden  string // the functions whose argument no longer seems to escape
		applies bool
	}{
		{"", "", true},
		{"drop_summary=keep", "callKeep", true},
		{"drop_summary=part", "callPart", true},
		{"drop_alias=main.go:8", "part callPart", true},
		{"drop_alias=main.go:5", "", false}, // a store derives no value
		{"drop_alias=other.go:8", "", false},
		{"drop_summary=nobody", "", false},
	} {
		prog, err := load.Load(load.Options{Dir: dir, Fault: tc.fault})
		if err != nil {
			t.Fatal(err)
		}
		g := Build(prog)
		if err := g.FaultApplies(); (err == nil) != tc.applies {
			t.Errorf("%q: applies: %v", tc.fault, err)
		}
		n := 0
		for _, fn := range g.Functions {
			if len(fn.Params) != 1 {
				continue
			}
			n++
			tr := g.TraceFrom(nil, map[ssa.Value][]string{fn.Params[0]: {"argument"}}, DeepMode)
			if got, want := len(tr.Blockers) == 0, slices.Contains(strings.Fields(tc.hidden), fn.Name()); got != want {
				t.Errorf("%q: the escape in %s is hidden: %v, want %v (%+v)", tc.fault, fn.Name(), got, want, tr.Blockers)
			}
		}
		if n != 4 {
			t.Errorf("%d functions looked at", n)
		}
	}
}
