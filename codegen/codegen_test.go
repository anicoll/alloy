package codegen

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// A small builder for MIR by hand.

type prog struct {
	u *types.Universe
	p *mir.Program
}

type fb struct {
	*prog
	f   *mir.Func
	cur *mir.Block
}

type op = mir.Operand
type id = mir.LocalID

var pos = ast.Pos{File: "t.alloy", Line: 7, Col: 1}

func newProg() *prog {
	u := types.NewUniverse()
	return &prog{u: u, p: &mir.Program{U: u, BySym: map[string]*mir.Func{}}}
}

func (p *prog) fn(sym string, res *types.Type, params ...*types.Type) *fb {
	f := &mir.Func{Sym: sym, NParams: len(params)}
	f.NewLocal("", res, pos)
	for _, t := range params {
		f.NewLocal("", t, pos)
	}
	p.p.Funcs = append(p.p.Funcs, f)
	p.p.BySym[sym] = f
	return &fb{prog: p, f: f, cur: f.NewBlock()}
}

func (p *prog) extern(sym string, res *types.Type, params ...*types.Type) {
	b := p.fn(sym, res, params...)
	b.f.Extern, b.f.Blocks = true, nil
}

func (b *fb) basic(k types.Kind) *types.Type { return b.u.Basic(k) }
func (b *fb) intT() *types.Type              { return b.u.Basic(types.Int64) }
func (b *fb) boolT() *types.Type             { return b.u.Basic(types.Bool) }
func (b *fb) void() *types.Type              { return b.u.Basic(types.Void) }
func (b *fb) local(t *types.Type) id         { return b.f.NewLocal("", t, pos) }
func (b *fb) stmt(s mir.Stmt)                { b.cur.Stmts = append(b.cur.Stmts, s) }
func (b *fb) set(dst mir.Place, x mir.Rvalue) {
	b.stmt(&mir.Assign{Dst: dst, X: x})
}

// let makes a new local holding x.
func (b *fb) let(t *types.Type, x mir.Rvalue) id {
	l := b.local(t)
	b.set(mir.L(l), x)
	return l
}

func (b *fb) cp(l id, proj ...mir.Proj) op {
	p := mir.Place{Local: l, Proj: proj}
	return op{Kind: mir.OpCopy, Place: p, Type: b.f.PlaceType(p)}
}

func (b *fb) mv(l id) op {
	o := b.cp(l)
	o.Kind = mir.OpMove
	return o
}

func konst(t *types.Type, v any) op { return op{Kind: mir.OpConst, Type: t, Const: v} }
func (b *fb) n(v int64) op          { return konst(b.intT(), v) }
func (b *fb) str(s string) op       { return konst(b.basic(types.String), s) }

func (b *fb) call(dst mir.Place, sym string, args ...op) {
	b.stmt(&mir.Call{Dst: dst, Sym: sym, Args: args})
}

// run calls sym and returns the local holding the result.
func (b *fb) run(res *types.Type, sym string, args ...op) id {
	l := b.local(res)
	b.call(mir.L(l), sym, args...)
	return l
}

func (b *fb) print(x op) {
	if x.Type != b.intT() {
		x = b.cp(b.let(b.intT(), &mir.Cast{X: x, To: b.intT()}))
	}
	b.call(mir.L(0), "put", x)
}

func (b *fb) bin(o string, x, y op) op {
	t := x.Type
	switch o {
	case "==", "!=", "<", "<=", ">", ">=":
		t = b.boolT()
	}
	return b.cp(b.let(t, &mir.Binary{Op: o, X: x, Y: y}))
}

func (b *fb) intr(res *types.Type, o hir.Op, targs []*types.Type, args ...op) op {
	l := b.local(res)
	b.set(mir.L(l), &mir.Intrinsic{Op: o, TArgs: targs, Args: args, Type: res})
	return b.cp(l)
}

func (b *fb) ref(t *types.Type, p mir.Place, mut bool) op {
	return b.cp(b.let(t, &mir.Ref{Place: p, Mut: mut}))
}

func (b *fb) ret() { b.cur.Term = &mir.Return{} }
func (b *fb) jump(to *mir.Block) {
	b.cur.Term = &mir.Goto{To: to}
	b.cur = to
}

func field(n int, t *types.Type) mir.Proj { return mir.Proj{Kind: mir.ProjField, N: n, Type: t} }
func variant(v, n int, t *types.Type) mir.Proj {
	return mir.Proj{Kind: mir.ProjVariant, V: v, N: n, Type: t}
}
func index(i op, t *types.Type) mir.Proj { return mir.Proj{Kind: mir.ProjIndex, Idx: i, Type: t} }
func deref(t *types.Type) mir.Proj       { return mir.Proj{Kind: mir.ProjDeref, Type: t} }

func (p *prog) named(k types.Kind, name string) *types.Type {
	t, _ := p.u.NamedType(k, name)
	return t
}

