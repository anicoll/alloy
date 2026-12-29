package mod

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCompare(t *testing.T) {
	// Each is before the next.
	order := []string{"v0.0.0-20250101000000-abcdefabcdef", "v0.0.0-20260101000000-000000000000", "v0.0.0", "v0.1.0",
		"v1.0.0-alpha", "v1.0.0-alpha.1", "v1.0.0-alpha.beta", "v1.0.0-beta.2", "v1.0.0-beta.11", "v1.0.0-rc.1", "v1.0.0",
		"v1.0.1", "v1.9.0", "v1.10.0", "v2.0.0"}
	for i, a := range order {
		if !ValidVersion(a) {
			t.Errorf("%s is not valid", a)
		}
		for j, b := range order {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", a, b, got, want)
			}
		}
	}
	for _, v := range []string{"", "1.0.0", "v1", "v1.0", "v01.0.0", "v1.0.0+meta", "-v1.0.0", "v1.0.0-", "v1.0.0-a..b", "v1.0.0 ", "v1.0.0/x"} {
		if ValidVersion(v) {
			t.Errorf("%q is valid", v)
		}
	}
}

func TestPseudoVersion(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.FixedZone("east", 3600))
	commit := "0123456789abcdef0123456789abcdef01234567"
	for path, want := range map[string]string{
		"example.com/a":    "v0.0.0-20260304040607-0123456789ab",
		"example.com/a/v3": "v3.0.0-20260304040607-0123456789ab",
	} {
		v := pseudoVersion(path, at, commit)
		if v != want || !ValidVersion(v) || !matches(path, v) || !pseudoSyntax.MatchString(v) {
			t.Errorf("pseudoVersion(%s) = %s, want %s", path, v, want)
		}
	}
}

func TestPaths(t *testing.T) {
	for _, p := range []string{"example.com/a", "github.com/Bob/my-tables_2", "a.io/x/y/v2", "host.example.com/~u/r.git"} {
		if err := CheckPath(p); err != nil {
			t.Error(err)
		}
	}
	for _, p := range []string{"", "example.com", "strings", "./a.b/c", "-x.com/a", "example.com/-a", "example.com/.git", "example.com/a/..",
		"example.com/a//b", "example.com/a/", "/example.com/a", "example.com:22/a", "user@example.com/a", "example.com/a b",
		"example.com/a\\b", "Example.com/a", "example.com/a@v1", "example.com/a/v1", "example.com/a%2f", "ext::sh.x/a"} {
		if CheckPath(p) == nil {
			t.Errorf("%q is accepted", p)
		}
	}
}

func TestModFile(t *testing.T) {
	text := `// A report.
module example.com/ann/report

alloy 0.1

require example.com/bob/tables v1.4.0 // for the table
require example.com/eve/colour v0.3.1

replace example.com/bob/tables => ../tables
`
	f, err := ParseFile("alloy.mod", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Format()) != text {
		t.Errorf("format changed the file:\n%s", f.Format())
	}
	f.setRequire("example.com/bob/tables", "v1.5.0")
	f.setRequire("example.com/new/one", "v0.1.0")
	f.dropRequire("example.com/eve/colour")
	want := strings.Replace(text, "v1.4.0 //", "v1.5.0 //", 1)
	want = strings.Replace(want, "require example.com/eve/colour v0.3.1\n", "require example.com/new/one v0.1.0\n", 1)
	if string(f.Format()) != want {
		t.Errorf("got:\n%s\nwant:\n%s", f.Format(), want)
	}
	for text, want := range map[string]string{
		"require example.com/a v1.0.0\n":                                                     `no "module" line`,
		"module example.com/a\nrequire example.com/b -x\n":                                   "not a version",
		"module example.com/a\nrequire -b v1.0.0\n":                                          "not a module path",
		"module example.com/a\nrequire example.com/b v2.0.0\n":                               "/v2",
		"module example.com/a\nrequire example.com/b v1.0.0\nrequire example.com/b v1.1.0\n": "twice",
		"module example.com/a\nexec rm\n":                                                    "alloy.mod:2: expected",
		"module example.com/a\nalloy 99.0\nsomething new\n":                                  "needs alloyc 99.0 or later",
	} {
		if _, err := ParseFile("alloy.mod", []byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", text, err, want)
		}
	}
}

