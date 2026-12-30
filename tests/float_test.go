package tests

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// math/big.Float agrees with Go's math/big.Float on random inputs
// across precisions and rounding modes, on special values, and on
// parsing and formatting. The Alloy program takes a mode and its
// arguments, prints each result on its own line.
func TestFloatAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main
import (
	"fmt"
	"math/big"
	"os"
	"strconv"
)
func parseF(s string, prec int, mode big.RoundingMode) big.Float {
	// Some cases are out of range on purpose: those give zero.
	if r := big.ParseFloat(s, 0, prec, mode); r.is_ok() {
		return r.unwrap()
	}
	var z big.Float
	z.SetPrec(prec)
	z.SetMode(mode)
	return z
}
func parseI(s string) big.Int { return big.ParseInt(s, 10).unwrap() }
func modeOf(s string) big.RoundingMode {
	if s == "1" { return big.RoundingMode.ToNearestAway }
	if s == "2" { return big.RoundingMode.ToZero }
	if s == "3" { return big.RoundingMode.AwayFromZero }
	if s == "4" { return big.RoundingMode.ToNegativeInf }
	if s == "5" { return big.RoundingMode.ToPositiveInf }
	return big.RoundingMode.ToNearestEven
}
func num3(a big.Accuracy) int {
	if a == big.Accuracy.Below {
		return -1
	}
	if a == big.Accuracy.Above {
		return 1
	}
	return 0
}

