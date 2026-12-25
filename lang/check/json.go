package check

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/parser"
	"github.com/anicoll/alloy/lang/types"
)

// std/json has no reflection. Its two builtins, __json_enc(e, v) and
// __json_dec[T](d), are replaced here by a call to a function written for the
// type: Alloy source generated from the type, with its parts bound to the type
// parameters T0, T1, .. and checked like any generic function of the package.

type jsonKey struct {
	t   *types.Type
	dec bool
}

// jsonGen is one generated function: its body and the types T0.. stand for.
type jsonGen struct {
	b     strings.Builder
	types []*types.Type
}

func (g *jsonGen) typ(t *types.Type) string {
	for i, u := range g.types {
		if u == t {
			return "T" + strconv.Itoa(i)
		}
	}
	g.types = append(g.types, t)
	return "T" + strconv.Itoa(len(g.types)-1)
}

func (g *jsonGen) line(format string, args ...any) {
	fmt.Fprintf(&g.b, format, args...)
	g.b.WriteByte('\n')
}

// jsonField is one member of a struct as JSON sees it.
type jsonField struct {
	field     string
	name      string
	t         *types.Type
	omitEmpty bool
}

// jsonFields lists the members of a struct: exported fields, under their names
// or the names of their `json:"..."` tags.
func jsonFields(t *types.Type) (out []jsonField, hidden []types.Field) {
	var decl *ast.StructType
	if o := origin(t); o != nil {
		decl, _ = o.d.Type.(*ast.StructType)
	}
	for i, fd := range t.Named.Fields {
		jf := jsonField{field: fd.Name, name: fd.Name, t: fd.Type}
		tag := ""
		if decl != nil && i < len(decl.Fields) {
			tag = decl.Fields[i].Tag
		}
		v, ok := reflect.StructTag(tag).Lookup("json")
		if !exported(fd.Name) || ok && v == "-" {
			hidden = append(hidden, fd)
			continue
		}
		name, opts, _ := strings.Cut(v, ",")
		if name != "" {
			jf.name = name
		}
		jf.omitEmpty = strings.Contains(","+opts+",", ",omitempty,")
		out = append(out, jf)
	}
	return out, hidden
}

func (c *checker) isJSONValue(t *types.Type) bool {
	o := origin(t)
	return o != nil && o.pkg.kind == pkgStd && o.pkg.path == "json" && o.d.Name == "Value"
}

// jsonWhyNot says why a type has no JSON form, or "".
func (c *checker) jsonWhyNot(t *types.Type, dec bool, seen map[*types.Type]bool) string {
	if t == c.bad || seen[t] {
		return ""
	}
	seen[t] = true
	no := func(why string) string { return c.ts(t) + " " + why }
	switch {
	case t.IsNumber() || t.Kind == types.Bool || t.Kind == types.String || c.isJSONValue(t):
		return ""
	case c.isIface(t):
		return no("is an interface, which JSON can't describe; use an enum or json.Value")
	}
	if h := c.method(t, map[bool]string{false: "MarshalJSON", true: "UnmarshalJSON"}[dec]); h.obj != nil {
		if dec && !c.hasZero(t) {
			return no("needs a zero value to be decoded with UnmarshalJSON")
		}
		return ""
	}
	sub := func(u *types.Type) string { return c.jsonWhyNot(u, dec, seen) }
	switch t.Kind {
	case types.Ref, types.Box:
		if dec && t.Kind == types.Ref {
			return no("is a borrow and can't be decoded")
		}
		return sub(t.Elem)
	case types.List:
		return sub(t.Elem)
	case types.Array:
		if dec && !c.hasZero(t) {
			return no("can't be decoded: its elements have no zero value")
		}
		return sub(t.Elem)
	case types.Tuple:
		for _, u := range t.Elems {
			if why := sub(u); why != "" {
				return why
			}
		}
		return ""
	case types.Struct:
		switch {
		case c.isPrelude(t, "Map"):
			k := t.Named.Args[0]
			if k.Kind != types.String && !k.IsInt() || k.Kind == types.String && k != c.tString {
				return no("has keys that are neither string nor an integer type")
			}
			return sub(t.Named.Args[1])
		case c.isPrelude(t, "Shared"):
			if dec {
				return no("can't be decoded; decode the value and then share it")
			}
			return sub(t.Named.Args[0])
		}
		fields, hidden := jsonFields(t)
		if o := origin(t); o != nil && o.pkg.kind != pkgUser && len(fields) == 0 && len(t.Named.Fields) > 0 {
			return no("has no exported fields")
		}
		for _, f := range fields {
			if why := sub(f.t); why != "" {
				return why
			}
		}
		if dec {
			for _, f := range hidden {
				if !c.hasZero(f.Type) {
					return no("can't be decoded: the field " + f.Name + " is not in the JSON and has no zero value")
				}
			}
		}
		return ""
	case types.Enum:
		for _, v := range t.Named.Variants {
			for _, u := range v.Types {
				if why := sub(u); why != "" {
					return why
				}
			}
		}
		return ""
	}
	return no("has no JSON form")
}

