package reuse

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
)

const regionProg = `package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// three buffers of growing, shrinking and zero lengths must never alias.
func cohort(rounds int) int {
	total := 0
	for r := 0; r < rounds; r++ {
		n := (r * 37) % 64
		a := make([]byte, n)
		b := make([]byte, n+3)
		c := make([]byte, 5)
		fill(a, byte(r+1))
		fill(b, byte(r+2))
		fill(c, byte(r+3))
		total += sum(a)*3 + sum(b)*5 + sum(c)*7 + len(a) + len(b)
	}
	return total
}

// a buffer leaving the loop keeps ordinary allocation.
var kept [][]byte

func leaky(rounds int) int {
	total := 0
	for r := 0; r < rounds; r++ {
		a := make([]byte, 4)
		b := make([]byte, 4)
		fill(a, byte(r))
		fill(b, 9)
		kept = append(kept, b)
		total += sum(a)
	}
	for _, k := range kept {
		total += sum(k)
	}
	return total
}

// a zero-length-read-before-write must see zeroes on every iteration.
func zeroes(rounds int) int {
	total := 0
	for r := 0; r < rounds; r++ {
		a := make([]byte, 8)
		b := make([]byte, 8)
		total += sum(a) + sum(b)
		fill(a, 200)
		fill(b, 100)
	}
	return total
}

func main() { fmt.Println(cohort(200), leaky(10), zeroes(10)) }
`

func regionTransform(t *testing.T, dir string, useRegions bool) *Result {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Plans: reclaim.Build(prog, "test")}
	if useRegions {
		opts.Regions = region.Analyse(prog, "test")
	}
	return transformWith(t, dir, opts)
}

func transformWith(t *testing.T, dir string, opts Options) *Result {
	t.Helper()
	return transform(t, dir, opts)
}

func TestRegionSlabPreservesBehaviour(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := writeModule(t, regionProg)
	want := runProgram(t, dir, "")
	with := regionTransform(t, dir, true)
	without := regionTransform(t, dir, false)

	inRegion := 0
	for _, s := range with.Sites {
		if s.Region != "" {
			inRegion++
			if !s.Transformed || !strings.Contains(s.Region, "cohort") {
				t.Fatalf("region site: %+v", s)
			}
		}
	}
	if inRegion < 3 {
		t.Fatalf("the three-buffer cohort must use the shared slab: %+v", with.Sites)
	}
	for _, s := range with.Sites {
		if s.Function == "leaky" && s.Var == "b" && s.Transformed {
			t.Fatalf("an escaping buffer must keep ordinary allocation: %+v", s)
		}
	}
	if got := runProgram(t, dir, overlayFor(t, with)); got != want {
		t.Fatalf("region reuse changed behaviour:\nwant %q\n got %q", want, got)
	}
	if got := runProgram(t, dir, overlayFor(t, without)); got != want {
		t.Fatalf("individual reuse changed behaviour (two buffers in one loop must not share storage):\nwant %q\n got %q", want, got)
	}
	src := ""
	for p, b := range with.Files {
		if filepath.Base(p) == "main.go" {
			src = string(b)
		}
	}
	if strings.Count(src, "var alloyRegionSlab") != 2 {
		t.Fatalf("each eligible cohort loop gets exactly one slab:\n%s", src)
	}
}
