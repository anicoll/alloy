package tests

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// With -overflow=panic, signed arithmetic overflow panics (exit 2, message and
// source line on stderr) instead of wrapping. Without the flag it wraps.

func overflowRun(t *testing.T, src string, flags ...string) (string, string, int) {
	t.Helper()
	bin := buildAlloy(t, src, flags...)
	return command(".", "", time.Minute, bin)
}

func TestOverflowPanic(t *testing.T) {
	cases := []struct {
		name string
		src  string
		msg  string
		line int
	}{
		{"add", `package main

import "fmt"

func main() {
	a := 9223372036854775807
	b := a + 1
	fmt.Println(b)
}
`, "integer overflow: 9223372036854775807 + 1", 7},
		{"sub", `package main

import "fmt"

func main() {
	x := -9223372036854775807 - 1
	y := 1
	fmt.Println(x - y)
}
`, "integer overflow: -9223372036854775808 - 1", 8},
		{"mul", `package main

import "fmt"

func main() {
	a := 3037000500
	fmt.Println(a * a)
}
`, "integer overflow: 3037000500 * 3037000500", 7},
		{"int8add", `package main

import "fmt"

func main() {
	var a int8 = 100
	var b int8 = 100
	fmt.Println(a + b)
}
`, "integer overflow: 100 + 100", 8},
		{"int32mul", `package main

import "fmt"

func main() {
	var a int32 = 100000
	fmt.Println(a * a)
}
`, "integer overflow: 100000 * 100000", 7},
		{"negate", `package main

import "fmt"

func main() {
	x := -9223372036854775807 - 1
	y := -x
	fmt.Println(y)
}
`, "integer overflow: -(-9223372036854775808)", 7},
		{"inc", `package main

import "fmt"

func main() {
	a := 9223372036854775807
	a++
	fmt.Println(a)
}
`, "integer overflow: 9223372036854775807 + 1", 7},
		{"pluseq", `package main

import "fmt"

func main() {
	a := 9223372036854775807
	a += 1
	fmt.Println(a)
}
`, "integer overflow: 9223372036854775807 + 1", 7},
		{"mineq", `package main

import "fmt"

func main() {
	x := -9223372036854775807 - 1
	x -= 1
	fmt.Println(x)
}
`, "integer overflow: -9223372036854775808 - 1", 7},
		{"muleq", `package main

import "fmt"

func main() {
	a := 9223372036854775807
	a *= 2
	fmt.Println(a)
}
`, "integer overflow: 9223372036854775807 * 2", 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, stderr, code := overflowRun(t, c.src, "-overflow=panic")
			wantLine := "p.alloy:" + strconv.Itoa(c.line)
			if code != 2 || !strings.Contains(stderr, c.msg) || !strings.Contains(stderr, wantLine) {
				t.Errorf("exit %d, want 2 with %q at %s\nstderr:\n%s", code, c.msg, wantLine, stderr)
			}
		})
	}
}

func TestOverflowPanicNoPanic(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"ordinary", `package main

import "fmt"

func main() {
	a := 40
	b := a + 2
	fmt.Println(b)
}
`, "42\n"},
		{"uint64wraps", `package main

import "fmt"

func main() {
	var a uint64 = 18446744073709551615
	a++
	fmt.Println(a)
}
`, "0\n"},
		{"conversionwraps", `package main

import "fmt"

func main() {
	v := 200
	fmt.Println(int8(v))
}
`, "-56\n"},
		{"mindiv", `package main

import "fmt"

func main() {
	x := -9223372036854775807 - 1
	y := -1
	fmt.Println(x / y)
}
`, "-9223372036854775808\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := overflowRun(t, c.src, "-overflow=panic")
			if code != 0 || stdout != c.want {
				t.Errorf("exit %d stdout %q, want 0 %q\nstderr:\n%s", code, stdout, c.want, stderr)
			}
		})
	}
}

func TestOverflowWrapByDefault(t *testing.T) {
	stdout, stderr, code := overflowRun(t, `package main

import "fmt"

func main() {
	a := 9223372036854775807
	b := a + 1
	fmt.Println(b)
}
`)
	if code != 0 || stdout != "-9223372036854775808\n" {
		t.Errorf("exit %d stdout %q, want wrapped minimum\nstderr:\n%s", code, stdout, stderr)
	}
}

// The program cache keys on the IR, so a flagged build must never reuse a
// plain build's binary (or the other way round).
func TestOverflowPanicCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	src := `package main

import "fmt"

func main() {
	a := 9223372036854775807
	b := a + 1
	fmt.Println(b)
}
`
	plain := buildAlloy(t, src)
	if _, stderr, code := command(".", "", time.Minute, plain); code != 0 || strings.Contains(stderr, "overflow") {
		t.Errorf("plain: exit %d\nstderr:\n%s", code, stderr)
	} else if out, _, _ := command(".", "", time.Minute, plain); out != "-9223372036854775808\n" {
		t.Errorf("plain stdout %q, want wrapped minimum", out)
	}
	flagged := buildAlloy(t, src, "-overflow=panic")
	if _, stderr, code := command(".", "", time.Minute, flagged); code != 2 || !strings.Contains(stderr, "integer overflow: 9223372036854775807 + 1") {
		t.Errorf("flagged: exit %d, want overflow panic\nstderr:\n%s", code, stderr)
	}
}

// The loop versioning pass synthesises range-test sums (here last+base with
// base = 1<<62 and last near MaxInt64) that assume wrapping arithmetic.
// Under -overflow=panic those must not be checked: the program has to reach
// the real index check in the slow loop and panic there. The bound comes
// from a helper call so it is not const-folded, which is what makes the
// optimiser version this loop at all.
func TestOverflowPanicVersionLoop(t *testing.T) {
	src := `package main

import "fmt"

func bound() int64 {
	return 9223372036854775807 - 100
}

func main() {
	xs := []int{1, 2, 3}
	base := int64(1) << 62
	n := bound()
	s := 0
	for i := int64(0); i < n; i++ {
		s += xs[i]
		s += xs[i+base]
	}
	fmt.Println(s)
}
`
	_, stderr, code := overflowRun(t, src, "-overflow=panic")
	if code != 2 || !strings.Contains(stderr, "index out of range") {
		t.Errorf("exit %d, want index-out-of-range panic\nstderr:\n%s", code, stderr)
	}
	if strings.Contains(stderr, "integer overflow") {
		t.Errorf("stderr reports integer overflow from a synthesised sum:\n%s", stderr)
	}
}

// A panic under --sanitize=address reports the overflow, not a memory error,
// even with owned values still live at the overflow point.
func TestOverflowPanicSanitize(t *testing.T) {
	src := `package main

import "fmt"

func main() {
	xs := []int{1, 2, 3}
	s := "hello"
	a := 9223372036854775807
	b := a + 1
	fmt.Println(b, xs, s)
}
`
	_, stderr, code := overflowRun(t, src, "-overflow=panic", "--sanitize=address")
	if code != 2 || !strings.Contains(stderr, "integer overflow: 9223372036854775807 + 1") {
		t.Errorf("exit %d, want overflow panic\nstderr:\n%s", code, stderr)
	}
	if strings.Contains(stderr, "AddressSanitizer") {
		t.Errorf("stderr reports a sanitizer error:\n%s", stderr)
	}
}