// checkJSONCall reports types that can't be used where the program asks for
// them, so the error isn't inside std.
func (c *checker) checkJSONCall(fo *funcObj, env map[string]*types.Type, pos ast.Pos) {
	if fo.pkg.kind != pkgStd || fo.pkg.path != "json" || fo.recv != nil {
		return
	}
	switch fo.d.Name {
	case "Encode", "EncodeIndent", "Decode":
	default:
		return
	}
	if t := env["T"]; t != nil {
		if why := c.jsonWhyNot(t, fo.d.Name == "Decode", map[*types.Type]bool{}); why != "" {
			c.errf(pos, "json.%s: %s", fo.d.Name, why)
		}
	}
}

func biJSONEnc(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 2) {
		return c.badOpd(b.pos)
	}
	e := f.argOpd(&b.args[0], nil)
	v := f.argOpd(&b.args[1], nil)
	if e.isBad(c) || v.isBad(c) {
		return c.badOpd(b.pos)
	}
	if v.t == nil {
		x := f.toValue(v)
		v = val(x, x.Type(), v.pos)
	}
	for v.t.Kind == types.Ref || v.t.Kind == types.Box || c.isPrelude(v.t, "Shared") {
		v = f.deref(v)
	}
	if c.jsonWhyNot(v.t, false, map[*types.Type]bool{}) != "" {
		return f.void(b.pos) // reported by checkJSONCall
	}
	in := f.jsonFunc(jsonKey{v.t, false}, b.pos)
	if in == nil {
		return c.badOpd(b.pos)
	}
	return val(f.callHIR(b.pos, in.hf, f.use(e, in.params[0], ""), f.use(v, in.params[1], "")), c.tVoid, b.pos)
}

func biJSONDec(f *fn, b *bcall) *opd {
	c := f.c
	if !f.count(b, 1) || len(b.targs) != 1 {
		return c.badOpd(b.pos)
	}
	d := f.argOpd(&b.args[0], nil)
	t := b.targs[0]
	if d.isBad(c) || c.jsonWhyNot(t, true, map[*types.Type]bool{}) != "" {
		return c.badOpd(b.pos)
	}
	in := f.jsonFunc(jsonKey{t, true}, b.pos)
	if in == nil {
		return c.badOpd(b.pos)
	}
	return val(f.callHIR(b.pos, in.hf, f.use(d, in.params[0], "")), in.result, b.pos)
}

