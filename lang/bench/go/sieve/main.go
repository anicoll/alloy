package main

import "fmt"

func sieve(n int) (int, int) {
	composite := make([]bool, n+1)
	count := 0
	last := 0
	for i := 2; i <= n; i++ {
		if !composite[i] {
			count++
			last = i
			for j := i * i; j <= n; j += i {
				composite[j] = true
			}
		}
	}
	return count, last
}

func main() {
	total := 0
	for r := 0; r < 3; r++ {
		count, last := sieve(20000000)
		fmt.Println(count, last)
		total += count
	}
	fmt.Println(total)
}
