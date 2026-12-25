package main

import "fmt"

func matrix(n int, seed int) []float64 {
	m := make([]float64, n*n)
	for i := 0; i < n*n; i++ {
		m[i] = float64((i*seed+7)%100) / 10.0
	}
	return m
}

func multiply(a []float64, b []float64, c []float64, n int) {
	for i := 0; i < n; i++ {
		for k := 0; k < n; k++ {
			x := a[i*n+k]
			for j := 0; j < n; j++ {
				c[i*n+j] += x * b[k*n+j]
			}
		}
	}
}

func main() {
	n := 800
	a := matrix(n, 31)
	b := matrix(n, 17)
	c := make([]float64, n*n)
	multiply(a, b, c, n)
	trace := 0.0
	sum := 0.0
	for i := 0; i < n; i++ {
		trace += c[i*n+i]
	}
	for _, v := range c {
		sum += v
	}
	fmt.Printf("%.2f %.2f\n", trace, sum)
}
