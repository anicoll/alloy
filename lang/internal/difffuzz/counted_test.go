package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Counted loops with bounds, offsets and factors from the command line, many at
// the limits of int, over lists that may be empty, too short or change in the
// loop. opt/version.go gives such loops a copy without bounds checks; the
// program must do the same as without Alloy's optimiser.

type countedGen struct{ r *rand.Rand }

func (g countedGen) of(xs ...string) string { return xs[g.r.Intn(len(xs))] }
func (g countedGen) pct(n int) bool         { return g.r.Intn(100) < n }

func (g countedGen) index(i string) string {
	return g.of(i, i, i, i+"+1", i+"-1", i+"+k", i+"-k", i+"+k-m", "k+"+i+"+m", i+"*s", "s*"+i+"+k", i+"*s-k", "m*s+"+i,
		i+"*3", i+"*g.w+k", "k", "k+m", "k-"+i, i+"&7", i+"%5", "2*k+"+i, i+"+9223372036854775807", i+"*-1", i+"*4611686018427387904", "("+i+"+k)*2")
}

func (g countedGen) list() string {
	return g.of("xs", "xs", "ys", "ys", "g.cells", "c[m]", "c[k]", "c[m+1]", "c[m-1]", "arr")
}

func (g countedGen) stmt(i string) string {
	x := func() string { return g.list() + "[" + g.index(i) + "]" }
	switch g.r.Intn(18) {
	case 0, 1, 2, 3:
		return "acc = acc*3 + " + x()
	case 4, 5, 6:
		return x() + " = acc ^ " + i
	case 7:
		return x() + " += " + x()
	case 8:
		return "if " + g.of(i+" > 0", i+"+1 < len(xs)", "acc%3 == 0", i+" == m", "k > 2") + " {\nacc += " + x() + "\n}"
	case 9:
		return "if " + g.of("acc%7 == 3", i+" == m", x()+" == 5") + " {\nbreak\n}"
	case 10:
		return "if acc%3 == 1 {\ncontinue\n}"
	case 11:
		return "if " + i + " == m {\n" + g.of("xs = append(xs, 7)", "_ = ys.pop()", "xs = make([]int, 2)", "c[0] = make([]int, 3)", "g.cells = []int{1}", "clip(xs)", "c = [][]int{}") + "\n}"
	case 12:
		return g.of("k++", "g.w++", "m--", "hi--", "s++", "h[0]--")
	case 13:
		return "if k < 9 {\nj := " + g.index(i) + "\nacc += " + g.of("xs", "ys", "c[m]") + "[j]*2 + j\n}"
	case 14:
		return "acc += len(xs[" + g.of("k", i, "0") + ":" + g.of("m", i, i+"+k", "hi") + "])"
	case 15:
		return "acc += twice(" + x() + ")"
	case 16:
		return "for j := 0; j < " + g.of("m", "hi", "len(ys)", i) + "; j++ {\nacc += " + g.list() + "[" + g.index("j") + "] ^ j\n}"
	}
	return "acc += " + i
}