// jsonFunc returns the generated function for a type, building it on first use.
func (f *fn) jsonFunc(k jsonKey, pos ast.Pos) *inst {
	c := f.c
	if in := c.jsonInsts[k]; in != nil {
		return in
	}
	p := c.pkgs["std/json"]
	if p == nil || len(p.files) == 0 {
		return nil
	}
	g := &jsonGen{}
	self := g.typ(k.t)
	name := fmt.Sprintf("__json_enc_%d", k.t.ID())
	if k.dec {
		name = fmt.Sprintf("__json_dec_%d", k.t.ID())
		c.jsonDecodeBody(g, k.t, self)
	} else {
		c.jsonEncodeBody(g, k.t)
	}
	var tps []string
	for i := range g.types {
		tps = append(tps, fmt.Sprintf("T%d any", i))
	}
	sig := "(e mut __Enc, v " + self + ")"
	if k.dec {
		sig = "(d mut __Dec) Result[" + self + "]"
	}
	src := "package json\n\nfunc " + name + "[" + strings.Join(tps, ", ") + "]" + sig + " {\n" + g.b.String() + "}\n"
	af := parser.ParseFile("json/generated for "+c.ts(k.t), []byte(src), c.d)
	if len(af.Decls) != 1 {
		return nil
	}
	d, ok := af.Decls[0].(*ast.FuncDecl)
	if !ok {
		return nil
	}
	fo := &funcObj{pkg: p, file: &file{pkg: p, ast: af, imports: map[string]*importRef{}}, d: d, insts: map[string]*inst{}}
	c.prepare(fo)
	env := map[string]*types.Type{}
	for i, t := range g.types {
		env["T"+strconv.Itoa(i)] = t
	}
	in := c.instantiate(fo, env, pos)
	c.jsonInsts[k] = in
	return in
}

// lit writes s as an Alloy string literal.
func lit(s string) string { return strconv.Quote(s) }

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// notEmpty is the omitempty test of a field, or "".
func (c *checker) notEmpty(t *types.Type, x string) string {
	switch {
	case t.IsNumber():
		return x + " != 0"
	case t.Kind == types.Bool:
		return "bool(" + x + ")"
	case t.Kind == types.String:
		return x + " != \"\""
	case t.Kind == types.List || c.isPrelude(t, "Map"):
		return "len(" + x + ") > 0"
	case c.isPrelude(t, "Option"):
		return x + ".is_some()"
	}
	return ""
}

func (c *checker) jsonEncodeBody(g *jsonGen, t *types.Type) {
	if c.isJSONValue(t) {
		g.line("v.__encode(e)")
		return
	}
	if c.method(t, "MarshalJSON").obj != nil {
		g.line("s := v.MarshalJSON()\ne.__raw(s)")
		return
	}
	switch {
	case t.Kind == types.Bool:
		g.line("e.__bool(bool(v))")
	case t.IsInt() && t.IsSigned():
		g.line("e.__int(int(v))")
	case t.IsInt():
		g.line("e.__uint(uint64(v))")
	case t.IsFloat():
		g.line("e.__float(float64(v), %d)", t.Bits())
	case t.Kind == types.String && t.Named == nil:
		g.line("e.__str(v)")
	case t.Kind == types.String:
		g.line("e.__str(string(v))")
	case t.Kind == types.List || t.Kind == types.Array:
		g.line("__enc_list(e, v[:])")
	case t.Kind == types.Tuple:
		g.line("e.__byte('[')")
		for i := range t.Elems {
			if i > 0 {
				g.line("e.__byte(',')")
			}
			g.line("__json_enc(e, v.%d)", i)
		}
		g.line("e.__byte(']')")
	case c.isPrelude(t, "Map"):
		if t.Named.Args[0].IsInt() {
			g.line("__enc_intmap(e, v)")
		} else {
			g.line("__enc_map(e, v)")
		}
	case c.isPrelude(t, "Option"):
		g.line("__enc_opt(e, v)")
	case t.Kind == types.Struct:
		fields, _ := jsonFields(t)
		g.line("e.__byte('{')")
		for _, f := range fields {
			cond := ""
			if f.omitEmpty {
				cond = c.notEmpty(f.t, "v."+f.field)
			}
			if cond != "" {
				g.line("if %s {", cond)
			}
			g.line("e.__key(%s)\n__json_enc(e, v.%s)", lit(jsonQuote(f.name)+":"), f.field)
			if cond != "" {
				g.line("}")
			}
		}
		g.line("e.__byte('}')")
	case t.Kind == types.Enum:
		g.line("match v {")
		for _, v := range t.Named.Variants {
			switch len(v.Types) {
			case 0:
				g.line("%s => e.__raw(%s)", v.Name, lit(jsonQuote(v.Name)))
			case 1:
				g.line("%s(x0) => {\ne.__raw(%s)\n__json_enc(e, x0)\ne.__byte('}')\n}", v.Name, lit("{"+jsonQuote(v.Name)+":"))
			default:
				var binds []string
				for i := range v.Types {
					binds = append(binds, "x"+strconv.Itoa(i))
				}
				g.line("%s(%s) => {\ne.__raw(%s)", v.Name, strings.Join(binds, ", "), lit("{"+jsonQuote(v.Name)+":["))
				for i, x := range binds {
					if i > 0 {
						g.line("e.__byte(',')")
					}
					g.line("__json_enc(e, %s)", x)
				}
				g.line("e.__raw(\"]}\")\n}")
			}
		}
		g.line("}")
	}
}

