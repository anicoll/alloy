package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/testexec"
)

// copyModule copies the reclaimable fixture into dir under a module name.
func copyModule(t *testing.T, dir, module string) {
	t.Helper()
	if err := os.CopyFS(dir, os.DirFS("../../testdata/native_reclaim_ok")); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(dir, "go.mod")
	data, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "example.com/native_reclaim_ok", module, 1))
	if err := os.WriteFile(mod, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func nativePlanReport(t *testing.T, bin, dir string) string {
	t.Helper()
	out, err := testexec.Command(bin, "run", "-shadow=native", "-plan=reclaim", "-format=json", "-dir", dir, ".").Output()
	if err != nil {
		t.Fatalf("native run: %v\n%s", err, out)
	}
	path := filepath.Join(t.TempDir(), "native.json")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// observedStatic is the number of sites credited with native evidence.
func observedStatic(t *testing.T, bin, dir, report string, patterns ...string) int {
	t.Helper()
	args := append([]string{"coverage", "-format=json", "-native-plans=" + report, "-dir", dir}, patterns...)
	out, err := testexec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("coverage: %v\n%s", err, out)
	}
	var rep struct {
		Pipeline struct {
			Stages []struct {
				Name   string
				Weight struct{ Sites int }
			}
		}
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatal(err)
	}
	for _, s := range rep.Pipeline.Stages {
		if s.Name == "native_observed_static" {
			return s.Weight.Sites
		}
	}
	t.Fatalf("no native stage: %s", out)
	return 0
}

// In a go.work workspace each module's evidence joins against that module's
// own root (#121).
func TestNativePlansJoinAcrossWorkspaceModules(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin, work := buildGolife(t), t.TempDir()
	copyModule(t, filepath.Join(work, "a"), "example.com/a")
	copyModule(t, filepath.Join(work, "b"), "example.com/b")
	if err := os.WriteFile(filepath.Join(work, "go.work"), []byte("go 1.27\n\nuse (\n\t./a\n\t./b\n)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, module := range []string{"a", "b"} {
		report := nativePlanReport(t, bin, filepath.Join(work, module))
		if got := observedStatic(t, bin, work, report, "./a", "./b"); got != 1 {
			t.Errorf("module %s: %d sites credited, want 1", module, got)
		}
	}
}

// A module-relative report is credited only to the source it ran (#121).
func TestNativePlansRequireTheSameSource(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	ran, same, changed := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{ran, same, changed} {
		copyModule(t, dir, "example.com/m")
	}
	report := nativePlanReport(t, bin, ran)
	// Same positions, different program.
	main := filepath.Join(changed, "main.go")
	data, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), "sink++", "sink--", 1))
	if err := os.WriteFile(main, data, 0o644); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]int{ran: 1, same: 1, changed: 0} {
		if got := observedStatic(t, bin, dir, report, "."); got != want {
			t.Errorf("%s: %d sites credited, want %d", dir, got, want)
		}
	}
}
