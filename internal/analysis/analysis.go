// Package analysis is the shared structural analysis context for
// issue #118 (B6): the flow graph, the effect summaries and the
// allocation-site inventory for one loaded program, built once and
// passed to every consumer instead of each consumer rebuilding them.
//
// A Context holds structural facts only. It never holds ownership or
// lifetime verdicts, trusted assumptions, or verification evidence:
// those belong to lifetime, reclaim and the verifiers, which derive
// them from the context and keep them separate. Sharing the graph
// and summaries does not make one layer's conclusions trusted by
// another.
//
// Cache lifetime is the process. A Context is built from one
// *load.Program and is valid only for that load: a new source
// revision, build tags, architecture or toolchain produces a new
// load, a new fingerprint and a new Context. There is no on-disk
// structural cache; the effects summary disk cache keys itself on
// source digests and stays a separate mechanism. Build the context
// after any scope application that mutates prog.Scope, because
// flow.Build reads the scope when it admits functions.
package analysis

import (
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Context is one program's shared structural analysis.
type Context struct {
	Prog        *load.Program
	Graph       *flow.Graph
	Summaries   effects.Summaries
	Fingerprint string // prog.Fingerprint: the configuration this context belongs to

	sites []*flow.AllocSite // cached allocation-site inventory; read-only
	memo  map[any]any       // see Memo
}

// Memo returns the value kept under key, making it on first use, so analyses
// over one context share an expensive index of it. The package that defines
// the key's type owns the value. Not safe for concurrent use.
func (c *Context) Memo(key any, make func() any) any {
	v, ok := c.memo[key]
	if !ok {
		v = make()
		if c.memo == nil {
			c.memo = map[any]any{}
		}
		c.memo[key] = v
	}
	return v
}

// Build constructs the context for prog: one flow.Build and one
// effects.ComputeAll, plus the allocation-site inventory.
func Build(prog *load.Program) *Context {
	g := flow.Build(prog)
	return &Context{
		Prog:        prog,
		Graph:       g,
		Summaries:   effects.ComputeAll(g),
		Fingerprint: prog.Fingerprint,
		sites:       g.AllocSites(),
	}
}

// BuildDeclared is Build over every function the root packages declare, called
// or not (flow.BuildDeclared).
func BuildDeclared(prog *load.Program) *Context {
	g := flow.BuildDeclared(prog)
	return BuildWithSummaries(prog, g, effects.ComputeAll(g))
}

// BuildForReport is BuildDeclared for the commands that describe a program and
// change nothing. The scope they print is that of the larger graph. A rewrite
// must keep to Build: a wider graph would widen what is rewritten.
func BuildForReport(prog *load.Program) *Context {
	ctx := BuildDeclared(prog)
	prog.ScopeResult = ctx.Graph.Prog.ScopeResult
	return ctx
}

// BuildWithSummaries constructs a context over prog's graph with
// caller-supplied summaries (the effects disk-cache path). The
// caller must have computed the summaries over the same graph.
func BuildWithSummaries(prog *load.Program, g *flow.Graph, sums effects.Summaries) *Context {
	return &Context{
		Prog:        prog,
		Graph:       g,
		Summaries:   sums,
		Fingerprint: prog.Fingerprint,
		sites:       g.AllocSites(),
	}
}

// AllocSites returns the cached allocation-site inventory, in the
// deterministic order flow.Graph.AllocSites produces. The returned
// slice is a copy; the sites themselves are shared and must not be
// mutated.
func (c *Context) AllocSites() []*flow.AllocSite {
	out := make([]*flow.AllocSite, len(c.sites))
	copy(out, c.sites)
	return out
}

// For reports whether c belongs to prog, by program identity and
// fingerprint. Consumers that accept a context built by another
// caller should check For before using it.
func (c *Context) For(prog *load.Program) bool {
	return c != nil && c.Prog == prog && prog != nil && c.Fingerprint == prog.Fingerprint
}
