package tests

import (
	"fmt"
	"math/big"
	"math/rand"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// edgeInt returns a signed number of 1 to n limbs, most of them 0, 1,
// 2^63-1, 2^63 or 2^64-1: the values that reach the corrections in long
// division and the carries, which uniformly random limbs almost never do.
func edgeInt(rng *rand.Rand, n int) *big.Int {
	v := new(big.Int)
	for i := rng.Intn(n); i >= 0; i-- {
		limb := []uint64{0, 1, 1<<63 - 1, 1 << 63, 1<<64 - 1, rng.Uint64()}[rng.Intn(6)]
		v.Lsh(v, 64).Or(v, new(big.Int).SetUint64(limb))
	}
	if rng.Intn(2) == 0 {
		v.Neg(v)
	}
	return v
}

// math/big agrees with Go's math/big on random inputs of every bit
// length from 1 to 256, in both signs, on numbers built from edge limbs,
// and on the edge cases where a limb boundary is crossed. The Alloy program takes x y pairs as
// arguments and prints each operation on one line.
func TestBigAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
)

func parse(s string) big.Int {
	return big.ParseInt(s, 10).unwrap()
}

func main() Result[void] {
	for i := 1; i + 1 < len(os.Args); i += 2 {
		x := parse(os.Args[i])
		y := parse(os.Args[i+1])
		fmt.Println(x.Add(y).String())
		fmt.Println(x.Sub(y).String())
		fmt.Println(x.Mul(y).String())
		fmt.Println(x.Quo(y).String())
		fmt.Println(x.Rem(y).String())
		fmt.Println(x.Div(y).String())
		fmt.Println(x.Mod(y).String())
		fmt.Println(x.GCD(y).String())
		if y.Sign() <= 0 {
			fmt.Println("none")
		} else if inv := x.ModInverse(y); inv.is_some() {
			fmt.Println(inv.unwrap().String())
		} else {
			fmt.Println("none")
		}
		e := y.Mod(big.NewInt(100000))
		fmt.Println(x.ExpMod(e, big.NewInt(1000000007)).String())
		q, r := x.QuoRem(y)
		fmt.Println(q.String(), r.String())
		d, m := x.DivMod(y)
		fmt.Println(d.String(), m.String())
		fmt.Println(x.Neg().String(), x.Abs().String())
		fmt.Println(x.Exp(e.Mod(big.NewInt(20))).String())
		fmt.Println(x.Add(x).String(), x.Sub(x).String(), x.Mul(x).String())
		fmt.Println(x.Text(16))
		fmt.Println(x.BitLen())
		fmt.Println(x.Cmp(y))
		i64, iok := x.Int64()
		u64, uok := x.Uint64()
		fmt.Println(i64, iok, u64, uok)
	}
	return Ok()
}
`)
	rng := rand.New(rand.NewSource(1))
	var args []string
	var want strings.Builder
	pair := func(x, y *big.Int) {
		args = append(args, x.String(), y.String())
		fmt.Fprintf(&want, "%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n",
			new(big.Int).Add(x, y), new(big.Int).Sub(x, y), new(big.Int).Mul(x, y),
			new(big.Int).Quo(x, y), new(big.Int).Rem(x, y), new(big.Int).Div(x, y),
			new(big.Int).Mod(x, y), new(big.Int).GCD(new(big.Int), new(big.Int), x, y))
		var inv *big.Int
		if y.Sign() > 0 {
			inv = new(big.Int).ModInverse(x, y)
		}
		if inv == nil {
			fmt.Fprintln(&want, "none")
		} else {
			fmt.Fprintln(&want, inv)
		}
		e := new(big.Int).Mod(y, big.NewInt(100000))
		fmt.Fprintln(&want, new(big.Int).Exp(x, e, big.NewInt(1000000007)))
		q, r := new(big.Int).QuoRem(x, y, new(big.Int))
		fmt.Fprintln(&want, q, r)
		d, m := new(big.Int).DivMod(x, y, new(big.Int))
		fmt.Fprintln(&want, d, m)
		fmt.Fprintln(&want, new(big.Int).Neg(x), new(big.Int).Abs(x))
		fmt.Fprintln(&want, new(big.Int).Exp(x, new(big.Int).Mod(e, big.NewInt(20)), nil))
		fmt.Fprintln(&want, new(big.Int).Add(x, x), new(big.Int).Sub(x, x), new(big.Int).Mul(x, x))
		fmt.Fprintf(&want, "%s\n%d\n%d\n", x.Text(16), x.BitLen(), x.Cmp(y))
		// Go leaves the value unspecified when x doesn't fit; Alloy gives 0.
		i64, iok := int64(0), x.IsInt64()
		if iok {
			i64 = x.Int64()
		}
		u64, uok := uint64(0), x.IsUint64()
		if uok {
			u64 = x.Uint64()
		}
		fmt.Fprintln(&want, i64, iok, u64, uok)
	}
	at := func(s string) *big.Int { v, _ := new(big.Int).SetString(s, 10); return v }
	for _, c := range [][2]string{
		{"0", "1"}, {"1", "1"}, {"-1", "-1"}, {"1", "-1"}, {"-1", "1"},
		{"0", "-7"}, {"18446744073709551615", "18446744073709551616"},
		{"18446744073709551616", "18446744073709551615"},
		{"340282366920938463463374607431768211456", "18446744073709551617"},
		{"-340282366920938463463374607431768211456", "18446744073709551617"},
		{"9223372036854775808", "-9223372036854775808"},
		{"9223372036854775807", "-9223372036854775809"},
		{"-18446744073709551615", "-18446744073709551616"},
	} {
		pair(at(c[0]), at(c[1]))
	}
	for i := 0; i < 200; i++ {
		bits := []int{1, 2, 63, 64, 65, 127, 128, 129, 255, 256}[i%10]
		mk := func() *big.Int {
			b := make([]byte, (bits+7)/8)
			if _, err := rng.Read(b); err != nil {
				t.Fatal(err)
			}
			if excess := uint((bits+7)/8*8 - bits); excess > 0 {
				b[0] &= 0xff >> excess
			}
			v := new(big.Int).SetBytes(b)
			if rng.Intn(2) == 0 {
				v.Neg(v)
			}
			return v
		}
		x := mk()
		y := mk()
		for y.Sign() == 0 {
			y = mk()
		}
		pair(x, y)
	}
	hex := func(s string) *big.Int { v, _ := new(big.Int).SetString(s, 16); return v }
	// The estimated quotient digit is 2^64 or more here.
	pair(hex("800000000000000080000000000000000000000000000000"), hex("8000000000000000ffffffffffffffff"))
	for i := 0; i < 400; i++ {
		x, y := edgeInt(rng, 6), edgeInt(rng, 4)
		for y.Sign() == 0 {
			y = edgeInt(rng, 4)
		}
		pair(x, y)
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if string(out) != want.String() {
		got := strings.Split(string(out), "\n")
		exp := strings.Split(want.String(), "\n")
		for i := range exp {
			if i >= len(got) || got[i] != exp[i] {
				t.Fatalf("line %d: got %q, want %q (args near %v)", i, gotAt(got, i), exp[i], argsAt(args, i))
			}
		}
		t.Fatalf("output differs in length: got %d lines, want %d", len(got), len(exp))
	}
}

// math/big.Rat agrees with Go's math/big.Rat on fixed edge cases and
// on random inputs, a quarter of them sharing a large common factor so
// the stored value must come back reduced. The Alloy program takes two
// rationals as four decimal-string arguments and prints 26 lines a pair.
func TestRatAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
	"strconv"
)

func parse(s string) big.Int {
	return big.ParseInt(s, 10).unwrap()
}

func mkrat(n string, d string) big.Rat {
	var r big.Rat
	r.SetFrac(parse(n), parse(d))
	return r
}

func f64(x big.Rat) {
	f, exact := x.Float64()
	fmt.Println(strconv.FormatFloat(f, 'g', -1, 64))
	fmt.Println(exact)
}

func f32(x big.Rat) {
	f, exact := x.Float32()
	fmt.Println(strconv.FormatFloat(float64(f), 'g', -1, 32))
	fmt.Println(exact)
}

func main() Result[void] {
	for i := 1; i+3 < len(os.Args); i += 4 {
		x := mkrat(os.Args[i], os.Args[i+1])
		n, fits := x.Num().Int64()
		d, dfits := x.Denom().Int64()
		if fits && dfits {
			fmt.Println(big.NewRat(n, d).String())
		} else {
			fmt.Println("big")
		}
		y := mkrat(os.Args[i+2], os.Args[i+3])
		fmt.Println(x.Add(y).String())
		fmt.Println(x.Sub(y).String())
		fmt.Println(x.Mul(y).String())
		if y.Sign() == 0 {
			fmt.Println("div0")
		} else {
			fmt.Println(x.Quo(y).String())
		}
		if x.Sign() == 0 {
			fmt.Println("div0")
		} else {
			fmt.Println(x.Inv().String())
		}
		fmt.Println(x.Neg().String())
		fmt.Println(x.Abs().String())
		fmt.Println(x.Cmp(y))
		fmt.Println(x.Sign())
		fmt.Println(x.IsInt())
		fmt.Println(x.Num().String())
		fmt.Println(x.Denom().String())
		fmt.Println(x.String())
		fmt.Println(x.RatString())
		f64(x.clone())
		f32(x.clone())
		fp, fpe := x.FloatPrec()
		fmt.Println(fp)
		fmt.Println(fpe)
		z := x.Add(y)
		f64(z.clone())
		f32(z.clone())
		fp2, fpe2 := z.FloatPrec()
		fmt.Println(fp2)
		fmt.Println(fpe2)
		fmt.Println(x.Add(x).String(), x.Sub(x).String(), x.Mul(x).String())
	}
	return Ok()
}
`)
	rng := rand.New(rand.NewSource(1))
	var args []string
	var want strings.Builder
	pair := func(xn, xd, yn, yd *big.Int) {
		args = append(args, xn.String(), xd.String(), yn.String(), yd.String())
		x := new(big.Rat).SetFrac(xn, xd)
		y := new(big.Rat).SetFrac(yn, yd)
		add := new(big.Rat).Add(x, y)
		if x.Num().IsInt64() && x.Denom().IsInt64() {
			fmt.Fprintln(&want, big.NewRat(x.Num().Int64(), x.Denom().Int64()))
		} else {
			fmt.Fprintln(&want, "big")
		}
		fmt.Fprintln(&want, add)
		fmt.Fprintln(&want, new(big.Rat).Sub(x, y))
		fmt.Fprintln(&want, new(big.Rat).Mul(x, y))
		if y.Sign() == 0 {
			fmt.Fprintln(&want, "div0")
		} else {
			fmt.Fprintln(&want, new(big.Rat).Quo(x, y))
		}
		if x.Sign() == 0 {
			fmt.Fprintln(&want, "div0")
		} else {
			fmt.Fprintln(&want, new(big.Rat).Inv(x))
		}
		fmt.Fprintln(&want, new(big.Rat).Neg(x))
		fmt.Fprintln(&want, new(big.Rat).Abs(x))
		fmt.Fprintf(&want, "%d\n%d\n%t\n%s\n%s\n%s\n%s\n",
			x.Cmp(y), x.Sign(), x.IsInt(), x.Num(), x.Denom(), x.String(), x.RatString())
		f64, ex64 := x.Float64()
		fmt.Fprintln(&want, strconv.FormatFloat(f64, 'g', -1, 64))
		fmt.Fprintln(&want, ex64)
		f32, ex32 := x.Float32()
		fmt.Fprintln(&want, strconv.FormatFloat(float64(f32), 'g', -1, 32))
		fmt.Fprintln(&want, ex32)
		fp, fpe := x.FloatPrec()
		fmt.Fprintln(&want, fp)
		fmt.Fprintln(&want, fpe)
		f64, ex64 = add.Float64()
		fmt.Fprintln(&want, strconv.FormatFloat(f64, 'g', -1, 64))
		fmt.Fprintln(&want, ex64)
		f32, ex32 = add.Float32()
		fmt.Fprintln(&want, strconv.FormatFloat(float64(f32), 'g', -1, 32))
		fmt.Fprintln(&want, ex32)
		fp, fpe = add.FloatPrec()
		fmt.Fprintln(&want, fp)
		fmt.Fprintln(&want, fpe)
		fmt.Fprintln(&want, new(big.Rat).Add(x, x), new(big.Rat).Sub(x, x), new(big.Rat).Mul(x, x))
	}
	at := func(s string) *big.Int { v, _ := new(big.Int).SetString(s, 10); return v }
	for _, c := range [][4]string{
		{"0", "1", "1", "1"},
		{"1", "1", "-1", "1"},
		{"1", "2", "-3", "4"},
		{"-3", "4", "3", "-4"},
		{"0", "5", "7", "1"},
		{"6", "10", "15", "25"},
	} {
		pair(at(c[0]), at(c[1]), at(c[2]), at(c[3]))
	}
	pow2 := func(k int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(2), big.NewInt(k), nil)
	}
	one := big.NewInt(1)
	for _, k := range []int64{63, 64, 65, 127, 128, 129, 255, 256, 257, 512} {
		p := pow2(k)
		pm1 := new(big.Int).Sub(p, one)
		pp1 := new(big.Int).Add(p, one)
		pair(pm1, pp1, pp1, pm1)
		pair(p, p, pp1, pm1)
		pair(big.NewInt(1), p, big.NewInt(1), pm1)
	}
	mk := func(bits int) *big.Int {
		b := make([]byte, (bits+7)/8)
		if _, err := rng.Read(b); err != nil {
			t.Fatal(err)
		}
		if excess := uint((bits+7)/8*8 - bits); excess > 0 {
			b[0] &= 0xff >> excess
		}
		v := new(big.Int).SetBytes(b)
		if rng.Intn(2) == 0 {
			v.Neg(v)
		}
		return v
	}
	bitLens := []int{1, 2, 63, 64, 65, 127, 128, 129, 255, 256, 257, 511, 512}
	for i := 0; i < 200; i++ {
		bits := bitLens[i%len(bitLens)]
		xn, xd, yn, yd := mk(bits), mk(bits), mk(bits), mk(bits)
		for xd.Sign() == 0 {
			xd = mk(bits)
		}
		for yd.Sign() == 0 {
			yd = mk(bits)
		}
		if i%4 == 0 {
			f := mk(64)
			for f.Sign() == 0 {
				f = mk(64)
			}
			xn.Mul(xn, f)
			xd.Mul(xd, f)
		}
		pair(xn, xd, yn, yd)
	}
	nonZero := func() *big.Int {
		v := edgeInt(rng, 4)
		for v.Sign() == 0 {
			v = edgeInt(rng, 4)
		}
		return v
	}
	for i := 0; i < 200; i++ {
		pair(edgeInt(rng, 6), nonZero(), edgeInt(rng, 4), nonZero())
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if string(out) != want.String() {
		got := strings.Split(string(out), "\n")
		exp := strings.Split(want.String(), "\n")
		for i := range exp {
			if i >= len(got) || got[i] != exp[i] {
				t.Fatalf("line %d: got %q, want %q (args near %v)", i, gotAt(got, i), exp[i], argsAtRat(args, i))
			}
		}
		t.Fatalf("output differs in length: got %d lines, want %d", len(got), len(exp))
	}
}

