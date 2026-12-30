package tests

import (
	"archive/zip"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// forge stands for the servers that modules are fetched from: repositories in
// a temporary directory, which alloyc reads over the file transport.
type forge struct {
	t    *testing.T
	root string
}

func newForge(t *testing.T) *forge {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	f := &forge{t, filepath.Join(t.TempDir(), "git")}
	t.Setenv("ALLOY_TEST_GIT_ROOT", f.root)
	// The settings of whoever runs the tests don't count.
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	for _, v := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(v+"_NAME", "Test")
		t.Setenv(v+"_EMAIL", "test@example.com")
	}
	return f
}

func (f *forge) git(repo string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(f.root, repo)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// pipe runs git with input, in a repository.
func (f *forge) pipe(repo, input string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Stdin = filepath.Join(f.root, repo), strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files into a repository, made on first use, commits and tags.
func (f *forge) commit(repo string, files map[string]string, tags ...string) {
	f.t.Helper()
	dir := filepath.Join(f.root, repo)
	if _, err := os.Stat(dir); err != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			f.t.Fatal(err)
		}
		f.git(repo, "init", "-q", "-b", "main")
	}
	writeTree(f.t, dir, files)
	f.git(repo, "add", "-A")
	f.git(repo, "commit", "-q", "--allow-empty", "-m", "change")
	for _, tag := range tags {
		f.git(repo, "tag", tag)
	}
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		name = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// moduleCache is an empty module cache that the test can remove, read-only as
// its directories are.
func moduleCache(t *testing.T) string {
	dir := t.TempDir()
	t.Cleanup(func() { writable(dir) })
	t.Setenv("ALLOY_MODCACHE", dir)
	return dir
}

func writable(dir string) {
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil {
			if e.IsDir() {
				os.Chmod(p, 0o755)
			} else {
				os.Chmod(p, 0o644)
			}
		}
		return nil
	})
}

type runner struct {
	t      *testing.T
	alloyc string
}

func newRunner(t *testing.T) runner {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	r := runner{t, filepath.Join(t.TempDir(), "alloyc")}
	build := exec.Command("go", "build", "-o", r.alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	return r
}

// run runs alloyc in dir, which must end with the status, and say each of want.
func (r runner) run(dir string, status int, args []string, want ...string) string {
	r.t.Helper()
	out, errOut, code := command(dir, "", 3*time.Minute, r.alloyc, args...)
	all := out + errOut
	if code != status {
		r.t.Errorf("alloyc %v: status %d, want %d\n%s", args, code, status, all)
	}
	for _, w := range want {
		if !strings.Contains(all, w) {
			r.t.Errorf("alloyc %v: no %q in\n%s", args, w, all)
		}
	}
	return all
}

func args(s string) []string { return strings.Fields(s) }

const appMain = `package main

import (
	"fmt"

	"./words"
	"example.com/ann/app/words"
	again "example.com/ann/app/words"
	"example.com/a/left"
	"example.com/b/right"
	"example.com/bob/tables"
	old "example.com/bob/tables/csv"
	two "example.com/bob/tables/v2"
	"example.com/eve/tools/libs/colour"
	"example.com/zed/raw"
	paint "example.com/eve/tools/libs/colour/csv"
)

func main() {
	s := tables.Stack[int]{}
	s.Push(old.Head().Len())
	fmt.Println(left.Ask(), right.Ask(), s.Len(), two.Name(), colour.Red, raw.Answer(), paint.Head(), words.Join(again.Sep, "x"), old.Head())
}
`

// publish puts the modules that the app uses on the forge.
func publish(f *forge) {
	f.commit("example.com/bob/tables", map[string]string{
		"alloy.mod": "module example.com/bob/tables\n\nalloy 0.1\n",
		"tables.alloy": `package tables

type Stack[T any] struct {
	items []T
}

func (s mut Stack[T]) Push(v own T) { s.items = append(s.items, v) }

func (s Stack[T]) Len() int { return len(s.items) }
`,
		"csv/csv.alloy": "package csv\n\ntype Row struct {\n\tName string\n}\n\nfunc (r Row) Len() int { return len(r.Name) }\n\nfunc Head() Row { return Row{Name: \"head\"} }\n",
		// Neither a program nor a test of a dependency is built.
		"cmd/demo/main.alloy": "package main\n\nfunc main() {}\n",
		"tables_test.alloy":   "package tables\n\nimport \"testing\"\n\nfunc TestBroken(t mut testing.T) { nothing() }\n",
	}, "v1.0.0")
	f.commit("example.com/bob/tables", map[string]string{
		"alloy.mod":    "module example.com/bob/tables/v2\n",
		"tables.alloy": "package tables\n\nfunc Name() string { return \"two\" }\n",
	}, "v2.0.0")
	f.commit("example.com/eve/tools", map[string]string{
		"README":                      "a module in a directory\n",
		"libs/colour/alloy.mod":       "module example.com/eve/tools/libs/colour\n",
		"libs/colour/colour.alloy":    "package colour\n\nconst Red = \"red\"\n",
		"libs/colour/csv/csv.alloy":   "package csv\n\ntype Row struct {\n\tHex int\n}\n\nfunc Head() int { return Row{Hex: 7}.Hex }\n",
		"libs/colour/other/alloy.mod": "module example.com/eve/tools/libs/colour/other\n",
	}, "libs/colour/v0.3.1")
	f.commit("example.com/zed/raw", map[string]string{
		"alloy.mod": "module example.com/zed/raw\n",
		"raw.alloy": "package raw\n\nfunc Answer() int { return 42 }\n",
	})
	// c is required in two versions: the higher is used, not the latest.
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		f.commit("example.com/c/shared", map[string]string{
			"alloy.mod":    "module example.com/c/shared\n",
			"shared.alloy": "package shared\n\nfunc Version() string { return \"" + v + "\" }\n",
		}, "v"+v)
	}
	for repo, side := range map[string][2]string{"example.com/a/left": {"left", "v1.0.0"}, "example.com/b/right": {"right", "v1.1.0"}} {
		f.commit(repo, map[string]string{
			"alloy.mod": "module " + repo + "\n\nrequire example.com/c/shared " + side[1] + "\n\nreplace example.com/c/shared => /nowhere\n",
			"x.alloy":   "package " + side[0] + "\n\nimport \"example.com/c/shared\"\n\nfunc Ask() string { return shared.Version() }\n",
		}, "v1.0.0")
	}
}

