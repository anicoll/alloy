package coverage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/load"
)

// TestCompilerHeapPositionsWarmCache pins RT-003: the build cache replays
// -m output, so positions must not depend on the directory that first
// filled it. The module covers a subpackage, a replaced module and vendor/.
func TestCompilerHeapPositionsWarmCache(t *testing.T) {
	const site = "var S []byte\n\nfunc F() { S = make([]byte, 100000) }\n"
	for _, mode := range []string{"replace", "vendor"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, data string) {
				t.Helper()
				p := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("m/go.mod", "module example.com/m\n\ngo 1.25\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n")
			write("m/a/a.go", "package a\n\nimport \"example.com/dep/d\"\n\n"+site+"\nfunc G() { d.F() }\n")
			write("dep/go.mod", "module example.com/dep\n\ngo 1.25\n")
			write("dep/d/d.go", "package d\n\n"+site)
			depFile := filepath.Join(root, "dep/d/d.go")
			if mode == "vendor" {
				write("m/vendor/modules.txt", "# example.com/dep v0.0.0 => ../dep\n## explicit; go 1.25\nexample.com/dep/d\n# example.com/dep => ../dep\n")
				write("m/vendor/example.com/dep/d/d.go", "package d\n\n"+site)
				depFile = filepath.Join(root, "m/vendor/example.com/dep/d/d.go")
			}
			t.Setenv("GOCACHE", t.TempDir())
			t.Setenv("GOWORK", "off")
			t.Setenv("GOFLAGS", "")

			check := func(dir, file string, patterns ...string) {
				t.Helper()
				prog, err := load.Load(load.Options{Dir: filepath.Join(root, dir), Patterns: patterns})
				if err != nil {
					t.Fatal(err)
				}
				heap, err := coverage.CompilerHeapPositions(prog)
				if err != nil {
					t.Fatal(err)
				}
				for _, h := range heap {
					if h.File == file {
						return
					}
				}
				t.Errorf("from %q %v: no heap position in %s; got %v", dir, patterns, file, heap)
			}
			// Fill the cache from the root, then read it from elsewhere.
			check("m", filepath.Join(root, "m/a/a.go"), "./a")
			check("m", depFile, "example.com/dep/d")
			check("m/a", filepath.Join(root, "m/a/a.go"), ".")
			check("m/a", depFile, "example.com/dep/d")
			if mode == "vendor" {
				return
			}
			// Packages named as files, cgo and //line are spelled differently.
			write("m/f/f.go", "package f\n\n"+site)
			check("m", filepath.Join(root, "m/f/f.go"), "f/f.go")
			check("m/f", filepath.Join(root, "m/f/f.go"), "f.go")
			write("m/c/c.go", "package c\n\n// int one(void) { return 1; }\nimport \"C\"\n\nvar S []byte\n\nfunc F() {\n\t_ = C.one()\n\tS = make([]byte, 100000)\n}\n")
			check("m", filepath.Join(root, "m/c/c.go"), "./c")
			check("m/c", filepath.Join(root, "m/c/c.go"), ".")
			write("m/l/l.go", "package l\n\nvar S []byte\n\n//line gen/l.tmpl:10:1\nfunc F() { S = make([]byte, 100000) }\n")
			check("m", filepath.Join(root, "m/l/gen/l.tmpl"), "./l")
		})
	}
}

// TestCompilerHeapPositionsLineOutsidePackage: -trimpath builds print a
// //line target outside the package directory relative to the cwd ("./" or
// "../"), never as an import path, and the cache replays it verbatim.
func TestCompilerHeapPositionsLineOutsidePackage(t *testing.T) {
	for name, tc := range map[string]struct{ directive, want string }{
		// "./strings/a.y" from the root must not map into GOROOT.
		"like_import_path": {"../strings/a.y", "strings/a.y"},
		"module_root":      {"../gram.y", "gram.y"},
		"sibling":          {"../q/a.y", "q/a.y"},
		"above_module":     {"../../out.y", "../out.y"},
	} {
		t.Run(name, func(t *testing.T) {
			// Only the first case is about the imported package. The others are
			// quicker without one, because each run builds everything anew.
			imports := ""
			if name == "like_import_path" {
				imports = "\nimport \"strings\"\n\nvar _ = strings.ToUpper\n"
			}
			root := filepath.Join(t.TempDir(), "m")
			for file, data := range map[string]string{
				"go.mod": "module example.com/m\n\ngo 1.25\n",
				"p/p.go": "package p\n" + imports + "\nvar S []byte\n\n//line " +
					tc.directive + ":10:1\nfunc F() { S = make([]byte, 100000) }\n",
			} {
				p := filepath.Join(root, file)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("GOCACHE", t.TempDir())
			t.Setenv("GOWORK", "off")
			t.Setenv("GOFLAGS", "")
			want := filepath.Join(root, tc.want)
			// Fill the cache from the root, then read it from p/.
			for _, run := range []struct{ dir, pattern string }{{".", "./p"}, {"p", "."}} {
				prog, err := load.Load(load.Options{Dir: filepath.Join(root, run.dir), Patterns: []string{run.pattern}})
				if err != nil {
					t.Fatal(err)
				}
				heap, err := coverage.CompilerHeapPositions(prog)
				if err != nil {
					t.Fatalf("from %q: %v", run.dir, err)
				}
				found := false
				for _, h := range heap {
					found = found || h.File == want && h.Line == 10
				}
				if !found {
					t.Errorf("from %q: no heap position at %s:10; got %v", run.dir, want, heap)
				}
			}
		})
	}
}
