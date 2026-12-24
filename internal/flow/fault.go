package flow

import (
	"fmt"
	"path/filepath"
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
	// FaultDropSummary makes one function look as if it only reads its
	// arguments: it keeps none and returns none. Its argument is the function's
	// name as the reports print it, or the part after its last dot.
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
		for _, fn := range g.Functions {
			if g.DropsSummary(fn) {
				return nil
			}
		}
		return fmt.Errorf("no analysed function is called %s", g.fault.Arg)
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

// DropsSummary reports whether the seeded fault is about fn.
func (g *Graph) DropsSummary(fn *ssa.Function) bool {
	if fn == nil || g.fault.Kind != FaultDropSummary {
		return false
	}
	if fn.Origin() != nil {
		fn = fn.Origin()
	}
	name := fn.String()
	return name == g.fault.Arg || name[strings.LastIndex(name, ".")+1:] == g.fault.Arg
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
