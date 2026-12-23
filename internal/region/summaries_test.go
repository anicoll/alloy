package region

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/load"
)

// What a recursion returns may be more than was seen, as long as the result of
// a call goes back into the result of its caller.
func TestResultOfARecursionIsOpen(t *testing.T) {
	const src = `package main

func made(n int) *int { if n == 0 { return new(int) }; return made(n-1) }
func ping(p *int, n int) *int { if n == 0 { return p }; return pong(p, n) }
func pong(p *int, n int) *int { return ping(p, n-1) }
func there(p *int, n int) *int { if n == 0 { return p }; return back(p) }
func back(p *int) *int { there(nil, 0); return p }
func main() { made(1); ping(nil, 1); there(nil, 1) }
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	ctx := analysis.Build(prog)
	open, n := map[string]bool{"made": true, "ping": true, "pong": true}, 0
	for fn, fi := range summarise(ctx.Graph, ctx.Summaries) {
		if fn.Signature.Results().Len() == 0 {
			continue
		}
		n++
		if !fi.settled || fi.other[0] != open[fn.Name()] {
			t.Errorf("%s: settled %v, other %v, want %v", fn, fi.settled, fi.other[0], open[fn.Name()])
		}
		if takes := len(fn.Params) > 0 && fn.Name() != "made"; takes != (len(fi.params[0]) == 1) {
			t.Errorf("%s: returns parameters %v", fn, fi.params[0])
		}
	}
	if n != 5 {
		t.Errorf("%d functions, want 5", n)
	}
}
