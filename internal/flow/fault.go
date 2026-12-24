package flow

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Seeded faults in the facts that every decision rests on (issues #120 and
// #172). The program stays as it is and the analysis believes something wrong
// about it, so a check that finds the result has not read the analysis.
const (
	// FaultDropAlias makes the walk miss the values that the code on one line
	// derives from tracked storage. Its argument is FILE.go:LINE.
	FaultDropAlias = "drop_alias"
	// FaultDropSummary makes a function look as if it only reads its
	// arguments: it keeps none and returns none. Its argument is the function's
	// name as the reports print it, such as (*path/to/pkg.T).keep, the same
	// without the package path, or the part after its last dot. The last two may
	// name several functions (FaultFunctions).
	FaultDropSummary = "drop_summary"
)

// AnalysisFaults lists the forms that ParseFault accepts.
var AnalysisFaults = []string{FaultDropAlias + "=FILE.go:LINE", FaultDropSummary + "=FUNCTION"}

// Fault is one seeded fault. The zero value is none.
type Fault struct {
	Kind string
	Arg  string // the function, or the base name of the file

	line int
}

// ParseFault reads a fault written as kind=argument. An empty string is none.
func ParseFault(s string) (Fault, error) {
	if s == "" {
		return Fault{}, nil
	}
	kind, arg, _ := strings.Cut(s, "=")
	switch kind {
	case FaultDropSummary:
		if arg != "" {
			return Fault{Kind: kind, Arg: arg}, nil
		}
	case FaultDropAlias:
		file, line, _ := strings.Cut(arg, ":")
		if n, err := strconv.Atoi(line); err == nil && n > 0 && file != "" && file == filepath.Base(file) {
			return Fault{Kind: kind, Arg: file, line: n}, nil
		}
	}
	return Fault{}, fmt.Errorf("a fault in the analysis is one of %s, got %q", strings.Join(AnalysisFaults, ", "), s)
}

// FaultApplies returns an error if the seeded fault names nothing in the
// program: a run that seeds nothing would look like a fault that went unseen.
func (g *Graph) FaultApplies() error {
	switch g.fault.Kind {
	case FaultDropSummary:
		if len(g.FaultFunctions()) == 0 {
			return fmt.Errorf("no analysed function is called %s", g.fault.Arg)
		}
	case FaultDropAlias:
		for _, uses := range g.Uses {
			for _, u := range uses {
				if v, ok := u.Instr.(ssa.Value); ok && g.dropsAlias(u.Instr, v) {
					return nil
				}
			}
		}
		return fmt.Errorf("no value is derived from another at %s:%d", g.fault.Arg, g.fault.line)
	}
	return nil
}

// FaultFunctions lists the functions that the seeded fault is about, under the
// names that drop_summary takes for one of them alone.
func (g *Graph) FaultFunctions() []string {
	names := map[string]bool{}
	for _, fn := range g.Functions {
		if g.DropsSummary(fn) {
			names[declared(fn).String()] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// FaultHidden counts the values that a seeded drop_alias has kept from the
// analysis so far. With none the analysis never came to the line.
func (g *Graph) FaultHidden() int {
	g.hiddenMu.Lock()
	defer g.hiddenMu.Unlock()
	return len(g.hidden)
}

// declared returns the function that fn is an instance of, or fn.
func declared(fn *ssa.Function) *ssa.Function {
	if fn.Origin() != nil {
		return fn.Origin()
	}
	return fn
}

// DropsSummary reports whether the seeded fault is about fn.
func (g *Graph) DropsSummary(fn *ssa.Function) bool {
	if fn == nil || g.fault.Kind != FaultDropSummary {
		return false
	}
	fn = declared(fn)
	name := fn.String()
	if name == g.fault.Arg || name[strings.LastIndex(name, ".")+1:] == g.fault.Arg {
		return true
	}
	return fn.Pkg != nil && fn.RelString(fn.Pkg.Pkg) == g.fault.Arg
}

// dropsAlias reports whether the seeded fault hides that by makes v from
// tracked storage.
func (g *Graph) dropsAlias(by ssa.Instruction, v ssa.Value) bool {
	if g.fault.Kind != FaultDropAlias || by == nil {
		return false
	}
	pos := by.Pos()
	if !pos.IsValid() {
		pos = v.Pos()
	}
	p := g.Prog.SSA.Fset.Position(pos)
	return p.Line == g.fault.line && filepath.Base(p.Filename) == g.fault.Arg
}

// hides is dropsAlias for a value that the walk has come to, which it counts.
func (g *Graph) hides(by ssa.Instruction, v ssa.Value) bool {
	if !g.dropsAlias(by, v) {
		return false
	}
	g.hiddenMu.Lock()
	defer g.hiddenMu.Unlock()
	if g.hidden == nil {
		g.hidden = map[ssa.Value]bool{}
	}
	g.hidden[v] = true
	return true
}
