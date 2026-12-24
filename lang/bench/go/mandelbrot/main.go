package main

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

func row(y int, size int) int {
	ci := 2.0*float64(y)/float64(size) - 1.0
	total := 0
	for x := 0; x < size; x++ {
		cr := 2.0*float64(x)/float64(size) - 1.5
		zr, zi := 0.0, 0.0
		i := 0
		for i < 200 && zr*zr+zi*zi <= 4.0 {
			zr, zi = zr*zr-zi*zi+cr, 2.0*zr*zi+ci
			i++
		}
		total += i
	}
	return total
}

func main() {
	size := 1600
	counts := make([]int, size)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				y := int(next.Add(1)) - 1
				if y >= size {
					return
				}
				counts[y] = row(y, size)
			}
		}()
	}
	wg.Wait()
	sum := 0
	for _, c := range counts {
		sum += c
	}
	fmt.Println(sum)
}
