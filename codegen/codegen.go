// Package codegen turns MIR into textual LLVM IR for LLVM 18.
package codegen

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// Options describe the target. All fields may be empty. CPU and Features must
// match what the C runtime is compiled with, or LLVM won't inline it.
type Options struct {
	Triple, DataLayout string
	CPU, Features      string
	Sanitize           string // "", "address" or "thread"
	// Lines adds line tables and unwind tables, for stack traces and profilers.
	// It doesn't change the code. Debug adds variables and types too.
	Lines, Debug bool
	// CountAllocs emits the _loc allocation calls, which count allocations
	// for testing.MaxAllocs and benchmark allocs/op. Test builds only.
	CountAllocs bool
}

type gen struct {
	p    *mir.Program
	o    Options
	out  strings.Builder // function definitions
	errs []string

	layouts  map[*types.Type]*layout
	typeDefs []string
	globals  []string
	strs     map[string]string

	decls     map[string]bool
	declOrder []string

	helpers map[string]bool // generated glue, by symbol
	queue   []func()        // glue still to be written
	meta    []string        // metadata nodes, !N
	weights map[string]string
	envDrop map[string]*types.Type
	plains  map[*types.Type]bool
	scopeMD string // the !alias.scope list of plain blocks
	di      *debugInfo
}

// Emit writes the whole program as one LLVM module.
func Emit(p *mir.Program, o Options, w io.Writer) (err error) {
	g := &gen{p: p, o: o, layouts: map[*types.Type]*layout{}, strs: map[string]string{},
		decls: map[string]bool{}, helpers: map[string]bool{}, weights: map[string]string{}, plains: map[*types.Type]bool{}}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("codegen: internal error: %v", r)
		}
	}()
	g.debugStart()
	hasMain := false
	for _, f := range p.Funcs {
		if f.Sym == "alloy_main" {
			hasMain = true
		}
		if f.Extern {
			g.declareExtern(f)
			continue
		}
		g.function(f)
	}
	if p.Main != nil && !hasMain {
		g.mainWrapper()
	}
	for len(g.queue) > 0 {
		f := g.queue[0]
		g.queue = g.queue[1:]
		f()
	}
	if len(g.errs) > 0 {
		return fmt.Errorf("codegen: %s", strings.Join(g.errs, "\n"))
	}
	named := g.debugEnd()
	b := bufio.NewWriter(w)
	if o.DataLayout != "" {
		fmt.Fprintf(b, "target datalayout = \"%s\"\n", o.DataLayout)
	}
	if o.Triple != "" {
		fmt.Fprintf(b, "target triple = \"%s\"\n", o.Triple)
	}
	for _, s := range [][]string{g.typeDefs, g.globals} {
		for _, l := range s {
			b.WriteString(l + "\n")
		}
	}
	b.WriteString(g.out.String())
	for _, d := range g.declOrder {
		b.WriteString(d + "\n")
	}
	// probe-stack: a frame bigger than the guard page is touched page by page, so
	// it faults there instead of landing in whatever is below.
	attrs := "nounwind \"probe-stack\"=\"inline-asm\""
	if o.Sanitize != "" {
		attrs += " sanitize_" + o.Sanitize
	}
	if g.di != nil {
		attrs += " uwtable"
	}
	if o.CPU != "" {
		attrs += fmt.Sprintf(" \"target-cpu\"=\"%s\"", o.CPU)
	}
	if o.Features != "" {
		attrs += fmt.Sprintf(" \"target-features\"=\"%s\"", o.Features)
	}
	fmt.Fprintf(b, "attributes #0 = { %s }\n", attrs)
	for _, l := range named {
		b.WriteString(l + "\n")
	}
	for i, m := range g.meta {
		fmt.Fprintf(b, "!%d = %s\n", i, m)
	}
	return b.Flush()
}

func (g *gen) errorf(format string, args ...any) {
	g.errs = append(g.errs, fmt.Sprintf(format, args...))
}

