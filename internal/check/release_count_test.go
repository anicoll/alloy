package check_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/check"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

const notUnique = "release_not_unique_on_path"

// outcome is what one path has done to the site when it ends.
type outcome struct {
	allocs, releases int
	end              ending
}

type ending int

const (
	returned ending = iota
	panicked
	looping // cut off after three visits to a block
)

// paths lists the outcomes of the paths through fn, stepping into static
// calls and goroutines where they start. It follows the CFG and nothing else:
// no dataflow, and no knowledge of how a plan was chosen. A block is visited
// at most three times on one path and a function is nested at most four deep;
// longer paths are left out.
type paths struct {
	alloc    ssa.Instruction
	releases []check.ReleasePoint
	depth    map[*ssa.Function]int
}

func (p *paths) through(fn *ssa.Function) map[outcome]bool {
	out := map[outcome]bool{}
	if p.depth[fn] == 4 {
		return out
	}
	p.depth[fn]++
	defer func() { p.depth[fn]-- }()
	visits := map[*ssa.BasicBlock]int{}
	var walk func(b *ssa.BasicBlock, in outcome)
	var step func(b *ssa.BasicBlock, i int, at outcome)
	step = func(b *ssa.BasicBlock, i int, at outcome) {
		for ; i < len(b.Instrs); i++ {
			ins := b.Instrs[i]
			if ins == p.alloc {
				at.allocs++
			}
			for _, r := range p.releases {
				if r.Instr == ins {
					at.releases++
				}
			}
			switch x := ins.(type) {
			case *ssa.Return:
				at.end = returned
				out[at] = true
				return
			case *ssa.Panic:
				at.end = panicked
				out[at] = true
				return
			case *ssa.Call, *ssa.Go:
				callee := x.(ssa.CallInstruction).Common().StaticCallee()
				if callee == nil || len(callee.Blocks) == 0 {
					continue
				}
				_, spawned := x.(*ssa.Go)
				for o := range p.through(callee) {
					next := outcome{at.allocs + o.allocs, at.releases + o.releases, o.end}
					if o.end == returned || o.end == looping && spawned {
						step(b, i+1, next)
					} else {
						out[next] = true // a panic in a goroutine ends the program
					}
				}
				return
			}
		}
		for _, s := range b.Succs {
			if visits[s] == 3 {
				out[outcome{at.allocs, at.releases, looping}] = true
				continue
			}
			walk(s, at)
		}
	}
	walk = func(b *ssa.BasicBlock, in outcome) {
		visits[b]++
		step(b, 0, in)
		visits[b]--
	}
	walk(fn.Blocks[0], outcome{})
	return out
}

// verdictOf checks the first site under fn, callees included, whose
// description contains object, and lists the outcomes of fn's paths
// under the proposed releases.
func verdictOf(t *testing.T, ctx *analysis.Context, fn, object string) (check.Verdict, map[outcome]bool) {
	t.Helper()
	var root *ssa.Function
	for _, f := range ctx.Graph.Functions {
		if f.Name() == fn {
			root = f
		}
	}
	if root == nil {
		t.Fatalf("no function %s", fn)
	}
	inside := map[*ssa.Function]bool{}
	var visit func(f *ssa.Function)
	visit = func(f *ssa.Function) {
		if f == nil || inside[f] {
			return
		}
		inside[f] = true
		for _, b := range f.Blocks {
			for _, ins := range b.Instrs {
				if c, ok := ins.(ssa.CallInstruction); ok {
					visit(c.Common().StaticCallee())
				}
			}
		}
	}
	visit(root)
	for _, s := range ctx.AllocSites() {
		if !inside[s.Function] || !strings.Contains(s.Object, object) {
			continue
		}
		tr := ctx.Graph.TraceFrom(s, map[ssa.Value][]string{s.Value: {"alloc"}}, flow.DeepMode)
		v := check.Check(ctx.Graph, s, tr, ctx.Summaries)
		p := &paths{alloc: s.Instr, releases: v.Releases, depth: map[*ssa.Function]int{}}
		return v, p.through(root)
	}
	t.Fatalf("no %s allocated under %s", object, fn)
	return check.Verdict{}, nil
}

func failed(v check.Verdict) []string {
	var codes []string
	for _, c := range v.Conditions {
		if !c.OK {
			codes = append(codes, c.Code)
		}
	}
	return codes
}

func contextOf(t *testing.T, fixture string) *analysis.Context {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: filepath.Join(wd, "..", "..", "testdata", fixture), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return analysis.Build(prog)
}

// F120-4: a plan with two releases on some path is not a candidate. The plan
// stays in the verdict, so the enumeration shows that the decline is earned.
func TestReleaseNotUniqueOnPathDeclines(t *testing.T) {
	cases := []struct {
		fixture, object string
		funcs           []string
		// undecided is set where counting releases does not show the defect:
		// the enumeration follows no recovered panic, and it does not tell
		// apart two buffers that one release point stands for.
		undecided bool
	}{
		{fixture: "research120/own003", object: "[16]byte", funcs: []string{"main"}},
		{fixture: "adversarial/surviving_subslice", object: "[128]byte", funcs: []string{"main"}},
		{fixture: "ownership171/release_declined", object: "[16]byte", funcs: []string{
			"threeWay", "loopBreak", "lateReturns", "callThenGo", "closureTwice", "recursive",
		}},
		{fixture: "ownership171/release_declined", object: "[16]byte", funcs: []string{"recovered", "ownerAndCallee"}, undecided: true},
	}
	for _, tc := range cases {
		ctx := contextOf(t, tc.fixture)
		for _, fn := range tc.funcs {
			t.Run(tc.fixture+"/"+fn, func(t *testing.T) {
				v, outs := verdictOf(t, ctx, fn, tc.object)
				if v.Candidate || !slices.Equal(failed(v), []string{notUnique}) {
					t.Errorf("candidate=%v failed=%v, want only %s", v.Candidate, failed(v), notUnique)
				}
				twice := false
				for o := range outs {
					twice = twice || o.releases > o.allocs
				}
				if !twice && !tc.undecided {
					t.Errorf("no path releases twice, the decline is not earned: %v", outs)
				}
			})
		}
	}
}

// Positive controls: the candidate stays, and on every enumerated path that
// returns there is one release per allocation. A path that ends otherwise has
// at most one.
func TestOneReleasePerPathKeepsCandidate(t *testing.T) {
	cases := []struct {
		fixture, object string
		funcs           []string
	}{
		{"branch_two_exits", "slice backing store", []string{"main", "launch"}},
		{"recursive_passthrough", "slice backing store", []string{"main", "launch"}},
		{"waitgroup_joined", "", []string{"main"}},
		{"ownership171/release_controls", "[16]byte", []string{
			"straight", "ownReturns", "readBeforeLoop", "panics", "exits", "forever", "unlocks", "twoOwners", "sharedReader", "recursiveOwner",
		}},
	}
	for _, tc := range cases {
		ctx := contextOf(t, tc.fixture)
		for _, fn := range tc.funcs {
			t.Run(tc.fixture+"/"+fn, func(t *testing.T) {
				v, outs := verdictOf(t, ctx, fn, tc.object)
				if !v.Candidate {
					t.Errorf("not a candidate: %v", failed(v))
				}
				returns := false
				for o := range outs {
					returns = returns || o.end == returned
					if o.releases > o.allocs || o.end == returned && o.releases != o.allocs {
						t.Errorf("path with %d allocations and %d releases (ending %d)", o.allocs, o.releases, o.end)
					}
				}
				if !returns {
					t.Errorf("no path returns: %v", outs)
				}
			})
		}
	}
}
