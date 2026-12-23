package region_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

// What is loaded through the address that a call returned may be an argument of
// the call, and a callee may load or store through the address of a caller's
// variable. y outlives its iteration in every case but the first two.
func TestCallsLeadToTheirArguments(t *testing.T) {
	const head = `package main

import "unsafe"

var _ unsafe.Pointer
var c bool
var kept, spare []byte
var at *[]byte

type cell struct{ v []byte }

func pick(v []byte) *[]byte { tmp := v; var none []byte; d := &none; if c { d = &tmp }; return d }
func up(v []byte) (bool, *[]byte) { return c, pick(v) }
func twice(v []byte) **[]byte { d := pick(v); return &d }
func fresh(v []byte) *cell { return &cell{v} }
func load(p *[]byte) []byte { return *p }
func loadTwo(p **[]byte) []byte { return **p }
func set(p **[]byte, v []byte) { **p = v }
func setHeld(p **[]byte, v []byte) { *p = &v }
func publish(v []byte) { at = &v }
func share(v []byte) *[]byte { d := &v; at = d; return d }
func once(p **[]byte) *[]byte { return *p }
func deep(v []byte) **[]byte { d := &v; if c { d = &kept }; return &d }
func where() *[]byte { return &kept }
func keep(v []byte) { *where() = v }
func keepHeld(v []byte) { *whereTwo() = &v }
func whereTwo() **[]byte { return &at }
func publishField(r cell) { t := r; p := &t; kept = p.v }
func n() int { return 3 }

type tagged struct { v []byte "t" }

func main() {
	var got []byte
	var held *[]byte
	for i := range 3 {
		x := make([]byte, n())
		y := make([]byte, n())
		x[0], y[0] = 1, byte(i)
		`
	upToY, _, _ := strings.Cut(head, "y := ")
	line := strconv.Itoa(strings.Count(upToY, "\n") + 1)
	for _, tc := range []struct {
		name, body string
		cohort     bool
	}{
		{"used", `println(len(*pick(y)), len(**twice(y)), len(fresh(y).v))`, true},
		{"loaded by a callee and used", `v := y; println(len(load(&v)))`, true},
		{"returned address", `if i == 0 { got = *pick(y) }`, false},
		{"second result", `if ok, p := up(y); ok { got = *p }`, false},
		{"pointer to pointer", `if i == 0 { got = **twice(y) }`, false},
		{"field of a new record", `if i == 0 { got = fresh(y).v }`, false},
		{"the address is kept", `if i == 0 { held = pick(y) }`, false},
		{"loaded by a callee", `v := y; if i == 0 { got = load(&v) }`, false},
		{"loaded twice by a callee", `v := y; p := &v; if i == 0 { got = loadTwo(&p) }`, false},
		{"stored by a callee", `var v []byte; p := &v; set(&p, y); if i == 0 { got = v }`, false},
		{"held in memory of the caller", `var p *[]byte; setHeld(&p, y); if i == 0 { got = *p }`, false},
		{"published with a variable", `publish(y)`, false},
		{"stored where others can see it", `*share(spare) = y`, false},
		{"an address loaded by a callee", `v := y; p := &v; if i == 0 { got = *once(&p) }`, false},
		{"stored in what a callee may have put there", `**deep(x) = y`, false},
		{"stored through an address of which nothing is known", `unsafe.Slice(&kept, 1)[0] = y`, false},
		{"stored by a callee in unknown memory", `keep(y)`, false},
		{"held in unknown memory by a callee", `keepHeld(y)`, false},
		{"published from a copy of a struct", `publishField(cell{y})`, false},
		{"through the address of a field", `r := &cell{}; p := &r.v; q := &p; **q = y; if i == 0 { got = r.v }`, false},
		{"loaded through the address of a field", `r := &cell{y}; p := &r.v; q := &p; if i == 0 { got = **q }`, false},
		{"loaded through the address of an element", `r := &[2][]byte{y}; p := &r[0]; q := &p; if i == 0 { got = **q }`, false},
		{"loaded through a slice of an array", `r := &[2][]byte{y}; p := r[:]; q := &p; if i == 0 { got = (*q)[0] }`, false},
		{"loaded through an array of a slice", `r := make([][]byte, n()); r[0] = y; p := (*[2][]byte)(r); q := &p; if i == 0 { got = (**q)[0] }`, false},
		{"loaded through a type with other tags", `r := &cell{y}; p := (*tagged)(r); q := &p; if i == 0 { got = (*q).v }`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": head + tc.body + "\n\t}\n\tprintln(len(got), held == nil)\n}\n"} {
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
				if p.Kind == region.KindCohort && p.Function == "m.main" && slices.ContainsFunc(p.Members, func(m region.Member) bool { return strings.Contains(m.Position, "main.go:"+line+":") }) {
					found = true
				}
			}
			if found != tc.cohort {
				t.Errorf("cohort found %v, want %v", found, tc.cohort)
			}
		})
	}
}
