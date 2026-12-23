package difftest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// removable enumerates deletion candidates in an op tree: each returned
// closure returns a deep copy of the program with one op removed.
func (p *Program) clone() *Program {
	q := &Program{Seed: p.Seed, Quiet: p.Quiet, Wrap: p.Wrap, Noise: p.Noise, Trail: p.Trail}
	for _, u := range p.Units {
		u2 := u
		u2.Ops = cloneOps(u.Ops)
		q.Units = append(q.Units, u2)
	}
	return q
}

func cloneOps(ops []Op) []Op {
	out := make([]Op, len(ops))
	for i, o := range ops {
		o.Body = cloneOps(o.Body)
		o.Else = cloneOps(o.Else)
		out[i] = o
	}
	return out
}

// deleteNth removes the n-th op (pre-order across all units) and reports
// whether n was in range.
func (p *Program) deleteNth(n int) bool {
	count := 0
	var walk func(ops *[]Op) bool
	walk = func(ops *[]Op) bool {
		for i := 0; i < len(*ops); i++ {
			if count == n {
				*ops = append((*ops)[:i], (*ops)[i+1:]...)
				return true
			}
			count++
			if walk(&(*ops)[i].Body) || walk(&(*ops)[i].Else) {
				return true
			}
		}
		return false
	}
	for i := range p.Units {
		if walk(&p.Units[i].Ops) {
			return true
		}
	}
	return false
}

// Minimise greedily deletes ops, then whole units, keeping the program
// for which pred (which must hold on p) still holds. It is a one-minimal
// reducer: no single remaining op or unit can be deleted.
func Minimise(p *Program, pred func(src string) bool) *Program {
	cur := p.clone()
	for changed := true; changed; {
		changed = false
		for n := 0; ; n++ {
			cand := cur.clone()
			if !cand.deleteNth(n) {
				break
			}
			if pred(cand.Render()) {
				cur = cand
				changed = true
				n--
			}
		}
		for i := 0; i < len(cur.Units) && len(cur.Units) > 1; i++ {
			cand := cur.clone()
			cand.Units = append(cand.Units[:i], cand.Units[i+1:]...)
			if pred(cand.Render()) {
				cur = cand
				changed = true
				i--
			}
		}
	}
	return cur
}

// MinimiseLoop deletes body statements while pred holds.
func MinimiseLoop(p *LoopProgram, pred func(src string) bool) *LoopProgram {
	cur := &LoopProgram{Seed: p.Seed, Body: append([]string{}, p.Body...)}
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(cur.Body); i++ {
			cand := &LoopProgram{Seed: p.Seed, Body: append(append([]string{}, cur.Body[:i]...), cur.Body[i+1:]...)}
			if pred(cand.Render()) {
				cur = cand
				changed = true
				i--
			}
		}
	}
	return cur
}

// Fixture is the data stored for one counterexample (issue #92 section 9.4).
type Fixture struct {
	ID          string
	Seed        int64
	Profile     string
	Original    string
	Minimised   string
	Expected    string
	Actual      string
	Analysis    string
	Plan        string
	Command     string
	Description string
}

// revision names the checkout the harness runs in: its commit, marked -dirty
// when files differ from it, or "unknown" outside a git checkout. It is read
// once, before the first fixture is written, so that fixtures stored inside
// the checkout do not count as changes. A golife given through GOLIFE_BIN is
// built by the caller, from whatever revision that was.
var revision = sync.OnceValue(func() string {
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	rev := strings.TrimSpace(string(head))
	status, err := exec.Command("git", "status", "--porcelain").Output()
	if err != nil {
		return rev + " (changes unknown)"
	}
	if len(status) > 0 {
		rev += "-dirty"
	}
	return rev
})

// WriteFixture stores a fixture under dir/<ID>.
func WriteFixture(dir string, f Fixture) error {
	rev := revision()
	d := filepath.Join(dir, f.ID)
	if err := os.MkdirAll(filepath.Join(d, "minimised"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(d, "original"), 0o755); err != nil {
		return err
	}
	for sub, src := range map[string]string{"original": f.Original, "minimised": f.Minimised} {
		if err := WriteProgram(filepath.Join(d, sub), src); err != nil {
			return err
		}
	}
	readme := fmt.Sprintf(`# %s

%s

- generation seed: %d (profile %s)
- toolchain: %s
- revision: %s

## Reproduce

%s

## Poison plan (release points replaced by destructive overwrite)

%s

## Expected behaviour (stock Go)

%s

## Actual behaviour

%s

## Analysis output (golife analyse, abridged)

%s
`, f.ID, f.Description, f.Seed, f.Profile, runtime.Version(), rev, f.Command, f.Plan, strings.TrimSpace(f.Expected), strings.TrimSpace(f.Actual), f.Analysis)
	return os.WriteFile(filepath.Join(d, "README.md"), []byte(readme), 0o644)
}

// Describe summarises candidate decisions for fixtures.
func Describe(r *Result) string {
	var b strings.Builder
	for _, s := range r.Decisions {
		fmt.Fprintf(&b, "site %s decision=%s verification=%s", filepath.Base(s.Position), s.Decision, s.Verification)
		if s.Release != nil {
			fmt.Fprintf(&b, " release=%s(%s)", filepath.Base(s.Release.Position), s.Release.Kind)
		}
		b.WriteString("\n")
	}
	return b.String()
}

var _ = context.Background
