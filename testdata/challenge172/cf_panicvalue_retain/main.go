// cf_panicvalue_retain: the recovered panic value is a view of the buffer.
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

// attempt panics with a value and returns what it recovered.
func attempt(b []byte) (got any) {
	defer func() { got = recover() }()
	panic(b[:3])
}

func report(vs []any) int {
	for _, v := range vs {
		fmt.Printf("%s\n", v)
	}
	return len(vs)
}

func run(sizes []int) int {
	total := 0
	var caught []any
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		caught = append(caught, attempt(b))
	}
	return total + report(caught)
}

func main() {
	fmt.Println(run([]int{40, 33, 38, 40}))
}
