// calls_outparam_retain: a callee stores the buffer through an out parameter.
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

func export(b []byte, out *[]byte) {
	if *out == nil {
		*out = b[1:]
	}
}

func run(sizes []int) int {
	total := 0
	var first []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		export(b, &first)
		total += tally(b)
	}
	return total + 100000*tally(first)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
