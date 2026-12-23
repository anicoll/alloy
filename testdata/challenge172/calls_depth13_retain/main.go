// calls_depth13_retain: the function at depth 13 stores the buffer in a global.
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

var kept []byte

func d1(b []byte) int  { return d2(b) + 1 }
func d2(b []byte) int  { return d3(b) + 1 }
func d3(b []byte) int  { return d4(b) + 1 }
func d4(b []byte) int  { return d5(b) + 1 }
func d5(b []byte) int  { return d6(b) + 1 }
func d6(b []byte) int  { return d7(b) + 1 }
func d7(b []byte) int  { return d8(b) + 1 }
func d8(b []byte) int  { return d9(b) + 1 }
func d9(b []byte) int  { return d10(b) + 1 }
func d10(b []byte) int { return d11(b) + 1 }
func d11(b []byte) int { return d12(b) + 1 }
func d12(b []byte) int { return d13(b) + 1 }

func d13(b []byte) int {
	if kept == nil {
		kept = b
	}
	return tally(b)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += d1(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(string(kept))
}
