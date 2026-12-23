// nx_copy_param_shadow: the parameter p is shadowed by the new buffer; only the length comes from the parameter.
package main

import "fmt"

func run(p []byte) int {
	total := 0
	for range 3 {
		p := make([]byte, len(p))
		copy(p, p)
		total = total*10 + tally(p)
		fill(p, 1)
	}
	return total + tally(p)
}

func main() { fmt.Println(run([]byte{3, 0, 4})) }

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
