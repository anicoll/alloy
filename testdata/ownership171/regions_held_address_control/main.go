// A control: what is loaded through a returned address ends with the iteration.
package main

import (
	"fmt"
)

type ref = []byte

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

func pickLocalUsed(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func localUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickLocalUsed(b, i)
		total += sum(x)
	}

	return total
}

func pickTwoCalleesUsed(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func upTwoCalleesUsed(v ref, i int) *ref { return pickTwoCalleesUsed(v, i) }

func twoCalleesUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *upTwoCalleesUsed(b, i)
		total += sum(x)
	}

	return total
}

func pickTupleUsed(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func pairTupleUsed(v ref, i int) (*ref, bool) { return pickTupleUsed(v, i), i == 0 }

func tupleUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		d, _ := pairTupleUsed(b, i)
		x := *d
		total += sum(x)
	}

	return total
}

func pickPointerUsed(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func twicePointerUsed(v ref, i int) **ref {
	d := pickPointerUsed(v, i)
	return &d
}

func pointerUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := **twicePointerUsed(b, i)
		total += sum(x)
	}

	return total
}

func pickGenericUsed[T any](v T, i int) *T {
	tmp := v
	var none T
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func genericUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *pickGenericUsed(b, i)
		total += sum(x)
	}

	return total
}

type methodMethodUsed struct{ n int }

func (methodMethodUsed) pick(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func methodUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := *methodMethodUsed{}.pick(b, i)
		total += sum(x)
	}

	return total
}

func pickLoadedUsed(v ref, i int) *ref {
	tmp := v
	var none ref
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}
func loadLoadedUsed(p *ref) ref { return *p }

func loadedUsed(sizes []int) int {
	total := 0

	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, i)
		fill(b, i+20)
		total += sum(a)
		x := loadLoadedUsed(pickLoadedUsed(b, i))
		total += sum(x)
	}

	return total
}

func run(name string, f func([]int) int) { fmt.Println(name, f([]int{5, 3, 5, 4})) }

func main() {
	run("localUsed", localUsed)
	run("twoCalleesUsed", twoCalleesUsed)
	run("tupleUsed", tupleUsed)
	run("pointerUsed", pointerUsed)
	run("genericUsed", genericUsed)
	run("methodUsed", methodUsed)
	run("loadedUsed", loadedUsed)
}
