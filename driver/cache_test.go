package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestProgramCache(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("HOME", dir)
	src, out := filepath.Join(dir, "p.alloy"), filepath.Join(dir, "p")
	build := func(text string) (printed, log string) {
		t.Helper()
		if err := os.WriteFile(src, []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\""+text+"\") }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var msg bytes.Buffer
		if err := Build(Options{Input: src, Out: out, Time: true, Stderr: &msg, Stdout: &msg}); err != nil {
			t.Fatal(err, msg.String())
		}
		b, err := exec.Command(out).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(b), msg.String()
	}
	hit := func(log string) bool { return bytes.Contains([]byte(log), []byte("cached")) }

	if p, l := build("one"); p != "one\n" || hit(l) {
		t.Fatalf("first build: %q\n%s", p, l)
	}
	if p, l := build("two"); p != "two\n" || hit(l) {
		t.Fatalf("a changed program came from the cache: %q\n%s", p, l)
	}
	// What the user does to the program must not reach the cache.
	if err := os.WriteFile(out, []byte("garbage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, l := build("two"); p != "two\n" || !hit(l) {
		t.Fatalf("an unchanged program: %q\n%s", p, l)
	}
	t.Setenv("ALLOYC_CACHE", "off")
	if p, l := build("two"); p != "two\n" || hit(l) {
		t.Fatalf("ALLOYC_CACHE=off: %q\n%s", p, l)
	}
	t.Setenv("ALLOYC_CACHE", "")

	link := filepath.Join(dir, "elsewhere")
	if err := os.Symlink(out, link); err != nil {
		t.Fatal(err)
	}
	if fetch(out, link, true) {
		t.Fatal("replaced something that isn't a regular file")
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for i, n := range []string{"old", "older", "new", "newest"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add([]time.Duration{-3, -4, -2, -1}[i] * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	prune(dir, 2)
	es, _ := os.ReadDir(dir)
	if len(es) != 2 || es[0].Name() != "new" || es[1].Name() != "newest" {
		t.Fatal(es)
	}
}

// A program can be run at once, whatever else is being started meanwhile.
func TestCopyIsNotBusy(t *testing.T) {
	program, err := exec.LookPath("true")
	if err != nil {
		t.Skip("there is no program to copy")
	}
	stop := make(chan struct{})
	var others sync.WaitGroup
	for range 4 {
		others.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					_ = exec.Command(program).Run()
				}
			}
		})
	}
	defer others.Wait()
	defer close(stop)
	for range 300 {
		to := filepath.Join(t.TempDir(), "program")
		if err := copyInto(program, to); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command(to).Run(); err != nil {
			t.Fatal(err)
		}
	}
}
