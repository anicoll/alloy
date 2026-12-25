package main

import (
	"fmt"
	"sync"
)

func work(seed int) int {
	s := seed
	for i := 0; i < 100; i++ {
		s = (s*31 + i) % 1000003
	}
	return s
}

func main() {
	total := 0
	for round := 0; round < 100; round++ {
		results := make([]int, 1000)
		var wg sync.WaitGroup
		for i := 0; i < 1000; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = work(round*1000 + i)
			}()
		}
		wg.Wait()
		for _, r := range results {
			total += r
		}
	}
	fmt.Println(total)
}