// quote makes a symbol or type name an LLVM quoted identifier.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '"' || c == '\\' || c < 32 || c >= 127 {
			fmt.Fprintf(&b, "\\%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// sym is the LLVM name of an Alloy function.
func sym(s string) string { return "@" + quote("al."+s) }

func (g *gen) declare(name, line string) {
	if !g.decls[name] {
		g.decls[name] = true
		g.declOrder = append(g.declOrder, line)
	}
}

// Metadata.

func (g *gen) md(body string) string {
	g.meta = append(g.meta, body)
	return fmt.Sprintf("!%d", len(g.meta)-1)
}

func (g *gen) cached(key, body string) string {
	if n, ok := g.weights[key]; ok {
		return n
	}
	n := g.md(body)
	g.weights[key] = n
	return n
}

func (g *gen) branchWeights(a, b int) string {
	body := fmt.Sprintf("!{!\"branch_weights\", i32 %d, i32 %d}", a, b)
	return g.cached(body, body)
}

func (g *gen) emptyMD() string { return g.cached("empty", "!{}") }

// nonNeg is !range for lengths and capacities.
func (g *gen) nonNeg() string {
	return g.cached("nonneg", "!{i64 0, i64 -9223372036854775808}")
}

func (g *gen) tagRange(tag string, n int) string {
	if n >= 1<<8 && tag == "i8" || n >= 1<<16 && tag == "i16" {
		return ""
	}
	body := fmt.Sprintf("!{%s 0, %s %d}", tag, tag, wrapTag(tag, n))
	return ", !range " + g.cached(body, body)
}

func wrapTag(tag string, n int) int {
	switch tag {
	case "i8":
		return int(int8(n))
	case "i16":
		return int(int16(n))
	}
	return n
}

// Strings are deduplicated.
func (g *gen) str(s string) string {
	if n, ok := g.strs[s]; ok {
		return n
	}
	n := fmt.Sprintf("@.str.%d", len(g.strs))
	g.strs[s] = n
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 32 || c >= 127 || c == '"' || c == '\\' {
			fmt.Fprintf(&b, "\\%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	g.globals = append(g.globals, fmt.Sprintf("%s = private unnamed_addr constant [%d x i8] c\"%s\", align 1", n, len(s), b.String()))
	return n
}

// Runtime functions, declared on first use.
var rtDecls = map[string]string{
	"rt_alloc":        `declare noalias nonnull align 16 ptr @rt_alloc(i64 noundef) allockind("alloc,uninitialized") allocsize(0) "alloc-family"="alloy" nounwind`,
	"rt_alloc_zeroed": `declare noalias nonnull align 16 ptr @rt_alloc_zeroed(i64 noundef) allockind("alloc,zeroed") allocsize(0) "alloc-family"="alloy" nounwind`,
	"rt_free":         `declare void @rt_free(ptr allocptr noundef, i64 noundef) allockind("free") "alloc-family"="alloy" nounwind`,
	// Not allockind("realloc"): LLVM would turn free(realloc(p)) into free(p)
	// and keep the new size, which rt_free takes as the size of the block.
	"rt_realloc": `declare noalias nonnull align 16 ptr @rt_realloc(ptr noundef, i64 noundef, i64 noundef) allocsize(2) nounwind`,
	// The counting variants, for CountAllocs builds, mirroring the plain
	// ones' attributes (and rt_realloc's warning above).
	"rt_alloc_loc":        `declare noalias nonnull align 16 ptr @rt_alloc_loc(i64 noundef, ptr, i64, i32, i32) allockind("alloc,uninitialized") allocsize(0) "alloc-family"="alloy" nounwind`,
	"rt_alloc_zeroed_loc": `declare noalias nonnull align 16 ptr @rt_alloc_zeroed_loc(i64 noundef, ptr, i64, i32, i32) allockind("alloc,zeroed") allocsize(0) "alloc-family"="alloy" nounwind`,
	"rt_realloc_loc":      `declare noalias nonnull align 16 ptr @rt_realloc_loc(ptr noundef, i64 noundef, i64 noundef, ptr, i64, i32, i32) allocsize(2) nounwind`,
	"rt_panic":            `declare void @rt_panic(ptr, i64, ptr, i64, i32) cold noreturn nounwind`,
	"rt_panic_index":      `declare void @rt_panic_index(i64, i64, ptr, i64, i32) cold noreturn nounwind`,
	"rt_panic_slice":      `declare void @rt_panic_slice(i64, i64, ptr, i64, i32) cold noreturn nounwind`,
	"rt_panic_div":        `declare void @rt_panic_div(ptr, i64, i32) cold noreturn nounwind`,
	"rt_write":            `declare i64 @rt_write(i32, ptr, i64) nounwind`,
	"rt_out_flush":        `declare void @rt_out_flush() nounwind`,
}

func (g *gen) rt(name string) string {
	g.declare(name, rtDecls[name])
	return "@" + name
}

func (g *gen) intrinsic(name, ret, params string) string {
	g.declare(name, fmt.Sprintf("declare %s @%s(%s)", ret, name, params))
	return "@" + name
}
