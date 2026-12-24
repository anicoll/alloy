package main

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// A package's files are instrumented together: they share one tracker, and an
// allocation, release and use may each lie in a different file (#121).
func TestNativeMultiFilePackages(t *testing.T) {
	bin := buildGolife(t)
	for _, tc := range []struct {
		name string
		args []string
		// want is text the run must print; clean asks for a complete run.
		want  []string
		clean bool
	}{
		// newBuffer, the send, the receive and os.Exit are in four files.
		{name: "clean", clean: true},
		{name: "use_after_release", want: []string{"allocated at buffer.go:4; released at main.go:7; accessed at use.go:4"}},
		{name: "named_go", want: []string{"released at main.go:8; accessed at worker.go:4"}},
		{name: "package_var", want: []string{"access 1 use.go:4", "released at main.go:9; accessed at use.go:8"}},
		{name: "hidden_var", want: []string{"use.go:4: package variable shared is not tracked in this file", "Analysis incomplete"}},
		// Clauses whose callees and types are declared in another file.
		{name: "clauses_clean", clean: true},
		{name: "clauses_release", want: []string{"released at main.go:8; accessed at"}},
		{name: "clauses_escape", want: []string{
			"release of stored not checked: may still be in use",
			"release of hidden not checked: may still be in use",
			"release of method not checked: may still be in use",
			"release of exits not checked: its scope can be left early",
			"no violations observed",
		}},
		// The report must survive os.Exit in a file other than main's.
		{name: "os_exit", want: []string{"released at main.go:7; accessed at main.go:8", "sound=false"}},
		{name: "plan_release", clean: true, want: []string{"release 1 worker.go:4"}},
		{name: "plan_release", args: []string{"-plan-mutate=before"}, want: []string{"released at worker.go:4; accessed at worker.go:4"}},
		// Files excluded by a constraint and test files are not part of
		// the program; -tags selects the same files for load and build.
		{name: "constraints", want: []string{"released at main.go:7; accessed at main.go:8"}},
		{name: "constraints", args: []string{"-tags=late"}, want: []string{"released at main.go:7; accessed at use_late.go:6"}},
		{name: "constraints", args: []string{"-tags=late", "-overhead"}, want: []string{"Instrumentation overhead"}},
	} {
		t.Run(strings.Join(append([]string{tc.name}, tc.args...), " "), func(t *testing.T) {
			args := append([]string{"run", "-shadow=native"}, tc.args...)
			b, err := testexec.Command(bin, append(args, "-dir", fixtureDir("native_multifile", tc.name), ".")...).CombinedOutput()
			out := string(b)
			if clean := err == nil && strings.Contains(out, "Analysis complete"); clean != tc.clean {
				t.Errorf("clean = %v, want %v (%v)\n%s", clean, tc.clean, err, out)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
		})
	}
}

func TestDifferentialMultiFilePackages(t *testing.T) {
	bin := buildGolife(t)
	for _, tc := range []struct{ name, tags, want string }{
		{"clean", "", "no violations observed"},
		{"constraints", "late", "released at main.go:7; accessed at use_late.go:6"},
	} {
		out, _ := testexec.Command(bin, "verify", "-differential", "-tags="+tc.tags, "-dir", fixtureDir("native_multifile", tc.name), ".").CombinedOutput()
		if !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "INCOMPLETE") {
			t.Errorf("%s: want %q in a finished run:\n%s", tc.name, tc.want, out)
		}
	}
}

// Event positions are matched to plan sites by whole file name: xmain.go:5 is
// not main.go:5.
func TestPlanSiteMatchesWholeFileName(t *testing.T) {
	sites := []planSiteStatus{{file: "main.go", line: 5}}
	events := []NativeEvent{{Kind: "alloc", Pos: "xmain.go:5"}}
	if got := resolvePlanSites(sites, events, nil, false)[0]; got.Allocations != 0 || got.Native != "not_executed" {
		t.Errorf("allocation in xmain.go counted for main.go: %+v", got)
	}
}

// The instrumented program must have the loop-variable rule of its module's Go
// version, not that of the installed toolchain.
func TestNativeKeepsLoopVariableRule(t *testing.T) {
	bin := buildGolife(t)
	for name, want := range map[string]string{"go117": "3 3 3 end", "go121": "3 3 3 end", "go122": "0 1 2 end"} {
		dir := fixtureDir("native_loopvar", name)
		stock := testexec.Command("go", "run", ".")
		stock.Dir = dir
		if out, err := stock.CombinedOutput(); err != nil || !strings.Contains(string(out), want) {
			t.Fatalf("%s: stock Go printed %q (%v), want %q", name, out, err, want)
		}
		out, _ := testexec.Command(bin, "run", "-shadow=native", "-overhead", "-dir", dir, ".").CombinedOutput()
		if !strings.Contains(string(out), want) || !strings.Contains(string(out), "Instrumentation overhead") {
			t.Errorf("%s: want %q and an overhead baseline:\n%s", name, want, out)
		}
		// go117 also shows that the build keeps the generics it needs.
		verify, _ := testexec.Command(bin, "verify", "-differential", "-dir", dir, ".").CombinedOutput()
		if strings.Contains(string(verify), "INCOMPLETE") {
			t.Errorf("%s: verify did not finish:\n%s", name, verify)
		}
	}
}
