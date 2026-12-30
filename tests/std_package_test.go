package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A std package can host its own _test.alloy files: in test mode the
// files declaring the package load from disk at std privilege, beside
// black-box package-main tests (#335).
func TestStdPackageTests(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	want := map[string][]string{
		"strconv": {"TestItoaAtoi", "TestFormatParseIntBase16", "TestWhiteBoxDigit", "TestRoundTripProperty"},
		"json":    {"TestRoundTrip", "TestScalars", "TestRoundTripProperty"},
		"sort":    {"TestInts", "TestIntsProperty"},
	}
	for _, pkg := range []string{"strconv", "json", "sort"} {
		dir, err := filepath.Abs(filepath.Join("..", "std", pkg))
		if err != nil {
			t.Fatal(err)
		}
		out, errOut, code := command(dir, "", time.Minute, alloyc, "test", "-v", dir)
		if code != 0 {
			t.Errorf("%s: exit status %d:\n%s%s", pkg, code, out, errOut)
			continue
		}
		if strings.Contains(out+errOut, "no tests to run") || !strings.Contains(out, "--- PASS") {
			t.Errorf("%s: no tests ran:\n%s%s", pkg, out, errOut)
		}
		for _, name := range want[pkg] {
			if !strings.Contains(out, "--- PASS: "+name) {
				t.Errorf("%s: %s did not pass:\n%s%s", pkg, name, out, errOut)
			}
		}
	}
}

// Only the std tree that the compiler was built from is std: a package is not
// for having a std package's name, or for being in a copy of std.
func TestNamedAsStdPackage(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	real, err := filepath.Abs(filepath.Join("..", "std"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(dir string, files map[string]string) string {
		t.Helper()
		for name, src := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	passing := "import \"testing\"\n\nfunc TestIt(t testing.T) {}\n"

	// What only std may use stays refused.
	unsafe := "package set\n\nfunc Bad() int {\n\tp := mem_alloc[int](1)\n\tmem_free(p, 1)\n\treturn ptr_load(p)\n}\n"
	for _, dir := range []string{"set", "std/container/set", "std/set"} {
		d := write(filepath.Join(tmp, "a", dir), map[string]string{"set.alloy": unsafe, "set_test.alloy": "package set\n\n" + passing})
		if dir == "std/set" {
			write(filepath.Join(tmp, "a"), map[string]string{"go.mod": "module github.com/anicoll/alloy\n", "std/embed.go": "package std\n"})
		}
		out, errOut, code := command(d, "", time.Minute, alloyc, "test", d)
		if code == 0 || !strings.Contains(out+errOut, "mem_alloc") {
			t.Errorf("%s: exit status %d, want mem_alloc refused:\n%s%s", dir, code, out, errOut)
		}
	}

	// A link into std's tree from elsewhere is std; one out of a directory
	// named std is not.
	if err := os.Symlink(filepath.Join(real, "sort"), filepath.Join(tmp, "linked")); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := command(tmp, "", time.Minute, alloyc, "test", "-v", "linked")
	if code != 0 || !strings.Contains(out, "--- PASS: TestIntsProperty") {
		t.Errorf("a link to std/sort: exit status %d:\n%s%s", code, out, errOut)
	}

	// Packages of one's own with std's names.
	for name, files := range map[string]map[string]string{
		"heap": {
			"alloy.mod":         "module github.com/me/app\n\nalloy 0.1\n",
			"util/util.alloy":   "package util\n\nfunc One() int { return 1 }\n",
			"heap/a.alloy":      "package heap\n\nimport \"github.com/me/app/util\"\n\nfunc Two() int { return util.One() + 1 }\n",
			"heap/a_test.alloy": "package heap\n\nimport \"testing\"\n\nfunc TestIt(t testing.T) {\n\tif Two() != 2 {\n\t\tt.Error(\"not two\")\n\t}\n}\n",
		},
		"strconv": {
			"strconv/a.alloy":      "package strconv\n\nimport \"strconv\"\n\nfunc Show(n int) string { return strconv.Itoa(n) }\n",
			"strconv/a_test.alloy": "package strconv\n\nimport \"testing\"\n\nfunc TestIt(t testing.T) {\n\tif Show(1) != \"1\" {\n\t\tt.Error(\"not 1\")\n\t}\n}\n",
		},
		"os": {
			"os/a.alloy":      "package os\n\nfunc One() int { return 1 }\n",
			"os/a_test.alloy": "package os\n\n" + passing,
		},
		"testing": {
			"testing/a.alloy":      "package testing\n\nfunc One() int { return 1 }\n",
			"testing/a_test.alloy": "package testing\n\n" + passing,
		},
	} {
		root := write(filepath.Join(tmp, "own", name), files)
		d := filepath.Join(root, name)
		out, errOut, code := command(d, "", time.Minute, alloyc, "test", "-v", d)
		if code != 0 || !strings.Contains(out, "--- PASS: TestIt") {
			t.Errorf("package %s: exit status %d:\n%s%s", name, code, out, errOut)
		}
	}
}

// The std tree of another checkout can't be tested by this compiler: its tests
// import std packages, which are the ones inside alloyc.
func TestOtherStdTree(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	build := func(name string, flags ...string) string {
		alloyc := filepath.Join(tmp, name)
		args := append(append([]string{"build"}, flags...), "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
		if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
			t.Fatalf("building alloyc: %v\n%s", err, out)
		}
		return alloyc
	}
	alloyc, release := build("alloyc"), build("release", "-trimpath")
	other := filepath.Join(tmp, "std")
	if err := os.CopyFS(other, os.DirFS(filepath.Join("..", "std"))); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.Abs(filepath.Join("..", "std"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "sort"), filepath.Join(tmp, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{alloyc, filepath.Join(other, "sort")},
		{alloyc, filepath.Join(other, "json")},
		{alloyc, filepath.Join(other, "strconv")},
		{alloyc, filepath.Join(tmp, "linked")},
		{release, filepath.Join(real, "sort")},
	} {
		out, errOut, code := command(tmp, "", time.Minute, c[0], "test", c[1])
		if code == 0 || !strings.Contains(out+errOut, "build alloyc from that tree") {
			t.Errorf("%s test %s: exit status %d:\n%s%s", filepath.Base(c[0]), c[1], code, out, errOut)
		}
	}
}
