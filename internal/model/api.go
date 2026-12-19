package model

// Verify runs the bounded ownership model checker over a program and
// returns the verdict: the violations found (if any), the unsupported
// shapes, and the bounds that were applied.
//
// Verify is the public entry point to the model. It explores the
// scheduler's choice space under the given bounds and reports every
// safety violation found on the modelled paths, together with a
// replayable execution trace for each.
func Verify(prog *Program, o Options) *Verdict {
	return run(prog, o)
}