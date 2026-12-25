package main

import (
	"fmt"
	"slices"
)

func main() {
	n := 10000000
	xs := make([]int, n)
	x := 12345
	for i := 0; i < n; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		xs[i] = x
	}
	slices.Sort(xs)
	check := 0
	for i := 0; i < n; i += 1000 {
		check = (check*31 + xs[i]) % 1000000007
	}
	fmt.Println(xs[0], xs[n/2], xs[n-1], check)
}
