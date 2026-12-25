package codegen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Producer marks the compile units that are Alloy's, for reading them back.
const Producer = "alloyc"

// debugInfo builds the DWARF metadata: always line tables, which panics and
// profilers need, and variables and types for a debugger when asked.
type debugInfo struct {
	cu    string
	files map[string]string // source path -> !DIFile
	types map[*types.Type]string
	subT  string
	dir   string
	subs  map[string]string       // function -> !DISubprogram
	calls map[*ast.Inlined]string // the !DILocation of each call opt replaced by a copy
}

func (g *gen) debugStart() {
	if !g.o.Lines && !g.o.Debug {
		return
	}
	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}
	g.di = &debugInfo{files: map[string]string{}, types: map[*types.Type]string{}, dir: dir,
		subs: map[string]string{}, calls: map[*ast.Inlined]string{}}
	main := "main.alloy"
	if g.p.Main != nil && g.p.Main.Pos.File != "" {
		main = g.p.Main.Pos.File
	}
	kind := "LineTablesOnly"
	if g.o.Debug {
		kind = "FullDebug"
	}
	f := g.difile(main)
	g.di.cu = g.md(fmt.Sprintf("distinct !DICompileUnit(language: DW_LANG_C99, file: %s, producer: \"%s\", isOptimized: true, runtimeVersion: 0, emissionKind: %s, nameTableKind: None)", f, Producer, kind))
	g.di.subT = g.md("!DISubroutineType(types: " + g.md("!{null}") + ")")
}

// debugEnd returns the named metadata that goes with the nodes.
func (g *gen) debugEnd() []string {
	if g.di == nil {
		return nil
	}
	v := g.md(`!{i32 2, !"Debug Info Version", i32 3}`)
	d := g.md(`!{i32 7, !"Dwarf Version", i32 4}`)
	return []string{"!llvm.dbg.cu = !{" + g.di.cu + "}", "!llvm.module.flags = !{" + v + ", " + d + "}"}
}

func mdString(s string) string { return strings.Trim(quote(s), `"`) }

func (g *gen) difile(path string) string {
	if n, ok := g.di.files[path]; ok {
		return n
	}
	name, dir := path, g.di.dir
	if filepath.IsAbs(path) {
		name, dir = filepath.Base(path), filepath.Dir(path)
	}
	n := g.md(fmt.Sprintf("!DIFile(filename: \"%s\", directory: \"%s\")", mdString(name), mdString(dir)))
	g.di.files[path] = n
	return n
}

type locKey struct {
	line, col int
	in        *ast.Inlined
}

// funcDebug is the debug information of one function being emitted.
type funcDebug struct {
	sp    string
	file  string // source path of the function
	line  int
	col   int
	locs  map[locKey]string
	start string
}

func (g *gen) subprogram(f *mir.Func) *funcDebug {
	if g.di == nil || f.Pos.File == "" {
		return nil
	}
	return &funcDebug{sp: g.scope(f.Sym, f.Pos), file: f.Pos.File, line: max(f.Pos.Line, 1), col: f.Pos.Col, locs: map[locKey]string{}}
}

// scope is the !DISubprogram of the function sym declared at p.
func (g *gen) scope(sym string, p ast.Pos) string {
	if sp, ok := g.di.subs[sym]; ok {
		return sp
	}
	file := g.difile(p.File)
	line := max(p.Line, 1)
	linkage := "al." + sym
	if sym == "alloy_main" {
		linkage = sym
	}
	sp := g.md(fmt.Sprintf("distinct !DISubprogram(name: \"%s\", linkageName: \"%s\", scope: %s, file: %s, line: %d, type: %s, scopeLine: %d, spFlags: DISPFlagDefinition | DISPFlagOptimized, unit: %s)",
		mdString(sym), mdString(linkage), file, file, line, g.di.subT, line, g.di.cu))
	g.di.subs[sym] = sp
	return sp
}

func (g *gen) location(d *funcDebug, line, col int, in *ast.Inlined) string {
	k := locKey{line, col, in}
	if n, ok := d.locs[k]; ok {
		return n
	}
	sp, at := d.sp, ""
	if in != nil {
		sp, at = g.scope(in.Sym, in.Decl), ", inlinedAt: "+g.callSite(d, in)
	}
	n := g.md(fmt.Sprintf("!DILocation(line: %d, column: %d, scope: %s%s)", line, col, sp, at))
	d.locs[k] = n
	return n
}

