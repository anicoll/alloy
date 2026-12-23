package region_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/region"
)

// A store goes to every memory that its address can denote. An address that a
// callee returns may be that of a package variable as well as the argument, and
// an address that the sets lost may be any.
func TestStoreGoesToEveryTarget(t *testing.T) {
	const head = `package main

var kept []byte
var c bool

func pick(p *[]byte) *[]byte {
	if c {
		return &kept
	}
	return p
}
func pickTwo(p *[]byte) (int, *[]byte) { return 1, pick(p) }
func same(p *[]byte) *[]byte { return p }
func two(p *[]byte) (int, *[]byte) { x := new([]byte); return 1, x }
func n() int { return 3 }

func main() {
	for range 3 {
		x := make([]byte, n())
		y := make([]byte, n())
		x[0], y[0] = 1, 2
		var cell []byte
		`
	for _, tc := range []struct {
		name, body string
		cohort     bool // y ends with its iteration, like x
	}{
		{"none", `_ = cell`, true},
		{"the argument", `*same(&cell) = y`, true},
		{"the argument or a package variable", `*pick(&cell) = y`, false},
		{"the same in a second result", `_, p := pickTwo(&cell); *p = y`, false},
		{"held by a variable", `p := pick(&cell); q := &p; *q = pick(&cell); **q = y`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": head + tc.body + "\n\t}\n}\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			prog, err := load.Load(load.Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, p := range region.Analyse(prog, "test").Regions {
				if p.Kind == region.KindCohort && p.Function == "m.main" {
					found = true
				}
			}
			if found != tc.cohort {
				t.Errorf("cohort found %v, want %v", found, tc.cohort)
			}
		})
	}
}
