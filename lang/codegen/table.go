package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/lang/types"
)

// table is the read-only global of Program.Tables[i].
func (g *gen) table(i int) string {
	name := fmt.Sprintf("@tab.%d", i)
	if g.helpers[name] {
		return name
	}
	g.helpers[name] = true
	t := g.p.Tables[i]
	elem, ty := t.Type.Elem, g.ty(t.Type.Elem)
	var vs []string
	for _, v := range t.Values {
		var s string
		switch v := v.(type) {
		case bool:
			s = "0"
			if v {
				s = "1"
			}
		case float64:
			s = floatLit(v, elem)
		case string:
			s = "zeroinitializer"
			if v != "" && elem.Kind == types.String {
				s = fmt.Sprintf("{ ptr %s, i64 %d, i64 0 }", g.str(v), len(v))
			}
		default:
			s = fmt.Sprint(v)
		}
		vs = append(vs, ty+" "+s)
	}
	g.globals = append(g.globals, fmt.Sprintf("%s = private unnamed_addr constant [%d x %s] [%s], align %d",
		name, len(vs), ty, strings.Join(vs, ", "), g.alignOf(elem)))
	return name
}
