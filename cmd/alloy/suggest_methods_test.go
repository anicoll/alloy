package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	suggestpkg "github.com/anicoll/alloy/internal/suggest"
)

// realProfile builds the main package in dir with the installed toolchain and
// returns the allocation profile that it writes to its first argument.
func realProfile(t *testing.T, dir string) string {
	t.Helper()
	bin, prof := filepath.Join(t.TempDir(), "prog"), filepath.Join(t.TempDir(), "mem.prof")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	if out, err := exec.Command(bin, prof).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return prof
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/m\n\ngo 1.27\n"
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const writeProfile = `
func writeProfile() {
	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		panic(err)
	}
	f.Close()
}
`

// Methods without a static caller hold the hot code of most servers (#187).
func TestSuggestListsMethodsWithoutStaticCaller(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"main.go": `package main

import (
	"os"
	"runtime"
	"runtime/pprof"

	"example.com/m/other"
)

type handler interface{ handle(n int) }

type srv struct{ last []byte }

func (s *srv) handle(n int) { s.last = make([]byte, n) }

type base struct{ last []byte }

func (b *base) handle(n int) { b.last = make([]byte, n) }

type embeds struct{ base }

type valued struct{ last []byte }

func (v *valued) set(n int) { v.last = make([]byte, n) }

type Outside struct{ last []byte }

func (o *Outside) Fill(n int) { o.last = make([]byte, n) }

var handlers = []handler{&srv{}, &embeds{}}

func main() {
	runtime.MemProfileRate = 1
	set := (&valued{}).set
	out := &Outside{}
	for range 100 {
		for _, h := range handlers {
			h.handle(4096)
		}
		set(4096)
		other.Call(out)
	}
	writeProfile()
}
` + writeProfile,
		"other/other.go": `package other

func Call(f interface{ Fill(int) }) { f.Fill(4096) }
`,
	})
	rep := suggestJSON(t, dir, "-profile="+realProfile(t, dir), ".")
	for _, fn := range []string{"srv).handle", "base).handle", "valued).set", "Outside).Fill"} {
		s := findSuggestion(t, &rep, fn)
		if s.Attribution != "exact" || s.Cost.Bytes < 100*4096 {
			t.Errorf("%s: %s, %d bytes, want exact and at least %d", fn, s.Attribution, s.Cost.Bytes, 100*4096)
		}
		if s.Eligibility != suggestpkg.Declined || len(s.Declines) == 0 {
			t.Errorf("%s: %s %q with declines %q, want declined with a reason", fn, s.Eligibility, s.EligibilityReason, s.Declines)
		}
	}
}

// suggest covers more functions than the rewrites do. It must not offer a
// rewrite that analyse, diff and build leave out.
func TestSuggestDoesNotOfferUnreachedRewrite(t *testing.T) {
	dir := writeTree(t, map[string]string{"main.go": `package main

import "fmt"

type summer interface{ sum(msgs [][]byte) int }

type t struct{}

func (t) sum(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		b := make([]byte, len(m))
		copy(b, m)
		for _, c := range b {
			total += int(c)
		}
	}
	return total
}

var s summer = t{}

func main() { fmt.Println(s.sum([][]byte{[]byte("hello")})) }
`})
	rep := suggestJSON(t, dir, ".")
	s := findSuggestion(t, &rep, "t).sum")
	if s.Eligibility != suggestpkg.Declined || !strings.Contains(s.EligibilityReason, "no static call") {
		t.Errorf("eligibility = %s %q", s.Eligibility, s.EligibilityReason)
	}
	if out, _, _ := runAlloy(t, dir, nil, "diff", "."); strings.Contains(out, "+++") {
		t.Errorf("diff rewrites the method, so this test shows nothing:\n%s", out)
	}
}
