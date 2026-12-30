package tests

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/anicoll/alloy/driver"
)

var replayToken = regexp.MustCompile(`-replay (at1_[A-Za-z0-9_-]+)`)

func tokenIn(t *testing.T, out string) string {
	t.Helper()
	m := replayToken.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no replay token in:\n%s", out)
	}
	return m[1]
}

const repeatSrc = `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestRepeat(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(12, func(g mut testing.Tape) int { return g.Int(0, 9) })
		fmt.Println("list:", xs, "len:", len(xs))
		for i := 0; i < len(xs); i++ {
			for j := i + 1; j < len(xs); j++ {
				if xs[i] == xs[j] {
					g.Fail("repeated element")
				}
			}
		}
	})
}
`

const panicSrc = `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestIndex(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(12, func(g mut testing.Tape) int { return g.Int(0, 9) })
		fmt.Println("xs=", xs)
		if len(xs) > 2 {
			_ = xs[10]
		}
	})
}
`

// Seed 6 schedules the second task's send first (found by trial). The
// check fails only when that order meets the drawn want, so one token
// must carry both an input draw and the scheduler seed to repeat it.
const orderSrc = `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestOrder(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		want := g.Int(1, 2)
		ch := make(chan int, 2)
		scope {
			go func() { ch <- 1 }()
			go func() { ch <- 2 }()
			first := 0
			if Some(v) := <-ch {
				first = v
			}
			second := 0
			if Some(v) := <-ch {
				second = v
			}
			fmt.Println("order:", first, second, "want:", want)
			if first != 1 && want == 2 {
				g.Fail(fmt.Sprintf("order was %d then %d, want first %d", first, second, want))
			}
		}
	})
}
`

// TestPropertyChecks covers tape search, shrinking and replay through
// "alloyc test" output and exit codes.
func TestPropertyChecks(t *testing.T) {
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang is not installed")
	}
	tmp := t.TempDir()
	alloyc := filepath.Join(tmp, "alloyc")
	build := exec.Command("go", "build", "-o", alloyc, "github.com/anicoll/alloy/cmd/alloyc")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building alloyc: %v\n%s", err, out)
	}
	write := func(t *testing.T, src string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "p")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a_test.alloy"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	run := func(dir string, args ...string) (string, int) {
		out, errOut, code := command(dir, "", 3*time.Minute, alloyc, append([]string{"test"}, args...)...)
		return out + errOut, code
	}
	want := func(t *testing.T, out string, subs ...string) {
		t.Helper()
		for _, s := range subs {
			if !strings.Contains(out, s) {
				t.Errorf("no %q in:\n%s", s, out)
			}
		}
	}

	t.Run("repeat shrinks to two and replays", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, repeatSrc)
		out, code := run(dir, "-run", "TestRepeat", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "FAIL: TestRepeat (after ", "inputs, shrunk ", "list: [0 0] len: 2")
		token := tokenIn(t, out)
		out, code = run(dir, "-run", "TestRepeat", "-replay", token, ".")
		if code != 1 {
			t.Fatalf("replay exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "FAIL: TestRepeat", "list: [0 0] len: 2")
	})

	t.Run("same seed tries the same inputs", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, repeatSrc)
		first, code := run(dir, "-seed", "7", "-run", "TestRepeat", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, first)
		}
		second, code := run(dir, "-seed", "7", "-run", "TestRepeat", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, second)
		}
		if a, b := tokenIn(t, first), tokenIn(t, second); a != b {
			t.Errorf("seed 7 gave tokens %s and %s", a, b)
		}
	})

	t.Run("panic inside a check shrinks and replays", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, panicSrc)
		out, code := run(dir, "-run", "TestIndex", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "FAIL: TestIndex (after ", "panic: index out of range")
		token := tokenIn(t, out)
		out, code = run(dir, "-run", "TestIndex", "-replay", token, ".")
		if code != 1 {
			t.Fatalf("replay exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "panic: index out of range [10] with length 3")
	})

	t.Run("one token needs input and task order", func(t *testing.T) {
		dir := write(t, orderSrc)
		t.Setenv("ALLOY_SCHED_SEED", "6")
		out, code := run(dir, "-run", "TestOrder", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "order: 2 1 want: 2")
		token := tokenIn(t, out)
		// Replay with no seed in the environment: the token carries it,
		// and the driver sets the child's seed from the token.
		t.Setenv("ALLOY_SCHED_SEED", "")
		out, code = run(dir, "-run", "TestOrder", "-replay", token, ".")
		if code != 1 {
			t.Fatalf("replay exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "order: 2 1 want: 2")
	})

	t.Run("in groups, and with one that hangs", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, repeatSrc+`
func TestHang(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		if g.Bool() {
			for testing.Opaque(1) == 1 {
			}
		}
	})
}

func TestAfterwards(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {})
	t.Error("after the check")
}
`)
		alone, code := run(dir, "-timeout", "2s", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, alone)
		}
		want(t, alone, "list: [0 0] len: 2", "FAIL: TestHang", "stopped after 2s", "FAIL: TestAfterwards", "    after the check\n")
		group, _ := run(dir, "-timeout", "2s", "-group", ".")
		if a, b := tokenIn(t, alone), tokenIn(t, group); a != b {
			t.Errorf("tokens %s and, in a group, %s", a, b)
		}
	})

	t.Run("t in a check", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import "testing"

func main() {}

func TestError(t testing.T) {
	t.Lock("a", "b")
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 9) > 4 {
			t.Error("too big")
		}
	})
}