// callSite is the location of the call that a copy of a function stands for. It
// is distinct, so that two copies on one line stay two.
func (g *gen) callSite(d *funcDebug, in *ast.Inlined) string {
	if n, ok := g.di.calls[in]; ok {
		return n
	}
	sp, at := d.sp, ""
	if out := in.Call.In; out != nil {
		sp, at = g.scope(out.Sym, out.Decl), ", inlinedAt: "+g.callSite(d, out)
	}
	n := g.md(fmt.Sprintf("distinct !DILocation(line: %d, column: %d, scope: %s%s)", in.Call.Line, in.Call.Col, sp, at))
	g.di.calls[in] = n
	return n
}

// locMark in the text of a function says where what follows comes from; it is
// taken out again by withLocations.
const locMark = ";@ "

// source notes the source position of the instructions that follow.
func (e *fn) source(p ast.Pos) {
	if e.dbg == nil {
		return
	}
	file := e.dbg.file
	if p.In != nil {
		file = p.In.Decl.File
	}
	if p.Line == 0 || p.File != file {
		if e.curIn == nil {
			return
		}
		p = ast.Pos{Line: e.dbg.line, Col: e.dbg.col} // it isn't part of the copy before it
	}
	e.cur, e.curIn = e.g.location(e.dbg, p.Line, p.Col, p.In), p.In
	e.body.WriteString(locMark + e.cur + "\n")
}

func stmtPos(s mir.Stmt) ast.Pos {
	switch s := s.(type) {
	case *mir.Assign:
		return s.Pos
	case *mir.Call:
		return s.Pos
	case *mir.Drop:
		return s.Pos
	case *mir.BoundsCheck:
		return s.Pos
	case *mir.NonZero:
		return s.Pos
	}
	return ast.Pos{}
}

// withLocations puts a !dbg on every instruction, as LLVM requires of the
// calls in a function that has debug information. start is the location before
// the first mark.
func withLocations(text, start string) string {
	var b strings.Builder
	b.Grow(len(text) + len(text)/4)
	cur := start
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, locMark); ok {
			cur = strings.TrimSuffix(rest, "\n")
			continue
		}
		body := strings.TrimSuffix(line, "\n")
		// Instructions are indented; labels, and the lines inside a switch, aren't
		// ones of their own.
		if strings.HasPrefix(body, "  ") && !strings.Contains(body, "!dbg") && !strings.HasSuffix(body, "[") {
			b.WriteString(body)
			b.WriteString(", !dbg " + cur + "\n")
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}

// declareLocals tells the debugger where the named variables are.
func (e *fn) declareLocals(entry *strings.Builder) {
	if e.dbg == nil || !e.g.o.Debug {
		return
	}
	g := e.g
	for i, l := range e.f.Locals {
		if i == 0 || !sourceName(l.Name) || e.locals[i] == "" || isVoid(l.Type) {
			continue
		}
		line, sp, file, at := l.Pos.Line, e.dbg.sp, e.dbg.file, ""
		if in := l.Pos.In; in != nil && l.Pos.File == in.Decl.File {
			sp, file = g.scope(in.Sym, in.Decl), l.Pos.File
			at = ", !dbg " + g.location(e.dbg, line, l.Pos.Col, in)
		} else if line == 0 || l.Pos.File != e.dbg.file {
			line = e.dbg.line
		}
		arg := ""
		if i <= e.f.NParams {
			arg = fmt.Sprintf(", arg: %d", i)
		}
		v := g.md(fmt.Sprintf("!DILocalVariable(name: \"%s\"%s, scope: %s, file: %s, line: %d, type: %s)",
			mdString(l.Name), arg, sp, g.difile(file), line, g.diType(l.Type)))
		decl := g.intrinsic("llvm.dbg.declare", "void", "metadata, metadata, metadata")
		fmt.Fprintf(entry, "  call void %s(metadata ptr %s, metadata %s, metadata !DIExpression())%s\n", decl, e.locals[i], v, at)
	}
}

