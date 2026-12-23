// A callee returns the address of memory that holds the storage. What is loaded
// through that address is the storage, and here it outlives the iteration.
package main

import (
	"fmt"
	"iter"
)

type ref = []byte

var kept ref

func sum(v ref) int {
	t := 0
	for _, x := range v {
		t += int(x)
	}
	return t
}

func fill(v ref, i int) {
	for j := range v {
		v[j] = byte(i + j + 1)
	}
}

type box struct {
	n  int
	at *ref
}

func pickLocalCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func localCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickLocalCarried(b, i)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickTwoCalleesCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func upTwoCalleesCarried(v ref, i int) *ref { return pickTwoCalleesCarried(v, i) }

func twoCalleesCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *upTwoCalleesCarried(b, i)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickTupleCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func pairTupleCarried(v ref, i int) (*ref, bool) { return pickTupleCarried(v, i), i == 0 }

func tupleCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		d, _ := pairTupleCarried(b, i)
		x := *d
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickFieldCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func boxedFieldCarried(v ref, i int) box { return box{n: i, at: pickFieldCarried(v, i)} }

func fieldCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *boxedFieldCarried(b, i).at
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickSliceCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func listSliceCarried(v ref, i int) []*ref { return []*ref{nil, pickSliceCarried(v, i)} }

func sliceCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *listSliceCarried(b, i)[1]
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickPointerCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func twicePointerCarried(v ref, i int) **ref {
	d := pickPointerCarried(v, i)
	return &d
}

func pointerCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := **twicePointerCarried(b, i)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickClosureCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func capturedClosureCarried(v ref, i int) func() *ref {
	d := pickClosureCarried(v, i)
	return func() *ref { return d }
}

func closureCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *capturedClosureCarried(b, i)()
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickMappedCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func tableMappedCarried(v ref, i int) map[int]*ref { return map[int]*ref{i: pickMappedCarried(v, i)} }

func mappedCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *tableMappedCarried(b, i)[i]
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickGenericCarried[T any](v T, i int) *T {
	tmp := v
	var none T
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func genericCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickGenericCarried(b, i)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

type methodMethodCarried struct{ n int }

func (methodMethodCarried) pick(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func methodCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *methodMethodCarried{}.pick(b, i)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickRangedCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func eachRangedCarried(v ref, i int) iter.Seq[*ref] {
	return func(yield func(*ref) bool) { yield(pickRangedCarried(v, i)) }
}

func rangedCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		var x ref
		for d := range eachRangedCarried(b, i) {
			x = *d
		}
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func outOutParamCarried(p *ref, v ref) { *p = v }

func outParamCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		var x ref
		outOutParamCarried(&x, b)
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickOutPointerCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func outOutPointerCarried(p **ref, v ref, i int) { *p = pickOutPointerCarried(v, i) }

func outPointerCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		var d *ref
		outOutPointerCarried(&d, b, i)
		x := *d
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickLoadedCarried(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func loadLoadedCarried(p *ref) ref { return *p }

func loadedCarried(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := loadLoadedCarried(pickLoadedCarried(b, i))
		if i == 0 {
			got = x
		}
		total += 3 * sum(got)
	}

	return total
}

func pickLocalAfter(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func localAfter(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickLocalAfter(b, i)
		if i == 1 {
			got = x
		}
	}
	total += sum(got)
	return total
}

func pickTupleAfter(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func pairTupleAfter(v ref, i int) (*ref, bool) { return pickTupleAfter(v, i), i == 0 }

func tupleAfter(sizes []int) int {
	total := 0
	var got ref
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		d, _ := pairTupleAfter(b, i)
		x := *d
		if i == 1 {
			got = x
		}
	}
	total += sum(got)
	return total
}

func pickLocalStored(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func localStored(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickLocalStored(b, i)
		if i == 0 {
			kept = x
		}
		total += 3 * sum(kept)
	}

	return total
}

func pickLocalReturned(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func localReturned(sizes []int) ref {
	total := 0
	for i := range len(sizes) {
		n := sizes[i]
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickLocalReturned(b, i)
		if i == 1 {
			defer func() { total += i }()
			return x
		}
		total += sum(x)
	}
	return nil
}

func run(name string, f func([]int) int) { fmt.Println(name, f([]int{5, 3, 5, 4})) }

func main() {
	run("localCarried", localCarried)
	run("twoCalleesCarried", twoCalleesCarried)
	run("tupleCarried", tupleCarried)
	run("fieldCarried", fieldCarried)
	run("sliceCarried", sliceCarried)
	run("pointerCarried", pointerCarried)
	run("closureCarried", closureCarried)
	run("mappedCarried", mappedCarried)
	run("genericCarried", genericCarried)
	run("methodCarried", methodCarried)
	run("rangedCarried", rangedCarried)
	run("outParamCarried", outParamCarried)
	run("outPointerCarried", outPointerCarried)
	run("loadedCarried", loadedCarried)
	run("localAfter", localAfter)
	run("tupleAfter", tupleAfter)
	run("localStored", localStored)
	fmt.Println("localReturned", sum(localReturned([]int{5, 3, 5, 4})))
}