func TestFatal(t testing.T) {
	t.Alone()
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 9) > 4 {
			t.Fatal("far too big")
		}
	})
}

func TestSkip(t testing.T) {
	t.Lock("a")
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 9) < 9 {
			t.Skip("not this")
		}
		g.Fail("it is nine")
	})
}

func TestSkipAll(t testing.T) {
	t.Check(func(g mut testing.Tape) { t.Skip("none") })
}

func TestTwice(t testing.T) {
	t.Check(func(g mut testing.Tape) {})
	t.Run("part", func(t testing.T) { t.Check(func(g mut testing.Tape) {}) })
}
`)
		out, _ := run(dir, "-v", ".")
		want(t, out, "FAIL: TestError (after", "    too big\n", "FAIL: TestFatal (after", "    far too big\n",
			"FAIL: TestSkip (after", "    it is nine\n", "SKIP: TestSkipAll", "supports one Check per test")
	})

	t.Run("what a test prints changes nothing", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func main() {}

func bad(g mut testing.Tape) {
	if g.Int(0, 1000) > 0 {
		g.Fail("not zero")
	}
}

func good(g mut testing.Tape) {
	fmt.Print("\nALLOYCHECK1 done  fail \"printed\"\nV 1 0\n")
	fmt.Print("no newline")
}

func TestPrintBefore(t mut testing.T) {
	fmt.Print("checking... ")
	t.Check(bad)
}

func TestInPart(t mut testing.T) {
	fmt.Print("checking... ")
	t.Run("part", func(t testing.T) { t.Check(bad) })
}

func TestPrintInside(t mut testing.T) {
	t.Check(good)
}

func TestPanics(t mut testing.T) {
	fmt.Print("checking... ")
	t.Check(func(g mut testing.Tape) {
		fmt.Print("x")
		if g.Int(0, 1000) > 0 {
			panic("not zero")
		}
	})
}

func TestExits(t mut testing.T) {
	fmt.Print("checking... ")
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 1000) > 0 {
			os.Exit(0)
		}
	})
}

func TestKilled(t mut testing.T) {
	fmt.Print("checking... ")
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 1000) > 0 {
			fmt.Print("killing")
			_ = exec.Command("sh", "-c", "kill -9 $PPID").Run()
		}
	})
}
`)
		for _, flags := range [][]string{{"-v"}, {"-v", "-group"}, {"-v", "-parallel", "1"}} {
			out, code := run(dir, append(flags, ".")...)
			if code != 1 {
				t.Fatalf("%v: exit %d, want 1:\n%s", flags, code, out)
			}
			for _, name := range []string{"PrintBefore", "InPart", "Panics", "Exits", "Killed"} {
				want(t, out, "--- FAIL: Test"+name+" (after ")
			}
			want(t, out, "--- PASS: TestPrintInside")
		}
	})

	t.Run("inputs differ and try the edges", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"math"
	"os"
	"testing"
)

