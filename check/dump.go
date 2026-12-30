package check

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/hir"
)

// Dump writes HIR as readable text. Copy is written plainly, Move as move(x),
// Borrow as &x or &mut x, a Temp as tmp(x), an unchecked index as x[i!].
func Dump(p *hir.Program, w io.Writer) {
	for _, f := range p.Funcs {
		DumpFunc(f, w)
	}
}

func DumpFunc(f *hir.Func, w io.Writer) {
	d := &dumper{names: map[*hir.Local]string{}, used: map[string]int{}, labels: map[*hir.Label]string{}}
	d.fn(f)
	io.WriteString(w, d.b.String())
}

type dumper struct {
	b      strings.Builder
	in     int
	names  map[*hir.Local]string
	used   map[string]int
	labels map[*hir.Label]string
}

func (d *dumper) line(format string, args ...any) {
	d.b.WriteString(strings.Repeat("\t", d.in))
	fmt.Fprintf(&d.b, format, args...)
	d.b.WriteByte('\n')
}

func (d *dumper) name(l *hir.Local) string {
	if l == nil {
		return "_"
	}
	if n, ok := d.names[l]; ok {
		return n
	}
	n := l.Name
	if k := d.used[n]; k > 0 {
		n += "'" + strconv.Itoa(k)
	}
	d.used[l.Name]++
	d.names[l] = n
	return n
}

func (d *dumper) label(l *hir.Label) string {
	if l == nil {
		return "?"
	}
	if n, ok := d.labels[l]; ok {
		return n
	}
	n := l.Name + strconv.Itoa(len(d.labels))
	d.labels[l] = n
	return n
}

func (d *dumper) locals(ls []*hir.Local) string {
	var s []string
	for _, l := range ls {
		s = append(s, d.name(l)+" "+l.Type.String())
	}
	return strings.Join(s, ", ")
}

func (d *dumper) fn(f *hir.Func) {
	attr := ""
	for _, a := range []struct {
		on bool
		s  string
	}{{f.Extern, "extern "}, {f.Inline, "inline "}, {f.HasGo, "scope "}} {
		if a.on {
			attr += a.s
		}
	}
	caps := ""
	if len(f.Captures) > 0 {
		caps = " captures(" + d.locals(f.Captures) + ")"
	}
	head := fmt.Sprintf("%sfunc %s(%s) %s%s", attr, f.Sym, d.locals(f.Params), f.Result, caps)
	if f.Body == nil {
		d.line("%s", head)
		return
	}
	d.line("%s {", head)
	d.block(f.Body)
	d.line("}")
}

func (d *dumper) block(b *hir.Block) {
	if b == nil {
		return
	}
	d.in++
	for _, s := range b.Stmts {
		d.stmt(s)
	}
	d.in--
}

func (d *dumper) stmt(s hir.Stmt) {
	switch s := s.(type) {
	case *hir.Let:
		ext := ""
		if s.Extend {
			ext = " (extend)"
		}
		init := "unset"
		if s.Init != nil {
			init = d.x(s.Init)
		}
		d.line("let %s %s = %s%s", d.name(s.Local), s.Local.Type, init, ext)
	case *hir.LetTuple:
		init := d.x(s.Init)
		var ns []string
		for _, l := range s.Locals {
			ns = append(ns, d.name(l))
		}
		d.line("let (%s) = %s", strings.Join(ns, ", "), init)
	case *hir.Assign:
		d.line("%s = %s", d.x(s.Place), d.x(s.Value))
	case *hir.ExprStmt:
		d.line("%s", d.x(s.X))
	case *hir.IfStmt:
		d.line("if %s {", d.x(s.Cond))
		d.block(s.Then)
		if s.Else != nil {
			d.line("} else {")
			d.block(s.Else)
		}
		d.line("}")
	case *hir.Loop:
		cond := ""
		if s.Cond != nil {
			cond = " " + d.x(s.Cond)
		}
		d.line("loop %s%s {", d.label(s.Label), cond)
		d.block(s.Body)
		if s.Post != nil {
			d.line("} post {")
			d.block(s.Post)
		}
		d.line("}")
	case *hir.Break:
		d.line("break %s", d.label(s.Label))
	case *hir.Continue:
		d.line("continue %s", d.label(s.Label))
	case *hir.Return:
		c := ""
		if s.Cancel {
			c = " (cancel)"
		}
		if s.Value == nil {
			d.line("return%s", c)
		} else {
			d.line("return %s%s", d.x(s.Value), c)
		}
	case *hir.BlockStmt:
		if s.Label != nil {
			d.line("%s: {", d.label(s.Label))
		} else {
			d.line("{")
		}
		d.block(s.Block)
		d.line("}")
	case *hir.Scope:
		d.line("scope {")
		d.block(s.Body)
		d.line("}")
	case *hir.Repoint:
	case *hir.Hold:
	case *hir.Defer:
		d.line("defer %s", d.x(s.Call))
	default:
		d.line("?? %T", s)
	}
}

