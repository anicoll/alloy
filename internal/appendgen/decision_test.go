package appendgen_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
)

// The shared decision is about the appends that grow one variable: not those of
// another variable in the function, and not one that starts from a reslice.
func TestGrowthChainIsOneVariable(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module example.com/chain\n\ngo 1.24\n",
		"main.go": `package main

func main() {
	n := 0
	for i := range 3 {
		var b []byte
		b = append(b, 1)
		for range i {
			b = append(b, 2)
		}
		var c []byte
		c = append(c, b...)
		n += len(b) + len(c)
	}
	println(n)
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"7": {"7", "9"}, "9": {"7", "9"}, "12": {"12"}}
	for _, s := range appendgen.Analyse(prog, "test").Sites {
		line := func(pos string) string { return strings.Split(strings.TrimPrefix(pos, dir), ":")[1] }
		var got []string
		for _, p := range s.Chain {
			got = append(got, line(p))
		}
		slices.SortFunc(got, func(a, b string) int { return len(a) - len(b) + strings.Compare(a, b) })
		if w := want[line(s.Position)]; !slices.Equal(got, w) || !slices.Contains(s.Eligible, appendgen.GrowthReuse) {
			t.Errorf("append at line %s: chain %v, want %v; eligible %v %v", line(s.Position), got, w, s.Eligible, s.Blockers)
		}
	}
}

// A grown buffer whose header is held by a callee's variable leaves with the
// variable's address, and a load brings it back.
func TestGrownBufferLoadedThroughAnAddress(t *testing.T) {
	const head = `package main

var c bool

func pick(v []byte) *[]byte { tmp := v; var none []byte; d := &none; if c { d = &tmp }; return d }
func up(v []byte) (int, *[]byte) { return 1, pick(v) }
func load(p *[]byte) []byte { return *p }
func use(v []byte) int { tmp := v; p := &tmp; return len(*p) }

func main() {
	var got []byte
	for i := range 3 {
		var b []byte
		b = append(b, byte(i))
		`
	for name, tc := range map[string]struct {
		code     string
		eligible bool
	}{
		"used":        {"println(use(b))", true},
		"returned":    {"if i == 0 { got = *pick(b) }", false},
		"two callees": {"_, d := up(b); if i == 0 { got = load(d) }", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for name, src := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": head + tc.code + "\n\t}\n\tprintln(string(got))\n}\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			prog, err := load.Load(load.Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			sites := appendgen.Analyse(prog, "test").Sites
			if len(sites) != 1 {
				t.Fatalf("%d appends", len(sites))
			}
			if got := slices.Contains(sites[0].Eligible, appendgen.GrowthReuse); got != tc.eligible {
				t.Errorf("eligible %v, want %v: %+v", got, tc.eligible, sites[0].Blockers)
			}
		})
	}
}