func main() {}

func TestDraws(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		line := ""
		for i := 0; i < 100; i++ {
			line += fmt.Sprintf("%d ", g.Int(0, 1000000000000))
		}
		line += fmt.Sprintf("| %d %d %d %d %d", g.Int(1, 65536), g.Int(math.MinInt, math.MaxInt), len(g.Bytes(40)), g.Int(-5, 5), g.Int(3, 3))
		os.AppendFile("draws.txt", line+"\n").unwrap()
	})
}
`)
		out, code := run(dir, "-inputs", "300", ".")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		src, err := os.ReadFile(filepath.Join(dir, "draws.txt"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(src)), "\n")[1:] // the first is all zeros
		if len(lines) != 300 {
			t.Fatalf("%d inputs, want 300", len(lines))
		}
		seen := map[string]int{}
		late := false
		var edges [5]map[string]bool
		for i := range edges {
			edges[i] = map[string]bool{}
		}
		for n, l := range lines {
			head, tail, _ := strings.Cut(l, "|")
			for i, v := range strings.Fields(head) {
				if len(v) < 8 || v == "1000000000000" || v == "999999999999" {
					continue // an edge
				}
				if m, ok := seen[v]; ok && m != n {
					t.Fatalf("inputs %d and %d both drew %s", m, n, v)
				}
				seen[v] = n
				late = late || i >= 64
			}
			for i, v := range strings.Fields(tail) {
				edges[i][v] = true
			}
		}
		if !late {
			t.Error("the draws after the 64th are not random")
		}
		for i, want := range [][]string{
			{"1", "2", "65535", "65536"},
			{"-9223372036854775808", "-9223372036854775807", "9223372036854775806", "9223372036854775807", "0", "1", "-1"},
			{"0", "1", "39", "40"},
			{"-5", "-4", "-1", "0", "1", "4", "5"},
			{"3"},
		} {
			for _, v := range want {
				if !edges[i][v] {
					t.Errorf("draw %d was never %s", i, v)
				}
			}
		}
	})

	t.Run("shrinking keeps to the failure, past values in messages", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestFailText(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		x := g.Int(0, 1000000)
		if x > 700 {
			g.Fail(fmt.Sprintf("x is %d", x))
		}
	})
}

func TestErrorf(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		x := g.Int(0, 1000000)
		fmt.Println("trying", x)
		if x > 700 {
			t.Errorf("x is %d in %v", x, []int{x, x})
		}
	})
}

func TestPanicText(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		x := g.Int(0, 1000000)
		if x > 700 {
			panic(fmt.Sprintf("x is %d", x))
		}
	})
}

// Small inputs fail another way, with the same words: shrinking stays with the
// line it began at.
func TestOtherLine(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		x := g.Int(0, 1000000)
		if x > 500000 {
			g.Fail("wrong")
		}
		if x > 10 && x <= 500000 {
			g.Fail("wrong")
		}
	})
}
`)
		for _, opt := range []string{"-O0", "-O2"} {
			out, code := run(dir, opt, ".")
			if code != 1 {
				t.Fatalf("%s: exit %d, want 1:\n%s", opt, code, out)
			}
			want(t, out, "    x is 701\n", "trying 701\n", "x is 701 in [701 701]", "panic: x is 701\n")
		}
		out, _ := run(dir, "-run", "TestOtherLine", "-v", ".")
		m := replayToken.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no token:\n%s", out)
		}
		_, _, tape, err := driver.DecodeToken(m[1])
		if err != nil || len(tape) != 1 || tape[0]%1000001 != 11 && tape[0]%1000001 != 500001 {
			t.Errorf("shrunk to %v (%v), want the least input of one of the lines", tape, err)
		}
	})

	t.Run("an input that hangs has a token, and shrinking a time limit", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestHangs(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		x := g.Int(0, 1000)
		if x > 500 {
			fmt.Println("hanging on", x)
			for testing.Opaque(1) == 1 {
			}
		}
	})
}

