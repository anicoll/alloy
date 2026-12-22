package slotgen_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
)

const cache = `package main

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) size(i int) int { return len(c.slots[i]) }

var c cache

func main() { c.put(0, []byte("a")); c.size(0) }
`

func forRewrite(t *testing.T, files map[string]string, patterns ...string) *slotgen.Report {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/m\n\ngo 1.24\n"
	for name, src := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: append([]string{"."}, patterns...)})
	if err != nil {
		t.Fatal(err)
	}
	return slotgen.AnalyseForRewrite(analysis.Build(prog), "test")
}

// putCodes returns the blockers of the only store, in put, and checks that the
// decision and the eligibility agree.
func putCodes(t *testing.T, rep *slotgen.Report) string {
	t.Helper()
	if len(rep.Sites) != 1 {
		t.Fatalf("%d sites: %+v", len(rep.Sites), rep.Sites)
	}
	s := rep.Sites[0]
	if s.Decision.Authorised() != (len(s.Eligible) > 0) || rep.Summary.Eligible != len(s.Eligible) || (len(s.Blockers) == 0) != (len(s.Eligible) > 0) {
		t.Errorf("decision and eligibility differ: authorised %v, %+v", s.Decision.Authorised(), s)
	}
	if id := s.Decision.Allocation(); id.Kind != "make_slice" || id.Line != 6 {
		t.Errorf("the decision must name the make: %+v", id)
	}
	return strings.Join(slices.Sorted(maps.Keys(codes(s))), " ")
}

// Functions that nothing calls are read as well: a harmless one costs nothing,
// and one that lets a slot out declines the store. They never add a store.
func TestUncalledFunctionsCount(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"harmless":        {"func (c *cache) empty(i int) bool { return c.slots[i] == nil }", ""},
		"returns a slot":  {"func (c *cache) get(i int) []byte { return c.slots[i] }", slotgen.ReaderReturns + " " + ownership.Returned + " returned_to_unknown_caller"},
		"starts a reader": {"type t struct{}\nfunc (t) run() { go c.size(0) }", slotgen.ConcurrentAccess},
		"reads capacity":  {"func (c *cache) room(i int) int { return cap(c.slots[i]) }", slotgen.CapObservable},
		"stores another":  {"func (c *cache) lend(v []byte) { c.slots[0] = v }", slotgen.ForeignStorage},
	} {
		if got := putCodes(t, forRewrite(t, map[string]string{"main.go": cache + "\n" + tc.src + "\n"})); got != tc.want {
			t.Errorf("%s: blockers %q, want %q", name, got, tc.want)
		}
	}
}

// The overlay of a rewrite is also what go test compiles.
func TestTestFilesCount(t *testing.T) {
	const head = "package main\n\nimport \"testing\"\n\n"
	for name, tc := range map[string]struct {
		test string
		want string
	}{
		"harmless":         {head + "func TestPut(t *testing.T) { c.put(0, []byte(\"b\")); if c.size(0) != 1 { t.Fail() } }\n", ""},
		"reads a slot":     {head + "func TestPut(t *testing.T) { old := c.slots[0]; c.put(0, nil); if len(old) > 0 { t.Log(old[0]) } }\n", slotgen.SurvivingReader},
		"copies it":        {head + "func TestPut(t *testing.T) { d := c; d.size(0) }\n", slotgen.ContainerCopied + " " + ownership.HolderCopied},
		"logs it":          {head + "func TestPut(t *testing.T) { t.Log(&c) }\n", slotgen.ReflectReach + " " + ownership.HolderReflect},
		"runs in t.Run":    {head + "func TestPut(t *testing.T) { t.Run(\"a\", func(*testing.T) { c.size(0) }) }\n", slotgen.ConcurrentAccess},
		"runs parallel":    {head + "func TestPut(t *testing.T) { t.Parallel(); c.size(0) }\n", slotgen.ConcurrentAccess},
		"does not compile": {head + "func TestPut(t *testing.T) { undefined() }\n", slotgen.TestsNotAnalysed},
	} {
		if got := putCodes(t, forRewrite(t, map[string]string{"main.go": cache, "main_test.go": tc.test})); got != tc.want {
			t.Errorf("%s: blockers %q, want %q", name, got, tc.want)
		}
	}
}

// An external test package, and the tests of an importing package, see the
// container through what the package exports to them.
func TestExternalTestPackagesCount(t *testing.T) {
	lib := strings.NewReplacer("package main", "package lib", "type cache struct", "type Cache struct", "*cache", "*Cache", "c cache", "c Cache", "func main()", "func Use()").Replace(cache)
	files := map[string]string{
		"lib/lib.go": lib,
		"main.go":    "package main\n\nimport \"example.com/m/lib\"\n\nfunc main() { lib.Use() }\n",
	}
	if got := putCodes(t, forRewrite(t, maps.Clone(files), "./lib")); got != "" {
		t.Errorf("closed program: blockers %q", got)
	}
	files["lib/export_test.go"] = "package lib\n\nfunc (c *Cache) Slot(i int) []byte { return c.slots[i] }\n"
	files["lib/lib_test.go"] = "package lib_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/lib\"\n)\n\nfunc TestSlot(t *testing.T) { var c lib.Cache; _ = len(c.Slot(0)) }\n"
	if got := putCodes(t, forRewrite(t, maps.Clone(files), "./lib")); got != slotgen.ReaderReturns+" "+ownership.Returned {
		t.Errorf("export_test accessor: blockers %q", got)
	}
	delete(files, "lib/export_test.go")
	delete(files, "lib/lib_test.go")
	files["main_test.go"] = "package main\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/lib\"\n)\n\nvar from, kept = &lib.Cache{}, lib.Cache{}\n\nfunc TestCopy(t *testing.T) { kept = *from }\n"
	if got := putCodes(t, forRewrite(t, files, "./lib")); got != slotgen.ContainerCopied+" "+ownership.HolderCopied {
		t.Errorf("importer's test: blockers %q", got)
	}
}
