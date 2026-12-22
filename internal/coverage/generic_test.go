package coverage

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

// PERF-005: pprof's "F[...]" must join SSA's "F[int]".
func TestGenericInstanceNamesMatchProfileNames(t *testing.T) {
	for _, c := range [][2]string{
		{"example.com/p.generic[int]", "example.com/p.generic[...]"},
		{"main.generic[example.com/x.T[[]int]]", "main.generic[...]"},
		{"(*example.com/p.T[int]).Run", "example.com/p.(*T[...]).Run"},
		{"example.com/p.F[int]$1", "example.com/p.F[...].func1"},
	} {
		if a, b := normalizeFunction(c[0]), normalizeFunction(c[1]); a != b {
			t.Errorf("normalize(%q) = %q, normalize(%q) = %q; want equal", c[0], a, c[1], b)
		}
	}
}

// An exact profile of a main package: allocations of a singly instantiated
// generic function and of a pointer-receiver method must join their sites.
func TestGenericAndMethodSitesAttribute(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a program")
	}
	dir := t.TempDir()
	for name, src := range map[string]string{"go.mod": "module probe\n\ngo 1.27\n", "main.go": `package main

import (
	"os"
	"runtime"
	"runtime/pprof"
)

var sink []byte

type box[T any] struct{}

func (*box[T]) fill() {
	for i := 0; i < 1; i++ {
		buf := make([]byte, 16384)
		sink = buf
	}
}

type plain struct{}

func (*plain) fill() {
	for i := 0; i < 1; i++ {
		buf := make([]byte, 8192)
		sink = buf
	}
}

func generic[T any]() {
	for i := 0; i < 1; i++ {
		buf := make([]byte, 12288)
		sink = buf
	}
}

func main() {
	runtime.MemProfileRate = 1
	for i := 0; i < 100; i++ {
		new(box[int]).fill()
		new(plain).fill()
		generic[string]()
	}
	runtime.GC()
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		panic(err)
	}
}
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prof := filepath.Join(dir, "mem.prof")
	cmd := exec.Command("go", "run", ".", prof)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	prog, err := load.Load(load.Options{Patterns: []string{"."}, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Build(prog, "test", prof)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, a := range rep.SiteAttributions {
		got[a.Function] += a.Bytes
	}
	for fn, want := range map[string]int64{"(*probe.box[int]).fill": 100 * 16384, "(*probe.plain).fill": 100 * 8192, "probe.generic[string]": 100 * 12288} {
		if got[fn] < want || got[fn] > want+want/100 {
			t.Errorf("%s: %d bytes, want %d (all: %v)", fn, got[fn], want, got)
		}
	}
}