func argsAtRat(args []string, line int) []string {
	p := line / 28
	if 4*p+3 < len(args) {
		return args[4*p : 4*p+4]
	}
	return nil
}

func gotAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "<missing>"
}

func argsAt(args []string, line int) []string {
	// Each pair prints 19 lines; show the pair this line belongs to.
	p := line / 19
	if 2*p+1 < len(args) {
		return args[2*p : 2*p+2]
	}
	return nil
}

// Text takes off many digits with each division, so compare numbers with
// zeros and edge limbs at every chunk boundary, in every base, and Floats
// whose decimal form has thousands of digits.
func TestBigTextAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
)

func main() {
	for i := 1; i < len(os.Args); i++ {
		if os.Args[i][0] == '@' {
			f := big.ParseFloat(os.Args[i][1:], 0, 0, big.RoundingMode.ToNearestEven).unwrap()
			fmt.Println(f.String())
			fmt.Println(f.Text('f', 30))
			continue
		}
		x := big.ParseInt(os.Args[i], 16).unwrap()
		for base := 2; base <= 36; base++ {
			fmt.Println(x.Text(base))
		}
	}
}
`)
	var args []string
	var want strings.Builder
	number := func(x *big.Int) {
		args = append(args, x.Text(16))
		for base := 2; base <= 36; base++ {
			fmt.Fprintln(&want, x.Text(base))
		}
	}
	for _, base := range []int64{10, 3, 7, 36} {
		for _, k := range []int64{19, 38, 190, 1000} {
			p := new(big.Int).Exp(big.NewInt(base), big.NewInt(k), nil)
			number(new(big.Int).Sub(p, big.NewInt(1)))
			number(p)
			number(new(big.Int).Neg(new(big.Int).Add(p, big.NewInt(1))))
		}
	}
	rng := rand.New(rand.NewSource(5))
	for i := 0; i < 50; i++ {
		number(edgeInt(rng, 40))
	}
	for _, s := range []string{"1e100000", "-3e-20000", "0x1.fffffffffffffffp20000", "0x3p-20000", "12345678901234567890e1000"} {
		args = append(args, "@"+s)
		var f big.Float
		if _, ok := f.SetString(s); !ok {
			t.Fatalf("Go SetString %q", s)
		}
		fmt.Fprintf(&want, "%s\n%s\n", f.String(), f.Text('f', 30))
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(want.String(), "\n")
	for i := range exp {
		if i >= len(got) || got[i] != exp[i] {
			t.Fatalf("line %d: got %.100q, want %.100q", i, gotAt(got, i), exp[i])
		}
	}
}

// ProbablyPrime with no random rounds is exact below 2^64: compare it
// with a sieve, and with Go's on the composites that pass one of the two
// fixed tests, on squares and on random numbers.
func TestProbablyPrimeAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
	"rand"
	"strconv"
)

func main() {
	rng := rand.New(1)
	args := os.Args
	for n := 0; n < strconv.Atoi(args[1]).unwrap(); n++ {
		if big.ProbablyPrime(big.NewInt(n), rng, 0) {
			fmt.Println(n)
		}
	}
	for i := 2; i < len(args); i++ {
		n := big.ParseInt(args[i], 10).unwrap()
		fmt.Println(args[i], big.ProbablyPrime(n, rng, 0), big.ProbablyPrime(n, rng, 5))
	}
}
`)
	const limit = 2_000_000
	var want strings.Builder
	composite := make([]bool, limit)
	for n := 2; n < limit; n++ {
		if composite[n] {
			continue
		}
		fmt.Fprintln(&want, n)
		for m := n * n; m < limit; m += n {
			composite[m] = true
		}
	}
	args := []string{strconv.Itoa(limit)}
	add := func(n *big.Int) {
		args = append(args, n.String())
		fmt.Fprintln(&want, n, n.ProbablyPrime(0), n.ProbablyPrime(5))
	}
	for _, s := range []string{
		"-7", "0", "1", "2", "97", "101",
		// Strong pseudoprimes to base 2, two of them squares.
		"2047", "3277", "4033", "1194649", "12327121", "3215031751",
		"341550071728321", "3825123056546413051",
		// Lucas pseudoprimes, strong and extra strong.
		"989", "3239", "5459", "5777", "10877", "16109", "27971", "29681", "75077", "97439",
		// Above 2^64: pseudoprimes to many prime bases.
		"318665857834031151167461", "3317044064679887385961981",
		// Primes and composites near limb boundaries, and squares.
		"18446744073709551557", "18446744073709551615", "18446744030759878681",
		"2305843009213693951", "618970019642690137449562111",
		"170141183460469231731687303715884105727",
		"340282366920938463463374607431768211457",
	} {
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			t.Fatalf("bad number %q", s)
		}
		add(n)
	}
	rng := rand.New(rand.NewSource(9))
	for _, bits := range []uint{32, 64, 65, 128} {
		for i := 0; i < 200; i++ {
			n := new(big.Int).Rand(rng, new(big.Int).Lsh(big.NewInt(1), bits))
			add(n.SetBit(n, 0, 1))
		}
		p := new(big.Int).Rand(rng, new(big.Int).Lsh(big.NewInt(1), bits))
		for !p.ProbablyPrime(20) {
			p.Add(p, big.NewInt(1))
		}
		add(p)
		add(new(big.Int).Mul(p, p))
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(want.String(), "\n")
	for i := range exp {
		if i >= len(got) || got[i] != exp[i] {
			t.Fatalf("line %d: got %q, want %q", i, gotAt(got, i), exp[i])
		}
	}
	if len(got) != len(exp) {
		t.Fatalf("got %d lines, want %d", len(got), len(exp))
	}
}
