package mir

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// FnSym is the Const of a RawPtr operand that means "the address of this
// function". A function referenced this way is called from C (task entry
// points, rawptr callbacks), so it needs the C calling convention.
type FnSym string

// Dump writes every function of p in a compact Rust-MIR-like form.
func Dump(p *Program, w io.Writer) {
	for i, f := range p.Funcs {
		if i > 0 {
			io.WriteString(w, "\n")
		}
		DumpFunc(f, w)
	}
}

// DumpFunc writes one function.
func DumpFunc(f *Func, w io.Writer) {
	var b strings.Builder
	if f.Extern {
		b.WriteString("extern ")
	}
	b.WriteString("fn " + f.Sym + "(")
	for i := 1; i <= f.NParams && i < len(f.Locals); i++ {
		if i > 1 {
			b.WriteString(", ")
		}
		l := f.Locals[i]
		fmt.Fprintf(&b, "_%d: %s", i, l.Type)
	}
	b.WriteString(")")
	if len(f.Locals) > 0 && f.Locals[0].Type.Kind != types.Void {
		b.WriteString(" -> " + f.Locals[0].Type.String())
	}
	for _, a := range []struct {
		on bool
		s  string
	}{{f.IsClosure, " closure"}, {f.Inline, " inline"}, {f.Cold, " cold"}} {
		if a.on {
			b.WriteString(a.s)
		}
	}
	if f.Extern {
		b.WriteString("\n")
		io.WriteString(w, b.String())
		return
	}
	b.WriteString(" {\n")
	for i := 1; i < len(f.Locals); i++ {
		l := f.Locals[i]
		if i <= f.NParams {
			if l.Name != "" {
				fmt.Fprintf(&b, "    // _%d: %s\n", i, l.Name)
			}
			continue
		}
		fmt.Fprintf(&b, "    let _%d: %s;", i, l.Type)
		if l.Name != "" {
			b.WriteString(" // " + l.Name)
		}
		b.WriteString("\n")
	}
	for _, bl := range f.Blocks {
		fmt.Fprintf(&b, "    bb%d:", bl.ID)
		if bl.Loop {
			b.WriteString(" // loop")
		}
		b.WriteString("\n")
		for _, s := range bl.Stmts {
			b.WriteString("        " + stmtString(f, s) + "\n")
		}
		b.WriteString("        " + termString(bl.Term) + "\n")
	}
	b.WriteString("}\n")
	io.WriteString(w, b.String())
}

func placeString(p Place) string {
	s := fmt.Sprintf("_%d", p.Local)
	for _, j := range p.Proj {
		switch j.Kind {
		case ProjField:
			s += "." + strconv.Itoa(j.N)
		case ProjVariant:
			s = fmt.Sprintf("(%s as %d).%d", s, j.V, j.N)
		case ProjIndex:
			s += "[" + opString(j.Idx) + "]"
		case ProjDeref:
			s = "(*" + s + ")"
		}
	}
	return s
}

func opString(o Operand) string {
	switch o.Kind {
	case OpCopy:
		return placeString(o.Place)
	case OpMove:
		return "move " + placeString(o.Place)
	}
	switch c := o.Const.(type) {
	case nil:
		if o.Type.Kind == types.RawPtr {
			return "null"
		}
		return "zero " + o.Type.String()
	case string:
		if o.Type.Kind == types.Ref {
			return "&" + strconv.Quote(c)
		}
		return strconv.Quote(c)
	case FnSym:
		return "fnptr " + string(c)
	case bool:
		return strconv.FormatBool(c)
	}
	s := fmt.Sprint(o.Const)
	if o.Type.Kind != types.Int64 {
		s += "_" + o.Type.String()
	}
	return s
}

func opsString(os []Operand) string {
	s := make([]string, len(os))
	for i, o := range os {
		s[i] = opString(o)
	}
	return strings.Join(s, ", ")
}

var opNames = []string{"invalid", "ptr_load", "ptr_store", "ptr_add", "ptr_sub", "ptr_of", "size_of", "align_of",
	"needs_drop", "drop_at", "drop_fn", "forget", "mem_alloc", "mem_free", "mem_realloc", "mem_copy", "mem_move",
	"mem_zero", "list_ptr", "list_cap", "list_from_raw", "list_set", "window_from_raw", "str_ptr", "str_cap",
	"str_from_raw", "str_window", "str_set", "len", "likely", "unlikely", "unpredictable", "panic", "ref_from_ptr",
	"ref_mut_from_ptr", "sqrt", "floor", "ceil", "trunc", "fabs", "fma", "popcount", "clz", "ctz", "bswap", "rotl",
	"mulhi", "atomic_load", "atomic_store", "atomic_add", "atomic_cas", "scope_current", "fn_ptr", "static_ref", "iface_make", "iface_ref", "iface_method", "iface_type_id", "vtable_ptr", "iface_recast"}

