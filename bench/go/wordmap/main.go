package main

import (
	"fmt"
	"strconv"
)

func main() {
	vocab := []string{}
	for i := 0; i < 50000; i++ {
		vocab = append(vocab, "word-"+strconv.Itoa(i*7919%100003))
	}
	counts := map[string]int{}
	x := 12345
	for i := 0; i < 5000000; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		r := x >> 8
		// Skewed: half the lookups hit a few hot words.
		k := r % 50000
		if r&1 == 0 {
			k = r % 500
		}
		counts[vocab[k]] += 1
	}
	best := 0
	total := 0
	for _, w := range vocab {
		if n, ok := counts[w]; ok {
			total += n
			best = max(best, n)
		}
	}
	fmt.Println(len(counts), total, best)
}
