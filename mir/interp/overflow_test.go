package interp_test

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/mir/interp"
)

func runOverflow(t *testing.T, src string, overflowPanic bool) (interp.Result, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.alloy")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var msg bytes.Buffer
	p, err := driver.MIR(driver.Options{Input: path, Opt: 3, NoMIROpt: true, OverflowPanic: overflowPanic, Stdout: &msg, Stderr: &msg})
	if err != nil {
		t.Fatalf("%v\n%s", err, msg.String())
	}
	if p.OverflowPanic != overflowPanic {
		t.Fatalf("program OverflowPanic %v, want %v", p.OverflowPanic, overflowPanic)
	}
	return interp.Run(p, 3_000_000)
}

// Signed overflow exits 2 with the flag on and wraps without it; unsigned
// arithmetic wraps either way.
func TestOverflowPanic(t *testing.T) {
	wraps := []struct{ name, src, want string }{
		{"add", "package main\nimport \"fmt\"\nfunc main() {\n\ta := 9223372036854775807\n\tfmt.Println(a + 1)\n}\n", "-9223372036854775808\n"},
		{"int8add", "package main\nimport \"fmt\"\nfunc main() {\n\tvar a int8 = 100\n\tvar b int8 = 100\n\tfmt.Println(a + b)\n}\n", "-56\n"},
		{"mul", "package main\nimport \"fmt\"\nfunc main() {\n\ta := 3037000500\n\tfmt.Println(a * a)\n}\n", "-9223372036709301616\n"},
		{"negate", "package main\nimport \"fmt\"\nfunc main() {\n\tx := -9223372036854775807 - 1\n\tfmt.Println(-x)\n}\n", "-9223372036854775808\n"},
	}
	for _, c := range wraps {
		t.Run(c.name, func(t *testing.T) {
			res, err := runOverflow(t, c.src, true)
			if err != nil || res.Exit != 2 {
				t.Errorf("flag on: exit %d err %v, want exit 2", res.Exit, err)
			}
			res, err = runOverflow(t, c.src, false)
			if err != nil || res.Exit != 0 {
				t.Errorf("flag off: exit %d err %v, want exit 0", res.Exit, err)
			}
			if res.Stdout != c.want {
				t.Errorf("flag off: stdout %q, want %q", res.Stdout, c.want)
			}
		})
	}

	res, err := runOverflow(t, "package main\nimport \"fmt\"\nfunc main() {\n\tvar a uint64 = 18446744073709551615\n\ta++\n\tfmt.Println(a)\n}\n", true)
	if err != nil || res.Exit != 0 || res.Stdout != "0\n" {
		t.Errorf("uint64 with flag on: exit %d err %v stdout %q, want wrapped 0", res.Exit, err, res.Stdout)
	}
}

// lit64 is an Alloy expression for a signed 64-bit value (MinInt64 has no
// literal).
func lit64(v int64) string {
	switch {
	case v == math.MinInt64:
		return "(-9223372036854775807 - 1)"
	case v < 0:
		return fmt.Sprintf("(-%d)", -v)
	default:
		return fmt.Sprintf("%d", v)
	}
}

// exactOf and wrappedAt compute the exact result of a op b and its wrapped
// value at the given signed width, independently of the interpreter.
func exactOf(op string, a, b int64) *big.Int {
	switch op {
	case "+":
		return new(big.Int).Add(big.NewInt(a), big.NewInt(b))
	case "-":
		return new(big.Int).Sub(big.NewInt(a), big.NewInt(b))
	default:
		return new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	}
}

func wrappedAt(exact *big.Int, width uint) int64 {
	mod := new(big.Int).Lsh(big.NewInt(1), width)
	r := new(big.Int).Mod(exact, mod)
	if r.Cmp(new(big.Int).Lsh(big.NewInt(1), width-1)) >= 0 {
		r.Sub(r, mod)
	}
	return r.Int64()
}

func overflowsAt(exact *big.Int, width uint) bool {
	lo := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), width-1))
	hi := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), width-1), big.NewInt(1))
	return exact.Cmp(lo) < 0 || exact.Cmp(hi) > 0
}

