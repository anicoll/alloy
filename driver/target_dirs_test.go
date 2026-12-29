package driver

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/target"
)

func writeTestFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTestDirsTarget(t *testing.T) {
	root := t.TempDir()
	darwinDir := filepath.Join(root, "dtest")
	linuxDir := filepath.Join(root, "ltest")
	writeTestFile(t, darwinDir, "x_darwin_test.alloy")
	writeTestFile(t, linuxDir, "x_linux_test.alloy")

	darwin := target.Target{OS: "darwin", Arch: "amd64"}
	got, err := TestDirs(root, darwin)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got, darwinDir) || slices.Contains(got, linuxDir) {
		t.Errorf("TestDirs(darwin) = %v, want only %s", got, darwinDir)
	}

	host := target.Host()
	got, err = TestDirs(root, host)
	if err != nil {
		t.Fatal(err)
	}
	if host.OS == "linux" {
		if !slices.Contains(got, linuxDir) || slices.Contains(got, darwinDir) {
			t.Errorf("TestDirs(host linux) = %v, want only %s", got, linuxDir)
		}
	} else if !slices.Contains(got, darwinDir) || slices.Contains(got, linuxDir) {
		t.Errorf("TestDirs(host darwin) = %v, want only %s", got, darwinDir)
	}
}

func TestAnalyzeForMixedTarget(t *testing.T) {
	dir := t.TempDir()
	darwinFile := filepath.Join(dir, "a_darwin.alloy")
	linuxFile := filepath.Join(dir, "a_linux.alloy")
	if err := os.WriteFile(darwinFile, []byte("package main\n\nfunc Name() string { return \"darwin\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(linuxFile, []byte("package main\n\nfunc Name() string { return \"linux\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lin := target.Target{OS: "linux", Arch: "amd64"}
	a := AnalyzeFor(darwinFile, nil, lin)
	foundDarwin := false
	for _, f := range a.Files {
		if f.Path == linuxFile {
			t.Errorf("linux sibling %s in Files for a darwin file on linux", linuxFile)
		}
		if f.Path == darwinFile {
			foundDarwin = true
		}
	}
	if !foundDarwin {
		t.Errorf("darwin file %s not in Files: %v", darwinFile, a.Files)
	}
	for name, files := range a.Std {
		for _, f := range files {
			if !target.Source(f.Path, &lin, false) {
				t.Errorf("Std[%s] holds %s, not for linux/amd64", name, f.Path)
			}
		}
	}
}

func TestAnalyzeForRelativeOtherOnly(t *testing.T) {
	dir := t.TempDir()
	mainFile := filepath.Join(dir, "main.alloy")
	libDir := filepath.Join(dir, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainFile, []byte("package main\n\nimport \"./lib\"\n\nfunc main() { _ = lib.F() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "lib_darwin.alloy"), []byte("package lib\n\nfunc F() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := AnalyzeFor(mainFile, nil, target.Target{OS: "linux", Arch: "amd64"})
	found := false
	for _, d := range a.Diags {
		if strings.Contains(d.Msg, "files are for darwin") {
			found = true
		}
	}
	if !found {
		t.Errorf("diags %v, want a files-are-for-darwin error on the import", a.Diags)
	}
}

func TestAnalyzeForZeroTarget(t *testing.T) {
	dir := t.TempDir()
	darwinFile := filepath.Join(dir, "a_darwin.alloy")
	linuxFile := filepath.Join(dir, "a_linux.alloy")
	for _, f := range []string{darwinFile, linuxFile} {
		if err := os.WriteFile(f, []byte("package main\n\nfunc Name() string { return \"x\" }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := AnalyzeFor(darwinFile, nil, target.Target{})
	for _, f := range a.Files {
		if f.Path == linuxFile {
			t.Errorf("linux sibling in Files for a zero-target analysis of the darwin file")
		}
	}
}

func TestAnalyzeForTestFileNoMainDiag(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main_test.alloy")
	if err := os.WriteFile(file, []byte("package main\n\nfunc Helper() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := AnalyzeFor(file, nil, target.Host())
	for _, d := range a.Diags {
		if d.Msg == "function main is not declared in the main package" {
			t.Errorf("spurious main diag for a test file: %v", a.Diags)
		}
	}
}