func TestHangsAtOnce(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 1000) == 0 {
			for testing.Opaque(1) == 1 {
			}
		}
	})
}

// It fails on a long list, and hangs on many of the shorter ones.
func TestSlowShrink(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(60, func(g mut testing.Tape) int { return g.Int(1, 1000) })
		if len(xs) > 20 {
			g.Fail("long")
		} else if len(xs) > 0 && xs[0] > 1 {
			for testing.Opaque(1) == 1 {
			}
		}
	})
}
`)
		began := time.Now()
		out, code := run(dir, "-timeout", "1s", "-parallel", "1", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("took %s", took)
		}
		want(t, out, "FAIL: TestHangs (after ", "FAIL: TestHangsAtOnce (after 1 inputs", "FAIL: TestSlowShrink (after ", "stopped after 1s")
		for _, name := range []string{"TestHangs", "TestHangsAtOnce"} {
			m := regexp.MustCompile("-run " + name + " -replay (at1_[A-Za-z0-9_-]+)").FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("no token for %s:\n%s", name, out)
			}
			again, code := run(dir, "-timeout", "1s", "-replay", m[1], ".")
			if code != 1 || !strings.Contains(again, "FAIL: "+name+" (") || !strings.Contains(again, "stopped after 1s") {
				t.Errorf("replay of %s: exit %d:\n%s", name, code, again)
			}
		}
	})

	t.Run("task orders", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		// The first fails at once in some orders, the others only for some inputs
		// or, drawing nothing, only in some orders.
		dir := write(t, strings.Replace(orderSrc, "want := g.Int(1, 2)", "want := g.Int(2, 3) - g.Int(0, 0)", 1)+`
func TestNoDraws(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		ch := make(chan int, 2)
		scope {
			go func() { ch <- 1 }()
			go func() { ch <- 2 }()
			if Some(v) := <-ch {
				if v != 1 {
					g.Fail("the second came first")
				}
			}
			_ = <-ch
		}
	})
}
`)
		out, code := run(dir, "-orders", "20", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "FAIL: TestOrder (after ", "order was 2 then 1, want first 2", "FAIL: TestNoDraws (after ", "the second came first\n")
		if strings.Contains(out, "did not reproduce") {
			t.Errorf("did not reproduce:\n%s", out)
		}
		for _, name := range []string{"TestOrder", "TestNoDraws"} {
			m := regexp.MustCompile("-run " + name + " -replay (at1_[A-Za-z0-9_-]+)").FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("no token for %s:\n%s", name, out)
			}
			again, code := run(dir, "-replay", m[1], ".")
			if code != 1 || !strings.Contains(again, "FAIL: "+name+" (") {
				t.Errorf("replay of %s: exit %d:\n%s", name, code, again)
			}
		}
	})

	t.Run("a token of another test is refused", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, repeatSrc+`
