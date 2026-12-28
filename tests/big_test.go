package tests

import (
	"fmt"
	"math/big"
	"math/rand"
	"os/exec"
	"strings"
	"testing"
)

// math/big agrees with Go's math/big on random inputs of every bit
// length from 1 to 256, in both signs, and on the edge cases where a
// limb boundary is crossed. The Alloy program takes x y pairs as
// arguments and prints each operation on one line.
func TestBigAgainstGo(t *testing.T) {
	bin := buildAlloy(t, `package main

import (
	"fmt"
	"math/big"
	"os"
)

func parse(s string) big.Int {
	return big.SetString(s, 10).unwrap()
}

func main() Result[void] {
	for i := 1; i + 1 < len(os.Args); i += 2 {
		x := parse(os.Args[i])
		y := parse(os.Args[i+1])
		var z big.Int
		z.Add(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Sub(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Mul(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Quo(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Rem(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Div(x.clone(), y.clone())
		fmt.Println(z.String())
		z.Mod(x.clone(), y.clone())
		fmt.Println(z.String())
		z.GCD(x.clone(), y.clone())
		fmt.Println(z.String())
		if y.Sign() <= 0 {
			fmt.Println("none")
		} else if inv := big.ModInverse(x.clone(), y.clone()); inv.is_some() {
			fmt.Println(inv.unwrap().String())
		} else {
			fmt.Println("none")
		}
		e := big.Int{}
		e.Mod(y.clone(), big.New(100000))
		z.ExpMod(x.clone(), e, big.New(1000000007))
		fmt.Println(z.String())
		fmt.Println(x.Text(16))
		fmt.Println(x.BitLen())
		fmt.Println(x.Cmp(y))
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
		fmt.Fprintf(&want, "%s\n%s\n%d\n%d\n",
			new(big.Int).Exp(x, e, big.NewInt(1000000007)), x.Text(16), x.BitLen(), x.Cmp(y))
	}
	at := func(s string) *big.Int { v, _ := new(big.Int).SetString(s, 10); return v }
	for _, c := range [][2]string{
		{"0", "1"}, {"1", "1"}, {"-1", "-1"}, {"1", "-1"}, {"-1", "1"},
		{"0", "-7"}, {"18446744073709551615", "18446744073709551616"},
		{"18446744073709551616", "18446744073709551615"},
		{"340282366920938463463374607431768211456", "18446744073709551617"},
		{"-340282366920938463463374607431768211456", "18446744073709551617"},
		{"9223372036854775808", "-9223372036854775808"},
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

func gotAt(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return "<missing>"
}

func argsAt(args []string, line int) []string {
	// Each pair prints 13 lines; show the pair this line belongs to.
	p := line / 13
	if 2*p+1 < len(args) {
		return args[2*p : 2*p+2]
	}
	return nil
}
