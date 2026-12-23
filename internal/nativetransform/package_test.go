package nativetransform

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// transformFilesOf instruments files given as name, source pairs and returns
// the code by name and all gaps.
func transformFilesOf(t *testing.T, opts TransformOptions, pairs ...string) (map[string]string, []string, PlanReport) {
	t.Helper()
	var files []SourceFile
	for i := 0; i < len(pairs); i += 2 {
		files = append(files, SourceFile{Name: pairs[i], Src: []byte("package main\n\n" + pairs[i+1])})
	}
	code, gaps, plan := map[string]string{}, []string{}, PlanReport{}
	for i, r := range TransformPackage(files, opts) {
		if len(r.Errors) > 0 {
			t.Fatal(files[i].Name, r.Errors)
		}
		code[files[i].Name] = string(r.Code)
		gaps = append(gaps, r.Unsupported...)
		plan.Mapped += r.Plan.Mapped
		plan.Ambiguous += r.Plan.Ambiguous
	}
	return code, gaps, plan
}

func TestPackageDeclaresHelpersOnce(t *testing.T) {
	exit := "import \"os\"\n\nfunc %s() { os.Exit(1) }\n"
	code, _, _ := transformFilesOf(t, DefaultOptions(),
		"a.go", fmt.Sprintf(exit, "a"),
		"b.go", fmt.Sprintf(exit, "b"),
		"main.go", "type T int\n\nfunc (T) main() {}\n\nfunc main() {\n\ta()\n\tb()\n}\n",
		"plain.go", "func plain() {}\n")
	all := code["a.go"] + code["b.go"] + code["main.go"] + code["plain.go"]
	for _, decl := range []string{"var __alloy_shadow =", "func __alloy_report()", "func __alloy_exit("} {
		if n := strings.Count(all, decl); n != 1 {
			t.Errorf("%d declarations of %q, want 1:\n%s", n, decl, all)
		}
	}
	if strings.Contains(code["plain.go"], "import") {
		t.Errorf("unused import added:\n%s", code["plain.go"])
	}
}

// A parse error in any file fails the package, and is reported on that file.
func TestPackageParseError(t *testing.T) {
	r := TransformPackage([]SourceFile{{"a.go", []byte("package p")}, {"b.go", []byte("nonsense")}}, DefaultOptions())
	if len(r) != 2 || len(r[0].Errors) != 0 || len(r[1].Errors) != 1 {
		t.Errorf("got %+v %+v", r[0], r[1])
	}
}

// Only package variables are shared between files, so a local allocation in
// one file does not make an unrelated name in another file tracked.
func TestPackageSharesOnlyPackageVariables(t *testing.T) {
	code, gaps, _ := transformFilesOf(t, DefaultOptions(),
		"a.go", "type config struct{ n int }\n\nvar cfg = load()\n\nvar buf []byte\n\nfunc load() *config { return nil }\n\nfunc local() {\n\tcfg := &config{}\n\tcfg.n = 1\n\tbuf = make([]byte, 4)\n}\n",
		"b.go", "func use() {\n\tprintln(cfg.n)\n\tprintln(buf[0])\n}\n")
	if strings.Contains(code["b.go"], "(cfg,") {
		t.Errorf("cfg is tracked because of a local in another file:\n%s", code["b.go"])
	}
	if !strings.Contains(code["b.go"], "LoadValue(buf,") {
		t.Errorf("buf is not tracked:\n%s", code["b.go"])
	}
	if len(gaps) != 0 {
		t.Errorf("unexpected gaps %v", gaps)
	}
}

// A method does not make a function call of the same name an allocation.
func TestPackageAllocFuncsIgnoreMethods(t *testing.T) {
	code, _, _ := transformFilesOf(t, DefaultOptions(),
		"a.go", "type T struct{}\n\nfunc (T) next() []byte { return make([]byte, 1) }\n",
		"b.go", "var kept []byte\n\nfunc next() []byte { return kept }\n\nfunc use() {\n\tb := next()\n\tprintln(b[0])\n}\n")
	if strings.Contains(code["b.go"], "Allocate(") {
		t.Errorf("next() registered as an allocation:\n%s", code["b.go"])
	}
}

