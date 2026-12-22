// Package stats computes t intervals on log ratios (audit PERF-002, B13).
package stats

import (
	"fmt"
	"math"
)

// Interval is a geometric-mean ratio with its two-sided 95% t interval.
type Interval struct {
	N        int     `json:"n"`
	Estimate float64 `json:"estimate"`
	Lo       float64 `json:"lo"`
	Hi       float64 `json:"hi"`
}

// LogInterval returns exp(mean(d)) and exp(mean(d) ± t(0.975, n-1) sd(d)/sqrt(n))
// for log ratios d.
func LogInterval(d []float64) (Interval, error) {
	n := len(d)
	if n < 2 {
		return Interval{}, fmt.Errorf("t interval needs at least 2 values, got %d", n)
	}
	var mean float64
	for _, v := range d {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return Interval{}, fmt.Errorf("log ratio %v: a metric is zero or negative", v)
		}
		mean += v
	}
	mean /= float64(n)
	var ss float64
	for _, v := range d {
		ss += (v - mean) * (v - mean)
	}
	half := TQuantile975(n-1) * math.Sqrt(ss/float64(n-1)) / math.Sqrt(float64(n))
	return Interval{N: n, Estimate: math.Exp(mean), Lo: math.Exp(mean - half), Hi: math.Exp(mean + half)}, nil
}

// Ratios is LogInterval over the paired ratios num[i]/den[i].
func Ratios(num, den []float64) (Interval, error) {
	if len(num) != len(den) {
		return Interval{}, fmt.Errorf("unpaired samples: %d and %d", len(num), len(den))
	}
	d := make([]float64, len(num))
	for i := range d {
		d[i] = math.Log(num[i]) - math.Log(den[i])
	}
	return LogInterval(d)
}

// TQuantile975 is the 0.975 quantile of Student's t with df degrees of freedom.
func TQuantile975(df int) float64 {
	v := float64(df)
	// P(|T| > t) = I_{v/(v+t²)}(v/2, 1/2), which falls as t grows.
	lo, hi := 0.0, 1000.0
	for range 200 {
		t := (lo + hi) / 2
		if regIncBeta(v/(v+t*t), v/2, 0.5) > 0.05 {
			lo = t
		} else {
			hi = t
		}
	}
	return (lo + hi) / 2
}

// regIncBeta is the regularized incomplete beta function I_x(a, b).
func regIncBeta(x, a, b float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	lab, _ := math.Lgamma(a + b)
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	front := math.Exp(lab - la - lb + a*math.Log(x) + b*math.Log1p(-x))
	if x < (a+1)/(a+b+2) {
		return front * betaFraction(x, a, b) / a
	}
	return 1 - front*betaFraction(1-x, b, a)/b
}

// betaFraction is the continued fraction of I_x(a, b), by Lentz's method.
func betaFraction(x, a, b float64) float64 {
	const tiny = 1e-300
	clamp := func(v float64) float64 {
		if math.Abs(v) < tiny {
			return tiny
		}
		return v
	}
	c, d := 1.0, 1/clamp(1-(a+b)*x/(a+1))
	h := d
	for i := 1; i <= 500; i++ {
		m := float64(i)
		for _, num := range [2]float64{
			m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m)),
			-(a + m) * (a + b + m) * x / ((a + 2*m) * (a + 2*m + 1)),
		} {
			d = 1 / clamp(1+num*d)
			c = clamp(1 + num/c)
			h *= d * c
		}
		if math.Abs(d*c-1) < 1e-15 {
			break
		}
	}
	return h
}
