package check

import (
	"reflect"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/types"
)

// jsonField is one member of a struct as JSON sees it.
type jsonField struct {
	field     string // how to get to it: Name, or Base.Name in an embedded struct
	name      string
	t         *types.Type
	omitEmpty bool
	tagged    bool // the name comes from a tag
	depth     int
}

// jsonFields lists the members of a struct as Go does: exported fields, under
// their names or the names of their `json:"..."` tags, those of embedded
// structs among them. Of several with one name the least deep counts, then the
// only one with a tag, or else none. The rest is hidden.
func (c *checker) jsonFields(t *types.Type) (out []jsonField, hidden []types.Field) {
	var all []jsonField
	var add func(t *types.Type, prefix string, depth int)
	add = func(t *types.Type, prefix string, depth int) {
		for i, fd := range t.Named.Fields {
			tag, ok := jsonTag(t, i)
			name, opts, _ := strings.Cut(tag, ",")
			if in := c.jsonInlined(t, i); in != nil {
				add(in, prefix+fd.Name+".", depth+1)
				continue
			}
			if !exported(fd.Name) || ok && tag == "-" {
				hidden = append(hidden, fd)
				continue
			}
			jf := jsonField{field: prefix + fd.Name, name: fd.Name, t: fd.Type, depth: depth}
			if name != "" {
				jf.name, jf.tagged = name, true
			}
			jf.omitEmpty = strings.Contains(","+opts+",", ",omitempty,")
			all = append(all, jf)
		}
	}
	add(t, "", 0)
	for i, f := range all {
		wins := true
		for j, o := range all {
			if i != j && o.name == f.name && (o.depth < f.depth || o.depth == f.depth && (o.tagged || !f.tagged)) {
				wins = false
			}
		}
		if wins {
			out = append(out, f)
		} else {
			hidden = append(hidden, types.Field{Name: f.field, Type: f.t})
		}
	}
	return out, hidden
}

// jsonTag is the json tag of field i of t, and whether it has one.
func jsonTag(t *types.Type, i int) (string, bool) {
	if o := origin(t); o != nil {
		if d, _ := o.d.Type.(*ast.StructType); d != nil && i < len(d.Fields) {
			return reflect.StructTag(d.Fields[i].Tag).Lookup("json")
		}
	}
	return "", false
}

// jsonInlined is the embedded struct in field i of t if its members count as
// members of t: it has no name in a tag and no JSON form of its own.
func (c *checker) jsonInlined(t *types.Type, i int) *types.Type {
	fd := t.Named.Fields[i]
	if !fd.Embedded {
		return nil
	}
	if tag, ok := jsonTag(t, i); ok && (tag == "-" || !strings.HasPrefix(tag, ",") && tag != "") {
		return nil
	}
	in := embeddedType(fd.Type)
	if in.Kind != types.Struct || in.Named.Iface {
		return nil
	}
	if o := origin(in); o == nil || o.pkg.kind != pkgUser {
		return nil
	}
	if c.method(in, "MarshalJSON").obj != nil || c.method(in, "UnmarshalJSON").obj != nil {
		return nil
	}
	return in
}

// jsonLiteral writes the struct t with the values that were read; at has them
// by jsonField.field. What was not read is left out and so gets its zero value.
func (c *checker) jsonLiteral(g *jsonGen, t *types.Type, prefix string, at map[string]string) string {
	var elems []string
	for i, fd := range t.Named.Fields {
		if in := c.jsonInlined(t, i); in != nil {
			x := c.jsonLiteral(g, in, prefix+fd.Name+".", at)
			if fd.Type.Kind == types.Box {
				x = "box(" + x + ")"
			}
			elems = append(elems, fd.Name+": "+x)
		} else if v, ok := at[prefix+fd.Name]; ok {
			elems = append(elems, fd.Name+": "+v)
		}
	}
	return g.typ(t) + "{" + strings.Join(elems, ", ") + "}"
}
