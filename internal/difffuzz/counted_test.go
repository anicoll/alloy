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
	x := func() string {
		if g.pct(12) { // the copy of the loop keeps this check
			return g.list() + "[" + g.list() + "[" + g.index(i) + "]" + g.of("&7", "&3", "%5", "") + "]"
		}
		return g.list() + "[" + g.index(i) + "]"
	}
	switch g.r.Intn(26) {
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
	case 17, 18: // small functions, which opt/inline.go copies into the loop
		return "acc = acc*3 + " + g.of("at("+strings.Replace(g.list(), "arr", "arr[:]", 1)+", ", "g.at(k, ", "g.at(m, ", "g.cell(", "g.cell(", "at(row(c, "+g.of("m", "k", "m+1")+"), ") + g.index(i) + ")"
	case 19:
		return "acc += slot(" + i + ", " + g.of("k", "m", "s") + ") + xs[slot(" + g.index(i) + ", " + g.of("k", "0", "-1") + ")]"
	case 20:
		return "swap(" + g.of("xs", "ys", "c[m]", "c[k]", "g.cells") + ", " + g.index(i) + ", " + g.of(i, "k", "m", "0") + ")"
	case 21:
		return "g.put(" + g.index(i) + ", " + g.of("acc", i, x()) + ")"
	case 22:
		return "acc += g.turn(" + g.index(i) + ")"
	case 23:
		return "acc ^= take(" + g.of("k", "m", "s", "acc", "h[0]", "g.w") + ", " + g.of(i, "s", "1") + ")"
	case 24:
		return "if Some(v) := maybe(" + g.of("xs", "ys", "c[m]") + ", " + g.index(i) + ") {\nacc += v\n}"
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
		bound := g.of("hi", "hi", "hi-k", "len(xs)", "len(ys)", "len(xs)-1", "len(xs)-k", "g.w", "h[0]", "h[k]", "c[m][k]", "h[k]-k", "len(c[m])", "len(xs)/2", "hi*s", "9")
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
	b.WriteString("hi, k, m, s := hi0, k0, m0, s0\nvar arr [" + g.of("8", "33") + "]int\narr[k0&7] = 3\nacc := 1\nfuel := 3000\n_, _, _, _, _ = hi, k, m, s, arr[0]\n")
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

func at(xs []int, i int) int { return xs[i] }

func row(c [][]int, i int) &[]int { return c[i] }

func slot(i int, k int) int { return i + k }

func maybe(xs []int, i int) Option[int] {
	if i < 0 || i >= len(xs) {
		return None
	}
	return Some(xs[i])
}

func swap(xs mut []int, i int, j int) {
	t := xs[i]
	xs[i] = xs[j]
	xs[j] = t
}

func take(n mut int, by int) int {
	old := n
	n += by & 1
	return old
}

func (g Grid) at(x int, y int) int { return g.cells[y*g.w+x] }

func (g Grid) cell(i int) int {
	if i < 0 {
		return -1
	}
	if i >= len(g.cells) {
		return -2
	}
	return g.cells[i]
}

func (g mut Grid) put(i int, v int) { g.cells[i] = v }

func (g mut Grid) turn(i int) int {
	g.w = g.w ^ 1
	g.cells[i]++
	return g.w + g.cells[i]
}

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
	var fs []string
	for i := range n {
		fs = append(fs, g.loop(fmt.Sprintf("f%d", i)))
	}
	return countedProgram(fs)
}

