package reusecheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

var wantRe = regexp.MustCompile(`// (want|also|maybe) (\w+)`)

// Each faulty program under testdata/cases has its fault marked: "want" and
// "also" for a definite finding, "maybe" for a possible one. The program next to
// it with _ok is the same with the fault repaired. The README there has the
// outputs that show the faults; this test does not run the programs.
func TestCases(t *testing.T) {
	root, err := filepath.Abs("testdata/cases")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: root, Patterns: []string{"./..."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	rep := Check(prog)
	got := map[string][]string{}
	for _, f := range rep.Findings {
		rel, err := filepath.Rel(root, f.Position)
		if err != nil {
			t.Fatal(err)
		}
		dir, rest, _ := strings.Cut(filepath.ToSlash(rel), "/")
		got[dir] = append(got[dir], strings.Split(rest, ":")[1]+" "+f.Confidence+" "+f.Code)
		if len(f.Path) < 3 {
			t.Errorf("%s: the path %v does not say where the memory comes from, goes back and is used", f.Position, f.Path)
		}
	}
	dirs, err := filepath.Glob(filepath.Join(root, "*", "main.go"))
	if err != nil || len(dirs) < 46 {
		t.Fatalf("%d cases, %v", len(dirs), err)
	}
	for _, file := range dirs {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range wantRe.FindAllStringSubmatch(line, -1) {
				confidence := Definite
				if m[1] == "maybe" {
					confidence = Possible
				}
				want = append(want, fmt.Sprint(i+1, " ", confidence, " ", m[2]))
			}
		}
		name := filepath.Base(filepath.Dir(file))
		if strings.HasSuffix(name, "_ok") == (len(want) > 0) {
			t.Errorf("%s: %d faults marked", name, len(want))
		}
		slices.Sort(got[name])
		slices.Sort(want)
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: found %q, want %q", name, got[name], want)
		}
	}
}

func TestSameReport(t *testing.T) {
	var first []byte
	for range 5 {
		prog, err := load.Load(load.Options{Dir: "testdata/cases", Patterns: []string{"./..."}, Dependencies: true})
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.MarshalIndent(Check(prog), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = got
		} else if !bytes.Equal(got, first) {
			t.Fatalf("two runs differ:\n%s\n%s", first, got)
		}
	}
}
