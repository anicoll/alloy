// gx_bytes_typeswitch_retain: a type switch on T decides whether the buffer is kept.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type countOnly struct{}

type keepAll struct{}

var kept [][]byte

func scan[M any](sizes []int) int {
	var mode M
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		switch any(mode).(type) {
		case keepAll:
			kept = append(kept, b)
		default:
			total = total*3 + tally(b)
		}
	}
	return total
}

func main() {
	sizes := []int{6, 4, 5}
	fmt.Println(scan[countOnly](sizes))
	f := scan[keepAll]
	fmt.Println(f(sizes))
	for _, b := range kept {
		fmt.Println(string(b))
	}
}
