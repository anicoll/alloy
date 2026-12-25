package check

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/parser"
	"github.com/anicoll/alloy/lang/std"
)

// library parses the embedded prelude and std packages.
func library(t testing.TB) *Input {
	in := &Input{Std: map[string][]*ast.File{}, User: map[string][]*ast.File{}}
	var d diag.List
	err := fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".alloy") {
			return err
		}
		src, err := fs.ReadFile(std.FS, p)
		if err != nil {
			return err
		}
		f := parser.ParseFile("std/"+p, src, &d)
		if dir := filepath.ToSlash(filepath.Dir(p)); dir == "prelude" {
			in.Prelude = append(in.Prelude, f)
		} else {
			in.Std[dir] = append(in.Std[dir], f)
		}
		return nil
	})
	if err != nil || d.HasErrors() {
		t.Fatalf("std doesn't parse: %v\n%s", err, text(&d))
	}
	return in
}

func text(d *diag.List) string {
	var b strings.Builder
	d.Print(&b)
	return b.String()
}

func checkSrc(t testing.TB, name, src string) (*hir.Program, string) {
	in := library(t)
	var d diag.List
	in.User[""] = []*ast.File{parser.ParseFile(name, []byte(src), &d)}
	if d.HasErrors() {
		return nil, text(&d)
	}
	p := Check(in, &d)
	return p, text(&d)
}

// TestCorpus checks every program of the test corpus, the examples and the
// benchmarks. Programs in tests/fail may get past the checker: ownership errors
// are found later.
func TestCorpus(t *testing.T) {
	for _, glob := range []string{"../tests/run/*.alloy", "../examples/*.alloy", "../bench/*/*.alloy", "../tests/fail/*.alloy", "../compat/*.alloy"} {
		files, _ := filepath.Glob(glob)
		for _, path := range files {
			if strings.Contains(path, "holdout") {
				continue
			}
			t.Run(path, func(t *testing.T) {
				src, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				p, errs := checkSrc(t, path, string(src))
				if !strings.Contains(path, "/fail/") {
					if errs != "" {
						t.Errorf("rejected:\n%s", errs)
					} else if p == nil {
						t.Error("no program and no error")
					}
					return
				}
				first, _, _ := strings.Cut(string(src), "\n")
				want := strings.TrimPrefix(first, "// error: ")
				if errs == "" {
					t.Logf("accepted; %q is left to the ownership check", want)
				} else if !strings.Contains(errs, want) {
					t.Errorf("want %q, got:\n%s", want, errs)
				}
			})
		}
	}
}
