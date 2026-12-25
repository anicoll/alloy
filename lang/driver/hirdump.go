package driver

import (
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// dumpHIR writes each function's signature and tree, for debugging.
func dumpHIR(w io.Writer, p *hir.Program) {
	for _, f := range p.Funcs {
		var ps []string
		for _, l := range f.Params {
			ps = append(ps, l.Name+" "+l.Type.String())
		}
		fmt.Fprintf(w, "func %s(%s) %s", f.Sym, strings.Join(ps, ", "), f.Result)
		if f.Body != nil {
			dumpNode(w, reflect.ValueOf(f.Body), 0)
		}
		fmt.Fprintln(w)
	}
}

func dumpNode(w io.Writer, v reflect.Value, depth int) {
	pad := "\n" + strings.Repeat("  ", depth+1)
	if !v.IsValid() {
		return
	}
	switch x := v.Interface().(type) {
	case *hir.Local:
		if x != nil {
			fmt.Fprintf(w, "%s:%s", x.Name, x.Type)
		}
		return
	case *hir.Func:
		if x != nil {
			io.WriteString(w, x.Sym)
		}
		return
	case *types.Type:
		if x != nil {
			io.WriteString(w, x.String())
		}
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			dumpNode(w, v.Elem(), depth)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			io.WriteString(w, pad)
			dumpNode(w, v.Index(i), depth+1)
		}
	case reflect.Struct:
		io.WriteString(w, v.Type().Name())
		for i := 0; i < v.NumField(); i++ {
			f, ft := v.Field(i), v.Type().Field(i)
			if ft.Name == "Pos" || !ft.IsExported() || f.IsZero() {
				continue
			}
			if ft.Anonymous {
				if ty := f.FieldByName("Ty"); !ty.IsNil() {
					fmt.Fprintf(w, "<%s>", ty.Interface())
				}
				continue
			}
			fmt.Fprintf(w, " %s=", ft.Name)
			dumpNode(w, f, depth+1)
		}
	default:
		fmt.Fprintf(w, "%#v", v.Interface())
	}
}