// nested renders something with statements inside an expression.
func (d *dumper) nested(f func()) string {
	old := d.b
	d.b = strings.Builder{}
	f()
	s := d.b.String()
	d.b = old
	return s
}

func (d *dumper) xs(es []hir.Expr) string {
	var s []string
	for _, e := range es {
		s = append(s, d.x(e))
	}
	return strings.Join(s, ", ")
}

var opNames = [...]string{"invalid", "ptr_load", "ptr_store", "ptr_add", "ptr_sub", "ptr_of", "size_of", "align_of", "needs_drop",
	"drop_at", "drop_fn", "forget", "mem_alloc", "mem_alloc_zero", "mem_free", "mem_realloc", "mem_copy", "mem_move", "mem_zero", "list_ptr", "list_cap",
	"list_from_raw", "list_set", "window_raw", "str_ptr", "str_cap", "str_from_raw", "str_window", "str_set", "len", "likely", "unlikely",
	"panic", "ref_from_ptr", "refmut_from_ptr", "sqrt", "floor", "ceil", "trunc", "fabs", "fma", "popcount", "clz", "ctz", "bswap", "rotl",
	"mul_hi", "atomic_load", "atomic_store", "atomic_add", "atomic_cas", "scope_current", "fn_ptr", "static_ref", "iface_make", "iface_ref", "iface_method", "iface_type_id", "vtable_ptr", "iface_recast"}