func TestPackageCrossFilePlan(t *testing.T) {
	const alloc = "func launch() {\n\tb := make([]byte, 4)\n\tconsume(b)\n}\n\nfunc main() { launch() }\n"
	const consume = "\nfunc consume(p []byte) {\n\t_ = p[0]\n}\n"
	plan := PlannedRelease{
		File: "main.go", AllocLine: 4, ReleaseFile: "use.go", ReleaseLine: 5,
		AllocFunc: "p.launch", ReleaseFunc: "p.consume", Site: "s",
	}
	for _, tc := range []struct {
		name, extra string
		file        string
		bound       bool
	}{
		{name: "bound", file: "use.go", bound: true},
		{name: "function is in another file", file: "other.go"},
		// Calls from these must count although no plan can name them.
		{name: "repeated init", file: "use.go", extra: "func init() { consume(kept) }\n\nfunc init() {}\n\nvar kept = []byte{1}\n"},
		{name: "same-named methods", file: "use.go", extra: "type A int\ntype B int\n\nfunc (A) run() { consume(kept) }\nfunc (B) run() {}\n\nvar kept = []byte{1}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultOptions()
			p := plan
			p.ReleaseFile = tc.file
			opts.Plan = []PlannedRelease{p}
			code, _, report := transformFilesOf(t, opts, "extra.go", tc.extra, "main.go", alloc, "use.go", consume)
			got := strings.Contains(code["use.go"], `ReleaseValue(p, "use.go:5")`)
			if got != tc.bound || (report.Mapped == 1) != tc.bound || (report.Ambiguous == 1) == tc.bound {
				t.Errorf("released in callee = %v, want %v; %+v\n%s", got, tc.bound, report, code["use.go"])
			}
			if fallback := strings.Contains(code["main.go"], "ReleaseValue(b,"); fallback == tc.bound {
				t.Errorf("scope-exit release = %v with bound = %v:\n%s", fallback, tc.bound, code["main.go"])
			}
		})
	}
}

// The order of the results is the order of the files.
func TestPackageResultOrder(t *testing.T) {
	r := TransformPackage([]SourceFile{{"b.go", []byte("package p\n\nfunc b() {}")}, {"a.go", []byte("package p\n\nfunc a() {}")}}, DefaultOptions())
	order := []bool{strings.Contains(string(r[0].Code), "func b()"), strings.Contains(string(r[1].Code), "func a()")}
	if slices.Contains(order, false) {
		t.Errorf("results out of order:\n%s\n%s", r[0].Code, r[1].Code)
	}
}

// A //line directive that names another file of the package makes positions,
// and so plan sites, ambiguous. One that names a file outside it does not.
func TestPackageLineDirectiveIntoAnotherFile(t *testing.T) {
	for target, want := range map[string]int{"main.go": 1, "gen.y": 0, "b.go": 0} {
		r := TransformPackage([]SourceFile{
			{"b.go", []byte("package p\n\nfunc b() {\n//line " + target + ":3\n\tprintln()\n}\n")},
			{"main.go", []byte("package p\n\nfunc a() {}\n")},
		}, DefaultOptions())
		if r[0].Unobserved != want || len(r[0].Unsupported) != want || r[1].Unobserved != 0 {
			t.Errorf("%s: unobserved %d, gaps %v; want %d", target, r[0].Unobserved, r[0].Unsupported, want)
		}
	}
}

// Fields and methods that share a package variable's name are neither uses of
// it nor names that hide it.
func TestPackageVariableNameElsewhere(t *testing.T) {
	const decl = "var buf []byte\n\nfunc main() {\n\tbuf = make([]byte, 4)\n}\n"
	for name, tc := range map[string]struct {
		src     string
		tracked bool
	}{
		"field":            {src: "type T struct{ buf int }\n\nfunc f(t T) {\n\tbuf := 1\n\tprintln(buf, t.buf)\n}\n"},
		"interface method": {src: "type I interface{ buf(buf int) }\n\nfunc f() { println(buf[0]) }\n", tracked: true},
	} {
		code, gaps, _ := transformFilesOf(t, DefaultOptions(), "main.go", decl, "use.go", tc.src)
		if len(gaps) != 0 || strings.Contains(code["use.go"], "LoadValue(buf,") != tc.tracked {
			t.Errorf("%s: gaps %v, want none; tracked want %v\n%s", name, gaps, tc.tracked, code["use.go"])
		}
	}
}