func opName(o hir.Op) string {
	if int(o) >= 0 && int(o) < len(opNames) {
		return opNames[o]
	}
	return "op" + strconv.Itoa(int(o))
}

func rvString(f *Func, x Rvalue) string {
	mut := func(m bool) string {
		if m {
			return "mut "
		}
		return ""
	}
	switch x := x.(type) {
	case *Use:
		return opString(x.X)
	case *Unary:
		return x.Op + opString(x.X)
	case *Binary:
		return opString(x.X) + " " + x.Op + " " + opString(x.Y)
	case *Cast:
		return opString(x.X) + " as " + x.To.String()
	case *Ref:
		return "&" + mut(x.Mut) + placeString(x.Place)
	case *Window:
		return "&" + mut(x.Mut) + placeString(x.Place) + "[" + opString(x.Lo) + ":" + opString(x.Hi) + "]"
	case *Aggregate:
		name := x.Type.String()
		if x.Type.Kind == types.Enum && x.V < len(x.Type.Named.Variants) {
			name += "." + x.Type.Named.Variants[x.V].Name
		}
		return name + "{" + opsString(x.Elems) + "}"
	case *Discr:
		return "discr(" + placeString(x.Place) + ")"
	case *Len:
		return "len(" + placeString(x.Place) + ")"
	case *FuncVal:
		s := "func " + x.Sym
		if x.Env.Kind != OpConst {
			s += " env=" + opString(x.Env)
		}
		if x.EnvDrop != "" {
			s += " envdrop=" + x.EnvDrop
		}
		return s
	case *Intrinsic:
		s := opName(x.Op)
		if len(x.TArgs) > 0 {
			t := make([]string, len(x.TArgs))
			for i, a := range x.TArgs {
				t[i] = a.String()
			}
			s += "[" + strings.Join(t, ", ") + "]"
		}
		return s + "(" + opsString(x.Args) + ")"
	}
	return fmt.Sprintf("?%T", x)
}

func stmtString(f *Func, s Stmt) string {
	switch s := s.(type) {
	case *Assign:
		return placeString(s.Dst) + " = " + rvString(f, s.X)
	case *Call:
		fn := s.Sym
		if s.Ptr != nil {
			fn = "(" + opString(*s.Ptr) + ")"
		}
		c := fn + "(" + opsString(s.Args) + ")"
		if f.PlaceType(s.Dst).Kind == types.Void {
			return c
		}
		return placeString(s.Dst) + " = " + c
	case *Drop:
		return "drop " + placeString(s.Place)
	case *Forget:
		return fmt.Sprintf("forget _%d", s.Local)
	case *StorageDead:
		return fmt.Sprintf("dead _%d", s.Local)
	case *BoundsCheck:
		op := "<"
		if s.Slice {
			op = "<="
		}
		return "check " + opString(s.Idx) + " " + op + " " + opString(s.Len)
	case *NonZero:
		return "check " + opString(s.X) + " != 0"
	case *Hold:
		return fmt.Sprintf("hold _%d <- %s", s.Holder, opsString(s.Args))
	case *Keep:
		return fmt.Sprintf("keep _%d", s.Local)
	}
	return fmt.Sprintf("?%T", s)
}

func termString(t Term) string {
	bb := func(b *Block) string {
		if b == nil {
			return "bb?"
		}
		return "bb" + strconv.Itoa(b.ID)
	}
	switch t := t.(type) {
	case *Goto:
		return "goto " + bb(t.To)
	case *If:
		s := "if " + opString(t.Cond) + " then " + bb(t.Then) + " else " + bb(t.Else)
		switch t.Likely {
		case 1:
			s += " // likely then"
		case 2:
			s += " // likely else"
		case Unpredictable:
			s += " // unpredictable"
		}
		return s
	case *Switch:
		s := "switch " + opString(t.X) + " ["
		for i, v := range t.Vals {
			if i > 0 {
				s += ", "
			}
			s += fmt.Sprintf("%d: %s", v, bb(t.To[i]))
		}
		if t.Default != nil {
			s += ", _: " + bb(t.Default)
		}
		return s + "]"
	case *Return:
		return "return"
	case *Panic:
		return "panic " + opString(t.Msg)
	case *Unreachable:
		return "unreachable"
	}
	return fmt.Sprintf("?%T", t)
}
