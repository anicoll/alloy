package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// mirOf returns what the optimiser made of main.f.
func mirOf(t *testing.T, src string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "p.alloy")
	if err := os.WriteFile(file, []byte("package main\n\n"+src+"\n\nfunc main() { g := f; _ = g }\n"), 0o644); err != nil {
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
	return body
}

// TestDispatch: the arms of an interpreter's switch get copies of the check of
// pc; loops that only look a little like one stay as they are.
func TestDispatch(t *testing.T) {
	const arms = `
		case 0: s[0] += pc
		case 1: s[1] += 2
		case 2: s[2] = s[0]
		case 3: pc = s[3]
		case 4: s[1] ^= s[0]
		case 5: s[3]--
		case 6: return s[0]
		default: s[4] = 0`
	for _, c := range []struct {
		name, src string
		copied    bool
	}{
		{"endless", "func f(code []int, s mut []int) int {\n pc := 0\n for {\n op := code[pc]\n pc++\n switch op {" + arms + "\n}\n}\n}", true},
		{"condition", "func f(code []int, s mut []int) int {\n pc := 0\n for pc < len(code) {\n switch code[pc] {" + arms + "\n}\n pc++\n}\n return 0\n}", true},
		{"few arms", "func f(code []int, s mut []int) int {\n pc := 0\n for {\n op := code[pc]\n pc++\n switch op {\ncase 0: s[0]++\ncase 1: s[1]++\ncase 2: return pc\n}\n}\n}", false},
		{"only numbers", "func f(code []int, s mut []int) int {\n n := 0\n for _, op := range code {\n switch op {\ncase 0: n++\ncase 1: n += 2\ncase 2: n += 5\ncase 3: n--\ncase 4: n ^= 3\ncase 5: n *= 2\ncase 6: n = 0\n}\n}\n return n\n}", false},
		{"a call first", "func g(s mut []int) int {\n s.append(1)\n return len(s)\n}\nfunc f(code []int, s mut []int) int {\n pc := 0\n for {\n op := code[pc] + g(s)\n pc++\n switch op {" + arms + "\n}\n}\n}", false},
	} {
		body := mirOf(t, c.src)
		if got := regexp.MustCompile(`// loop\n\s+switch `).MatchString(body); got != c.copied {
			t.Errorf("%s: copied %v, want %v\n%s", c.name, got, c.copied, body)
		}
	}
}

// TestShortRows: nothing of the first round is done twice in front of a loop
// whose lists are fields, and a loop that keeps a check has no test for four
// rounds.
func TestShortRows(t *testing.T) {
	body := mirOf(t, `type M struct {
	cols []int32
	vals []float64
}

func f(m M, x []float64, lo int, hi int) float64 {
	sum := 0.0
	for i := lo; i < hi; i++ {
		sum += m.vals[i] * x[m.cols[i]]
	}
	return sum
}`)
	// The loop as it was has three checks, its copy one.
	if n := strings.Count(body, "check "); n != 4 {
		t.Errorf("%d checks, want 4\n%s", n, body)
	}
	if strings.Contains(body, ">= 3") || strings.Contains(body, "4611686018427387904") {
		t.Errorf("a test that isn't needed\n%s", body)
	}
}
