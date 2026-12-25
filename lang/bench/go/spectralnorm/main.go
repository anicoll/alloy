package main

import (
	"fmt"
	"math"
)

func a(i int, j int) float64 {
	ij := i + j
	return 1.0 / float64(ij*(ij+1)/2+i+1)
}

func mulAv(v []float64, av []float64) {
	for i := 0; i < len(av); i++ {
		sum := 0.0
		for j := 0; j < len(v); j++ {
			sum += a(i, j) * v[j]
		}
		av[i] = sum
	}
}

func mulAtv(v []float64, atv []float64) {
	for i := 0; i < len(atv); i++ {
		sum := 0.0
		for j := 0; j < len(v); j++ {
			sum += a(j, i) * v[j]
		}
		atv[i] = sum
	}
}

func mulAtAv(v []float64, out []float64, tmp []float64) {
	mulAv(v, tmp)
	mulAtv(tmp, out)
}

func main() {
	n := 1500
	u := make([]float64, n)
	for i := 0; i < n; i++ {
		u[i] = 1.0
	}
	v := make([]float64, n)
	t := make([]float64, n)
	for i := 0; i < 10; i++ {
		mulAtAv(u, v, t)
		mulAtAv(v, u, t)
	}
	vbv := 0.0
	vv := 0.0
	for i := 0; i < n; i++ {
		vbv += u[i] * v[i]
		vv += v[i] * v[i]
	}
	fmt.Printf("%.9f\n", math.Sqrt(vbv/vv))
}
