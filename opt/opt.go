// Package opt optimises checked, drop-elaborated MIR using facts LLVM cannot
// recover: which values alias, which are exclusively borrowed, and which own
// no heap storage. Every pass assumes own.Check accepted the program, in
// particular that nobody else can change a value while it can be read.
package opt

import "github.com/anicoll/alloy/mir"

// Options turns single passes off; the zero value runs everything.
type Options struct {
	NoBoundsElim bool
	NoDropElide  bool
	NoForward    bool
	NoStack      bool
	NoHoist      bool
	NoVersion    bool
	NoInline     bool
	NoDispatch   bool
}

// Run optimises p in place.
func Run(p *mir.Program, o Options) {
	if !o.NoInline {
		inlineCalls(p)
	}
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 {
			continue
		}
		if !o.NoForward {
			forward(f)
		}
		if !o.NoHoist && p.U != nil {
			hoist(p.U, f)
		}
		if !o.NoBoundsElim || !o.NoDropElide {
			prove(f, o)
		}
		// The version pass synthesises its range-test sums (s*last + a and
		// the like) assuming wrapping arithmetic; under -overflow=panic
		// codegen would check them and panic where the program must not.
		if !o.NoVersion && !o.NoBoundsElim && p.U != nil && !p.OverflowPanic {
			version(p.U, f)
		}
		expectSuccess(f)
		if !o.NoStack {
			stackLists(p.U, f)
		}
	}
	if !o.NoStack && p.U != nil {
		fr := newFramer(p)
		for _, f := range p.Funcs {
			if !f.Extern && len(f.Blocks) > 0 {
				fr.run(f)
			}
		}
	}
	if !o.NoDispatch {
		for _, f := range p.Funcs {
			if !f.Extern && len(f.Blocks) > 0 {
				dispatch(f)
			}
		}
	}
	markCold(p)
	markNoAlloc(p)
}
