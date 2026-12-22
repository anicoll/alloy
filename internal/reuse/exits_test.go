package reuse

import (
	"strings"
	"testing"
)

// Reads that outlast an iteration (#121). The plan declines a reference that
// reaches the next iteration; these are the ones it accepts: by the post
// statement, and after a break.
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

func main() {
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

func TestTypedReuseKeepsReadsThatOutlastAnIteration(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, exitsProgram)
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
	// Premise: the break shapes are rewritten, so their output means something.
	for _, fn := range []string{"breakKeeps", "breakForever", "breakNested"} {
		if s := sites[fn]; !s.Transformed {
			t.Errorf("%s must be transformed: %+v", fn, s)
		}
	}
	a, b := runProgram(t, dir, ""), runProgram(t, dir, overlayFor(t, res))
	if a != b {
		t.Errorf("output changed:\noriginal:\n%s\nrewritten:\n%s", a, b)
	}
}