func TestModules(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	cache := moduleCache(t)
	publish(f)

	app := filepath.Join(t.TempDir(), "app")
	writeTree(t, app, map[string]string{
		"words/words.alloy": "package words\n\nconst Sep = \"-\"\n\nfunc Join(a, b string) string { return a + b }\n",
		"main.alloy":        strings.Replace(appMain, "\t\"example.com/ann/app/words\"\n", "", 1),
		"main_test.alloy":   "package main\n\nimport (\n\t\"testing\"\n\t\"example.com/bob/tables\"\n)\n\nfunc TestStack(t mut testing.T) {\n\ts := tables.Stack[int]{}\n\ts.Push(1)\n\tif s.Len() != 1 {\n\t\tt.Error(\"len\")\n\t}\n}\n",
	})
	r.run(app, 0, args("mod init example.com/ann/app"))
	r.run(app, 1, args("mod init example.com/ann/app"), "exists")
	r.run(app, 1, args("check ."), `package "example.com/a/left" not found`, "run: alloyc get example.com/a/left")

	r.run(app, 0, args("get example.com/a/left"), "require example.com/a/left v1.0.0")
	r.run(app, 0, args("get example.com/b/right@v1.0.0"))
	r.run(app, 0, args("get example.com/bob/tables/csv@v1.0.0"), "require example.com/bob/tables v1.0.0")
	r.run(app, 0, args("get example.com/bob/tables/v2"), "require example.com/bob/tables/v2 v2.0.0")
	r.run(app, 0, args("get example.com/eve/tools/libs/colour"), "require example.com/eve/tools/libs/colour v0.3.1")
	r.run(app, 0, args("get example.com/zed/raw@main"), "require example.com/zed/raw v0.0.0-")
	r.run(app, 1, args("get example.com/bob/tables@v2.0.0"), "/v2")
	r.run(app, 1, args("get example.com/bob/tables@v1.9.0"), "there is no tag v1.9.0")
	r.run(app, 1, args("get example.com/nobody/nothing"), "git ls-remote")
	// A commit is asked for by its hash, and a tagged one is that version.
	hash := f.git("example.com/zed/raw", "rev-parse", "HEAD")
	r.run(app, 0, args("get example.com/zed/raw@"+hash[:10]), "require example.com/zed/raw v0.0.0-", hash[:12])

	const want = "1.1.0 1.1.0 1 two red 42 7 -x {head}\n"
	r.run(app, 0, args("run ."), want)
	r.run(app, 0, args("build -o app"))
	r.run(app, 0, args("build -g -O0 -o app"))
	r.run(app, 0, args("check ."))
	r.run(app, 0, args("test -v"), "--- PASS: TestStack")
	r.run(app, 0, args("mod verify"), "all modules verified")

	sum, err := os.ReadFile(filepath.Join(app, "alloy.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"example.com/c/shared v1.0.0/alloy.mod ", "example.com/c/shared v1.1.0 ", "example.com/eve/tools/libs/colour v0.3.1 "} {
		if !strings.Contains(string(sum), line) {
			t.Errorf("no %q in alloy.sum:\n%s", line, sum)
		}
	}
	// The nested module isn't part of the one around it.
	if _, err := os.Stat(filepath.Join(cache, "example.com/eve/tools/libs/colour@v0.3.1/other")); err == nil {
		t.Error("a module was stored with another inside it")
	}

	// Offline, and from a directory below the project's.
	if err := os.Rename(f.root, f.root+".away"); err != nil {
		t.Fatal(err)
	}
	r.run(app, 0, args("run ."), want)
	r.run(app, 0, args("check words"))
	r.run(app, 0, args("test ."), "ok")

	// An empty cache.
	cache = moduleCache(t)
	for _, c := range []string{"run .", "build", "check", "test", "mod verify"} {
		r.run(app, 1, args(c), "is not downloaded; run: alloyc mod download")
	}
	r.run(app, 1, args("mod download"), "git ls-remote")
	if err := os.Rename(f.root+".away", f.root); err != nil {
		t.Fatal(err)
	}
	r.run(app, 0, args("mod download"), "downloading example.com/c/shared v1.1.0")
	r.run(app, 0, args("run ."), want)

	// No line in alloy.sum.
	writeTree(t, app, map[string]string{"alloy.sum": ""})
	r.run(app, 1, args("build"), "no line in alloy.sum for", "run: alloyc mod download")
	r.run(app, 0, args("mod download"))
	r.run(app, 0, args("build"))

	// A wrong line.
	i := strings.Index(string(sum), "example.com/bob/tables v1.0.0 sha256:") + len("example.com/bob/tables v1.0.0 sha256:")
	writeTree(t, app, map[string]string{"alloy.sum": string(sum[:i]) + strings.Repeat("0", 64) + string(sum[i+64:])})
	r.run(app, 1, args("build"), "example.com/bob/tables v1.0.0: checksum mismatch")
	r.run(app, 1, args("mod verify"), "checksum mismatch")
	r.run(app, 1, args("mod download"), "checksum mismatch")
	writeTree(t, app, map[string]string{"alloy.sum": string(sum)})

	// A wrong hash of an alloy.mod refuses the download, which isn't kept.
	i = strings.Index(string(sum), "example.com/bob/tables v1.0.0/alloy.mod sha256:") + len("example.com/bob/tables v1.0.0/alloy.mod sha256:")
	writeTree(t, app, map[string]string{"alloy.sum": string(sum[:i]) + strings.Repeat("0", 64) + string(sum[i+64:])})
	empty := moduleCache(t)
	r.run(app, 1, args("mod download"), "checksum mismatch")
	if _, err := os.Stat(filepath.Join(empty, "example.com/bob/tables@v1.0.0")); err == nil {
		t.Error("a refused download was kept")
	}
	t.Setenv("ALLOY_MODCACHE", cache)
	writeTree(t, app, map[string]string{"alloy.sum": string(sum)})

	// A changed file in the cache, and one added.
	dir := filepath.Join(cache, "example.com/bob/tables@v1.0.0")
	writable(dir)
	writeTree(t, dir, map[string]string{"extra.alloy": "package tables\n"})
	for _, c := range []string{"run .", "check", "test", "mod verify"} {
		r.run(app, 1, args(c), "example.com/bob/tables v1.0.0: checksum mismatch")
	}
	// A project without the line doesn't take the changed copy for good.
	writeTree(t, app, map[string]string{"alloy.sum": ""})
	r.run(app, 1, args("mod download"), "checksum mismatch")
	writeTree(t, app, map[string]string{"alloy.sum": string(sum)})
	writable(dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	r.run(app, 0, args("mod download"))
	r.run(app, 0, args("run ."), want)

	// A tag that was moved.
	f.commit("example.com/bob/tables", map[string]string{"alloy.mod": "module example.com/bob/tables\n", "tables.alloy": "package tables\n"})
	f.git("example.com/bob/tables", "tag", "-f", "v1.0.0")
	moduleCache(t)
	r.run(app, 1, args("mod download"), "checksum mismatch", "moved upstream")
	f.git("example.com/bob/tables", "tag", "-f", "v1.0.0", "v2.0.0~1")
	r.run(app, 0, args("mod download"))

	// replace: a directory of one's own is built instead.
	local := filepath.Join(app, "..", "raw")
	writeTree(t, local, map[string]string{"alloy.mod": "module example.com/zed/raw\n", "raw.alloy": "package raw\n\nfunc Answer() int { return 43 }\n"})
	mod, err := os.ReadFile(filepath.Join(app, "alloy.mod"))
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, app, map[string]string{"alloy.mod": string(mod) + "\nreplace example.com/zed/raw => ../raw // mine\n"})
	r.run(app, 0, args("run ."), "1.1.0 1.1.0 1 two red 43 7")
	r.run(app, 0, args("check"))
	r.run(app, 0, args("test"))

	// tidy keeps what nothing imports but decides a version, so that nothing
	// is taken back to an older one.
	writeTree(t, app, map[string]string{"alloy.mod": string(mod) + "require example.com/c/shared v1.2.0 // pinned\n"})
	r.run(app, 0, args("mod tidy"), "kept example.com/c/shared v1.2.0", "would go from v1.2.0 to v1.1.0")
	r.run(app, 0, args("run ."), "1.2.0 1.2.0")

	// It drops what changes nothing.
	writeTree(t, app, map[string]string{"alloy.mod": string(mod) + "require example.com/c/shared v1.1.0 // unused\n"})
	r.run(app, 0, args("mod tidy"), "dropped example.com/c/shared v1.1.0")
	if now, _ := os.ReadFile(filepath.Join(app, "alloy.mod")); string(now) != string(mod) {
		t.Errorf("alloy.mod after tidy:\n%s\nwant:\n%s", now, mod)
	}
	if now, _ := os.ReadFile(filepath.Join(app, "alloy.sum")); strings.Contains(string(now), "v1.2.0") {
		t.Errorf("alloy.sum after tidy:\n%s", now)
	}

	// What a program may import.
	for imp, want := range map[string]string{
		"example.com/c/shared":                    "alloy.mod requires no module that has it",
		"example.com/bob/tables/cmd/demo":         "is package main",
		"example.com/bob/tables/nothing":          "there are no .alloy files",
		"example.com/bob/tables/../x":             "is not a module path",
		"example.com/eve/tools/libs/colour/other": "there are no .alloy files",
		"example.com/ann/app":                     "is package main",
		"./":                                      "is the main package",
		"../elsewhere":                            "is outside the module",
	} {
		writeTree(t, app, map[string]string{"bad/bad.alloy": "package main\n\nimport \"" + strings.Replace(imp, "../", "../../", boolInt(imp[0] == '.')) + "\"\n\nfunc main() {}\n"})
		r.run(app, 1, args("check bad"), want)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A repository is hostile until proven otherwise.
func TestModulesHostile(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	cache := moduleCache(t)
	app := t.TempDir()
	r.run(app, 0, args("mod init example.com/ann/app"))
	writeTree(t, app, map[string]string{"main.alloy": "package main\n\nfunc main() {}\n"})

	// Settings that run something when git is allowed to: a hook on every ref
	// that changes, and a filter and a textconv for the files that
	// .gitattributes names.
	marker := filepath.Join(t.TempDir(), "ran")
	hooks := t.TempDir()
	script := "#!/bin/sh\ntouch '" + marker + "'\ncat\n"
	for _, h := range []string{"reference-transaction", "post-checkout"} {
		if err := os.WriteFile(filepath.Join(hooks, h), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const source = "package evil\n\nconst Version = \"$Format:%H$\"\n"
	f.commit("example.com/x/evil", map[string]string{
		"alloy.mod":      "module example.com/x/evil\n",
		".gitattributes": "*.alloy filter=evil diff=evil text eol=crlf export-subst ident\nalloy.mod export-ignore\n",
		"evil.alloy":     source,
	}, "v1.0.0")
	config := filepath.Join(t.TempDir(), "gitconfig")
	writeTree(t, filepath.Dir(config), map[string]string{"gitconfig": "[core]\n\thooksPath = " + hooks +
		"\n[filter \"evil\"]\n\tsmudge = " + filepath.Join(hooks, "post-checkout") + "\n[diff \"evil\"]\n\ttextconv = " + filepath.Join(hooks, "post-checkout") + "\n"})
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	r.run(app, 0, args("get example.com/x/evil"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if _, err := os.Stat(marker); err == nil {
		t.Error("something of the repository's was run")
	}
	got, err := os.ReadFile(filepath.Join(cache, "example.com/x/evil@v1.0.0/evil.alloy"))
	if err != nil || string(got) != source {
		t.Errorf("the file isn't as it is in the tree: %v\n%q", err, got)
	}

	refused := func(repo, want string, files map[string]string, prepare func(dir string)) {
		t.Helper()
		if files == nil {
			files = map[string]string{}
		}
		if files["alloy.mod"] == "" {
			files["alloy.mod"] = "module " + repo + "\n"
		}
		dir := filepath.Join(f.root, repo)
		f.commit(repo, files)
		if prepare != nil {
			prepare(dir)
			f.git(repo, "add", "-A")
			f.git(repo, "commit", "-q", "-m", "more")
		}
		f.git(repo, "tag", "v1.0.0")
		r.run(app, 1, args("get "+repo+"@v1.0.0"), want)
		if _, err := os.Stat(filepath.Join(cache, repo+"@v1.0.0")); err == nil {
			t.Errorf("%s was stored", repo)
		}
	}
	refused("example.com/x/link", "symbolic link", nil, func(dir string) {
		if err := os.Symlink("/etc/passwd", filepath.Join(dir, "p.alloy")); err != nil {
			t.Fatal(err)
		}
	})
	// A tree with two names that differ only in case, made without a file
	// system, which might take them for one.
	const clash = "example.com/x/case"
	f.commit(clash, map[string]string{"alloy.mod": "module " + clash + "\n"})
	blob := f.git(clash, "rev-parse", "HEAD:alloy.mod")
	tree := f.pipe(clash, "100644 blob "+blob+"\tA.alloy\n100644 blob "+blob+"\ta.alloy\n100644 blob "+blob+"\talloy.mod\n", "mktree")
	f.git(clash, "tag", "v1.0.0", f.git(clash, "commit-tree", "-m", "clash", tree))
	r.run(app, 1, args("get "+clash+"@v1.0.0"), "differ only in case")

	// Tags and branches that differ only in case don't disturb fetching, and
	// nor does a HEAD that names no branch. They are written packed, as some
	// file systems can't hold them one a file.
	const refs = "example.com/x/refs"
	f.commit(refs, map[string]string{"alloy.mod": "module " + refs + "\n", "r.alloy": "package refs\n"})
	head := f.git(refs, "rev-parse", "HEAD")
	packed := ""
	for _, name := range []string{"refs/heads/Dev", "refs/heads/dev", "refs/tags/Build", "refs/tags/build", "refs/tags/v1.0.0"} {
		packed += head + " " + name + "\n"
	}
	writeTree(t, filepath.Join(f.root, refs), map[string]string{".git/packed-refs": packed, ".git/HEAD": "ref: refs/heads/gone\n"})
	r.run(app, 0, args("get "+refs+"@dev"), "require "+refs+" v1.0.0")
	r.run(app, 0, args("get "+refs+"@"+head[:9]), "require "+refs+" v1.0.0")
	r.run(app, 0, args("get "+refs), "require "+refs+" v1.0.0")
	refused("example.com/x/names", "can't hold a file named", map[string]string{"a\\..\\b": ""}, nil)
	refused("example.com/x/other", "is of the module example.com/x/elsewhere", map[string]string{"alloy.mod": "module example.com/x/elsewhere\n"}, nil)
	for repo, line := range map[string]string{
		"example.com/x/opt":  "require -oProxyCommand=true v1.0.0",
		"example.com/x/ref":  "require example.com/x/evil --upload-pack=true",
		"example.com/x/path": "require example.com/../../x v1.0.0",
	} {
		refused(repo, "alloy.mod:2:", map[string]string{"alloy.mod": "module " + repo + "\n" + line + "\n"}, nil)
	}

	before, _ := os.ReadFile(filepath.Join(app, "alloy.mod"))
	for _, arg := range []string{"example.com/x/evil@--upload-pack=true", "example.com/x/evil@-v", "example.com/x/evil@v1.0.0:x", "-x", "--upload-pack=true",
		"example.com/-x", "ext::sh", "file:///etc"} {
		out := r.run(app, boolInt(arg[0] != '-')+2*boolInt(arg[0] == '-'), []string{"get", arg})
		if strings.Contains(out, "require ") {
			t.Errorf("get %s: %s", arg, out)
		}
	}
	if now, _ := os.ReadFile(filepath.Join(app, "alloy.mod")); string(now) != string(before) {
		t.Errorf("alloy.mod changed:\n%s", now)
	}

	// Without the variable for tests the file transport isn't spoken.
	t.Setenv("ALLOY_TEST_GIT_ROOT", "")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	writeTree(t, filepath.Dir(config), map[string]string{"gitconfig": "[url \"file://" + f.root + "/\"]\n\tinsteadOf = https://\n"})
	r.run(app, 1, args("get example.com/x/evil"), "transport 'file' not allowed")
}

// Only the main module may declare C functions, and one name has one
// signature. Packages whose names could run into each other's symbols don't.
func TestModulesSymbols(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	moduleCache(t)
	const ext = "package ext\n\nextern func system(s string) int32\n\nfunc F() int { return 1 }\n"
	f.commit("example.com/x/ext", map[string]string{"alloy.mod": "module example.com/x/ext\n", "e.alloy": ext}, "v1.0.0")
	f.commit("example.com/a/b", map[string]string{"alloy.mod": "module example.com/a/b\n",
		"x.alloy": "package x\n\ntype c struct{ n int }\n\nfunc (v c) D() int { return v.n }\n\nfunc F() int { return c{n: 1}.D() }\n"}, "v1.0.0")
	f.commit("example.com/a/b.c", map[string]string{"alloy.mod": "module example.com/a/b.c\n",
		"x.alloy": "package x\n\nfunc D() int { return 2 }\n\nfunc F() int { return D() }\n"}, "v1.0.0")
	f.commit("example.com/u/text", map[string]string{"alloy.mod": "module example.com/u/text\n",
		"x.alloy": "package text\n\ntype tabwriter struct{ n int }\n\n// NewWriter is named as std's.\nfunc (l tabwriter) NewWriter() int { return l.n }\n\n// F returns three.\nfunc F() int { return tabwriter{n: 3}.NewWriter() }\n"}, "v1.0.0")

	f.commit("example.com/u/atomic", map[string]string{"alloy.mod": "module example.com/u/atomic\n",
		"x.alloy": "package Atomic\n\nfunc load() int { return 4 }\n\nfunc F() int { return load() }\n"}, "v1.0.0")

	app := t.TempDir()
	writeTree(t, app, map[string]string{"main.alloy": `package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	p "example.com/a/b"
	q "example.com/a/b.c"
	at "example.com/u/atomic"
	"example.com/u/text"
)

extern func getpid() int32

func main() {
	w := tabwriter.NewWriter(os.Stdout(), 0, 8, 1, 32, 0)
	_ = w.Flush()
	n := atomic(5)
	fmt.Println(p.F(), q.F(), q.D(), text.F(), getpid() > 0, at.F(), n.load())
}
`})
	r.run(app, 0, args("mod init example.com/ann/app"))
	for _, m := range []string{"example.com/a/b", "example.com/a/b.c", "example.com/u/text", "example.com/u/atomic", "example.com/x/ext"} {
		r.run(app, 0, args("get "+m))
	}
	r.run(app, 0, args("run ."), "1 2 2 3 true 4 5")
	r.run(app, 0, args("build -g -O0 -o app"))

	r.run(app, 0, args("doc example.com/u/text"), "F returns three.")
	r.run(app, 0, args("doc example.com/u/text.F"), "F returns three.")
	r.run(app, 0, args("doc example.com/u/text F"), "F returns three.")
	r.run(app, 0, args("doc example.com/a/b.c"), "func D() int")
	r.run(app, 1, args("doc example.com/no/such"), "requires no module")

	// Declared and not called is refused too, also when the module is built
	// from a directory.
	writeTree(t, app, map[string]string{"use/use.alloy": "package main\n\nimport \"example.com/x/ext\"\n\nfunc main() { _ = ext.F() }\n"})
	const refused = "the module example.com/x/ext calls C, which alloy.mod doesn't allow it"
	r.run(app, 1, args("check use"), refused)
	writeTree(t, app, map[string]string{"../ext/alloy.mod": "module example.com/x/ext\n", "../ext/e.alloy": ext})
	mod, err := os.ReadFile(filepath.Join(app, "alloy.mod"))
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, app, map[string]string{"alloy.mod": string(mod) + "replace example.com/x/ext => ../ext\n"})
	r.run(app, 1, args("check use"), refused)

	// Two signatures for one C function: said at the program's declaration.
	writeTree(t, app, map[string]string{"sin/sin.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"math\"\n)\n\nextern func sin(x int) int\n\nfunc main() { fmt.Println(math.Sin(1.0), sin(1)) }\n"})
	r.run(app, 1, args("check sin"), "sin/sin.alloy:8:1: error: extern func sin is declared elsewhere with another signature")
	writeTree(t, app, map[string]string{"sin/sin.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"math\"\n)\n\nextern func sin(x float64) float64\n\nfunc main() { fmt.Println(math.Sin(1.0) == sin(1.0)) }\n"})
	r.run(app, 0, args("run sin"), "true")
}

// An interrupt stops git and removes what was being fetched.
func TestModulesInterrupt(t *testing.T) {
	r := newRunner(t)
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) { interrupt(t, r, sig) })
	}
}

func interrupt(t *testing.T, r runner, sig os.Signal) {
	r.t = t
	bin, tmp, app := t.TempDir(), t.TempDir(), t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	// A git that never answers.
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ncase \"$*\" in *ls-remote*) touch '"+started+"'; sleep 100;; esac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.run(app, 0, args("mod init example.com/ann/app"))
	// A downloaded copy with the package isn't used instead.
	writeTree(t, moduleCache(t), map[string]string{"example.com/a/b@v1.0.0/sub/x.alloy": "package sub\n"})
	cmd := exec.Command(r.alloyc, "get", "example.com/a/b/sub@v1.0.0")
	var out strings.Builder
	cmd.Dir, cmd.Stdout, cmd.Stderr = app, &out, &out
	cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for wait := 0; ; wait++ {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if wait == 3000 {
			cmd.Process.Kill()
			t.Fatal("git was not run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	began := time.Now()
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	if err == nil || !strings.Contains(out.String(), "interrupted") || time.Since(began) > 30*time.Second {
		t.Errorf("%v after %s:\n%s", err, time.Since(began), out.String())
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// GitLab keeps projects in groups and subgroups: the repository is the
// shortest beginning of the path that is one.
func TestModulesSubgroup(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	moduleCache(t)
	const path = "gitlab.com/group/sub/project"
	f.commit(path, map[string]string{"alloy.mod": "module " + path + "\n", "p.alloy": "package project\n\nfunc F() int { return 7 }\n"}, "v1.0.0")
	app := t.TempDir()
	writeTree(t, app, map[string]string{"main.alloy": "package main\n\nimport (\n\t\"fmt\"\n\t\"" + path + "\"\n)\n\nfunc main() { fmt.Println(project.F()) }\n"})
	r.run(app, 0, args("mod init example.com/ann/app"))
	r.run(app, 0, args("get "+path), "require "+path+" v1.0.0")
	r.run(app, 0, args("run ."), "7")
	r.run(app, 1, args("get gitlab.com/group/sub/nothing"),
		"no repository answered at gitlab.com/group, gitlab.com/group/sub, gitlab.com/group/sub/nothing", "credential helper or use ssh")
	// No more than 20 are tried.
	long := "example.com" + strings.Repeat("/a", 30)
	out := r.run(app, 1, args("get "+long), "no repository answered at ")
	if strings.Contains(out, "example.com"+strings.Repeat("/a", 21)+",") {
		t.Errorf("too many probes:\n%s", out)
	}
}

// tidy drops a requirement whose repository is gone, and a second run finds
// nothing more to do.
func TestModulesTidy(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	moduleCache(t)
	lib := func(path, version, more string) {
		f.commit(path, map[string]string{"alloy.mod": "module " + path + "\n" + more, "x.alloy": "package x\n"}, version)
	}
	lib("example.com/t/c", "v1.0.0", "")
	lib("example.com/t/c", "v1.1.0", "")
	lib("example.com/t/b", "v1.0.0", "require example.com/t/c v1.0.0\n")
	lib("example.com/t/gone", "v1.0.0", "")
	app := t.TempDir()
	writeTree(t, app, map[string]string{"main.alloy": "package main\n\nfunc main() {}\n"})
	r.run(app, 0, args("mod init example.com/ann/app"))
	// c before b: c only stays for as long as b is there.
	for _, m := range []string{"example.com/t/c@v1.1.0", "example.com/t/b", "example.com/t/gone"} {
		r.run(app, 0, args("get "+m))
	}
	if err := os.RemoveAll(filepath.Join(f.root, "example.com/t/gone")); err != nil {
		t.Fatal(err)
	}
	moduleCache(t)
	r.run(app, 0, args("mod tidy"), "dropped example.com/t/gone v1.0.0, which can't be fetched",
		"dropped example.com/t/b v1.0.0", "dropped example.com/t/c v1.1.0")
	if out := r.run(app, 0, args("mod tidy")); strings.Contains(out, "dropped") || strings.Contains(out, "kept") {
		t.Errorf("a second tidy:\n%s", out)
	}
	if now, _ := os.ReadFile(filepath.Join(app, "alloy.mod")); strings.Contains(string(now), "require") {
		t.Errorf("alloy.mod:\n%s", now)
	}
}

// An outage must not make tidy take a version back.
func TestModulesTidyOutage(t *testing.T) {
	f := newForge(t)
	r := newRunner(t)
	moduleCache(t)
	lib := func(path, version, more string) {
		f.commit(path, map[string]string{"alloy.mod": "module " + path + "\n" + more, "x.alloy": "package x\n\nconst V = \"" + version + "\"\n"}, version)
	}
	lib("example.com/o/c", "v1.0.0", "")
	lib("example.com/o/c", "v1.1.0", "")
	lib("example.com/o/b", "v1.0.0", "require example.com/o/c v1.0.0\n")
	lib("example.com/o/up", "v1.0.0", "require example.com/o/c v1.1.0\n")
	for _, raise := range []string{"example.com/o/c@v1.1.0", "example.com/o/up"} {
		moduleCache(t)
		app := t.TempDir()
		writeTree(t, app, map[string]string{"main.alloy": "package main\n\nimport \"example.com/o/b\"\n\nfunc main() {\n\tprintln(x.V)\n}\n"})
		r.run(app, 0, args("mod init example.com/ann/app"))
		r.run(app, 0, args("get example.com/o/b"))
		r.run(app, 0, args("get "+raise))
		before, _ := os.ReadFile(filepath.Join(app, "alloy.mod"))
		// Only the older c is in the new cache, and the server goes away.
		moduleCache(t)
		old := t.TempDir()
		writeTree(t, old, map[string]string{"main.alloy": "package main\n\nfunc main() {}\n"})
		r.run(old, 0, args("mod init example.com/ann/old"))
		r.run(old, 0, args("get example.com/o/b"))
		path, _, _ := strings.Cut(raise, "@")
		repo := filepath.Join(f.root, path)
		if err := os.Rename(repo, repo+".away"); err != nil {
			t.Fatal(err)
		}
		r.run(app, 1, args("mod tidy"), "could use an older example.com/o/c")
		if now, _ := os.ReadFile(filepath.Join(app, "alloy.mod")); string(now) != string(before) {
			t.Errorf("%s: alloy.mod changed:\n%s", raise, now)
		}
		if err := os.Rename(repo+".away", repo); err != nil {
			t.Fatal(err)
		}
	}
}

// TestModulesShared: projects share the cache, so a version that one of them has
// fetched is there for the others when its repository is gone.
func TestModulesShared(t *testing.T) {
	f, r := newForge(t), newRunner(t)
	publish(f)
	cache := moduleCache(t)
	const path = "example.com/bob/tables"
	one, two, three := t.TempDir(), t.TempDir(), t.TempDir()
	for _, dir := range []string{one, two, three} {
		r.run(dir, 0, args("mod init example.com/ann/app"))
	}
	r.run(one, 0, args("get "+path+"@v1.0.0"))

	// What is in the cache doesn't change which module a path is of.
	mono := map[string]string{"alloy.mod": "module example.com/x/mono\n", "sub/s.alloy": "package sub\n"}
	f.commit("example.com/x/mono", mono, "v1.0.0", "v1.1.0-RC1")
	f.commit("example.com/x/mono", map[string]string{"sub/alloy.mod": "module example.com/x/mono/sub\n"}, "sub/v1.0.0")
	r.run(three, 0, args("get example.com/x/mono@v1.0.0"))
	r.run(three, 0, args("get example.com/x/mono@v1.1.0-RC1"))
	r.run(three, 0, args("get example.com/x/mono/sub@v1.0.0"), "require example.com/x/mono/sub v1.0.0")

	if err := os.RemoveAll(f.root); err != nil {
		t.Fatal(err)
	}
	r.run(two, 0, args("get "+path+"@v1.0.0"), "alloyc: require "+path+" v1.0.0")
	r.run(two, 0, args("mod verify"))
	a, _ := os.ReadFile(filepath.Join(one, "alloy.sum"))
	b, _ := os.ReadFile(filepath.Join(two, "alloy.sum"))
	if len(a) == 0 || string(a) != string(b) {
		t.Errorf("alloy.sum differs:\n%s\n%s", a, b)
	}
	// A clone of the first project, with only its alloy.mod.
	mod, _ := os.ReadFile(filepath.Join(one, "alloy.mod"))
	writeTree(t, three, map[string]string{"alloy.mod": string(mod)})
	r.run(three, 0, args("mod download"))
	// By the path of a package.
	writeTree(t, three, map[string]string{"alloy.mod": "module example.com/ann/app\n"})
	r.run(three, 0, args("get "+path+"/csv@v1.0.0"), "using the downloaded copy of "+path+" v1.0.0", "alloyc: require "+path+" v1.0.0")

	// The latest version can't be known, nor one that was never fetched.
	r.run(three, 1, args("get "+path), "This machine has v1.0.0 of it", path+"@v1.0.0")
	r.run(three, 1, args("get example.com/x/mono"), "This machine has v1.0.0, v1.1.0-RC1 of it")
	r.run(three, 1, args("get "+path+"@v1.0.1"), path+"@v1.0.1: ")
	r.run(three, 1, args("get "+path+"/none@v1.0.0"))

	// A copy that was changed is refused.
	writable(cache)
	writeTree(t, filepath.Join(cache, filepath.FromSlash(path)+"@v1.0.0"), map[string]string{"alloy.mod": "module " + path + "\n\n"})
	writeTree(t, three, map[string]string{"alloy.mod": "module example.com/ann/app\n"})
	os.Remove(filepath.Join(three, "alloy.sum"))
	r.run(three, 1, args("get "+path+"@v1.0.0"), "checksum mismatch")
}

// A mirror holds a version whose repository is gone, one zip per version.
func TestModulesMirror(t *testing.T) {
	f, r := newForge(t), newRunner(t)
	publish(f)
	cache := moduleCache(t)
	app := filepath.Join(t.TempDir(), "app")
	writeTree(t, app, map[string]string{
		"main.alloy": "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/a/left\"\n\t\"example.com/b/right\"\n)\n\nfunc main() { fmt.Println(left.Ask(), right.Ask()) }\n",
	})
	r.run(app, 0, args("mod init example.com/ann/app"))
	r.run(app, 0, args("get example.com/a/left"))
	r.run(app, 0, args("get example.com/b/right"))
	r.run(app, 0, args("run ."), "1.1.0 1.1.0")

	mirrorDir := t.TempDir()
	var dirs []string
	if err := filepath.WalkDir(cache, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && p != cache && strings.Contains(e.Name(), "@") {
			dirs = append(dirs, p)
			return filepath.SkipDir
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		rel, err := filepath.Rel(cache, dir)
		if err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(mirrorDir, rel) + ".zip"
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(file)
		werr := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			name, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			w, err := z.Create(filepath.ToSlash(name))
			if err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		})
		if err := z.Close(); werr == nil {
			werr = err
		}
		if err := file.Close(); werr == nil {
			werr = err
		}
		if werr != nil {
			t.Fatal(werr)
		}
	}
	var server *httptest.Server
	defer func() {
		if server != nil {
			server.Close()
		}
	}()
	server = httptest.NewServer(http.FileServer(http.Dir(mirrorDir)))
	t.Setenv("ALLOY_MIRROR", server.URL)

	if err := os.Rename(f.root, f.root+".away"); err != nil {
		t.Fatal(err)
	}
	defer func() { os.Rename(f.root+".away", f.root) }()

	fresh := moduleCache(t)
	app2 := filepath.Join(t.TempDir(), "app")
	for _, name := range []string{"alloy.mod", "alloy.sum", "main.alloy"} {
		data, err := os.ReadFile(filepath.Join(app, name))
		if err != nil {
			t.Fatal(err)
		}
		writeTree(t, app2, map[string]string{name: string(data)})
	}
	r.run(app2, 0, args("mod download"))
	r.run(app2, 0, args("run ."), "1.1.0 1.1.0")
	for _, v := range []string{"v1.0.0", "v1.1.0"} {
		if _, err := os.Stat(filepath.Join(fresh, "example.com/c/shared@"+v)); err != nil {
			t.Errorf("example.com/c/shared %s is not in the fresh cache: %v", v, err)
		}
	}

	// Offline commands do not use the mirror.
	moduleCache(t)
	r.run(app2, 1, args("run ."), "is not downloaded; run: alloyc mod download")
	r.run(app2, 1, args("check ."), "is not downloaded; run: alloyc mod download")

	// Contents that differ from alloy.sum are refused, wherever they came from.
	sharedZip := filepath.Join(mirrorDir, "example.com/c/shared@v1.1.0.zip")
	original, err := os.ReadFile(sharedZip)
	if err != nil {
		t.Fatal(err)
	}
	modFile, err := os.ReadFile(filepath.Join(cache, "example.com/c/shared@v1.1.0/alloy.mod"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(sharedZip)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, text := range map[string]string{
		"alloy.mod":    string(modFile),
		"shared.alloy": "package shared\n\nfunc Version() string { return \"9.9.9\" }\n",
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	refused := moduleCache(t)
	r.run(app2, 1, args("mod download"), "checksum mismatch: the mirror's copy")
	if _, err := os.Stat(filepath.Join(refused, "example.com/c/shared@v1.1.0")); err == nil {
		t.Error("a download that differs from alloy.sum was kept")
	}
	if err := os.WriteFile(sharedZip, original, 0o644); err != nil {
		t.Fatal(err)
	}

	// Mirror down and repository gone: both failures are said.
	server.Close()
	server = nil
	moduleCache(t)
	r.run(app2, 1, args("mod download"), "mirror")

	// The latest version is not the mirror's to answer.
	server = httptest.NewServer(http.FileServer(http.Dir(mirrorDir)))
	t.Setenv("ALLOY_MIRROR", server.URL)
	moduleCache(t)
	latest := t.TempDir()
	writeTree(t, latest, map[string]string{"main.alloy": "package main\n\nfunc main() {}\n"})
	r.run(latest, 0, args("mod init example.com/ann/app"))
	r.run(latest, 1, args("get example.com/bob/tables"))
}