func (c *checker) jsonDecodeBody(g *jsonGen, t *types.Type, self string) {
	what := c.ts(t)
	q := lit(what)
	if c.isJSONValue(t) {
		g.line("return d.__value()")
		return
	}
	if c.method(t, "UnmarshalJSON").obj != nil {
		g.line("d.__ws()\nstart := d.i\nd.__skip()?\nvar v %s", self)
		g.line("v.UnmarshalJSON(str_window(ptr_add(d.p, start), d.i - start))?\nreturn Ok(v)")
		return
	}
	switch {
	case t.Kind == types.Bool:
		g.line("x := d.__bool()?\nreturn Ok(%s(x))", self)
	case t.IsInt() && t.IsSigned():
		g.line("x := d.__int(%d, %s)?\nreturn Ok(%s(x))", t.Bits(), q, self)
	case t.IsInt():
		g.line("x := d.__uint(%d, %s)?\nreturn Ok(%s(x))", t.Bits(), q, self)
	case t.IsFloat():
		g.line("x := d.__float(%s)?\nreturn Ok(%s(x))", q, self)
	case t.Kind == types.String:
		g.line("x := d.__str()?\nreturn Ok(%s(x))", self)
	case t.Kind == types.Box:
		g.line("return __dec_box[%s](d)", g.typ(t.Elem))
	case t.Kind == types.List:
		if origin(t) != nil {
			g.line("x := __dec_list[%s](d)?\nreturn Ok(%s(x))", g.typ(t.Elem), self)
		} else {
			g.line("return __dec_list[%s](d)", g.typ(t.Elem))
		}
	case t.Kind == types.Array:
		elem := g.typ(t.Elem)
		g.line("var a %s\nif d.__null() {\nreturn Ok(a)\n}\nd.__open('[', %s)?", self, q)
		g.line("if !d.__empty(']') {\ni := 0\nfor {")
		g.line("if i < %d {\na[i] = __json_dec[%s](d)?\n} else {\nd.__skip()?\n}\ni++", t.Len, elem)
		g.line("more := d.__more(']')?\nif !more {\nbreak\n}\n}\n}\nreturn Ok(a)")
	case t.Kind == types.Tuple:
		g.line("d.__open('[', %s)?", q)
		var names []string
		for i, u := range t.Elems {
			if i > 0 {
				g.line("d.__comma(%s)?", q)
			}
			g.line("x%d := __json_dec[%s](d)?", i, g.typ(u))
			names = append(names, "x"+strconv.Itoa(i))
		}
		g.line("d.__close(']', %s)?\nreturn Ok((%s))", q, strings.Join(names, ", "))
	case c.isPrelude(t, "Map"):
		k, v := t.Named.Args[0], t.Named.Args[1]
		if k.IsInt() {
			g.line("return __dec_intmap[%s, %s](d)", g.typ(k), g.typ(v))
		} else {
			g.line("return __dec_map[%s](d)", g.typ(v))
		}
	case c.isPrelude(t, "Option"):
		g.line("return __dec_opt[%s](d)", g.typ(t.Named.Args[0]))
	case t.Kind == types.Struct:
		c.jsonDecodeStruct(g, t, self)
	case t.Kind == types.Enum:
		c.jsonDecodeEnum(g, t, self)
	}
}

