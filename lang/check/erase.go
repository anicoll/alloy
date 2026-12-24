package check

import (
	"reflect"

	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// erase replaces declared types like `type ID int` by what they are made of,
// everywhere in the program. After this, equal layouts mean equal types.
func (c *checker) erase(p *hir.Program) {
	if len(c.under) == 0 {
		return
	}
	memo := map[*types.Type]*types.Type{}
	var erase func(t *types.Type) *types.Type
	list := func(ts []*types.Type) []*types.Type {
		out := make([]*types.Type, len(ts))
		for i, t := range ts {
			out[i] = erase(t)
		}
		return out
	}
	erase = func(t *types.Type) *types.Type {
		if t == nil {
			return nil
		}
		if r, ok := memo[t]; ok {
			return r
		}
		memo[t] = t
		r := t
		if u, ok := c.under[t]; ok {
			r = erase(u)
			memo[t] = r
			return r
		}
		switch t.Kind {
		case types.List:
			r = c.U.List(erase(t.Elem))
		case types.Array:
			r = c.U.Array(t.Len, erase(t.Elem))
		case types.Box:
			r = c.U.Box(erase(t.Elem))
		case types.RawPtr:
			r = c.U.RawPtr(erase(t.Elem))
		case types.Ref:
			if r = c.U.Ref(erase(t.Elem)); t.Mut {
				r = c.U.RefMut(erase(t.Elem))
			}
		case types.Tuple:
			r = c.U.Tuple(list(t.Elems)...)
		case types.Func:
			r = c.U.Func(list(t.Elems), erase(t.Result))
		case types.Struct, types.Enum: // changed in place
			for i := range t.Named.Fields {
				t.Named.Fields[i].Type = erase(t.Named.Fields[i].Type)
			}
			for i := range t.Named.Variants {
				t.Named.Variants[i].Types = list(t.Named.Variants[i].Types)
			}
			t.Named.Args = list(t.Named.Args)
		}
		memo[t] = r
		return r
	}
	seen := map[any]bool{}
	tt := reflect.TypeFor[*types.Type]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			walk(v.Elem())
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
			if v.Type() == tt {
				if v.CanSet() {
					v.Set(reflect.ValueOf(erase(v.Interface().(*types.Type))))
				}
				return
			}
			if p := v.Interface(); !seen[p] {
				seen[p] = true
				walk(v.Elem())
			}
		case reflect.Slice:
			if k := v.Type().Elem().Kind(); k == reflect.Interface || k == reflect.Pointer || k == reflect.Struct {
				for i := range v.Len() {
					walk(v.Index(i))
				}
			}
		case reflect.Struct:
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		}
	}
	for _, f := range p.Funcs {
		walk(reflect.ValueOf(f))
	}
	for _, t := range p.Tables {
		t.Type = erase(t.Type)
	}
	for _, v := range p.VTables {
		v.Iface, v.Concrete = erase(v.Iface), erase(v.Concrete)
	}
}
