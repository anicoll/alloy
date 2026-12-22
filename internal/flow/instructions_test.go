package flow

import (
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
)

// treatment is what the walk does with each kind of ssa instruction that uses a
// tracked value (docs/research/171/results.md explains each). A kind that is not
// here, for example a new one, must block.
var treatment = map[string]string{
	"Alloc": "no operands", "Jump": "no operands", "RunDefers": "no operands",
	"BinOp": "number or boolean; string concatenation followed", "If": "condition", "DebugRef": "note",
	"MakeSlice": "size", "MakeMap": "size", "MakeChan": "size",
	"Convert": "followed; blocks at unsafe.Pointer and integers", "ChangeType": "followed",
	"Extract": "followed", "Field": "followed", "FieldAddr": "followed", "Index": "followed", "IndexAddr": "followed",
	"Lookup": "followed", "Next": "followed", "Phi": "followed", "Range": "followed", "Slice": "followed",
	"SliceToArrayPointer": "followed", "TypeAssert": "followed", "UnOp": "load or receive followed",
	"Call": "callee", "Go": "spawn", "Defer": "blocks", "Return": "caller",
	"Store": "followed or blocks", "Send": "blocks", "MapUpdate": "blocks", "MakeClosure": "capture",
	"MakeInterface": "blocks and followed", "Panic": "blocks", "Select": "blocks",
	"ChangeInterface": "blocks", "MultiConvert": "blocks",
}

// Every kind of instruction that go/ssa has is in the table.
func TestEveryInstructionKindIsTreated(t *testing.T) {
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps}, "golang.org/x/tools/go/ssa")
	if err != nil || len(pkgs) != 1 || pkgs[0].Types == nil {
		t.Fatalf("cannot load go/ssa: %v", err)
	}
	scope := pkgs[0].Types.Scope()
	instruction := scope.Lookup("Instruction").Type().Underlying().(*gotypes.Interface)
	var kinds []string
	for _, name := range scope.Names() {
		if o, ok := scope.Lookup(name).(*gotypes.TypeName); ok && o.Exported() && !gotypes.IsInterface(o.Type()) &&
			gotypes.Implements(gotypes.NewPointer(o.Type()), instruction) {
			kinds = append(kinds, name)
		}
	}
	if len(kinds) < 30 {
		t.Fatalf("found only %v", kinds)
	}
	for _, k := range kinds {
		if treatment[k] == "" {
			t.Errorf("ssa.%s is new: decide what the walk does with it", k)
		}
	}
}

type futureInstruction struct{ ssa.Instruction }

func TestUnlistedInstructionBlocks(t *testing.T) {
	g := &Graph{}
	v := ssa.NewConst(nil, gotypes.NewPointer(gotypes.Typ[gotypes.Int]))
	for _, ins := range []ssa.Instruction{futureInstruction{}, &ssa.ChangeInterface{X: v}, &ssa.MultiConvert{X: v}} {
		tr := &Trace{Values: map[ssa.Value][]string{}}
		g.step(tr, v, nil, Use{Instr: ins}, func(ssa.Value, []string, string) {})
		if !tr.HasBlockerCode("unmodelled_use") {
			t.Errorf("%T must block: %+v", ins, tr.Blockers)
		}
	}
}

func TestConversionsThatLoseAReference(t *testing.T) {
	const src = `package main

import "unsafe"

type word uintptr

func integer(p unsafe.Pointer) uintptr      { return uintptr(p) }
func named(p unsafe.Pointer) word           { return word(p) }
func pointer(p *int) unsafe.Pointer         { return unsafe.Pointer(p) }
func back(p unsafe.Pointer) *byte           { return (*byte)(p) }
func plain(b []byte) string                 { return string(b) }
func compare(p, q *int) bool                { return p == q }
func concat(b []byte) string                { return string(b) + "" }

func main() {
	x := 1
	integer(nil); named(nil); pointer(&x); back(nil); plain(nil); compare(&x, &x); concat(nil)
}
`
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module m\n\ngo 1.24\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	g := Build(prog)
	want := map[string]string{"integer": ReferenceToInteger, "named": ReferenceToInteger, "pointer": UnsafeConversion, "back": UnsafeConversion, "plain": "", "compare": "", "concat": ""}
	for _, fn := range g.Functions {
		code, ok := want[fn.Name()]
		if !ok {
			continue
		}
		delete(want, fn.Name())
		p := fn.Params[0]
		tr := g.TraceFrom(nil, map[ssa.Value][]string{p: {"parameter"}}, LocalMode)
		var got string
		for _, b := range tr.Blockers {
			got += b.Code
			if _, ok := b.Instr.(*ssa.Convert); !ok || b.Func != fn || b.Instr.Pos() == token.NoPos {
				t.Errorf("%s: the blocker is at %v, not at the conversion", fn.Name(), b.Instr)
			}
		}
		if got != code {
			t.Errorf("%s: blockers %q, want %q", fn.Name(), got, code)
		}
		if fn.Name() == "concat" && len(tr.Returns) != 1 {
			t.Error(`x + "" may be x, so its result is followed`)
		}
	}
	if len(want) > 0 {
		t.Errorf("not analysed: %v", want)
	}
}
