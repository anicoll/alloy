package research120

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/slotgen"
)

// Regression tests for mutants that survived the suite although the mutated
// condition is the only guard against an unsafe decision
// (docs/research/120/flag-profiles.md section 5). Each pairs the unsafe
// program with a minimally different safe one, so that a decline of both
// would also fail.

func loadSource(t *testing.T, src string) *load.Program {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module probe\n\ngo 1.27\n", "main.go": "package main\n" + src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

// decisionIn returns the decision for the []byte allocated in fn.
func decisionIn(t *testing.T, src, fn string) string {
	t.Helper()
	for _, s := range lifetime.Analyse(loadSource(t, src), "test").Sites {
		if strings.HasSuffix(s.Function, "."+fn) && s.Object == "slice backing store" {
			return string(s.Decision)
		}
	}
	t.Fatalf("no []byte site in %s", fn)
	return ""
}

func TestSurvivingMutantGuards(t *testing.T) {
	t.Parallel()
	const joined = `
import "sync"

var total int

func use(b []byte) { total += int(b[0]) }

func work(n int) {
	b := make([]byte, n)
	b[0] = 1
	var wg sync.WaitGroup
	wg.Add(1)
	go func(b []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		use(b)
	}(b, &wg)
	wg.Wait()
}

func main() { work(8) }
`
	const loopSpawn = `
var ch = make(chan int, 8)

func g(b []byte) { ch <- int(b[0]) }

func child(b []byte) {
	for i := 0; i < 2; i++ {
		go g(b)
	}
}

func work(n int) {
	b := make([]byte, n)
	b[0] = 1
	go child(b)
}

func main() { work(8); <-ch; <-ch }
`
	const dynamic = `
type sink interface{ put([]byte) }

type keeper struct{ kept []byte }

func (k *keeper) put(b []byte) { k.kept = b }

type reader struct{ n int }

func (r *reader) put(b []byte) { r.n += int(b[0]) }

func work(n int, s sink) {
	b := make([]byte, n)
	b[0] = 1
	s.put(b)
}

func main() { work(8, &keeper{}); work(8, &reader{}) }
`
	for _, c := range []struct{ name, unsafe, safe string }{
		// M36: another group's Wait does not join the child.
		{"wait on another group", strings.Replace(strings.Replace(joined, "var wg sync.WaitGroup", "var wg, other sync.WaitGroup", 1), "\twg.Wait()", "\tother.Wait()", 1), joined},
		// M12: the child hands the buffer to two goroutines, so the first
		// one to finish is not its last reader.
		{"spawn in a loop", loopSpawn, strings.Replace(loopSpawn, "for i := 0; i < 2; i++ {\n\t\tgo g(b)\n\t}", "go g(b)", 1)},
		// M07: an interface method may keep its argument.
		{"dynamic call", dynamic, strings.Replace(strings.Replace(dynamic, "s sink)", "s *reader)", 1), "work(8, &keeper{}); ", "", 1)},
	} {
		if got := decisionIn(t, c.safe, "work"); got != string(lifetime.DecisionCandidate) {
			t.Errorf("%s: the safe twin must stay a candidate, or the decline below shows nothing: %s", c.name, got)
		}
		if got := decisionIn(t, c.unsafe, "work"); got == string(lifetime.DecisionCandidate) {
			t.Errorf("%s: accepted as a release candidate", c.name)
		}
	}
}

// M21: retention two calls down is retention by the callee.
func TestSlotReuseSeesNestedRetention(t *testing.T) {
	t.Parallel()
	const src = `
var kept []byte
var total int

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func inner(b []byte) { kept = b }
func outer(b []byte) { inner(b) }

func main() {
	c := &cache{}
	for i := 0; i < 8; i++ {
		c.put(i%4, []byte("abcd"))
		outer(c.slots[i%4])
	}
	println(string(kept), total)
}
`
	eligible := func(src string) bool {
		for _, s := range slotgen.Analyse(loadSource(t, src), "test").Sites {
			if len(s.Eligible) > 0 {
				return true
			}
		}
		return false
	}
	if !eligible(strings.Replace(src, "{ kept = b }", "{ total += int(b[0]) }", 1)) {
		t.Error("the slot must stay eligible when the nested callee only reads it")
	}
	if eligible(src) {
		t.Error("a slot whose value a nested callee keeps must not be reused")
	}
}
