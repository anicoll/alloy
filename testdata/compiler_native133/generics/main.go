// Fixture for issue #133: generic instantiation allocation origins.
// Run: go run ./testdata/compiler_native133/generics  (deterministic checksum)
package main

import "fmt"

func sumSlice[T any](s []T) int {
	n := 0
	for _, v := range s {
		n += len(fmt.Sprint(v))
	}
	return n
}

type record struct {
	id   int
	data []byte
}

var storedRecords []*record

// genericSlice: one generic source site instantiated at []byte and at
// []record; the profile/compiler sees two instantiations of one site.
func genericSlice[T any](items [][]T) int {
	total := 0
	for _, it := range items {
		buf := make([]T, len(it))
		copy(buf, it)
		total += sumSlice(buf)
	}
	return total
}

// genericStore: the generic allocation is stored into a package-level
// slice of pointers, escaping every iteration.
func genericStore[T any](items [][]T) int {
	storedRecords = nil
	for _, it := range items {
		buf := make([]T, len(it))
		copy(buf, it)
		storedRecords = append(storedRecords, &record{id: len(buf), data: append([]byte(nil), fmt.Sprint(buf)...)})
	}
	return len(storedRecords)
}

// genericUnknown: the result of a generic helper flows to the caller.
func genericUnknown[T any](v T) []T {
	buf := make([]T, 2)
	buf[0] = v
	return buf
}

func main() {
	a := genericSlice([][]byte{[]byte("ab"), []byte("c")})
	b := genericSlice([][]record{{{id: 1}, {id: 2}}})
	c := genericStore([][]byte{[]byte("xy")})
	d := sumSlice(genericUnknown('z'))
	fmt.Println(a + b + c + d)
}
