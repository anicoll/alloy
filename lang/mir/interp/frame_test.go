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

// A frame pass that got it wrong: the interpreter must notice a box or an
// environment in the frame that is used after its storage has ended.
func TestFrameFaults(t *testing.T) {
	const src = `package main

import "fmt"

func made(n int) *int {
	p := box(n)
	return p
}

func chain(n int) int {
	prev := box(-1)
	sum := 0
	for i := 0; i < n; i++ {
		cur := box(i)
		sum += *prev
		prev = cur
	}
	return sum + *prev
}

func fn(n int) func(int) int {
	return own func(x int) int { return x + n }
}

func main() {
	fmt.Println(*made(1) + chain(4) + fn(2)(3))
}
`
	file := filepath.Join(t.TempDir(), "main.alloy")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	// inFrame gives the last allocation of f storage in the frame, whether or
	// not it can leave, with the end of it after the statement that end picks.
	inFrame := func(p *mir.Program, f *mir.Func, end func(mir.Stmt) bool) {
		n := 0
		each(f, func(s mir.Stmt) []mir.Stmt {
			if o, ok := op(s); ok && o == hir.MemAlloc {
				n++
			}
			return []mir.Stmt{s}
		})
		store := mir.LocalID(-1)
		each(f, func(s mir.Stmt) []mir.Stmt {
			if o, ok := op(s); ok && o == hir.MemAlloc {
				if n--; n > 0 {
					return []mir.Stmt{s}
				}
				a := s.(*mir.Assign)
				elem := a.X.(*mir.Intrinsic).TArgs[0]
				store = f.NewLocal("block", elem, a.Pos)
				ref := f.NewLocal("", p.U.RefMut(elem), a.Pos)
				return []mir.Stmt{
					&mir.Assign{Dst: mir.L(ref), X: &mir.Ref{Place: mir.L(store), Mut: true}},
					&mir.Assign{Dst: a.Dst, X: &mir.Intrinsic{Op: hir.PtrOfPlace, Type: f.Locals[a.Dst.Local].Type,
						Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(ref), Type: f.Locals[ref].Type}}}},
				}
			}
			if store >= 0 && end(s) {
				return []mir.Stmt{s, &mir.StorageDead{Local: store}}
			}
			return []mir.Stmt{s}
		})
	}
	never := func(mir.Stmt) bool { return false }
	for _, c := range []struct {
		in  string
		end func(mir.Stmt) bool
	}{
		{"main.made", never},
		{"main.fn", never},
		{"main.chain", func(s mir.Stmt) bool {
			a, ok := s.(*mir.Assign)
			if !ok {
				return false
			}
			_, use := a.X.(*mir.Use) // prev = move cur
			return use && len(a.Dst.Proj) == 0
		}},
	} {
		t.Run(c.in, func(t *testing.T) {
			p, err := driver.MIR(driver.Options{Input: file, NoMIROpt: true})
			if err != nil {
				t.Fatal(err)
			}
			inFrame(p, p.BySym[c.in], c.end)
			_, err = interp.Run(p, 3_000_000)
			var v *interp.Violation
			if !errors.As(err, &v) || !strings.Contains(v.Msg, "after it is gone") {
				t.Errorf("got %v, want a use of a block after it is gone", err)
			}
		})
	}
}
