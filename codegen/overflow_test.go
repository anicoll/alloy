package codegen

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/anicoll/alloy/mir"
)

// With OverflowPanic set, signed arithmetic checks llvm.*.with.overflow and
// branches to rt_panic_overflow; without it the IR is the plain operations.
func TestOverflowPanicEmit(t *testing.T) {
	for _, on := range []bool{false, true} {
		p, m := start()
		a := m.cp(m.let(m.intT(), &mir.Use{X: m.n(math.MaxInt64)}))
		m.print(m.bin("+", a, m.n(1)))
		m.print(m.bin("*", a, m.n(2)))
		m.print(m.cp(m.let(m.intT(), &mir.Unary{Op: "-", X: a})))
		m.ret()
		p.p.OverflowPanic = on
		var ir bytes.Buffer
		if err := Emit(p.p, Options{}, &ir); err != nil {
			t.Fatal(err)
		}
		s := ir.String()
		if on {
			if !strings.Contains(s, "llvm.sadd.with.overflow") || !strings.Contains(s, "llvm.smul.with.overflow") || !strings.Contains(s, "llvm.ssub.with.overflow") ||
				!strings.Contains(s, "rt_panic_overflow") {
				t.Errorf("flag on: IR lacks the overflow check:\n%s", s)
			}
		} else if strings.Contains(s, ".sadd.") || strings.Contains(s, ".smul.") || strings.Contains(s, ".ssub.") || strings.Contains(s, "rt_panic_overflow") {
			t.Errorf("flag off: IR has an overflow check:\n%s", s)
		}
	}
}

func TestOverflowPanicRun(t *testing.T) {
	p, m := start()
	a := m.cp(m.let(m.intT(), &mir.Use{X: m.n(math.MaxInt64)}))
	m.print(m.bin("+", a, m.n(1)))
	m.ret()
	p.p.OverflowPanic = true
	// op is '+' (43).
	expect(t, p.p, 2, "overflow 9223372036854775807 1 43 line 0")

	p2, m2 := start()
	a2 := m2.cp(m2.let(m2.intT(), &mir.Use{X: m2.n(math.MaxInt64)}))
	m2.print(m2.bin("+", a2, m2.n(1)))
	m2.ret()
	expect(t, p2.p, 0, "-9223372036854775808 live 0")
}

func TestOverflowPanicMulRun(t *testing.T) {
	p, m := start()
	a := m.cp(m.let(m.intT(), &mir.Use{X: m.n(math.MaxInt64)}))
	m.print(m.bin("*", a, m.n(2)))
	m.ret()
	p.p.OverflowPanic = true
	// op is '*' (42).
	expect(t, p.p, 2, "overflow 9223372036854775807 2 42 line 0")
}

func TestOverflowPanicNegateRun(t *testing.T) {
	p, m := start()
	a := m.cp(m.let(m.intT(), &mir.Use{X: m.n(math.MinInt64)}))
	m.print(m.cp(m.let(m.intT(), &mir.Unary{Op: "-", X: a})))
	m.ret()
	p.p.OverflowPanic = true
	expect(t, p.p, 2, "overflow -9223372036854775808 0 0 line 0")
}
