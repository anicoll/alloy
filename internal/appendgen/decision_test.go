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
