package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// table is a borrow of Program.Tables[i], which is a read-only global. For a
// list that is the pair of pointer and length.
func (g *gen) table(i int) string {
	t := g.p.Tables[i]
	name := fmt.Sprintf("@tab.%d", i)
	if t.Type.Kind == types.List {
		n := len(t.Value.([]any))
		if n == 0 || isVoid(t.Type.Elem) {
			return fmt.Sprintf("{ ptr null, i64 %d }", n)
		}
		if !g.helpers[name] {
			g.helpers[name] = true
			g.listData(name, t.Type, t.Value.([]any))
		}
		return fmt.Sprintf("{ ptr %s, i64 %d }", name, n)
	}
	if g.helpers[name] {
		return name
	}
	g.helpers[name] = true
	g.globals = append(g.globals, fmt.Sprintf("%s = private unnamed_addr constant %s %s, align %d",
		name, g.ty(t.Type), g.tableValue(t.Type, t.Value), g.alignOf(t.Type)))
	return name
}

// tableValue is an LLVM constant of type t.
func (g *gen) tableValue(t *types.Type, v any) string {
	switch v := v.(type) {
	case nil:
		return "zeroinitializer"
	case bool:
		if v {
			return "1"
		}
		return "0"
	case float64:
		return floatLit(v, t)
	case string:
		if v == "" || t.Kind != types.String {
			return "zeroinitializer"
		}
		return fmt.Sprintf("{ ptr %s, i64 %d, i64 0 }", g.str(v), len(v))
	case hir.TableTag:
		l := g.layoutOf(t)
		return fmt.Sprintf("{ %s %d }", l.tag, wrapTag(l.tag, int(v)))
	case []any:
		var vs []string
		if t.Kind == types.Array {
			for _, x := range v {
				vs = append(vs, g.ty(t.Elem)+" "+g.tableValue(t.Elem, x))
			}
			if len(vs) == 0 {
				return "zeroinitializer"
			}
			return "[" + strings.Join(vs, ", ") + "]"
		}
		if t.Kind == types.List {
			if len(v) == 0 || isVoid(t.Elem) {
				return "zeroinitializer"
			}
			name := fmt.Sprintf("@tab.list.%d", len(g.helpers))
			g.helpers[name] = true
			g.listData(name, t, v)
			return fmt.Sprintf("{ ptr %s, i64 %d, i64 0 }", name, len(v))
		}
		ts := memberTypes(t)
		for i, x := range v {
			if !isVoid(ts[i]) {
				vs = append(vs, g.ty(ts[i])+" "+g.tableValue(ts[i], x))
			}
		}
		if len(vs) == 0 {
			return "zeroinitializer"
		}
		return "{ " + strings.Join(vs, ", ") + " }"
	}
	return fmt.Sprint(v)
}

// listData is a global with the elements of a constant list.
func (g *gen) listData(name string, t *types.Type, v []any) {
	var vs []string
	for _, x := range v {
		vs = append(vs, g.ty(t.Elem)+" "+g.tableValue(t.Elem, x))
	}
	g.globals = append(g.globals, fmt.Sprintf("%s = private unnamed_addr constant [%d x %s] [%s], align %d",
		name, len(vs), g.ty(t.Elem), strings.Join(vs, ", "), g.alignOf(t.Elem)))
}
