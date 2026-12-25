package codegen

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

func emitted(t *testing.T, p *prog) string {
	t.Helper()
	var b strings.Builder
	if err := Emit(p.p, Options{}, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// One wide load of an enum whose tag and payload were stored apart is slow:
// the processor can't forward two stores to it.
func TestSmallEnumIsCopiedInParts(t *testing.T) {
	p := newProg()
	i := p.u.Basic(types.Int64)
	val := p.enum("Val", nil, []*types.Type{i}, []*types.Type{p.u.Basic(types.Float64)})
	f := p.fn("f", val, p.u.Ref(val))
	f.set(mir.L(0), &mir.Use{X: f.cp(1, deref(val))})
	f.ret()
	ir := emitted(t, p)
	if strings.Contains(ir, "call void @llvm.memcpy") || !strings.Contains(ir, "store i8") || !strings.Contains(ir, "store i64") {
		t.Errorf("want a copy of the tag and one of the payload:\n%s", ir)
	}
}

// The stack space of a temporary can be used again once its value has moved
// on, which keeps the frames of recursive functions small.
func TestForgottenTemporaryEnds(t *testing.T) {
	p := newProg()
	i := p.u.Basic(types.Int64)
	pair := p.structT("Three", i, i, i)
	mk := p.fn("make", pair)
	mk.set(mir.L(0).With(field(0, i)), &mir.Use{X: mk.n(1)})
	mk.set(mir.L(0).With(field(1, i)), &mir.Use{X: mk.n(2)})
	mk.set(mir.L(0).With(field(2, i)), &mir.Use{X: mk.n(3)})
	mk.ret()
	f := p.fn("f", i)
	tmp := f.local(pair)
	f.call(mir.L(tmp), "make")
	f.set(mir.L(0), &mir.Use{X: f.cp(tmp, field(1, i))})
	f.stmt(&mir.Forget{Local: tmp})
	f.ret()
	ir := emitted(t, p)
	if !strings.Contains(ir, "call void @llvm.lifetime.start") || !strings.Contains(ir, "call void @llvm.lifetime.end") {
		t.Errorf("no lifetime markers:\n%s", ir)
	}

	// Set only in part, the rest would be lost at the start: no markers.
	p = newProg()
	pair = p.structT("Three", i, i, i)
	f = p.fn("f", i)
	tmp = f.local(pair)
	f.set(mir.L(tmp).With(field(0, i)), &mir.Use{X: f.n(1)})
	f.stmt(&mir.Forget{Local: tmp})
	f.ret()
	if ir := emitted(t, p); strings.Contains(ir, "call void @llvm.lifetime") {
		t.Errorf("lifetime markers for a local that is set in parts:\n%s", ir)
	}
}
