// Fixture for issue #133: append growth at three retention levels.
// Run: go run ./testdata/compiler_native133/append  (deterministic checksum)
package main

import "fmt"

func sum(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s
}

var retained []byte

// localAppend: growth is confined to the iteration and consumed in place.
func localAppend(parts [][]byte) int {
	total := 0
	for _, p := range parts {
		var buf []byte
		for i := 0; i < 4; i++ {
			buf = append(buf, p...)
		}
		total += sum(buf)
	}
	return total
}

// appendToGlobal: growth escapes into a package-level slice through
// append result assignment, so no iteration boundary ends its life.
func appendToGlobal(parts [][]byte) int {
	retained = retained[:0]
	for _, p := range parts {
		retained = append(retained, p...)
	}
	return sum(retained)
}

// appendReturned: the grown buffer is returned to an unknown caller.
func appendReturned(p []byte) []byte {
	var buf []byte
	for i := 0; i < 3; i++ {
		buf = append(buf, p...)
	}
	return buf
}

func main() {
	parts := [][]byte{[]byte("ab"), []byte("cde")}
	fmt.Println(localAppend(parts) + appendToGlobal(parts) + sum(appendReturned(parts[0])))
}
