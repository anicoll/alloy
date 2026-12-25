package interp_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/driver"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/mir/interp"
)

// A map with keys kept in their entries and keys on the heap, that grows,
// removes and is cleared.
const mapUser = `package main

import "fmt"

func main() {
	m := map[string]string{}
	for i := 0; i < 10; i++ {
		m.insert(fmt.Sprint("k", i), fmt.Sprint("v", i))
		m.insert(fmt.Sprint("a key too long for its entry ", i), fmt.Sprint("w", i))
	}
	_ = m.remove("k3")
	_ = m.remove("a key too long for its entry 4")
	n := 0
	for k, v := range m {
		n += len(k) + len(v)
	}
	m.clear()
	m.insert("again", "y")
	fmt.Println(n, m.has("again"), m.has("k1"))
}
`

func each(f *mir.Func, change func(mir.Stmt) []mir.Stmt) {
	for _, b := range f.Blocks {
		var out []mir.Stmt
		for _, s := range b.Stmts {
			out = append(out, change(s)...)
		}
		b.Stmts = out
	}
}

func op(s mir.Stmt) (hir.Op, bool) {
	if a, ok := s.(*mir.Assign); ok {
		if in, ok := a.X.(*mir.Intrinsic); ok {
			return in.Op, true
		}
	}
	return 0, false
}

// without deletes the statements drop picks.
func without(drop func(mir.Stmt) bool) func(*mir.Func) {
	return func(f *mir.Func) {
		each(f, func(s mir.Stmt) []mir.Stmt {
			if drop(s) {
				return nil
			}
			return []mir.Stmt{s}
		})
	}
}

func setsField(n int) func(mir.Stmt) bool {
	return func(s mir.Stmt) bool {
		a, ok := s.(*mir.Assign)
		return ok && len(a.Dst.Proj) == 2 && a.Dst.Proj[1].N == n
	}
}

// What the map library must not do is noticed when it does it: the model of
// keys as bytes hides nothing.
func TestMapFaults(t *testing.T) {
	src := filepath.Join(t.TempDir(), "main.alloy")
	if err := os.WriteFile(src, []byte(mapUser), 0o644); err != nil {
		t.Fatal(err)
	}
	const fn = "Map[string, string]."
	for _, c := range []struct {
		name, in string
		change   func(*mir.Func)
		want     string // in the message
	}{
		{"correct", fn + "remove", func(*mir.Func) {}, ""},
		{"entries used after growing", fn + "__resize", without(setsField(1)), "null pointer"},
		{"index used after it is freed", fn + "__resize", func(f *mir.Func) {
			var size *mir.Operand // of the index, which is made before it is cleared
			each(f, func(s mir.Stmt) []mir.Stmt {
				if o, ok := op(s); ok && o == hir.MemAlloc && size == nil {
					size = &s.(*mir.Assign).X.(*mir.Intrinsic).Args[0]
				}
				if o, ok := op(s); ok && o == hir.MemZero {
					// free(m.table) right after it is made
					a := *s.(*mir.Assign)
					in := *a.X.(*mir.Intrinsic)
					in.Op = hir.MemFree
					in.Args = []mir.Operand{in.Args[0], *size}
					a.X = &in
					return []mir.Stmt{s, &a}
				}
				return []mir.Stmt{s}
			})
		}, "after it is gone"},
		{"text of a key dropped as a string", fn + "__drop_key", func(f *mir.Func) {
			i := f.Blocks[0].Term.(*mir.If)
			i.Then = i.Else
		}, "text of a key"},
		{"long keys not dropped", fn + "__drop_key", func(f *mir.Func) {
			i := f.Blocks[0].Term.(*mir.If)
			i.Else = i.Then
		}, "leaked"},
		{"key dropped twice", fn + "remove", func(f *mir.Func) {
			each(f, func(s mir.Stmt) []mir.Stmt {
				if c, ok := s.(*mir.Call); ok && c.Sym == fn+"__drop_key" {
					first := *c
					first.Args = append([]mir.Operand(nil), c.Args...)
					first.Args[0].Kind = mir.OpCopy
					return []mir.Stmt{&first, c}
				}
				return []mir.Stmt{s}
			})
		}, "no value"},
		{"removed entry not filled", fn + "remove", without(func(s mir.Stmt) bool {
			o, ok := op(s)
			return ok && o == hir.MemCopy
		}), "after it is gone"}, // the value, which the caller has dropped
		{"entries dropped twice by clear", fn + "clear", without(setsField(3)), "no value"},
		{"key without its length", "__key_put", without(func(s mir.Stmt) bool {
			o, ok := op(s)
			return ok && o == hir.PtrStore && s.(*mir.Assign).X.(*mir.Intrinsic).Args[1].Kind != mir.OpConst
		}), "no value"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := driver.MIR(driver.Options{Input: src, NoMIROpt: true})
			if err != nil {
				t.Fatal(err)
			}
			f := p.BySym[c.in]
			if f == nil {
				t.Fatalf("no function %s", c.in)
			}
			c.change(f)
			_, err = interp.Run(p, 3_000_000)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var v *interp.Violation
			if !errors.As(err, &v) || !strings.Contains(v.Msg, c.want) {
				t.Errorf("got %v, want a violation with %q", err, c.want)
			}
		})
	}
}