func (d *dumper) x(e hir.Expr) string {
	switch e := e.(type) {
	case nil:
		return ""
	case *hir.Var:
		return d.name(e.Local)
	case *hir.Field:
		n := strconv.Itoa(e.Index)
		if t := e.X.Type(); t.Named != nil && e.Index < len(t.Named.Fields) {
			n = t.Named.Fields[e.Index].Name
		}
		return d.x(e.X) + "." + n
	case *hir.Index:
		u := ""
		if e.Unchecked {
			u = "!"
		}
		return d.x(e.X) + "[" + d.x(e.I) + u + "]"
	case *hir.Deref:
		return "*" + d.x(e.X)
	case *hir.Temp:
		return "tmp(" + d.x(e.X) + ")"
	case *hir.Const:
		if s, ok := e.V.(string); ok {
			return strconv.Quote(s)
		}
		return fmt.Sprint(e.V)
	case *hir.Copy:
		return d.x(e.Place)
	case *hir.Move:
		return "move(" + d.x(e.Place) + ")"
	case *hir.Borrow:
		if e.Mut {
			return "&mut " + d.x(e.Place)
		}
		return "&" + d.x(e.Place)
	case *hir.Window:
		return "&" + d.x(e.Place) + "[" + d.x(e.Lo) + ":" + d.x(e.Hi) + "]"
	case *hir.Call:
		if e.Fn != nil {
			return e.Fn.Sym + "(" + d.xs(e.Args) + ")"
		}
		return "(" + d.x(e.Ptr) + ")(" + d.xs(e.Args) + ")"
	case *hir.Unary:
		return e.Op + d.x(e.X)
	case *hir.Binary:
		return "(" + d.x(e.X) + " " + e.Op + " " + d.x(e.Y) + ")"
	case *hir.Logic:
		op := " || "
		if e.And {
			op = " && "
		}
		return "(" + d.x(e.X) + op + d.x(e.Y) + ")"
	case *hir.Conv:
		return e.Ty.String() + "(" + d.x(e.X) + ")"
	case *hir.If:
		return "if " + d.x(e.Cond) + " then " + d.x(e.Then) + " else " + d.x(e.Else)
	case *hir.StructLit:
		return e.Ty.String() + "{" + d.xs(e.Fields) + "}"
	case *hir.EnumLit:
		return e.Ty.Named.Variants[e.Variant].Name + "(" + d.xs(e.Args) + ")"
	case *hir.ArrayLit:
		return e.Ty.String() + "{" + d.xs(e.Elems) + "}"
	case *hir.ListLit:
		return e.Ty.String() + "{" + d.xs(e.Elems) + "}"
	case *hir.Repeat:
		return "zero[" + e.Ty.String() + "](" + d.x(e.X) + ")"
	case *hir.BoxNew:
		return "box(" + d.x(e.X) + ")"
	case *hir.FuncRef:
		return "func " + e.Fn.Sym
	case *hir.Closure:
		k := "closure "
		if e.Heap {
			k = "own closure "
		}
		return k + e.Fn.Sym + "[" + d.xs(e.Captured) + "]"
	case *hir.Match:
		return d.nested(func() {
			mv := ""
			if e.ByMove {
				mv = "move "
			}
			fmt.Fprintf(&d.b, "match %s%s {\n", mv, d.x(e.X))
			d.in++
			for _, a := range e.Arms {
				g := ""
				p := d.pat(a.Pat)
				if a.Guard != nil {
					g = " if " + d.x(a.Guard)
				}
				d.line("%s%s => %s", p, g, d.x(a.Body))
			}
			d.in--
			d.b.WriteString(strings.Repeat("\t", d.in) + "}")
		})
	case *hir.BlockExpr:
		if len(e.Block.Stmts) == 0 {
			if e.Value == nil {
				return "{}"
			}
			return d.x(e.Value)
		}
		return d.nested(func() {
			d.b.WriteString("{\n")
			d.block(e.Block)
			d.in++
			if e.Value != nil {
				d.line("=> %s", d.x(e.Value))
			}
			d.in--
			d.b.WriteString(strings.Repeat("\t", d.in) + "}")
		})
	case *hir.Intrinsic:
		t := ""
		for _, a := range e.TArgs {
			t += "[" + a.String() + "]"
		}
		n := fmt.Sprintf("op%d", e.Op)
		if int(e.Op) < len(opNames) {
			n = opNames[e.Op]
		}
		return n + t + "(" + d.xs(e.Args) + ")"
	case *hir.Go:
		return "go " + e.Fn.Sym + "(" + d.xs(e.Args) + ")"
	}
	return fmt.Sprintf("??%T", e)
}

func (d *dumper) pats(ps []hir.Pat, sep string) string {
	var s []string
	for _, p := range ps {
		s = append(s, d.pat(p))
	}
	return strings.Join(s, sep)
}

func (d *dumper) pat(p hir.Pat) string {
	switch p := p.(type) {
	case *hir.WildPat:
		return "_"
	case *hir.BindPat:
		return [...]string{"copy ", "ref ", "refmut ", "move "}[p.Mode] + d.name(p.Local)
	case *hir.ConstPat:
		return d.x(p.Value)
	case *hir.VariantPat:
		n := p.Type.Named.Variants[p.Variant].Name
		if len(p.Args) == 0 {
			return n
		}
		return n + "(" + d.pats(p.Args, ", ") + ")"
	case *hir.TuplePat:
		return "(" + d.pats(p.Args, ", ") + ")"
	case *hir.OrPat:
		return d.pats(p.Alts, " | ")
	case *hir.DerefPat:
		return "*" + d.pat(p.X)
	}
	return fmt.Sprintf("??%T", p)
}
