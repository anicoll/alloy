package provenance

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/load"
)

// Entry names a library function that fills or creates a value, and where
// its destination is.
type Entry struct {
	// Func is the function as types.Func.FullName prints it.
	Func string
	Kind string
	// DestArg is the index of the destination argument, or -1 when the
	// destination is a type argument or a reflect type value.
	DestArg int
}

// DefaultEntries are the decode and reflection-creation calls recognised.
// Anything not listed is not a site; a custom decoder is analysed only if
// the user adds it.
var DefaultEntries = []Entry{
	{"encoding/json.Unmarshal", "decode", 1},
	{"(*encoding/json.Decoder).Decode", "decode", 0},
	{"encoding/json/v2.Unmarshal", "decode", 1},
	{"encoding/json/v2.UnmarshalRead", "decode", 1},
	{"(*encoding/json/jsontext.Decoder).ReadValue", "decode", -1},
	{"encoding/xml.Unmarshal", "decode", 1},
	{"encoding/gob.(*Decoder).Decode", "decode", 0},
	{"(*encoding/gob.Decoder).Decode", "decode", 0},
	{"reflect.New", "reflect_create", -1},
	{"reflect.MakeSlice", "reflect_create", -1},
	{"reflect.MakeMap", "reflect_create", -1},
	{"reflect.MakeMapWithSize", "reflect_create", -1},
	{"reflect.Zero", "reflect_create", -1},
}

// Static finds the decode and reflection-creation sites of the loaded
// packages and builds each destination's field tree.
func Static(prog *load.Program, version string, entries []Entry) *Report {
	if entries == nil {
		entries = DefaultEntries
	}
	byName := map[string]Entry{}
	for _, e := range entries {
		byName[e.Func] = e
	}
	rep := &Report{SchemaVersion: SchemaVersion, Tool: version}
	for _, pkg := range prog.Packages {
		for _, file := range pkg.Syntax {
			scanFile(pkg, file, byName, rep)
		}
	}
	sort.Slice(rep.Sites, func(i, j int) bool { return rep.Sites[i].ID < rep.Sites[j].ID })
	for _, s := range rep.Sites {
		rep.Summary.Sites++
		if s.Resolved {
			rep.Summary.Resolved++
		} else {
			rep.Summary.Unresolved++
		}
		for _, f := range s.Fields {
			if f.Sink == SinkDynamic {
				rep.Summary.Dynamic++
			}
		}
	}
	return rep
}

func scanFile(pkg *packages.Package, file *ast.File, entries map[string]Entry, rep *Report) {
	info := pkg.TypesInfo
	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn := calledFunc(info, call.Fun)
			if fn == nil {
				return true
			}
			e, ok := entries[fn.FullName()]
			if !ok {
				return true
			}
			p := pkg.Fset.Position(call.Pos())
			site := Site{
				Position: fmt.Sprintf("%s:%d:%d", filepath.Base(p.Filename), p.Line, p.Column),
				Function: fd.Name.Name, Entry: fn.FullName(), Kind: e.Kind,
			}
			site.ID = site.Function + "@" + site.Position
			resolve(info, call, e, &site)
			rep.Sites = append(rep.Sites, site)
			return true
		})
	}
}

func calledFunc(info *types.Info, fun ast.Expr) *types.Func {
	switch f := fun.(type) {
	case *ast.Ident:
		fn, _ := info.Uses[f].(*types.Func)
		return fn
	case *ast.SelectorExpr:
		if sel, ok := info.Selections[f]; ok {
			fn, _ := sel.Obj().(*types.Func)
			return fn
		}
		fn, _ := info.Uses[f.Sel].(*types.Func)
		return fn
	case *ast.IndexExpr:
		return calledFunc(info, f.X)
	case *ast.ParenExpr:
		return calledFunc(info, f.X)
	}
	return nil
}

// resolve finds the destination type of one call.
func resolve(info *types.Info, call *ast.CallExpr, e Entry, site *Site) {
	var dest types.Type
	switch {
	case e.DestArg >= 0 && e.DestArg < len(call.Args):
		t := info.TypeOf(call.Args[e.DestArg])
		if t == nil {
			site.Why = "the destination argument has no type"
			return
		}
		ptr, ok := t.Underlying().(*types.Pointer)
		if !ok {
			// A value of interface type (any): the concrete type is
			// whatever a caller supplied.
			site.Why = "the destination is a " + t.String() + " value, not a pointer of a known type"
			return
		}
		dest = ptr.Elem()
	case strings.HasPrefix(e.Func, "reflect."):
		dest = reflectDest(info, call, site)
		if dest == nil {
			return
		}
	default:
		site.Why = "the destination is not an argument of the call"
		return
	}
	site.Dest = dest.String()
	site.Resolved = true
	site.Fields = tree(dest)
}

// reflectDest reads a statically known type from reflect.TypeOf(x),
// reflect.TypeFor[T]() or a composite type literal passed to the call.
func reflectDest(info *types.Info, call *ast.CallExpr, site *Site) types.Type {
	if len(call.Args) == 0 {
		site.Why = "the reflect call has no type argument"
		return nil
	}
	arg := call.Args[0]
	if c, ok := arg.(*ast.CallExpr); ok {
		if fn := calledFunc(info, c.Fun); fn != nil {
			switch fn.FullName() {
			case "reflect.TypeOf":
				if len(c.Args) == 1 {
					if t := info.TypeOf(c.Args[0]); t != nil {
						return t
					}
				}
			case "reflect.TypeFor":
				if ix, ok := c.Fun.(*ast.IndexExpr); ok {
					if t := info.TypeOf(ix.Index); t != nil {
						return t
					}
				}
				if inst, ok := info.Instances[calleeIdent(c.Fun)]; ok && inst.TypeArgs.Len() == 1 {
					return inst.TypeArgs.At(0)
				}
			}
		}
	}
	site.Why = "the reflect type is not statically known (not reflect.TypeOf(x) or reflect.TypeFor[T]())"
	return nil
}

