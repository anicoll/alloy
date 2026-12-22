// refs_iface_safe: as refs_iface_retain, but the interface holds a copy.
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

func run(sizes []int) int {
	total := 0
	var v any
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			v = append([]byte(nil), b...)
		}
	}
	return total + tally(v.([]byte))
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