func TestSums(t *testing.T) {
	text := "a.com/x v1.0.0 sha256:aa\na.com/x v1.0.0/alloy.mod sha256:bb\n"
	s, err := ParseSums("alloy.sum", []byte(text))
	if err != nil || string(s.Format()) != text {
		t.Fatalf("%v: %s", err, s.Format())
	}
	for _, bad := range []string{"a.com/x v1.0.0\n", "a.com/x v1.0.0 md5:aa\n", "a.com/x v1.0.0 sha256:aa\na.com/x v1.0.0 sha256:bb\n"} {
		if _, err := ParseSums("alloy.sum", []byte(bad)); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestHashAndCache(t *testing.T) {
	cache := t.TempDir()
	defer removeTree(cache)
	files := []blob{{"b/c.alloy", []byte("c")}, {"alloy.mod", []byte("module example.com/A\n")}}
	// As hash.go says it is made, worked out with sha256sum.
	const want = "sha256:90da234a00e3cbecd69a387c957fa14dcb70be2f2668a37f2ad5ae43735ba3f3"
	got := hashFiles(files)
	if got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
	slices.Reverse(files)
	if again := hashFiles(files); again != got {
		t.Errorf("the order of the files counts: %s, %s", got, again)
	}
	done := make(chan error)
	for range 8 {
		go func() { done <- addToCache(cache, "example.com/A", "v1.0.0", files) }()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(cache, "example.com", "!a@v1.0.0")
	if onDisk, err := HashDir(dir); err != nil || onDisk != got {
		t.Errorf("HashDir = %s, %v, want %s", onDisk, err, got)
	}
	for _, name := range []string{dir, filepath.Join(dir, "b"), filepath.Join(dir, "b", "c.alloy")} {
		if fi, err := os.Stat(name); err != nil || fi.Mode().Perm()&0o222 != 0 {
			t.Errorf("%s is not read-only: %v", name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(cache, ".tmp-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestCheckNames(t *testing.T) {
	if err := checkNames([]string{"a/b.alloy", "a/c.alloy", ".gitignore", "console.alloy", "com10"}); err != nil {
		t.Error(err)
	}
	for _, names := range [][]string{{"../x"}, {"a/../../x"}, {"/x"}, {"a//b"}, {".git/config"}, {"a/.GIT/x"}, {"a\\b"}, {"c:x"},
		{"x\ny"}, {"x."}, {"é.txt"}, {"nul"}, {"a/CON.alloy"}, {"com1.txt"}, {"Lpt9"}, {"a.alloy", "A.alloy"}, {"Dir/a", "dir/b"}} {
		if checkNames(names) == nil {
			t.Errorf("%q are accepted", names)
		}
	}
}

// Minimal version selection takes the highest of the versions required, not
// the latest there is.
func TestBuildList(t *testing.T) {
	file := func(lines ...string) *File {
		f, err := ParseFile("alloy.mod", []byte(strings.Join(lines, "\n")))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	mods := map[version]*File{
		{"a.com/a", "v1.0.0"}: file("module a.com/a", "require a.com/c v1.1.0"),
		{"a.com/b", "v1.0.0"}: file("module a.com/b", "require a.com/c v1.2.0", "require a.com/main v1.0.0"),
		{"a.com/c", "v1.0.0"}: file("module a.com/c"),
		{"a.com/c", "v1.1.0"}: file("module a.com/c", "require a.com/d v1.0.0"),
		{"a.com/c", "v1.2.0"}: file("module a.com/c"),
		{"a.com/d", "v1.0.0"}: file("module a.com/d"),
	}
	main := file("module a.com/main", "require a.com/a v1.0.0", "require a.com/b v1.0.0", "require a.com/c v1.0.0")
	p := &Project{Root: t.TempDir(), Main: &Module{Path: "a.com/main", File: main}}
	if _, err := p.build(func(path, v string) (*Module, error) {
		f := mods[version{path, v}]
		if f == nil {
			t.Fatalf("asked for %s %s", path, v)
		}
		return &Module{Path: path, Version: v, File: f}, nil
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range p.sorted() {
		got = append(got, m.Path+" "+m.Version)
	}
	// d is in the build because a version of c that was required needs it.
	want := []string{"a.com/a v1.0.0", "a.com/b v1.0.0", "a.com/c v1.2.0", "a.com/d v1.0.0", "a.com/main "}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// repo makes a repository that the test forge serves as example.com/a/b.
func testRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	t.Setenv("ALLOY_TEST_GIT_ROOT", root)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir := filepath.Join(root, "github.com", "bob", "tables")
	if err := os.MkdirAll(filepath.Join(dir, "csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"alloy.mod": "module github.com/bob/tables\n", "csv/csv.alloy": "package csv\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"init -q -b main", "add -A", "commit -q -m x"} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, strings.Fields(a)...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", a, err, out)
		}
	}
}

// A forge's repository is the owner and the name: nothing else is asked for,
// which could bring up a prompt.
func TestLocateOnAForge(t *testing.T) {
	testRepo(t)
	g, err := newFetcher()
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	_, sub, err := g.locate("github.com/bob/tables/csv")
	if err != nil || sub != "csv" || len(g.repos) != 1 || len(g.fails) != 0 {
		t.Errorf("locate: sub %q, %v; asked %d, failed %v", sub, err, len(g.repos), g.fails)
	}
}

func TestFetchLimits(t *testing.T) {
	testRepo(t)
	for name, set := range map[string]func(){
		"fetching took longer than": func() { fetchTime = time.Nanosecond },
		"fetching wrote more than":  func() { maxTemp = 1 },
	} {
		oldTime, oldSize := fetchTime, maxTemp
		set()
		g, err := newFetcher()
		if err != nil {
			t.Fatal(err)
		}
		_, err = g.get("github.com/bob/tables", "")
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("error %v, want %q", err, name)
		}
		g.close()
		if _, err := os.Stat(g.tmp); err == nil {
			t.Errorf("%s is left", g.tmp)
		}
		fetchTime, maxTemp = oldTime, oldSize
	}
}

// Only the directory of a downloaded version does without alloy.sum, not any
// project that happens to lie in the cache.
func TestDownloadedProject(t *testing.T) {
	cache := t.TempDir()
	defer removeTree(cache)
	if err := addToCache(cache, "example.com/a", "v1.0.0-RC.1", []blob{{"alloy.mod", []byte("module example.com/a\n")}}); err != nil {
		t.Fatal(err)
	}
	p := &Project{Cache: cache, Root: moduleDir(cache, "example.com/a", "v1.0.0-RC.1"), Main: &Module{Path: "example.com/a"}}
	if !p.downloaded() {
		t.Error("a downloaded module isn't taken for one")
	}
	for _, root := range []string{filepath.Join(cache, "mine"), filepath.Join(cache, "example.com", "a@v9.0.0"), filepath.Join(p.Root, "sub"), t.TempDir()} {
		p.Root = root
		if p.downloaded() {
			t.Errorf("%s is taken for a downloaded module", root)
		}
	}
}

// A build machine gives its token through an askpass program: without a
// terminal those stay, and only the terminal is never asked.
func TestAskpassWithoutATerminal(t *testing.T) {
	if interactive() {
		t.Skip("a terminal is there")
	}
	t.Setenv("GIT_ASKPASS", "/usr/bin/token")
	t.Setenv("SSH_ASKPASS", "/usr/bin/key")
	for _, prompt := range []bool{false, true} {
		env := gitEnv(prompt)
		last := map[string]string{}
		for _, e := range env {
			name, value, _ := strings.Cut(e, "=")
			last[name] = value
		}
		if last["GIT_ASKPASS"] != "/usr/bin/token" || last["SSH_ASKPASS"] != "/usr/bin/key" {
			t.Errorf("askpass programs are gone: %q, %q", last["GIT_ASKPASS"], last["SSH_ASKPASS"])
		}
		if !prompt && last["GIT_TERMINAL_PROMPT"] != "0" {
			t.Error("git may ask on the terminal")
		}
	}
}

func TestImportsOtherTargetBroken(t *testing.T) {
	dir := t.TempDir()
	other := "darwin"
	if runtime.GOOS == "darwin" {
		other = "linux"
	}
	files := map[string]string{
		"alloy.mod":                  "module example.com/ann/app\n",
		"main.alloy":                 "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(1) }\n",
		"broken_" + other + ".alloy": "package main\n\nfunc Broken( {\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := newProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	imps, err := p.imports(&log)
	if err == nil || !strings.Contains(err.Error(), "fix its syntax errors first") || !strings.Contains(err.Error(), "broken_"+other+".alloy") {
		t.Fatalf("imports: %v, want an error naming the other system's broken file", err)
	}
	if !strings.Contains(log.String(), "has errors") {
		t.Errorf("log %q, want a has-errors warning", log.String())
	}
	if !slices.Contains(imps, "fmt") {
		t.Errorf("imports %v, want fmt", imps)
	}
}
