package main

import "fmt"

func fill(v []byte, seed int) {
	for i := range v {
		v[i] = byte(seed + i)
	}
}

// overwrite: every put replaces a slot; a cache-wide region would retain
// every historical value (negative control for naive region inference).
func overwrite(n int) int {
	cache := make(map[int][]byte, 16)
	for i := 0; i < n; i++ {
		v := make([]byte, 64)
		fill(v, i)
		cache[i%16] = v
	}
	return len(cache)
}

// accumulate only appends: every value stays live, so retention equals
// the live data.
func accumulate(n int) int {
	var all [][]byte
	for i := 0; i < n; i++ {
		v := make([]byte, 64)
		fill(v, i)
		all = append(all, v)
	}
	return len(all)
}

func main() { fmt.Println(overwrite(100), accumulate(10)) }