func main() {
	if os.Args[1] == "arith" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		mode := modeOf(os.Args[3])
		x := parseF(os.Args[4], prec, mode)
		y := parseF(os.Args[5], prec, mode)
		op := os.Args[6]
		var z big.Float
		if op == "Add" { z = x.Add(y) }
		if op == "Sub" { z = x.Sub(y) }
		if op == "Mul" { z = x.Mul(y) }
		if op == "Quo" { z = x.Quo(y) }
		fmt.Println(z.Text('g', -1))
		fmt.Println(z.Text('f', 10))
		fmt.Println(z.Text('e', 6))
		fmt.Println(z.Text('x', 4))
		fmt.Println(z.Prec(), num3(z.Acc()), z.Sign(), z.IsInt(), z.MinPrec())
		f64, a64 := z.Float64()
		fmt.Println(f64, num3(a64))
		f32, a32 := z.Float32()
		fmt.Println(f32, num3(a32))
		return
	}
	if os.Args[1] == "setint" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		var z big.Float
		z.SetPrec(prec)
		z.SetInt(parseI(os.Args[3]))
		fmt.Println(z.Text('g', -1), z.Prec(), num3(z.Acc()))
		return
	}
	if os.Args[1] == "setfloat64" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		f := strconv.ParseFloat(os.Args[3], 64).unwrap()
		var z big.Float
		z.SetPrec(prec)
		z.SetFloat64(f)
		fmt.Println(z.Text('g', -1), z.Prec(), num3(z.Acc()), z.Signbit())
		return
	}
	if os.Args[1] == "parse" {
		base := strconv.Atoi(os.Args[2]).unwrap()
		if r := big.ParseFloat(os.Args[3], base, 0, big.RoundingMode.ToNearestEven); r.is_ok() {
			z := r.unwrap()
			fmt.Println("ok", z.Text('g', -1), z.Prec(), num3(z.Acc()))
		} else {
			fmt.Println("err")
		}
		return
	}
	if os.Args[1] == "text" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		z := parseF(os.Args[3], prec, big.RoundingMode.ToNearestEven)
		fmt.Println(z.Text(byte(os.Args[4][0]), -1))
		fmt.Println(z.Text(byte(os.Args[4][0]), 0))
		fmt.Println(z.Text(byte(os.Args[4][0]), 2))
		fmt.Println(z.Text(byte(os.Args[4][0]), 6))
		fmt.Println(z.Text(byte(os.Args[4][0]), 10))
		return
	}
	if os.Args[1] == "convert" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		z := parseF(os.Args[3], prec, big.RoundingMode.ToNearestEven)
		i64, a1 := z.Int64()
		fmt.Println(i64, num3(a1))
		u64, a2 := z.Uint64()
		fmt.Println(u64, num3(a2))
		f64, a3 := z.Float64()
		fmt.Println(f64, num3(a3))
		f32, a4 := z.Float32()
		fmt.Println(f32, num3(a4))
		m, e := z.MantExp()
		fmt.Println(m.Text('g', -1), e)
		fmt.Println(z.IsInt(), z.IsInf(), z.Sign(), z.Signbit())
		return
	}
	if os.Args[1] == "convhex" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		z := parseF(os.Args[3], prec, big.RoundingMode.ToNearestEven)
		f32, a32 := z.Float32()
		f64, a64 := z.Float64()
		fmt.Println(f32, num3(a32))
		fmt.Println(f64, num3(a64))
		return
	}
	if os.Args[1] == "setmant" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		exp := strconv.Atoi(os.Args[3]).unwrap()
		m := parseF(os.Args[4], prec, big.RoundingMode.ToNearestEven)
		var z big.Float
		z.SetMantExp(m.clone(), exp)
		fmt.Println(z.Text('g', -1), num3(z.Acc()), z.Sign(), z.Prec())
		return
	}
	if os.Args[1] == "arithprec" {
		zprec := strconv.Atoi(os.Args[2]).unwrap()
		xprec := strconv.Atoi(os.Args[3]).unwrap()
		mk := func(s string) big.Float {
			return parseF(s, xprec, big.RoundingMode.ToNearestEven)
		}
		x := mk(os.Args[4])
		y := mk(os.Args[5])
		var z big.Float
		mode := big.RoundingMode.ToNearestEven
		if os.Args[6] == "Add" { z = x.AddRound(y, zprec, mode) }
		if os.Args[6] == "Mul" { z = x.MulRound(y, zprec, mode) }
		fmt.Println(z.Text('g', -1), num3(z.Acc()), z.Sign(), z.IsInf())
		return
	}
	if os.Args[1] == "special" {
		mk := func(t string) big.Float {
			var z big.Float
			z.SetPrec(53)
			if t == "Inf" { z.SetInf(false) }
			if t == "-Inf" { z.SetInf(true) }
			if t == "-0" {
				negzero := 0.0
				negzero = -negzero
				z.SetFloat64(negzero)
				return z
			}
			return parseF(t, 53, big.RoundingMode.ToNearestEven)
		}
		x := mk(os.Args[2])
		y := mk(os.Args[3])
		op := os.Args[4]
		var z big.Float
		if op == "Add" { z = x.Add(y) }
		if op == "Sub" { z = x.Sub(y) }
		if op == "Mul" { z = x.Mul(y) }
		if op == "Quo" { z = x.Quo(y) }
		fmt.Println(z.Text('g', -1), num3(z.Acc()), z.Sign(), z.Signbit())
		return
	}
	if os.Args[1] == "appendtext" {
		prec := strconv.Atoi(os.Args[2]).unwrap()
		z := parseF(os.Args[3], prec, big.RoundingMode.ToNearestEven)
		b := z.AppendText([]byte{'x'})
		fmt.Println(string(b))
		return
	}
	// setprec: args prec, newprec, value
	prec := strconv.Atoi(os.Args[2]).unwrap()
	newprec := strconv.Atoi(os.Args[3]).unwrap()
	z := parseF(os.Args[4], prec, big.RoundingMode.ToNearestEven)
	z.SetPrec(newprec)
	fmt.Println(z.Text('g', -1), z.Prec(), num3(z.Acc()))
}
`)
	run := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		var out strings.Builder
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			t.Fatalf("run %v: %v", args, err)
		}
		return strings.TrimSpace(out.String())
	}
	wantGo := func(prec int, mode big.RoundingMode, x, y string, op string) string {
		mk := func(s string) *big.Float {
			var f big.Float
			f.SetPrec(uint(prec))
			f.SetMode(mode)
			if _, ok := f.SetString(s); !ok {
				t.Fatalf("Go SetString %q", s)
			}
			return &f
		}
		var z big.Float
		z.SetPrec(uint(prec))
		z.SetMode(mode)
		switch op {
		case "Add":
			z.Add(mk(x), mk(y))
		case "Sub":
			z.Sub(mk(x), mk(y))
		case "Mul":
			z.Mul(mk(x), mk(y))
		case "Quo":
			z.Quo(mk(x), mk(y))
		}
		var b strings.Builder
		fmt.Fprintln(&b, z.Text('g', -1))
		fmt.Fprintln(&b, z.Text('f', 10))
		fmt.Fprintln(&b, z.Text('e', 6))
		fmt.Fprintln(&b, z.Text('x', 4))
		fmt.Fprintf(&b, "%d %d %d %v %d\n", z.Prec(), z.Acc(), z.Sign(), z.IsInt(), z.MinPrec())
		f64, a64 := z.Float64()
		fmt.Fprintln(&b, f64, int(a64))
		f32, a32 := z.Float32()
		fmt.Fprintln(&b, f32, int(a32))
		return strings.TrimSpace(b.String())
	}
	rng := rand.New(rand.NewSource(7))
	dec := func(bits int) string {
		// Random decimal with up to bits significant digits.
		n := bits/3 + 1
		if n < 1 {
			n = 1
		}
		var sb strings.Builder
		if rng.Intn(2) == 0 {
			sb.WriteByte('-')
		}
		sb.WriteString(strconv.Itoa(rng.Intn(1000)))
		if rng.Intn(3) != 0 {
			sb.WriteByte('.')
			for j := 0; j < n; j++ {
				sb.WriteByte(byte('0' + rng.Intn(10)))
			}
		}
		if rng.Intn(3) == 0 {
			fmt.Fprintf(&sb, "e%d", rng.Intn(40)-20)
		}
		return sb.String()
	}
	modes := []big.RoundingMode{big.ToNearestEven, big.ToNearestAway, big.ToZero, big.AwayFromZero, big.ToNegativeInf, big.ToPositiveInf}
	ops := []string{"Add", "Sub", "Mul", "Quo"}
	for i := 0; i < 120; i++ {
		prec := []int{1, 2, 3, 4, 8, 24, 53, 64, 100, 129, 256, 257, 512}[i%13]
		mode := modes[i%len(modes)]
		x, y := dec(prec), dec(prec)
		op := ops[i%len(ops)]
		if op == "Quo" {
			var yv big.Float
			if _, ok := yv.SetString(y); ok && yv.Sign() == 0 {
				y = "3"
			}
		}
		got := run("arith", strconv.Itoa(prec), strconv.Itoa(int(mode)), x, y, op)
		if want := wantGo(prec, mode, x, y, op); got != want {
			t.Fatalf("arith prec=%d mode=%d %s %s %s:\ngot:\n%s\nwant:\n%s", prec, mode, op, x, y, got, want)
		}
	}
	// Exact quotients, and ones just short of exact, at precisions that
	// fill whole limbs, where the division needs no shift and has to
	// see that its remainder is zero.
	for _, prec := range []int{64, 128, 192, 256, 512} {
		bound := new(big.Int).Lsh(big.NewInt(1), uint(prec/2-1))
		factor := new(big.Int).Sub(bound, big.NewInt(int64(rng.Intn(1000)+1)))
		divisor := new(big.Int).Rsh(bound, uint(rng.Intn(prec/4)))
		divisor.Add(divisor, big.NewInt(int64(rng.Intn(1000)*2+1)))
		x := new(big.Int).Mul(factor, divisor)
		for _, c := range [][2]string{
			{"6", "3"},
			{x.String(), divisor.String()},
			{"-" + x.String(), factor.String()},
			{new(big.Int).Add(x, big.NewInt(1)).String(), divisor.String()},
		} {
			for _, mode := range modes {
				got := run("arith", strconv.Itoa(prec), strconv.Itoa(int(mode)), c[0], c[1], "Quo")
				if want := wantGo(prec, mode, c[0], c[1], "Quo"); got != want {
					t.Fatalf("Quo prec=%d mode=%d %s / %s:\ngot:\n%s\nwant:\n%s", prec, mode, c[0], c[1], got, want)
				}
			}
		}
	}
	// SetInt at limb boundaries.
	for _, s := range []string{"0", "1", "-1", "255", "9223372036854775807", "-9223372036854775808", "18446744073709551615", "18446744073709551616", "340282366920938463463374607431768211455"} {
		for _, prec := range []int{0, 1, 8, 53, 64, 65, 128} {
			got := run("setint", strconv.Itoa(prec), s)
			var z big.Float
			if prec != 0 {
				z.SetPrec(uint(prec))
			}
			iv, _ := new(big.Int).SetString(s, 10)
			z.SetInt(iv)
			want := fmt.Sprintf("%s %d %d", z.Text('g', -1), z.Prec(), z.Acc())
			if got != want {
				t.Fatalf("setint prec=%d %s: got %q want %q", prec, s, got, want)
			}
		}
	}
	// SetFloat64, including subnormals and infinities.
	for _, s := range []string{"0", "-0", "1.5", "-2.25", "1e300", "1e-300", "5e-324", "2.5e-324", "1.5e-323", "1e-320", "3.141592653589793"} {
		f, _ := strconv.ParseFloat(s, 64)
		for _, prec := range []int{0, 24, 53, 64, 100} {
			got := run("setfloat64", strconv.Itoa(prec), s)
			var z big.Float
			if prec != 0 {
				z.SetPrec(uint(prec))
			}
			z.SetFloat64(f)
			want := fmt.Sprintf("%s %d %d %v", z.Text('g', -1), z.Prec(), z.Acc(), z.Signbit())
			if got != want {
				t.Fatalf("setfloat64 prec=%d %s: got %q want %q", prec, s, got, want)
			}
		}
	}
	// Parse in all supported bases, valid and invalid.
	for _, c := range [][2]any{
		{0, "1.5e3"}, {0, "0x1.8p1"}, {0, "0b1.1p1"}, {0, "017"}, {0, "0o17"},
		{0, "Inf"}, {0, "-Inf"}, {0, "inf"}, {0, "0"}, {0, "+inf"}, {0, "1_000.5"}, {0, "1__0"},
		{0, "1_"}, {0, ".5"}, {0, "5."}, {0, ""}, {0, "1e"}, {0, "1.2.3"},
		{2, "0b1.1p1"}, {2, "1.1p1"}, {2, "101"}, {8, "0o17"}, {8, "17"}, {16, "0x1.8p1"}, {16, "ff"}, {10, "1.5"},
		// An 'e' exponent is a power of ten whatever the mantissa's base.
		{8, "17e3"}, {0, "0b1e3"}, {0, "0o17e-3"}, {2, "1.1e5"}, {2, "101.01e-7"},
		{8, "1234567.01234567e-40"}, {0, "0b1.1p3"}, {8, "17p-3"}, {16, "f.fp-2"},
		// Underscores.
		{0, "1_e5"}, {0, "1_a"}, {0, "0b1_2"}, {0, "0x_1f"}, {0, "0x1_F.a_8p1_0"},
		{0, "1_000.000_1e1_0"}, {0, "1_.5"}, {0, "1._5"}, {0, "1e_5"}, {0, "1e5_"}, {10, "1_0"},
		// A tail far past the precision still decides the rounding.
		{10, "9007199254740993.00000000000000000001"},
		{10, "1.000000000000000000000000000000000000000000000001"},
		{0, "1234567890123456789012345678901234567890e-25"},
		{0, "99999999999999999999999999999999999999999999999999e300"},
		{0, "3.3e-400"}, {0, "7e27"}, {0, "7e28"}, {0, "7e-28"}, {0, "1e1000000000000"},
		{0, "0e99999999999999999999"}, {0, "1e99999999999999999999"},
	} {
		base := c[0].(int)
		s := c[1].(string)
		got := run("parse", strconv.Itoa(base), s)
		var z big.Float
		_, _, err := z.Parse(s, base)
		var want string
		if err != nil {
			want = "err"
		} else {
			want = fmt.Sprintf("ok %s %d %d", z.Text('g', -1), z.Prec(), z.Acc())
		}
		if got != want {
			t.Fatalf("parse base=%d %q: got %q want %q", base, s, got, want)
		}
	}
	// Text formats.
	for _, s := range []string{"0", "1", "1.5", "123456789.125", "0.000123456", "100000000000", "0.1", "3.14159265358979323846", "-42.5", "2.5", "1e100"} {
		for _, fmtByte := range []byte{'b', 'e', 'f', 'g', 'x'} {
			for _, prec := range []int{0, 53} {
				got := run("text", strconv.Itoa(prec), s, string(fmtByte))
				var z big.Float
				z.SetPrec(uint(prec))
				z.SetString(s)
				var b strings.Builder
				for _, p := range []int{-1, 0, 2, 6, 10} {
					fmt.Fprintln(&b, z.Text(fmtByte, p))
				}
				if want := strings.TrimSpace(b.String()); got != want {
					t.Fatalf("text prec=%d %q %c:\ngot:\n%s\nwant:\n%s", prec, s, fmtByte, got, want)
				}
			}
		}
	}
	// Conversions.
	for _, s := range []string{"0", "-0.5", "42", "-42", "1e20", "-1e20", "0.0001", "1.5", "9223372036854775807", "-9223372036854775808"} {
		got := run("convert", "53", s)
		var z big.Float
		z.SetPrec(53)
		z.SetString(s)
		i64, a1 := z.Int64()
		u64, a2 := z.Uint64()
		f64, a3 := z.Float64()
		f32, a4 := z.Float32()
		m := new(big.Float)
		e := z.MantExp(m)
		var b strings.Builder
		fmt.Fprintln(&b, i64, int(a1))
		fmt.Fprintln(&b, u64, int(a2))
		fmt.Fprintln(&b, f64, int(a3))
		fmt.Fprintln(&b, f32, int(a4))
		fmt.Fprintln(&b, m.Text('g', -1), e)
		fmt.Fprintln(&b, z.IsInt(), z.IsInf(), z.Sign(), z.Signbit())
		if want := strings.TrimSpace(b.String()); got != want {
			t.Fatalf("convert %q:\ngot:\n%s\nwant:\n%s", s, got, want)
		}
	}
	// SetPrec, including 0.
	for _, c := range [][3]int{{53, 10, 0}, {53, 0, 0}, {10, 53, 0}, {53, 53, 0}, {53, 1, 0}, {53, 200, 0}} {
		got := run("setprec", strconv.Itoa(c[0]), strconv.Itoa(c[1]), "1.5")
		var z big.Float
		z.SetPrec(uint(c[0]))
		z.SetString("1.5")
		z.SetPrec(uint(c[1]))
		want := fmt.Sprintf("%s %d %d", z.Text('g', -1), z.Prec(), z.Acc())
		if got != want {
			t.Fatalf("setprec %d->%d: got %q want %q", c[0], c[1], got, want)
		}
	}
	// Regression: Float32/Float64 of infinities, overflow, and
	// rounding up to a power of two (review of PR #313).
	for _, c := range [][2]any{
		{53, "0x1.fffffffffffffp0"}, {53, "0x1.ffffffffp127"}, {53, "0x1.8p-1074"},
		{53, "0x1.8p-1075"}, {53, "0x1.8p-150"}, {65, "0x1.fffffffffffffffp0"},
		{64, "0x1.fffffffffffffffp0"}, {53, "0x1p2147483647"},
	} {
		prec := c[0].(int)
		hexStr := c[1].(string)
		got := run("convhex", strconv.Itoa(prec), hexStr)
		var z big.Float
		z.SetPrec(uint(prec))
		z.Parse(hexStr, 0)
		f32, a32 := z.Float32()
		f64, a64 := z.Float64()
		want := fmt.Sprintf("%v %d\n%v %d", f32, int(a32), f64, int(a64))
		if got != want {
			t.Fatalf("convhex prec=%d %q:\ngot:\n%s\nwant:\n%s", prec, hexStr, got, want)
		}
	}
	// Regression: SetMantExp shifts the mantissa's own exponent.
	for _, c := range [][3]any{{53, 10, "1.5"}, {53, 5, "0.25"}, {53, 2147483647, "1.5"}, {53, -10, "1.5"}, {10, -3, "123.5"}, {53, 0, "0"}} {
		prec := c[0].(int)
		exp := c[1].(int)
		mantStr := c[2].(string)
		got := run("setmant", strconv.Itoa(prec), strconv.Itoa(exp), mantStr)
		var m, z big.Float
		m.SetPrec(uint(prec))
		m.SetString(mantStr)
		z.SetMantExp(&m, exp)
		want := fmt.Sprintf("%s %d %d %d", z.Text('g', -1), int(z.Acc()), z.Sign(), z.Prec())
		if got != want {
			t.Fatalf("setmant prec=%d exp=%d %q: got %q want %q", prec, exp, mantStr, got, want)
		}
	}
	// Regression: Add/Mul overflow with a larger receiver precision.
	for _, c := range [][5]any{{512, 53, "Add", "0x1p2147483646", "0x1p2147483646"}, {512, 53, "Mul", "0x1p-2147483649", "0.5"}, {512, 53, "Add", "0x1p2147483646", "0x1p2147483646"}} {
		zprec := c[0].(int)
		xprec := c[1].(int)
		op := c[2].(string)
		x, y := c[3].(string), c[4].(string)
		got := run("arithprec", strconv.Itoa(zprec), strconv.Itoa(xprec), x, y, op)
		var xv, yv, zv big.Float
		xv.SetPrec(uint(xprec))
		xv.Parse(x, 0)
		yv.SetPrec(uint(xprec))
		yv.Parse(y, 0)
		zv.SetPrec(uint(zprec))
		if op == "Add" {
			zv.Add(&xv, &yv)
		} else {
			zv.Mul(&xv, &yv)
		}
		want := fmt.Sprintf("%s %d %d %v", zv.Text('g', -1), int(zv.Acc()), zv.Sign(), zv.IsInf())
		if got != want {
			t.Fatalf("arithprec %s %s %s: got %q want %q", op, x, y, got, want)
		}
	}
	// Special values: zeros and infinities.
	special := func(x, y, op string) (out string, ok bool) {
		ok = true
		var xv, yv, zv big.Float
		mk := func(z *big.Float, t string) {
			z.SetPrec(53)
			if t == "Inf" {
				z.SetInf(false)
				return
			}
			if t == "-Inf" {
				z.SetInf(true)
				return
			}
			if t == "-0" {
				z.SetFloat64(math.Copysign(0, -1))
				return
			}
			z.SetString(t)
		}
		mk(&xv, x)
		mk(&yv, y)
		zv.SetPrec(53)
		defer func() {
			if r := recover(); r != nil {
				out, ok = "", false
			}
		}()
		switch op {
		case "Add":
			zv.Add(&xv, &yv)
		case "Sub":
			zv.Sub(&xv, &yv)
		case "Mul":
			zv.Mul(&xv, &yv)
		case "Quo":
			zv.Quo(&xv, &yv)
		}
		out = fmt.Sprintf("%s %d %d %v", zv.Text('g', -1), int(zv.Acc()), zv.Sign(), zv.Signbit())
		return out, ok
	}
	for _, c := range [][3]string{
		{"Inf", "1.5", "Add"}, {"Inf", "-Inf", "Add"}, {"-Inf", "-Inf", "Add"},
		{"Inf", "Inf", "Sub"}, {"Inf", "-Inf", "Sub"}, {"1.5", "Inf", "Sub"},
		{"0", "Inf", "Mul"}, {"Inf", "0", "Mul"}, {"Inf", "-2.5", "Mul"}, {"-Inf", "-2.5", "Mul"},
		{"0", "0", "Quo"}, {"Inf", "Inf", "Quo"}, {"1.5", "0", "Quo"}, {"-1.5", "0", "Quo"},
		{"0", "Inf", "Quo"}, {"Inf", "1.5", "Quo"}, {"-0", "-0", "Add"}, {"-0", "0", "Add"},
		{"-0", "0", "Sub"}, {"0", "-0", "Sub"}, {"-0", "-0", "Sub"}, {"1.5", "-1.5", "Add"},
	} {
		// Go oracle with panic recovery.
		var want string
		func() {
			defer func() {
				if r := recover(); r != nil {
					want = "panic"
				}
			}()
			w, ok2 := special(c[0], c[1], c[2])
			if !ok2 {
				want = "panic"
			} else {
				want = w
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, bin, "special", c[0], c[1], c[2])
		var out strings.Builder
		cmd.Stdout = &out
		err := cmd.Run()
		cancel()
		if want == "panic" {
			if err == nil {
				t.Fatalf("special %s %s %s: Alloy did not panic, got %q", c[0], c[2], c[1], out.String())
			}
		} else if err != nil || strings.TrimSpace(out.String()) != want {
			t.Fatalf("special %s %s %s: got %q (err %v), want %q", c[0], c[2], c[1], strings.TrimSpace(out.String()), err, want)
		}
	}
	// AppendText appends 'g' at prec -1 onto the given bytes, as in Go.
	for _, c := range []struct {
		prec int
		s    string
	}{{53, "1.5"}, {53, "3.141592653589793238462643383279"}, {256, "1.7976931348623157081452742373170435679807056752584499659891747680315726078002852720237038438125"}, {53, "Inf"}, {53, "-Inf"}} {
		got := run("appendtext", strconv.Itoa(c.prec), c.s)
		var z big.Float
		z.SetPrec(uint(c.prec))
		switch c.s {
		case "Inf":
			z.SetInf(false)
		case "-Inf":
			z.SetInf(true)
		default:
			z.SetString(c.s)
		}
		b, err := z.AppendText([]byte{'x'})
		if err != nil {
			t.Fatalf("appendtext %q: Go error %v", c.s, err)
		}
		if want := string(b); got != want {
			t.Fatalf("appendtext prec=%d %q: got %q want %q", c.prec, c.s, got, want)
		}
	}
	_ = math.MaxFloat64
}

// Random Parse and arithmetic cases against Go, many to a run: operands
// of edge limbs and random precisions for the arithmetic, and random text
// in every base, with exponents, underscores and long tails, for Parse.
func TestFloatRandomAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
	"strconv"
)

func num(s string) int {
	return strconv.Atoi(s).unwrap()
}

func modeOf(s string) big.RoundingMode {
	if s == "1" { return big.RoundingMode.ToNearestAway }
	if s == "2" { return big.RoundingMode.ToZero }
	if s == "3" { return big.RoundingMode.AwayFromZero }
	if s == "4" { return big.RoundingMode.ToNegativeInf }
	if s == "5" { return big.RoundingMode.ToPositiveInf }
	return big.RoundingMode.ToNearestEven
}

func flt(m string, prec int, exp int) big.Float {
	var z big.Float
	z.SetPrec(prec)
	z.SetInt(big.ParseInt(m, 16).unwrap())
	var out big.Float
	out.SetMantExp(z.clone(), exp)
	return out
}

func num3(a big.Accuracy) int {
	if a == big.Accuracy.Below {
		return -1
	}
	if a == big.Accuracy.Above {
		return 1
	}
	return 0
}

func main() {
	// os.Args makes a new list at each use.
	args := os.Args
	for i := 1; i < len(args); {
		prec := num(args[i+1])
		mode := modeOf(args[i+2])
		var z big.Float
		if args[i] == "parse" {
			r := big.ParseFloat(args[i+4], num(args[i+3]), prec, mode)
			i += 5
			if r.is_err() {
				fmt.Println("err")
				continue
			}
			z = r.unwrap()
		} else {
			x := flt(args[i+3], num(args[i+4]), num(args[i+5]))
			y := flt(args[i+6], num(args[i+7]), num(args[i+8]))
			op := args[i]
			// The default: the larger precision, and x's mode.
			x.SetMode(mode)
			var d big.Float
			if op == "add" {
				z = x.AddRound(y, prec, mode)
				d = x.Add(y)
			}
			if op == "sub" {
				z = x.SubRound(y, prec, mode)
				d = x.Sub(y)
			}
			if op == "mul" {
				z = x.MulRound(y, prec, mode)
				d = x.Mul(y)
			}
			if op == "quo" {
				z = x.QuoRound(y, prec, mode)
				d = x.Quo(y)
			}
			fmt.Println(d.Text('b', 0), d.Prec(), num3(d.Acc()), d.Signbit())
			fmt.Println(x.Neg().Text('b', 0), x.Abs().Text('b', 0))
			i += 9
		}
		fmt.Println(z.Text('b', 0), z.Prec(), num3(z.Acc()), z.Signbit())
	}
}
`)
	rng := rand.New(rand.NewSource(3))
	modes := []big.RoundingMode{big.ToNearestEven, big.ToNearestAway, big.ToZero, big.AwayFromZero, big.ToNegativeInf, big.ToPositiveInf}
	precs := []uint{1, 2, 24, 53, 63, 64, 65, 128, 192, 256, 512}
	var args []string
	var cases []string
	var want []string
	add := func(z *big.Float, ok bool, c ...string) {
		args = append(args, c...)
		for len(cases) <= len(want) {
			cases = append(cases, strings.Join(c, " "))
		}
		if !ok {
			want = append(want, "err")
			return
		}
		want = append(want, fmt.Sprintf("%s %d %d %v", z.Text('b', 0), z.Prec(), z.Acc(), z.Signbit()))
	}
	for i := 0; i < 1500; i++ {
		zp, mode := precs[rng.Intn(len(precs))], rng.Intn(len(modes))
		op := []string{"add", "sub", "mul", "quo"}[i%4]
		xp, yp := precs[rng.Intn(len(precs))], precs[rng.Intn(len(precs))]
		x, y := edgeInt(rng, 5), edgeInt(rng, 3)
		if y.Sign() == 0 {
			y.SetInt64(3)
		}
		if i%8 < 4 && op == "quo" {
			// An exact quotient.
			xp, yp = zp, zp
			half := int(zp)/2 + 1
			y.Rsh(y, uint(max(0, y.BitLen()-half)))
			if y.Sign() == 0 {
				y.SetInt64(3)
			}
			q := edgeInt(rng, 5)
			x.Mul(q.Rsh(q, uint(max(0, q.BitLen()-half))), y)
		}
		xe, ye := rng.Intn(200)-100, rng.Intn(200)-100
		mk := func(m *big.Int, p uint, e int) *big.Float {
			return new(big.Float).SetMantExp(new(big.Float).SetPrec(p).SetInt(m), e)
		}
		xv, yv := mk(x, xp, xe), mk(y, yp, ye)
		if op == "quo" && yv.Sign() == 0 {
			op = "mul"
		}
		xv.SetMode(modes[mode])
		apply := func(z *big.Float) *big.Float {
			switch op {
			case "add":
				return z.Add(xv, yv)
			case "sub":
				return z.Sub(xv, yv)
			case "mul":
				return z.Mul(xv, yv)
			}
			return z.Quo(xv, yv)
		}
		// Go's receiver with no precision takes the larger one.
		d := apply(new(big.Float).SetMode(modes[mode]))
		want = append(want, fmt.Sprintf("%s %d %d %v", d.Text('b', 0), d.Prec(), d.Acc(), d.Signbit()))
		want = append(want, fmt.Sprintf("%s %s", new(big.Float).Neg(xv).Text('b', 0), new(big.Float).Abs(xv).Text('b', 0)))
		z := apply(new(big.Float).SetPrec(zp).SetMode(modes[mode]))
		add(z, true, op, fmt.Sprint(zp), fmt.Sprint(mode), x.Text(16), fmt.Sprint(xp), fmt.Sprint(xe), y.Text(16), fmt.Sprint(yp), fmt.Sprint(ye))
	}
	pick := func(s ...string) string { return s[rng.Intn(len(s))] }
	digits := func(base int) string {
		all := "0123456789abcdef"
		n := 1 + rng.Intn(6)
		if rng.Intn(4) == 0 {
			n = 20 + rng.Intn(40)
		}
		zeros := rng.Intn(4) == 0
		var b strings.Builder
		for i := 0; i < n; i++ {
			c := all[rng.Intn(base)]
			if zeros && i > 0 && i < n-1 {
				c = '0'
			}
			b.WriteByte(c)
			if rng.Intn(20) == 0 {
				b.WriteByte('_')
			}
		}
		return b.String()
	}
	for i := 0; i < 2000; i++ {
		zp, mode := precs[rng.Intn(len(precs))], rng.Intn(len(modes))
		base := []int{0, 0, 0, 2, 8, 10, 16}[rng.Intn(7)]
		db, s := base, pick("", "-", "+")
		if base == 0 {
			db = []int{2, 8, 10, 10, 16}[rng.Intn(5)]
			s += map[int]string{2: "0b", 8: "0o", 10: "", 16: "0x"}[db]
		}
		s += digits(db)
		if rng.Intn(2) == 0 {
			s += "." + digits(db)
		}
		if rng.Intn(2) == 0 {
			s += pick("e", "p") + pick("", "+", "-") + strconv.Itoa(rng.Intn(400))
			if rng.Intn(10) == 0 {
				s += "_" + strconv.Itoa(rng.Intn(9))
			}
		}
		if rng.Intn(30) == 0 {
			s += pick("_", "x", ".", "e")
		}
		z := new(big.Float).SetPrec(zp).SetMode(modes[mode])
		_, _, err := z.Parse(s, base)
		add(z, err == nil, "parse", fmt.Sprint(zp), fmt.Sprint(mode), fmt.Sprint(base), s)
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got := strings.Split(string(out), "\n")
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("%s: got %q, want %q", cases[i], gotAt(got, i), want[i])
		}
	}
}