func calleeIdent(fun ast.Expr) *ast.Ident {
	switch f := fun.(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	case *ast.IndexExpr:
		return calleeIdent(f.X)
	}
	return nil
}

// unmarshaler reports a type with its own decoding logic, which the type
// tree cannot see into.
func unmarshaler(t types.Type) string {
	for _, name := range []string{"UnmarshalJSON", "UnmarshalText", "UnmarshalXML", "GobDecode", "UnmarshalBinary"} {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, name)
		if f, ok := obj.(*types.Func); ok && f != nil {
			return name
		}
	}
	return ""
}

const maxFields = 400

// tree lists the fields of a destination type with the storage each can
// receive. A type reached twice in one path is cut (recursive types).
func tree(root types.Type) []Field {
	var out []Field
	var walk func(path string, t types.Type, onPath map[types.Type]bool, optional bool)
	walk = func(path string, t types.Type, onPath map[types.Type]bool, optional bool) {
		if len(out) >= maxFields {
			return
		}
		f := Field{Path: path, Type: t.String(), Optional: optional}
		if name := unmarshaler(t); name != "" && path != "" {
			f.Kind, f.Sink, f.Why = KindCustom, SinkDynamic, "the type has "+name+"; what it allocates is not in the type"
			out = append(out, f)
			return
		}
		// inside lists what a value of type t holds, once per path.
		inside := func(list func()) {
			if !onPath[t] {
				onPath[t] = true
				list()
				delete(onPath, t)
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Basic:
			if u.Info()&types.IsString != 0 {
				f.Kind, f.Sink = KindString, SinkStringBytes
			} else {
				f.Kind, f.Sink = KindScalar, SinkNone
			}
			out = append(out, f)
		case *types.Slice:
			f.Kind, f.Sink = KindSlice, SinkSliceBacking
			out = append(out, f)
			inside(func() { walk(path+"[]", u.Elem(), onPath, false) })
		case *types.Array:
			f.Kind, f.Sink = KindArray, SinkNone
			out = append(out, f)
			walk(path+"[]", u.Elem(), onPath, false)
		case *types.Map:
			f.Kind, f.Sink = KindMap, SinkMapStorage
			out = append(out, f)
			inside(func() {
				walk(path+"[key]", u.Key(), onPath, false)
				walk(path+"[value]", u.Elem(), onPath, false)
			})
		case *types.Pointer:
			f.Kind, f.Sink = KindPointer, SinkPointerTarget
			out = append(out, f)
			inside(func() { walk(path+"*", u.Elem(), onPath, true) })
		case *types.Interface:
			f.Kind, f.Sink, f.Why = KindInterface, SinkDynamic, "the dynamic type is chosen by the input"
			out = append(out, f)
		case *types.Struct:
			f.Kind, f.Sink = KindStruct, SinkNone
			if path != "" {
				out = append(out, f)
			}
			inside(func() {
				for i := 0; i < u.NumFields(); i++ {
					fl := u.Field(i)
					name := fl.Name()
					sub := name
					if path != "" {
						sub = path + "." + name
					}
					tag := reflect.StructTag(u.Tag(i)).Get("json")
					omitted := !fl.Exported() || tag == "-"
					if omitted {
						out = append(out, Field{Path: sub, Type: fl.Type().String(), Kind: kindName(fl.Type()), Sink: SinkNone, Omitted: true})
						continue
					}
					walk(sub, fl.Type(), onPath, false)
				}
			})
		default:
			f.Kind, f.Sink, f.Why = KindScalar, SinkNone, "not followed"
			out = append(out, f)
		}
	}
	// The root's own storage is the caller's variable; name it by type.
	name := ""
	if n, ok := root.(*types.Named); ok {
		name = n.Obj().Name()
	}
	if _, isStruct := root.Underlying().(*types.Struct); isStruct {
		walkRoot(&out, name, root, walk)
	} else {
		walk(name, root, map[types.Type]bool{}, false)
	}
	return out
}

// walkRoot walks a struct root so field paths read "Type.Field".
func walkRoot(out *[]Field, name string, root types.Type, walk func(string, types.Type, map[types.Type]bool, bool)) {
	st := root.Underlying().(*types.Struct)
	onPath := map[types.Type]bool{root: true}
	for i := 0; i < st.NumFields(); i++ {
		fl := st.Field(i)
		sub := name + "." + fl.Name()
		tag := reflect.StructTag(st.Tag(i)).Get("json")
		if !fl.Exported() || tag == "-" {
			*out = append(*out, Field{Path: sub, Type: fl.Type().String(), Kind: kindName(fl.Type()), Sink: SinkNone, Omitted: true})
			continue
		}
		walk(sub, fl.Type(), onPath, false)
	}
}

func kindName(t types.Type) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return KindString
		}
		return KindScalar
	case *types.Slice:
		return KindSlice
	case *types.Array:
		return KindArray
	case *types.Map:
		return KindMap
	case *types.Pointer:
		return KindPointer
	case *types.Interface:
		return KindInterface
	case *types.Struct:
		return KindStruct
	}
	return KindScalar
}
