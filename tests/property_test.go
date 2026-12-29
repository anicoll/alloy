package tests

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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

// Seed 12 schedules the second task's send first (found by trial). The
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

const sortSrc = `package main

import (
	"sort"
	"testing"
)

func main() {}

func TestIntsProperty(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		xs := g.List(12, func(g mut testing.Tape) int { return g.Int(-100, 100) })
		want := xs.clone()
		sort.Ints(want)
		got := xs.clone()
		sort.Ints(got)
		if !sort.IsSorted(got) {
			g.Fail("sorted clone is not sorted")
		}
		for i := 0; i < len(got); i++ {
			if got[i] != want[i] {
				g.Fail("sorted clone differs from the sorted list")
			}
		}
	})
}
`

const strconvSrc = `package main

import (
	"strconv"
	"testing"
)

func main() {}

func TestRoundTripProperty(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		v := g.Int(-1000000000000, 1000000000000)
		match strconv.Atoi(strconv.Itoa(v)) {
			Ok(got) => {
				if got != v {
					g.Fail("round trip changed the value")
				}
			}
			Err(_) => g.Fail("round trip did not parse")
		}
		match strconv.ParseInt(strconv.FormatInt(v, 16), 16, 64) {
			Ok(got) => {
				if got != v {
					g.Fail("base 16 round trip changed the value")
				}
			}
			Err(_) => g.Fail("base 16 round trip did not parse")
		}
	})
}
`

const jsonSrc = `package main

import (
	"json"
	"testing"
)

func main() {}

func TestRoundTripProperty(t mut testing.T) {
	t.Check(func(g mut testing.Tape) {
		s := g.Pick([]string{"", "plain", "with \"quotes\"", "back\\slash", "line\nbreak", "héllo", "tab\there"})
		match json.Decode[string](json.Encode(s)) {
			Ok(got) => {
				if got != s {
					g.Fail("text round trip changed the value")
				}
			}
			Err(_) => g.Fail("text round trip did not decode")
		}
		xs := g.List(8, func(g mut testing.Tape) int { return g.Int(-1000, 1000) })
		match json.Decode[[]int](json.Encode(xs)) {
			Ok(got) => {
				if len(got) != len(xs) {
					g.Fail("list round trip changed the length")
				}
				for i := 0; i < len(xs) && i < len(got); i++ {
					if got[i] != xs[i] {
						g.Fail("list round trip changed an element")
					}
				}
			}
			Err(_) => g.Fail("list round trip did not decode")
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
		t.Setenv("ALLOY_SCHED_SEED", "12")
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

	t.Run("token from another version is refused", func(t *testing.T) {
		dir := write(t, repeatSrc)
		v2 := "at1_" + base64.RawURLEncoding.EncodeToString([]byte{2, 0, 0})
		out, code := run(dir, "-run", "TestRepeat", "-replay", v2, ".")
		if code == 0 {
			t.Fatalf("exit 0, want nonzero:\n%s", out)
		}
		want(t, out, "unsupported version 2")
		if strings.Contains(out, "=== RUN") || strings.Contains(out, "FAIL\t") {
			t.Errorf("tests ran under a refused token:\n%s", out)
		}
	})

	for _, c := range []struct {
		name string
		src  string
		pass string
	}{
		{"sort", sortSrc, "PASS: TestIntsProperty"},
		{"strconv", strconvSrc, "PASS: TestRoundTripProperty"},
		{"json", jsonSrc, "PASS: TestRoundTripProperty"},
	} {
		t.Run("std "+c.name+" property passes", func(t *testing.T) {
			t.Setenv("ALLOY_SCHED_SEED", "")
			dir := write(t, c.src)
			out, code := run(dir, "-v", ".")
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			want(t, out, c.pass)
			if strings.Contains(out, "ALLOYCHECK1") {
				t.Errorf("protocol lines leaked into a passing run:\n%s", out)
			}
		})
	}
}
