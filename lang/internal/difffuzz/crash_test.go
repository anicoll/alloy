package main

import (
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/driver"
)

var token = regexp.MustCompile(`"(\\.|[^"\\\n])*"|\w+|:=|\+\+|--|&&|\|\||<<|>>|<-|=>|[=!<>+\-*/%&|^]=|\S|\n`)

// mutate deletes, repeats, swaps and replaces tokens of a source file.
func mutate(r *rand.Rand, src, other []string) string {
	t := append([]string(nil), src...)
	for n := 1 + r.Intn(3); n > 0 && len(t) > 2; n-- {
		i, j := r.Intn(len(t)), r.Intn(len(t))
		switch r.Intn(6) {
		case 0:
			t = append(t[:i], t[i+1:]...)
		case 1:
			t[i] = t[j]
		case 2:
			t[i], t[j] = t[j], t[i]
		case 3:
			t[i] = other[r.Intn(len(other))]
		case 4:
			t = append(t[:i], append([]string{t[j]}, t[i:]...)...)
		default:
			// Repeat or move a whole line.
			a := i
			for a > 0 && t[a-1] != "\n" {
				a--
			}
			b := i
			for b < len(t)-1 && t[b] != "\n" {
				b++
			}
			line := append([]string(nil), t[a:b+1]...)
			t = append(t[:j], append(line, t[j:]...)...)
		}
	}
	return strings.Join(t, " ")
}

// TestMutatedSources: a user's mistake gets a diagnostic, never a crash.
// DIFFFUZZ_MUTANTS sets how many to try, DIFFFUZZ_SEED where to start.
func TestMutatedSources(t *testing.T) {
	count, seed := 150, int64(1)
	if v, err := strconv.Atoi(os.Getenv("DIFFFUZZ_MUTANTS")); err == nil {
		count = v
	}
	if v, err := strconv.Atoi(os.Getenv("DIFFFUZZ_SEED")); err == nil {
		seed = int64(v)
	}
	var corpus [][]string
	for _, pat := range []string{"../../tests/run/*.alloy", "../../tests/fail/*.alloy", "../../examples/*.alloy"} {
		files, _ := filepath.Glob(pat)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			corpus = append(corpus, token.FindAllString(regexp.MustCompile(`//.*`).ReplaceAllString(string(b), ""), -1))
		}
	}
	if len(corpus) == 0 {
		t.Fatal("no corpus")
	}
	r := rand.New(rand.NewSource(seed))
	file := filepath.Join(t.TempDir(), "m.alloy")
	seen := map[string]bool{}
	for i := 0; i < count; i++ {
		src := mutate(r, corpus[r.Intn(len(corpus))], corpus[r.Intn(len(corpus))])
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					stack := strings.Split(string(debug.Stack()), "\n")
					where := ""
					for k, l := range stack {
						if strings.HasPrefix(l, "panic(") && k+3 < len(stack) {
							where = stack[k+2] + stack[k+3]
						}
					}
					if !seen[where] {
						seen[where] = true
						os.WriteFile(filepath.Join(os.TempDir(), "difffuzz-crash"+strconv.Itoa(len(seen))+".alloy"), []byte(src), 0o644)
						t.Errorf("compiler panic on mutant %d: %.200v\n%s", i, p, where)
					}
				}
			}()
			// Emitting LLVM runs every phase, including mir.Verify.
			err := driver.Build(driver.Options{Input: file, Emit: "llvm", Opt: 3, CPU: "baseline", Stdout: io.Discard, Stderr: io.Discard})
			if err == nil && os.Getenv("DIFFFUZZ_LINK") != "" {
				// Only clang checks that the LLVM is well formed.
				var out strings.Builder
				err = driver.Build(driver.Options{Input: file, Out: file + ".bin", Opt: 0, CPU: "baseline", Stdout: &out, Stderr: &out})
				if err != nil && strings.Contains(err.Error(), "error:") {
					err = fmt.Errorf("internal: %w", err)
				}
			}
			if err != nil && strings.Contains(err.Error(), "internal") && !seen[err.Error()[:20]] {
				seen[err.Error()[:20]] = true
				os.WriteFile(filepath.Join(os.TempDir(), "difffuzz-internal.alloy"), []byte(src), 0o644)
				t.Errorf("mutant %d: %.400v", i, err)
			}
		}()
	}
}