func (p *prog) enum(name string, vs ...[]*types.Type) *types.Type {
	t := p.named(types.Enum, name)
	for _, v := range vs {
		t.Named.Variants = append(t.Named.Variants, types.Variant{Types: v})
	}
	return t
}

func (p *prog) structT(name string, fs ...*types.Type) *types.Type {
	t := p.named(types.Struct, name)
	for _, f := range fs {
		t.Named.Fields = append(t.Named.Fields, types.Field{Type: f})
	}
	return t
}

const harness = `
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdint.h>
#include <stdbool.h>
int32_t alloy_main(void);
static long live;
void put(int64_t v) { printf("%lld\n", (long long)v); }
void puts_alloy(const char *p, int64_t n) { printf("%.*s\n", (int)n, p); }
bool cbool(bool b, uint8_t x, int8_t y, double *out) { *out = x + y; return !b; }
void *rt_alloc(int64_t n) { live++; return malloc(n ? n : 1); }
void *rt_alloc_zeroed(int64_t n) { live++; return calloc(n ? n : 1, 1); }
void rt_free(void *p, int64_t n) { live--; free(p); }
void *rt_realloc(void *p, int64_t o, int64_t n) { return realloc(p, n ? n : 1); }
void rt_out_flush(void) { fflush(stdout); }
int64_t rt_write(int32_t fd, const uint8_t *p, int64_t n) { fwrite(p, 1, n, stdout); return n; }
void rt_panic(const char *m, int64_t n, const char *f, int64_t fn, int32_t line) { printf("panic: %.*s %.*s:%d\n", (int)n, m, (int)fn, f, line); exit(2); }
void rt_panic_index(int64_t i, int64_t n, const char *f, int64_t fn, int32_t line) { printf("index %lld/%lld line %d\n", (long long)i, (long long)n, line); exit(2); }
void rt_panic_slice(int64_t i, int64_t n, const char *f, int64_t fn, int32_t line) { printf("slice\n"); exit(2); }
void rt_panic_div(const char *f, int64_t fn, int32_t line) { printf("div\n"); exit(2); }
void rt_panic_overflow(int64_t x, int64_t y, int64_t op, const char *f, int64_t fn, int32_t line) { printf("overflow %lld %lld %lld line %d\n", (long long)x, (long long)y, (long long)op, line); exit(2); }
void callentry(void (*f)(void *, void *), void (*drop)(void *), void *env, void *res) { f(env, res); if (drop) drop(env); }
int main(void) { int r = alloy_main(); printf("live %ld\n", live); return r; }
`

// compile emits p, verifies the IR, links it with the harness and runs it.
func compile(t *testing.T, p *mir.Program) (string, int) {
	t.Helper()
	var ir bytes.Buffer
	if err := Emit(p, Options{}, &ir); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	ll, c := filepath.Join(dir, "p.ll"), filepath.Join(dir, "h.c")
	os.WriteFile(ll, ir.Bytes(), 0o644)
	os.WriteFile(c, []byte(harness), 0o644)
	if keep := os.Getenv("KEEP_LL"); keep != "" {
		os.WriteFile(filepath.Join(keep, t.Name()+".ll"), ir.Bytes(), 0o644)
	}
	if opt, err := exec.LookPath("opt"); err == nil {
		if out, err := exec.Command(opt, "-passes=verify", "-disable-output", ll).CombinedOutput(); err != nil {
			t.Fatalf("verify: %s\n%s", out, numbered(ir.String()))
		}
	}
	var first string
	var code int
	for _, level := range []string{"-O0", "-O2"} {
		exe := filepath.Join(dir, "a"+level)
		if out, err := exec.Command("clang", level, "-Wno-override-module", ll, c, "-o", exe, "-lm").CombinedOutput(); err != nil {
			t.Fatalf("clang: %s\n%s", out, numbered(ir.String()))
		}
		cmd := exec.Command(exe)
		out, _ := cmd.Output()
		if level == "-O0" {
			first, code = string(out), cmd.ProcessState.ExitCode()
		} else if string(out) != first || code != cmd.ProcessState.ExitCode() {
			t.Fatalf("%s differs:\n%s\nvs -O0:\n%s", level, out, first)
		}
	}
	return first, code
}

func numbered(s string) string { return s }

func expect(t *testing.T, p *mir.Program, code int, want string) {
	t.Helper()
	got, c := compile(t, p)
	w := strings.Join(strings.Fields(want), " ")
	g := strings.Join(strings.Fields(got), " ")
	if g != w || c != code {
		t.Errorf("exit %d (want %d)\n got: %s\nwant: %s", c, code, g, w)
	}
}

func start() (*prog, *fb) {
	p := newProg()
	u := p.u
	p.extern("put", u.Basic(types.Void), u.Basic(types.Int64))
	m := p.fn("main.main", u.Basic(types.Void))
	p.p.Main = m.f
	return p, m
}