func sourceName(s string) bool {
	for i, r := range s {
		if !(r == '_' || unicode.IsLetter(r) || i > 0 && unicode.IsDigit(r)) {
			return false
		}
	}
	return s != "" && s != "_" && s != "env" && !strings.HasPrefix(s, "__")
}

func typeName(t *types.Type) string {
	return strings.ReplaceAll(t.String(), "main.", "")
}

// diType describes t for the debugger. Types can contain themselves, so the
// node is reserved before its parts are described.
func (g *gen) diType(t *types.Type) string {
	if n, ok := g.di.types[t]; ok {
		return n
	}
	n := g.md("")
	at := len(g.meta) - 1
	g.di.types[t] = n
	set := func(format string, args ...any) { g.meta[at] = fmt.Sprintf(format, args...) }
	basic := func(name string, bits int64, enc string) {
		set("!DIBasicType(name: \"%s\", size: %d, encoding: %s)", mdString(name), bits, enc)
	}
	type member struct {
		name   string
		ty     string
		size   int64 // bytes
		offset int64
	}
	composite := func(tag, name string, size int64, ms []member) {
		var refs []string
		for _, m := range ms {
			refs = append(refs, g.md(fmt.Sprintf("!DIDerivedType(tag: DW_TAG_member, name: \"%s\", baseType: %s, size: %d, offset: %d)",
				mdString(m.name), m.ty, m.size*8, m.offset*8)))
		}
		set("distinct !DICompositeType(tag: %s, name: \"%s\", size: %d, elements: %s)", tag, mdString(name), size*8, g.md("!{"+strings.Join(refs, ", ")+"}"))
	}
	fields := func(names []string, ts []*types.Type) []member {
		var ms []member
		var off int64
		for i, ft := range ts {
			if isVoid(ft) {
				continue
			}
			l := g.layoutOf(ft)
			off = alignUp(off, l.align)
			ms = append(ms, member{names[i], g.diType(ft), l.size, off})
			off += l.size
		}
		return ms
	}
	num := func() string { return g.diType(g.p.U.Basic(types.Int64)) }
	pointer := func(to string) string {
		return g.md(fmt.Sprintf("!DIDerivedType(tag: DW_TAG_pointer_type, baseType: %s, size: 64)", to))
	}
	// {ptr, len, cap} of a string or list; a borrow has no cap.
	header := func(name string, elem *types.Type, n int) {
		var et string
		switch {
		case elem == nil:
			et = g.diType(g.p.U.Basic(types.Uint8))
		case isVoid(elem):
			et = "null"
		default:
			et = g.diType(elem)
		}
		ms := []member{{"ptr", pointer(et), 8, 0}, {"len", num(), 8, 8}, {"cap", num(), 8, 16}}
		composite("DW_TAG_structure_type", name, int64(n)*8, ms[:n])
	}
	l := g.layoutOf(t)
	switch t.Kind {
	case types.Bool:
		basic("bool", 8, "DW_ATE_boolean")
	case types.Int8, types.Int16, types.Int32, types.Int64:
		basic(typeName(t), l.size*8, "DW_ATE_signed")
	case types.Uint8:
		basic(typeName(t), 8, "DW_ATE_unsigned_char")
	case types.Uint16, types.Uint32, types.Uint64:
		basic(typeName(t), l.size*8, "DW_ATE_unsigned")
	case types.Float32, types.Float64:
		basic(typeName(t), l.size*8, "DW_ATE_float")
	case types.String:
		header("string", nil, 3)
	case types.List:
		header(typeName(t), t.Elem, 3)
	case types.Box:
		set("!DIDerivedType(tag: DW_TAG_pointer_type, baseType: %s, size: 64)", g.diType(t.Elem))
	case types.RawPtr:
		set("!DIDerivedType(tag: DW_TAG_pointer_type, baseType: null, size: 64)")
	case types.Ref:
		switch {
		case isPair(t) && t.Elem.Kind == types.String:
			header("&string", nil, 2)
		case isPair(t):
			header("&"+typeName(t.Elem), t.Elem.Elem, 2)
		default:
			set("!DIDerivedType(tag: DW_TAG_reference_type, baseType: %s, size: 64)", g.diType(t.Elem))
		}
	case types.Array:
		if isVoid(t.Elem) {
			basic(typeName(t), 0, "DW_ATE_unsigned")
			break
		}
		r := g.md(fmt.Sprintf("!DISubrange(count: %d)", t.Len))
		set("!DICompositeType(tag: DW_TAG_array_type, baseType: %s, size: %d, elements: %s)", g.diType(t.Elem), l.size*8, g.md("!{"+r+"}"))
	case types.Struct, types.Tuple:
		ts := memberTypes(t)
		var names []string
		for i := range ts {
			if t.Kind == types.Struct {
				names = append(names, t.Named.Fields[i].Name)
			} else {
				names = append(names, fmt.Sprintf("_%d", i))
			}
		}
		composite("DW_TAG_structure_type", typeName(t), l.size, fields(names, ts))
	case types.Enum:
		vs := t.Named.Variants
		if l.niche {
			set("!DIDerivedType(tag: DW_TAG_typedef, name: \"%s\", baseType: %s)", mdString(typeName(t)), g.diType(vs[l.full].Types[g.nonVoidIndex(vs[l.full].Types)]))
			break
		}
		var es []string
		for i, v := range vs {
			es = append(es, g.md(fmt.Sprintf("!DIEnumerator(name: \"%s\", value: %d, isUnsigned: true)", mdString(v.Name), i)))
		}
		tag := g.md(fmt.Sprintf("!DICompositeType(tag: DW_TAG_enumeration_type, name: \"%s.tag\", size: %d, elements: %s)",
			mdString(typeName(t)), l.tagSize*8, g.md("!{"+strings.Join(es, ", ")+"}")))
		ms := []member{{"tag", tag, l.tagSize, 0}}
		var palign int64 = 1
		for _, v := range vs {
			_, _, a := g.fieldsOf(v.Types)
			palign = max(palign, a)
		}
		off := alignUp(l.tagSize, palign)
		for _, v := range vs {
			_, size, _ := g.fieldsOf(v.Types)
			if size == 0 {
				continue
			}
			var names []string
			for i := range v.Types {
				names = append(names, fmt.Sprintf("_%d", i))
			}
			var refs []string
			for _, m := range fields(names, v.Types) {
				refs = append(refs, g.md(fmt.Sprintf("!DIDerivedType(tag: DW_TAG_member, name: \"%s\", baseType: %s, size: %d, offset: %d)", m.name, m.ty, m.size*8, m.offset*8)))
			}
			vt := g.md(fmt.Sprintf("distinct !DICompositeType(tag: DW_TAG_structure_type, name: \"%s.%s\", size: %d, elements: %s)",
				mdString(typeName(t)), mdString(v.Name), size*8, g.md("!{"+strings.Join(refs, ", ")+"}")))
			ms = append(ms, member{v.Name, vt, size, off})
		}
		composite("DW_TAG_structure_type", typeName(t), l.size, ms)
	case types.Func:
		p := pointer("null")
		composite("DW_TAG_structure_type", "func", 24, []member{{"code", p, 8, 0}, {"env", p, 8, 8}, {"drop", p, 8, 16}})
	default:
		basic(typeName(t), l.size*8, "DW_ATE_unsigned")
	}
	return n
}

func (g *gen) nonVoidIndex(ts []*types.Type) int {
	for i, t := range ts {
		if !isVoid(t) {
			return i
		}
	}
	return 0
}

// Generated glue gets a nameless place too: what is inlined into a function
// without one is missing from stack traces.
const glueName = "alloy_glue"

// glueDebug returns body with locations and the attribute that names the place, for
// a generated function.
func (g *gen) glueDebug(body string) (attr, text string) {
	if g.di == nil {
		return "", body
	}
	file := g.difile("<generated>")
	sp := g.md(fmt.Sprintf("distinct !DISubprogram(name: \"%s\", scope: %s, file: %s, line: 0, type: %s, spFlags: DISPFlagDefinition | DISPFlagOptimized | DISPFlagLocalToUnit, unit: %s)",
		glueName, file, file, g.di.subT, g.di.cu))
	loc := g.md(fmt.Sprintf("!DILocation(line: 0, scope: %s)", sp))
	return " !dbg " + sp, withLocations(body, loc)
}