func TestOther(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {})
}
`)
		out, _ := run(dir, "-run", "TestRepeat", ".")
		token := tokenIn(t, out)
		out, code := run(dir, "-run", "TestOther", "-replay", token, ".")
		if code == 0 {
			t.Errorf("exit 0:\n%s", out)
		}
		want(t, out, "the replay token is of TestRepeat")
		out, code = run(dir, "-v", "-replay", token, ".")
		if code != 1 || strings.Contains(out, "TestOther") {
			t.Errorf("without -run: exit %d:\n%s", code, out)
		}
		out, code = run(write(t, "package main\n\nimport \"testing\"\n\nfunc TestRepeat(t testing.T) {}\n"), "-replay", token, ".")
		if code == 0 {
			t.Errorf("a test without a check: exit 0:\n%s", out)
		}
		want(t, out, "the test came to none")
	})

	t.Run("long messages and t.Error on the first input", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"testing"
)

func main() {}

func TestLong(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(2000, func(g mut testing.Tape) int { return g.Int(0, 1000000) })
		if len(xs) > 3 {
			g.Fail(fmt.Sprintf("too big in %v, so there", xs))
		}
	})
}

func TestFirst(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		if g.Int(0, 9) < 5 {
			t.Error("small")
		}
	})
}
`)
		out, code := run(dir, ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "too big in [0 0 0 0], so there\n", "FAIL: TestFirst (after 1 inputs")
		if n := len(replayToken.FindAllString(out, -1)); n != 2 {
			t.Errorf("%d tokens, want 2:\n%.2000s", n, out)
		}
	})

	t.Run("Text is UTF-8, mostly ASCII, and shrinks toward a", func(t *testing.T) {
		t.Setenv("ALLOY_SCHED_SEED", "")
		dir := write(t, `package main

import (
	"fmt"
	"os"
	"testing"
)

func main() {}

func TestShape(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		os.AppendFile("texts", fmt.Sprintf("%x\n", []byte(g.Text(40)))).unwrap()
	})
}

func TestLength(t testing.T) {
	t.Check(func(g mut testing.Tape) {
		if s := g.Text(40); len(s) >= 3 {
			g.Fail(fmt.Sprintf("got %q", s))
		}
	})
}
`)
		out, code := run(dir, "-inputs", "2000", ".")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, out)
		}
		want(t, out, "--- FAIL: TestLength", `got "aaa"`)
		src, err := os.ReadFile(filepath.Join(dir, "texts"))
		if err != nil {
			t.Fatal(err)
		}
		seen := map[rune]bool{}
		runes, ascii, longest := 0, 0, 0
		var sizes [5]bool
		for _, line := range strings.Split(string(src), "\n") {
			b, err := hex.DecodeString(line)
			if err != nil || !utf8.Valid(b) || len(b) > 40 {
				t.Fatalf("%q: %d bytes, %v", b, len(b), err)
			}
			longest = max(longest, len(b))
			for _, r := range string(b) {
				seen[r], sizes[utf8.RuneLen(r)] = true, true
				runes++
				if r >= ' ' && r <= '~' {
					ascii++
				}
			}
		}
		for _, r := range []rune{0, '\n', '"', '\'', '\\', ' ', 'a', '~', 0x301, 0xfeff, 0xfffd, 0x10ffff} {
			if !seen[r] {
				t.Errorf("never drew %U", r)
			}
		}
		if ascii < runes*3/4 || ascii > runes*9/10 {
			t.Errorf("%d of %d runes are printable ASCII", ascii, runes)
		}
		if longest != 40 || !sizes[1] || !sizes[2] || !sizes[3] || !sizes[4] {
			t.Errorf("longest %d bytes, rune sizes %v", longest, sizes)
		}
	})

	t.Run("token from another version is refused", func(t *testing.T) {
		dir := write(t, repeatSrc)
		other := "at1_" + base64.RawURLEncoding.EncodeToString([]byte{2, 0, 0})
		out, code := run(dir, "-run", "TestRepeat", "-replay", other, ".")
		if code == 0 {
			t.Fatalf("exit 0, want nonzero:\n%s", out)
		}
		want(t, out, "unsupported version 2")
		if strings.Contains(out, "=== RUN") || strings.Contains(out, "FAIL\t") {
			t.Errorf("tests ran under a refused token:\n%s", out)
		}
	})
}