// Boundary pairs for +, - and * (and negation) at i64, i32, i16 and i8.
// Operands pass through a helper so the operation runs in the interpreter
// rather than being folded away; expected overflow comes from math/big.
func TestOverflowBoundaries(t *testing.T) {
	const (
		max32 = int64(math.MaxInt32)
		min32 = int64(math.MinInt32)
	)
	type binCase struct {
		width uint
		op    string
		a, b  int64
	}
	bins := []binCase{
		{64, "+", math.MaxInt64, 1},
		{64, "+", math.MaxInt64, 0},
		{64, "+", math.MinInt64, -1},
		{64, "+", math.MaxInt64, math.MaxInt64},
		{64, "+", -5, 7},
		{64, "+", math.MinInt64, math.MinInt64},
		{64, "-", math.MinInt64, 1},
		{64, "-", math.MaxInt64, -1},
		{64, "-", math.MinInt64, -1},
		{64, "-", 5, 7},
		{64, "*", math.MinInt64, 1},
		{64, "*", math.MinInt64, -1},
		{64, "*", math.MaxInt64, -1},
		{64, "*", -1, -1},
		{64, "*", -5, 7},
		{64, "*", -5, -7},
		{64, "*", 3037000500, 3037000500},
		{64, "*", -3037000500, 3037000500},
		{64, "*", -3037000500, -3037000500},
		{64, "*", 1 << 32, 1 << 32},
		{64, "*", 0, math.MinInt64},
		{64, "*", math.MaxInt64, 2},
		{32, "+", max32, 1},
		{32, "+", min32, -1},
		{32, "*", -5, 7},
		{32, "*", 100000, 100000},
		{32, "*", -100000, 100000},
		{32, "*", min32, -1},
		{32, "*", -1, -1},
		{32, "*", 46341, 46341},
		{16, "*", -5, 7},
		{16, "*", 1000, 100},
		{8, "+", 100, 100},
		{8, "+", 127, 1},
		{8, "+", -128, -1},
		{8, "*", -5, 7},
		{8, "*", 100, 2},
		{8, "*", -128, -1},
		{8, "*", -1, -1},
		{8, "*", 16, 16},
	}
	typeOf := func(width uint) string {
		switch width {
		case 8:
			return "int8"
		case 16:
			return "int16"
		case 32:
			return "int32"
		default:
			return "int64"
		}
	}
	for _, c := range bins {
		name := fmt.Sprintf("i%d_%d%s%d", c.width, c.a, c.op, c.b)
		t.Run(name, func(t *testing.T) {
			ty := typeOf(c.width)
			var src string
			if c.width == 64 {
				src = fmt.Sprintf("package main\nimport \"fmt\"\nfunc calc(a, b int64) int64 { return a %s b }\nfunc main() {\n\ta := %s\n\tb := %s\n\tfmt.Println(calc(a, b))\n}\n", c.op, lit64(c.a), lit64(c.b))
			} else {
				src = fmt.Sprintf("package main\nimport \"fmt\"\nfunc calc(a, b %s) %s { return a %s b }\nfunc main() {\n\tvar a %s = %s(%s)\n\tvar b %s = %s(%s)\n\tfmt.Println(calc(a, b))\n}\n", ty, ty, c.op, ty, ty, lit64(c.a), ty, ty, lit64(c.b))
			}
			exact := exactOf(c.op, c.a, c.b)
			want := fmt.Sprintf("%d\n", wrappedAt(exact, c.width))
			res, err := runOverflow(t, src, true)
			if err != nil {
				t.Fatalf("flag on: %v", err)
			}
			if overflowsAt(exact, c.width) {
				if res.Exit != 2 {
					t.Errorf("flag on: exit %d stdout %q, want overflow exit 2", res.Exit, res.Stdout)
				}
			} else if res.Exit != 0 || res.Stdout != want {
				t.Errorf("flag on: exit %d stdout %q, want exit 0 stdout %q", res.Exit, res.Stdout, want)
			}
			res, err = runOverflow(t, src, false)
			if err != nil || res.Exit != 0 || res.Stdout != want {
				t.Errorf("flag off: exit %d err %v stdout %q, want wrapped %q", res.Exit, err, res.Stdout, want)
			}
		})
	}

	negs := []struct {
		width uint
		a     int64
	}{
		{64, math.MinInt64},
		{64, -5},
		{64, math.MaxInt64},
		{32, min32},
		{32, -5},
		{16, -32768},
		{8, -128},
		{8, 127},
	}
	for _, c := range negs {
		name := fmt.Sprintf("neg_i%d_%d", c.width, c.a)
		t.Run(name, func(t *testing.T) {
			ty := typeOf(c.width)
			var src string
			if c.width == 64 {
				src = fmt.Sprintf("package main\nimport \"fmt\"\nfunc calc(a int64) int64 { return -a }\nfunc main() {\n\ta := %s\n\tfmt.Println(calc(a))\n}\n", lit64(c.a))
			} else {
				src = fmt.Sprintf("package main\nimport \"fmt\"\nfunc calc(a %s) %s { return -a }\nfunc main() {\n\tvar a %s = %s(%s)\n\tfmt.Println(calc(a))\n}\n", ty, ty, ty, ty, lit64(c.a))
			}
			exact := new(big.Int).Neg(big.NewInt(c.a))
			want := fmt.Sprintf("%d\n", wrappedAt(exact, c.width))
			res, err := runOverflow(t, src, true)
			if err != nil {
				t.Fatalf("flag on: %v", err)
			}
			if overflowsAt(exact, c.width) {
				if res.Exit != 2 {
					t.Errorf("flag on: exit %d stdout %q, want overflow exit 2", res.Exit, res.Stdout)
				}
			} else if res.Exit != 0 || res.Stdout != want {
				t.Errorf("flag on: exit %d stdout %q, want exit 0 stdout %q", res.Exit, res.Stdout, want)
			}
		})
	}
}
