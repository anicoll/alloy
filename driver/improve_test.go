package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Which copies own.Improve removes, and which it must keep because somebody
// would notice.
func TestCopyElision(t *testing.T) {
	const head = `package main

type Loud struct { name string }

func (l Loud) clone() Loud { return Loud{name: l.name.clone() + "'"} }

func eat(s own string) int { return len(s) }

func push(s mut string) int { s += "x"; return 1 }

`
	for _, c := range []struct {
		name, src string
		copies    int
	}{
		{"map key from bytes", `func f(b []byte, m mut map[string]int) { m[string(b[1:2])] += 1 }`, 0},
		{"comparison", `func f(b []byte) bool { return string(b) == "x" }`, 0},
		{"last use moves", `func f(b []byte) int {
	s := string(b)
	return eat(s.clone())
}`, 1},
		{"unused after", `func f(s own string) int { t := s.clone(); return len(t) + len(s) }`, 0},
		{"key from the same map", `func f(m mut map[string]string) { m[m["a"].unwrap().clone()].unwrap() }`, 0},
		{"grows the map it came from", `func f(m mut map[string]string) {
	k := m["a"].unwrap().clone()
	m["b"] += "x"
	m[k] += "y"
}`, 1},
		{"original changes", `func f(s mut string) int {
	t := s.clone()
	s += "x"
	return len(t)
}`, 1},
		{"original changes in a call", `func f(s mut string) int {
	t := s.clone()
	return push(s) + len(t)
}`, 1},
		{"original changes on one path", `func f(b mut []byte, c bool) int {
	t := string(b)
	if c { b[0] = 'x' }
	return len(t)
}`, 1},
		{"used after", `func f(s own string) int { return eat(s.clone()) + len(s) }`, 1},
		{"used in the next pass", `func f(s own string) int {
	n := 0
	for i := 0; i < 3; i++ { n += eat(s.clone()) }
	return n
}`, 1},
		{"copy changes", `func f(s string) int {
	t := s.clone()
	t += "x"
	return len(t)
}`, 1},
		{"copy is kept", `func f(s string, out mut []string) { out.append(s.clone()) }`, 1},
		{"user's clone", `func f(l own Loud) int { return len(l.clone().name) }`, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "p.alloy")
			if err := os.WriteFile(file, []byte(head+c.src+"\n\nfunc main() { g := f; _ = g }\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errs bytes.Buffer
			if err := Build(Options{Input: file, Opt: 3, Emit: "mir-opt", Stdout: &out, Stderr: &errs}); err != nil {
				t.Fatalf("%v\n%s", err, errs.String())
			}
			_, body, ok := strings.Cut(out.String(), "fn main.f(")
			if !ok {
				t.Fatal("f was not kept")
			}
			body, _, _ = strings.Cut(body, "\n}")
			if n := len(regexp.MustCompile(`= (clone\$|main\.Loud\.clone|__str_from_bytes|__bytes_from_str)`).FindAllString(body, -1)); n != c.copies {
				t.Errorf("%d copies, want %d\n%s", n, c.copies, body)
			}
		})
	}
}