func (c *checker) jsonDecodeStruct(g *jsonGen, t *types.Type, self string) {
	q := lit(c.ts(t))
	fields, _ := jsonFields(t)
	if c.hasZero(t) {
		g.line("if d.__null() {\nvar z %s\nreturn Ok(z)\n}", self)
	}
	g.line("d.__open('{', %s)?", q)
	for i, f := range fields {
		if c.hasZero(f.t) {
			g.line("var f%d %s", i, g.typ(f.t))
		} else {
			g.line("var s%d Option[%s] = None", i, g.typ(f.t))
		}
	}
	g.line("if !d.__empty('}') {\nfor {\nd.__read_key()?")
	if len(fields) == 0 {
		g.line("d.__skip()?")
	} else {
		g.line("k := -1")
		for i, f := range fields {
			g.line("if d.__is(%s) {\nk = %d\n} else", lit(f.name), i)
		}
		// Go also matches names whatever their case.
		for i, f := range fields {
			g.line("if d.__fold(%s) {\nk = %d\n} else", lit(f.name), i)
		}
		g.line("{}")
		for i, f := range fields {
			g.line("if k == %d {", i)
			if c.hasZero(f.t) {
				g.line("f%d = __json_dec[%s](d)?", i, g.typ(f.t))
			} else {
				g.line("x := __json_dec[%s](d)?\ns%d = Some(x)", g.typ(f.t), i)
			}
			g.line("} else")
		}
		g.line("{\nd.__skip()?\n}")
	}
	g.line("more := d.__more('}')?\nif !more {\nbreak\n}\n}\n}")
	var elems []string
	for i, f := range fields {
		if !c.hasZero(f.t) {
			g.line("f%d := match move(s%d) {\nSome(x) => x\nNone => return Err(d.__missing(%s, %s))\n}", i, i, lit(f.name), q)
		}
		elems = append(elems, fmt.Sprintf("%s: f%d", f.field, i))
	}
	g.line("return Ok(%s{%s})", self, strings.Join(elems, ", "))
}

func (c *checker) jsonDecodeEnum(g *jsonGen, t *types.Type, self string) {
	q := lit(c.ts(t))
	g.line("if d.__peek() == '\"' {\nd.__variant()?")
	for _, v := range t.Named.Variants {
		if len(v.Types) == 0 {
			g.line("if d.__is(%s) {\nreturn Ok(%s.%s)\n}", lit(v.Name), self, v.Name)
		}
	}
	g.line("return Err(d.__unknown_variant(%s))\n}", q)
	g.line("d.__open('{', %s)?\nd.__read_key()?", q)
	for _, v := range t.Named.Variants {
		if len(v.Types) == 0 {
			continue
		}
		g.line("if d.__is(%s) {", lit(v.Name))
		if len(v.Types) > 1 {
			g.line("d.__open('[', %s)?", q)
		}
		var names []string
		for i, u := range v.Types {
			if i > 0 {
				g.line("d.__comma(%s)?", q)
			}
			g.line("x%d := __json_dec[%s](d)?", i, g.typ(u))
			names = append(names, "x"+strconv.Itoa(i))
		}
		if len(v.Types) > 1 {
			g.line("d.__close(']', %s)?", q)
		}
		g.line("d.__close('}', %s)?\nreturn Ok(%s.%s(%s))\n}", q, self, v.Name, strings.Join(names, ", "))
	}
	g.line("return Err(d.__unknown_variant(%s))", q)
}