func (g countedGen) loop(name string) string {
	step := g.of("1", "1", "1", "2", "3", "7", "2147483647", "4611686018427387904")
	k := g.of("", "", "+k", "-k", "+1", "-1", "+k-m")
	var head string
	if g.pct(70) {
		bound := g.of("hi", "hi", "hi-k", "len(xs)", "len(ys)", "len(xs)-1", "len(xs)-k", "g.w", "h[0]", "h[k]", "len(c[m])", "len(xs)/2", "hi*s", "9")
		cond := "i" + k + g.of(" < ", " < ", " <= ") + bound
		if g.pct(10) {
			cond = bound + " > i" + k
		}
		head = "i := " + g.of("lo", "0", "1", "k", "lo+1") + "; " + cond + "; i += " + step
	} else {
		head = "i := " + g.of("hi", "len(xs)-1", "len(ys)", "hi-1", "k") + "; i" + k + g.of(" >= ", " > ") + g.of("0", "lo", "lo", "-1", "k") + "; i -= " + step
	}
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(xs mut []int, ys mut []int, c mut [][]int, g mut Grid, h mut []int, lo int, hi0 int, k0 int, m0 int, s0 int) int {\n", name)
	b.WriteString("hi, k, m, s := hi0, k0, m0, s0\narr := [8]int{1, 2, 3, 4, 5, 6, 7, 8}\nacc := 1\nfuel := 3000\n_, _, _, _, _ = hi, k, m, s, arr[0]\n")
	fmt.Fprintf(&b, "for %s {\n", head)
	fuel := "fuel--\nif fuel < 0 {\nbreak\n}\n"
	last := g.pct(50)
	if !last {
		b.WriteString(fuel)
	}
	for n := 1 + g.r.Intn(4); n > 0; n-- {
		b.WriteString(g.stmt("i") + "\n")
	}
	if last {
		b.WriteString(fuel)
	}
	b.WriteString("}\nreturn acc*31 + hi + k + m + s\n}\n\n")
	return b.String()
}

const countedShared = `package main

import (
	"fmt"
	"os"
	"strconv"
)

type Grid struct {
	cells []int
	w     int
}

func clip(xs mut []int) {
	if len(xs) > 2 {
		_ = xs.pop()
	}
}

func twice(x int) int { return 2 * x }

func table(n int, a int) []int {
	t := make([]int, n)
	for i := range t {
		t[i] = i*a + 1
	}
	return t
}

func num(i int) int { return strconv.Atoi(os.Args[i]).unwrap() }

`

func (g countedGen) program(n int) string {
	var b strings.Builder
	b.WriteString(countedShared)
	for i := range n {
		b.WriteString(g.loop(fmt.Sprintf("f%d", i)))
	}
	b.WriteString(`func main() {
	n := num(2)
	xs, ys := table(n, 5), table(num(3), 11)
	c := [][]int{table(n, 3), table(4, 2), table(n+1, 7)}
	g := Grid{cells: table(num(3)*2, 13), w: num(4)}
	h := []int{num(4), 3}
	lo, hi, k, m, s := num(5), num(6), num(7), num(8), num(9)
	r := 0
	switch num(1) {
`)
	for i := range n {
		fmt.Fprintf(&b, "\tcase %d:\n\t\tr = f%d(xs, ys, c, g, h, lo, hi, k, m, s)\n", i, i)
	}
	b.WriteString("\t}\n\tfmt.Println(r, xs, ys, c, g.cells, g.w, h)\n}\n")
	return b.String()
}

func (g countedGen) args(fn int) []string {
	small := func(n int) int { return g.r.Intn(n) }
	wild := func(calm int) int {
		if g.pct(70) {
			return calm
		}
		edge := []int{math.MinInt64, math.MaxInt64, 1 << 62, -1 << 62, 1 << 31, -1 << 31, 1 << 63 / 3, 0, -1, 12, 1 << 32, 1 << 61}
		return edge[g.r.Intn(len(edge))] + g.r.Intn(5) - 2
	}
	out := []string{strconv.Itoa(fn)}
	n := small(14)
	hi := n - small(3)
	for _, v := range []int{n, small(14), wild(hi), wild(small(3)), wild(hi), wild(small(3)), wild(small(3)), wild(small(3))} {
		out = append(out, strconv.Itoa(v))
	}
	return out
}

// TestCountedLoops: DIFFFUZZ_LOOPS sets the number of programs, DIFFFUZZ_SEED
// the first seed.
func TestCountedLoops(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	count, seed := 1, int64(1)
	if v, err := strconv.Atoi(os.Getenv("DIFFFUZZ_LOOPS")); err == nil {
		count = v
	}
	if v, err := strconv.Atoi(os.Getenv("DIFFFUZZ_SEED")); err == nil {
		seed = int64(v)
	}
	const funcs, calls = 40, 30
	run := func(bin string, args []string) (string, bool) {
		cmd := exec.Command(bin, args...)
		var out, errOut limited
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Start(); err != nil {
			return err.Error(), true
		}
		slow := time.AfterFunc(200*time.Millisecond, func() { cmd.Process.Kill() })
		cmd.Wait()
		return fmt.Sprint(cmd.ProcessState, "\n", errOut.b.String(), out.b.String()), slow.Stop()
	}
	for n := range count {
		g := countedGen{rand.New(rand.NewSource(seed + int64(n)))}
		dir := t.TempDir()
		src := filepath.Join(dir, "main.alloy")
		if err := os.WriteFile(src, []byte(pretty(g.program(funcs))), 0o644); err != nil {
			t.Fatal(err)
		}
		plain, fast := filepath.Join(dir, "plain"), filepath.Join(dir, "fast")
		for _, b := range []string{plain, fast} {
			if err := buildAlloy(src, b, 3, b == plain, true, "baseline"); err != nil {
				t.Fatalf("seed %d: %v", seed+int64(n), err)
			}
		}
		panics, bad := 0, 0
		for i := range funcs * calls {
			args := g.args(i % funcs)
			want, ok1 := run(plain, args)
			got, ok2 := run(fast, args)
			if strings.Contains(want, "panic: ") {
				panics++
			}
			if ok1 && ok2 && want != got && bad < 5 {
				bad++
				t.Errorf("seed %d, args %v:\nwithout the optimiser: %s\nwith it: %s", seed+int64(n), args, want, got)
			}
		}
		t.Logf("seed %d: %d calls, %d panics", seed+int64(n), funcs*calls, panics)
		if bad > 0 {
			t.Logf("the program:\n%s", pretty(g.reprint(seed+int64(n), funcs)))
		}
	}
}

func (countedGen) reprint(seed int64, funcs int) string {
	return countedGen{rand.New(rand.NewSource(seed))}.program(funcs)
}