// countedProgram calls function number os.Args[1], named f and that number.
func countedProgram(fs []string) string {
	var b strings.Builder
	b.WriteString(countedShared)
	for _, f := range fs {
		b.WriteString(f)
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
	for i := range fs {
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
		edge := []int{math.MinInt64, math.MaxInt64, 1 << 62, -1 << 62, 1 << 31, -1 << 31, 1 << 40, 0, -1, 12, 1 << 32, 1 << 61}
		return edge[g.r.Intn(len(edge))] + []int{0, 0, 0, 1, -1, 2, -2}[g.r.Intn(7)]
	}
	out := []string{strconv.Itoa(fn)}
	n := small(14)
	hi := n - small(3)
	for _, v := range []int{n, small(14), wild(hi), wild(small(3)), wild(hi), wild(small(3)), wild(small(3)), wild(small(3))} {
		out = append(out, strconv.Itoa(v))
	}
	return out
}

func buildCounted(t *testing.T, src string) (plain, fast string) {
	plain, fast = filepath.Join(filepath.Dir(src), "plain"), filepath.Join(filepath.Dir(src), "fast")
	for _, b := range []string{plain, fast} {
		if err := buildAlloy(src, b, 3, b == plain, true, "baseline"); err != nil {
			t.Fatal(err)
		}
	}
	return plain, fast
}

// runCounted returns all there is to see of a run; false if it took too long.
func runCounted(bin string, args []string) (string, bool) {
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

// TestCountedLimits: each part of the range test is needed for one of these.
func TestCountedLimits(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	const low, high = math.MinInt64, math.MaxInt64
	loops := []struct{ head, body string }{
		{"i := lo; i+k <= hi; i++", "acc += xs[i]"},
		{"i := lo; i < hi; i++", "acc += xs[i*s]"},
		{"i := hi; i-k >= lo; i--", "acc += xs[i]"},
		{"i := lo; i < hi; i++", "acc += c[m][i]"},
		{"i := lo; i < hi; i++", "acc += c[m+1][i+k]"},
		{"i := lo; i < hi; i++", "xs[i+k] = xs[i-k]"},
		{"i := lo; i < len(xs); i++", "xs = append(xs[:0].clone(), 1)\nacc += xs[i]"},
		{"i := lo; i < g.w; i += 2", "acc += xs[i]\nif acc > 40 {\ng.w = 1000\n}"},
		{"i := lo; i < hi; i++", "acc += xs[k]\nif i == m {\nk += 100\n}"},
		{"i := lo; i < hi; i++", "if i%4 != 2 {\nacc += xs[i+k]\n}"}, // not in the first round
		{"i := lo; i < hi; i++", "if i%4 != 2 {\nacc += c[m][i]\n}"},
		{"i := lo; i < h[k]; i++", "acc += xs[i]"},
		{"i := lo; i < h[k]; i++", "acc += xs[i]\nif i == m {\nh[k] = s\n}"},
		{"i := lo; i+1 <= c[1][k+1]; i++", "xs[i] += 1\nif i == m {\nc[1][k+1] = s\n}"},
		// The copy keeps the check of an index that comes from a list.
		{"i := lo; i < hi; i++", "acc += xs[c[0][i]&7]"},
		{"i := lo; i <= hi; i++", "acc += xs[ys[i]&7]"},
		{"i := lo; i < hi; i += 4611686018427387904", "acc += xs[ys[i]&7]"},
		{"i := lo; i < hi; i++", "acc += g.cells[i] * xs[c[0][i]&7] + c[m][k]"},
	}
	calls := []struct{ f, n, w, lo, hi, k, m, s int }{
		{0, 7, 0, 0, high, high - 6, 0, 0}, // i+k wraps where i passes the last index
		{0, 7, 0, 0, 6, 0, 0, 0},
		{0, 7, 0, 0, 7, 0, 0, 0},
		{0, 7, 0, 0, low + 4, low, 0, 0},
		{1, 9, 0, 0, 5, 0, 0, low}, // 4*s is 0 again, s isn't
		{1, 9, 0, 0, 5, 0, 0, 1 << 62},
		{1, 9, 0, 0, 1<<33 + 1, 0, 0, 1 << 31}, // the last i*s is 0 again
		{1, 9, 0, 0, 1<<32 + 1, 0, 0, 1 << 32},
		{1, 9, 0, 0, 5, 0, 0, 2},
		{1, 9, 0, 0, 5, 0, 0, -1},
		{1, 0, 0, 0, 5, 0, 0, 0},
		{2, 9, 0, low, 8, low, 0, 0}, // i-k wraps where i passes 0
		{2, 9, 0, 0, 8, 0, 0, 0},
		{2, 9, 0, -1, 8, 0, 0, 0},
		{2, 9, 0, 0, 9, 0, 0, 0},
		{3, 6, 0, 0, 6, 0, 0, 0},
		{3, 6, 0, 0, 6, 0, -1, 0},
		{3, 6, 0, 0, 6, 0, 3, 0},
		{3, 6, 0, 0, 6, 0, high, 0},
		{3, 6, 0, 0, 6, 0, low, 0},
		{3, 6, 0, -2, 6, 0, 0, 0},
		{3, 6, 0, 6, 0, 0, 99, 0}, // no round: c[99] isn't looked at
		{4, 6, 0, 0, 4, 0, 1, 0},
		{4, 6, 0, 0, 4, 1, high, 0},
		{4, 6, 0, 0, 4, -1, 1, 0},
		{4, 6, 0, 1, 4, -1, 1, 0},
		{5, 9, 0, 2, 7, 2, 0, 0},
		{5, 9, 0, 2, 8, 2, 0, 0},
		{5, 9, 0, 1, 7, 2, 0, 0},
		{5, 9, 0, 2, 7, high, 0, 0},
		{5, 9, 0, 2, 7, low, 0, 0},
		{6, 9, 0, 0, 0, 0, 0, 0},
		{7, 9, 9, 0, 0, 0, 0, 0},
		{7, 9, 9, 1, 0, 0, 0, 0},
		{8, 9, 0, 0, 9, 2, 5, 0},
		{8, 9, 0, 0, 9, 2, 50, 0},
		{9, 9, 0, 2, 9, 0, 0, 0},
		{9, 9, 0, 2, 9, -4, 0, 0},
		{9, 9, 0, 2, 9, 1, 0, 0},
		{9, 9, 0, 2, 9, low, 0, 0},
		{10, 9, 0, 2, 9, 0, 0, 0},
		{10, 9, 0, 2, 9, 0, 1 << 40, 0},
		{10, 9, 0, 2, 9, 0, -1, 0},
		{10, 9, 0, 2, 3, 0, 1 << 40, 0},
		{11, 9, 8, 0, 0, 0, 0, 0},
		{11, 9, 10, 0, 0, 0, 0, 0},
		{11, 9, 8, 0, 0, 2, 0, 0},
		{11, 9, 8, 0, 0, low, 0, 0},
		{11, 9, high, 0, 0, 0, 0, 0},
		{12, 9, 8, 0, 0, 0, 5, 4},
		{12, 9, 8, 0, 0, 0, 5, 20},
		{12, 9, 8, 0, 0, 0, 99, 0},
		{13, 9, 0, 0, 0, 2, 3, 9},
		{13, 9, 0, 0, 0, 1, 3, 9},
		{13, 9, 0, 0, 0, 3, 3, 9},
		{14, 8, 0, 0, 7, 0, 0, 0},
		{14, 8, 0, 0, 8, 0, 0, 0},
		{14, 8, 0, 0, 9, 0, 0, 0},
		{14, 8, 0, 0, high, 0, 0, 0},
		{14, 8, 0, 0, high - 1, 0, 0, 0},
		{14, 8, 0, 0, low, 0, 0, 0},
		{14, 8, 0, 0, low + 1, 0, 0, 0},
		{14, 8, 0, low, low + 2, 0, 0, 0},
		{14, 8, 0, -1, 5, 0, 0, 0},
		{14, 8, 0, high - 1, high, 0, 0, 0},
		{14, 8, 0, low, low, 0, 0, 0},
		{15, 8, 0, 0, 7, 0, 0, 0},
		{15, 8, 0, 0, 8, 0, 0, 0},
		{15, 8, 0, 0, 9, 0, 0, 0},
		{15, 8, 0, 0, high, 0, 0, 0},
		{15, 8, 0, 0, high - 1, 0, 0, 0},
		{15, 8, 0, 0, low, 0, 0, 0},
		{15, 8, 0, 0, low + 1, 0, 0, 0},
		{15, 8, 0, low, low + 2, 0, 0, 0},
		{15, 8, 0, -1, 5, 0, 0, 0},
		{15, 8, 0, high - 1, high, 0, 0, 0},
		{15, 8, 0, low, low, 0, 0, 0},
		{16, 8, 0, 0, 7, 0, 0, 0},
		{16, 8, 0, 0, 8, 0, 0, 0},
		{16, 8, 0, 0, 9, 0, 0, 0},
		{16, 8, 0, 0, high, 0, 0, 0},
		{16, 8, 0, 0, high - 1, 0, 0, 0},
		{16, 8, 0, 0, low, 0, 0, 0},
		{16, 8, 0, 0, low + 1, 0, 0, 0},
		{16, 8, 0, low, low + 2, 0, 0, 0},
		{16, 8, 0, -1, 5, 0, 0, 0},
		{16, 8, 0, high - 1, high, 0, 0, 0},
		{16, 8, 0, low, low, 0, 0, 0},
		{17, 8, 0, 0, 8, 0, 0, 0},
		{17, 8, 0, 0, 9, 9, 0, 0},
		{17, 5, 0, 0, 5, 9, 0, 0},
		{17, 5, 0, 0, 5, 0, 9, 0},
		{17, 8, 0, 0, 8, 7, 2, 0},
		{17, 8, 0, -1, 8, 0, 9, 0},
		{17, 8, 0, 3, 3, 0, 9, 0},
	}
	var fs []string
	for i, l := range loops {
		fs = append(fs, fmt.Sprintf("func f%d(xs mut []int, ys mut []int, c mut [][]int, g mut Grid, h mut []int, lo int, hi int, k0 int, m int, s int) int {\nk, acc := k0, 1\n_ = k\nfor %s {\n%s\n}\nreturn acc\n}\n", i, l.head, l.body))
	}
	src := filepath.Join(t.TempDir(), "main.alloy")
	if err := os.WriteFile(src, []byte(countedProgram(fs)), 0o644); err != nil {
		t.Fatal(err)
	}
	plain, fast := buildCounted(t, src)
	for _, c := range calls {
		var args []string
		for _, v := range []int{c.f, c.n, c.n, c.w, c.lo, c.hi, c.k, c.m, c.s} {
			args = append(args, strconv.Itoa(v))
		}
		want, ok := runCounted(plain, args)
		got, _ := runCounted(fast, args)
		if !ok || want != got {
			t.Errorf("%+v:\nwithout the optimiser: %s\nwith it: %s", c, want, got)
		}
	}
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
	for n := range count {
		g := countedGen{rand.New(rand.NewSource(seed + int64(n)))}
		dir := t.TempDir()
		src := filepath.Join(dir, "main.alloy")
		text := pretty(g.program(funcs))
		if err := os.WriteFile(src, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		plain, fast := buildCounted(t, src)
		panics, bad := 0, 0
		for i := range funcs * calls {
			args := g.args(i % funcs)
			want, ok1 := runCounted(plain, args)
			got, ok2 := runCounted(fast, args)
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
			t.Logf("the program:\n%s", text)
		}
	}
}
