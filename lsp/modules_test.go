package lsp

import (
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/mod"
)

// The server resolves imports of modules as the compiler does, and goes to
// definitions in them.
func TestModules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	tmp := t.TempDir()
	root, cache, app := filepath.Join(tmp, "git"), filepath.Join(tmp, "cache"), filepath.Join(tmp, "app")
	t.Setenv("ALLOY_TEST_GIT_ROOT", root)
	t.Setenv("ALLOY_MODCACHE", cache)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Cleanup(func() { // the cache is read-only
		filepath.WalkDir(cache, func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.IsDir() {
				os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	repo := filepath.Join(root, "example.com/bob/tables")
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, "alloy.mod"), "module example.com/bob/tables\n")
	write(filepath.Join(repo, "tables.alloy"), "package tables\n\n// Title names the table.\nfunc Title() string { return \"t\" }\n")
	for _, a := range []string{"init -q -b main", "add -A", "commit -q -m x", "tag v1.0.0"} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com"}, strings.Fields(a)...)...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", a, err, out)
		}
	}
	const main = "package main\n\nimport (\n\t\"fmt\"\n\t\"example.com/bob/tables\"\n)\n\nfunc main() {\n\tfmt.Println(tables.Title())\n}\n"
	write(filepath.Join(app, "main.alloy"), main)
	write(filepath.Join(app, "alloy.mod"), "module example.com/ann/app\n\nrequire example.com/bob/tables v1.0.0\n")

	uri := uriOf(filepath.Join(app, "main.alloy"))
	open := func() *client {
		c := start(t)
		c.call("initialize", map[string]any{})
		c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "text": main}})
		return c
	}
	// Nothing is fetched for an editor.
	c := open()
	if d := c.diagnostics(uri); !strings.Contains(d, "4:1 module example.com/bob/tables v1.0.0 is not downloaded; run: alloyc mod download") {
		t.Errorf("before the download:\n%s", d)
	}
	if err := mod.Download(app, io.Discard); err != nil {
		t.Fatal(err)
	}
	c = open()
	if d := c.diagnostics(uri); d != "" {
		t.Fatalf("diagnostics:\n%s", d)
	}
	// A dependency that uses what isn't allowed: said at the import.
	const reads = "package tables\n\nimport \"os\"\n\nfunc Title() string { return os.Getenv(\"T\").or(\"\") }\n"
	write(filepath.Join(tmp, "tables/alloy.mod"), "module example.com/bob/tables\n")
	write(filepath.Join(tmp, "tables/tables.alloy"), reads)
	projectFile, err := os.ReadFile(filepath.Join(app, "alloy.mod"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(app, "alloy.mod"), string(projectFile)+"replace example.com/bob/tables => ../tables\n")
	if d := open().diagnostics(uri); !strings.Contains(d, "4:1 in example.com/bob/tables: the module example.com/bob/tables uses env, which alloy.mod doesn't allow it") {
		t.Errorf("not allowed:\n%s", d)
	}
	write(filepath.Join(app, "alloy.mod"), string(projectFile))
	at := params(uri, where(main, "Title", 1, 1))
	r, _ := c.call("textDocument/definition", at)
	in := uriOf(filepath.Join(cache, "example.com/bob/tables@v1.0.0/tables.alloy"))
	if !strings.Contains(js(r), in) || !strings.Contains(js(r), `"line":3`) {
		t.Errorf("definition: %s", js(r))
	}
	if r, _ := c.call("textDocument/hover", at); !strings.Contains(js(r), "Title names the table.") {
		t.Errorf("hover: %s", js(r))
	}
	if r, _ := c.call("textDocument/completion", params(uri, where(main, "Title", 1, 0))); !strings.Contains(js(r), `"Title"`) {
		t.Errorf("completion: %s", js(r))
	}
	at["newName"] = "Name"
	if _, e := c.call("textDocument/rename", at); e == nil || !strings.Contains(js(e), "downloaded module") {
		t.Errorf("rename: %s", js(e))
	}
	// What the build refuses in a dependency shows on the line that imports it.
	local := filepath.Join(tmp, "tables")
	write(filepath.Join(local, "alloy.mod"), "module example.com/bob/tables\n")
	write(filepath.Join(local, "tables.alloy"), "package tables\n\nextern func abs(x int32) int32\n\nfunc Title() string { return \"t\" }\n")
	write(filepath.Join(app, "alloy.mod"), "module example.com/ann/app\n\nrequire example.com/bob/tables v1.0.0\nreplace example.com/bob/tables => ../tables\n")
	if d := open().diagnostics(uri); !strings.Contains(d, "4:1 in example.com/bob/tables: the module example.com/bob/tables calls C, which alloy.mod doesn't allow it") {
		t.Errorf("an error of a dependency:\n%s", d)
	}
	write(filepath.Join(app, "alloy.mod"), "module example.com/ann/app\n\nrequire example.com/bob/tables v1.0.0\n")

	// The definition's file opens without errors of its own.
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": in, "text": "package tables\n\nfunc Title() string { return \"t\" }\n"}})
	if d := c.diagnostics(in); d != "" {
		t.Errorf("diagnostics in the module:\n%s", d)
	}
}
