// lx_b_arrayptrkey_retain: the map key is a pointer to an array over the
// buffer, so four live buffers give four keys.
package main

import "fmt"

func main() {
	sizes := []int{4, 6, 5, 8}
	seen := map[*[4]byte]int{}
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		b[0] = byte(i + 1)
		seen[(*[4]byte)(b)] = i
	}
	for k := range seen {
		total += int(k[0])
	}
	fmt.Println(len(seen), total)
}
