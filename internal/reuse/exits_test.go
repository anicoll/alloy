package reuse

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Reads that outlast an iteration (#121). The plan declines a reference that
// reaches the next iteration; these are the ways past that: the post
// statement, a break, and a loop whose exit test follows its body.
const exitsProgram = `package main

import "fmt"

type T struct {
	N int
	P *int
}

type E struct{ P *int }

//go:noinline
func two() int { return 2 }

func postField() {
	var last *T
	sum := 0
	for i := 0; i < 3; i, sum = i+1, sum+*last.P {
		one := 1
		var r T
		r.P = &one
		last = &r
	}
	fmt.Println("postField", sum)
}

func postDrives() {
	var last *T
	n := 0
	for i := 0; i < 4; i = last.N {
		r := &T{N: i + 1}
		last = r
		n++
		if n > 10 {
			break
		}
	}
	fmt.Println("postDrives", n)
}

func postContinue() {
	var last *T
	out := 0
	for i := 0; i < 3; i, out = i+1, out*10+last.N {
		r := &T{N: i + 1}
		last = r
		if i == 1 {
			continue
		}
	}
	fmt.Println("postContinue", out)
}

func postSlice() {
	var last []E
	out := ""
	one := 1
	for i := 0; i < 3; i, out = i+1, out+fmt.Sprint(last[0].P != nil) {
		items := make([]E, two())
		items[0].P = &one
		last = items
	}
	fmt.Println("postSlice", out)
}

func breakKeeps(k int) {
	var last *T
	for i := 0; i < 10; i++ {
		r := &T{N: i + 1}
		if i == k {
			last = r
			break
		}
	}
	fmt.Println("breakKeeps", last.N)
}

func breakForever(k int) {
	var last *T
	for i := 0; ; i++ {
		r := &T{N: i + 1}
		last = r
		if i == k {
			break
		}
	}
	fmt.Println("breakForever", last.N)
}

func breakSlice(k int) {
	one := 1
	var last []E
	for i := 0; i < 10; i++ {
		items := make([]E, two())
		items[0].P = &one
		if i == k {
			last = items
			break
		}
	}
	fmt.Println("breakSlice", last[0].P != nil)
}

func breakNested() {
	var last *T
	out := 0
	for j := 0; j < 3; j++ {
		if last != nil {
			out = out*10 + last.N
		}
		for i := 0; i < 4; i++ {
			r := &T{N: j + 1}
			if i == 1 {
				last = r
				break
			}
		}
	}
	fmt.Println("breakNested", out, last.N)
}

// A "for range N" loop tests for its exit after the body, so these leave it
// from the back edge, after the end-of-iteration clear.
func rangeIntSlice() {
	one := 1
	var last []E
	for range two() {
		items := make([]E, two())
		items[0].P = &one
		last = items
	}
	fmt.Println("rangeIntSlice", last[0].P != nil)
}

func rangeInt() {
	var last *T
	for range two() {
		r := &T{N: 7}
		last = r
	}
	fmt.Println("rangeInt", last.N)
}

func rangeIntConst() {
	var last *T
	for range 3 {
		r := &T{N: 8}
		last = r
	}
	fmt.Println("rangeIntConst", last.N)
}

func rangeIntVar() {
	var last *T
	for i := range two() {
		var r T
		r.N = i + 10
		last = &r
	}
	fmt.Println("rangeIntVar", last.N)
}

func rangeIntContinue() {
	var last *T
	for i := range two() {
		r := &T{N: i + 10}
		if i > 0 {
			last = r
			continue
		}
		last = r
	}
	fmt.Println("rangeIntContinue", last.N)
}

func rangeIntNested() {
	var last *T
	out := 0
	for k := range two() {
		for range two() {
			r := &T{N: k + 1}
			last = r
		}
		out = out*10 + last.N
	}
	fmt.Println("rangeIntNested", out)
}

// Controls: nothing is read after the back-edge exit.
func rangeIntLocal() {
	s := 0
	for i := range two() {
		r := &T{N: i + 1}
		s += r.N
	}
	fmt.Println("rangeIntLocal", s)
}

func rangeIntBreak() {
	var last *T
	for i := range 10 {
		r := &T{N: i + 1}
		if i == 2 {
			last = r
			break
		}
	}
	fmt.Println("rangeIntBreak", last.N)
}

func main() {
	rangeIntSlice()
	rangeInt()
	rangeIntConst()
	rangeIntVar()
	rangeIntContinue()
	rangeIntNested()
	rangeIntLocal()
	rangeIntBreak()
	postField()
	postDrives()
	postContinue()
	postSlice()
	breakKeeps(2)
	breakForever(2)
	breakSlice(2)
	breakNested()
}
`

// writeModern is writeModule with a language version that has range over int.
func writeModern(t *testing.T, src string) string {
	t.Helper()
	dir := writeModule(t, src)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module reusecase\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTypedReuseKeepsReadsThatOutlastAnIteration(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModern(t, exitsProgram)
	res, _ := typedRewrite(t, dir)
	sites := map[string]Site{}
	for _, s := range res.Sites {
		if strings.HasPrefix(s.Kind, "typed_") {
			sites[s.Function] = s
		}
	}
	for _, fn := range []string{"postField", "postDrives", "postContinue", "postSlice"} {
		if s := sites[fn]; s.Transformed || !strings.Contains(s.Reason, "post_statement_after_release") {
			t.Errorf("%s must be declined: %+v", fn, s)
		}
	}
	for _, fn := range []string{"rangeIntSlice", "rangeInt", "rangeIntConst", "rangeIntVar", "rangeIntContinue", "rangeIntNested"} {
		if s := sites[fn]; s.Transformed || !strings.Contains(s.Reason, "latch_exit_alias") {
			t.Errorf("%s must be declined: %+v", fn, s)
		}
	}
	// Premise: the break shapes are rewritten, so their output means something.
	for _, fn := range []string{"breakKeeps", "breakForever", "breakNested", "rangeIntLocal", "rangeIntBreak"} {
		if s := sites[fn]; !s.Transformed {
			t.Errorf("%s must be transformed: %+v", fn, s)
		}
	}
	a, b := runProgram(t, dir, ""), runProgram(t, dir, overlayFor(t, res))
	if a != b {
		t.Errorf("output changed:\noriginal:\n%s\nrewritten:\n%s", a, b)
	}
}

// The zero value that ends an iteration must not cost a second copy of a
// record too big for the stack. A shadowed type name needs a hoisted zero
// variable, which only a small record can afford.
const largeProgram = `package main

import (
	"fmt"
	"runtime"
)

type Big struct {
	P   *int
	Pad [1 << 20]int
}

type Small struct{ P *int }

var sink int

//go:noinline
func set(r *Big, p *int) { r.P = p }

//go:noinline
func large(p *int) {
	for i := 0; i < 2; i++ {
		r := &Big{}
		set(r, p)
		sink += *r.P
	}
}

func largeShadowed(p *int) {
	for i := 0; i < 2; i++ {
		r := &Big{}
		set(r, p)
		Big := *r.P
		sink += Big
	}
}

func smallShadowed(p *int) {
	for i := 0; i < 2; i++ {
		r := &Small{P: p}
		Small := *r.P
		sink += Small
	}
}

func main() {
	x := 1
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	for range 5 {
		large(&x)
	}
	runtime.ReadMemStats(&b)
	smallShadowed(&x)
	largeShadowed(&x)
	fmt.Println((b.TotalAlloc-a.TotalAlloc)>>20, sink)
}
`

func TestTypedReuseResetDoesNotCopyLargeRecords(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModern(t, largeProgram)
	res, _ := typedRewrite(t, dir)
	for _, c := range []struct {
		fn   string
		want bool
	}{{"large", true}, {"smallShadowed", true}, {"largeShadowed", false}} {
		s := typedSite(res, c.fn, "record")
		if s == nil || s.Transformed != c.want {
			t.Fatalf("%s: want transformed %v: %+v", c.fn, c.want, s)
		}
	}
	stock := strings.Fields(runProgram(t, dir, ""))
	got := strings.Fields(runProgram(t, dir, overlayFor(t, res)))
	if len(stock) != 2 || len(got) != 2 || stock[1] != got[1] {
		t.Fatalf("output changed: %q %q", stock, got)
	}
	// Stock allocates two records per call, the rewrite one.
	s, _ := strconv.Atoi(stock[0])
	g, err := strconv.Atoi(got[0])
	if err != nil || g > s*3/4 {
		t.Errorf("MiB allocated: rewritten %s, stock %s", got[0], stock[0])
	}
}
