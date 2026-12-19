package main

import (
	"math/rand"
	"testing"
)

func TestMedian(t *testing.T) {
	if got := median([]float64{3, 1, 2}); got != 2 {
		t.Fatalf("odd median = %v", got)
	}
	if got := median([]float64{4, 1, 2, 3}); got != 2.5 {
		t.Fatalf("even median = %v", got)
	}
}

func TestBootstrapIntervalContainsMedianAndTightensWithAgreement(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	same := []float64{0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5, 0.5}
	lo, hi := bootstrapMedian(same, 2000, rng)
	if lo != 0.5 || hi != 0.5 {
		t.Fatalf("identical ratios must give a point interval, got [%v,%v]", lo, hi)
	}
	noisy := []float64{0.2, 0.9, 0.4, 1.3, 0.7, 0.5, 1.1, 0.3, 0.8, 0.6}
	lo, hi = bootstrapMedian(noisy, 2000, rng)
	if m := median(noisy); lo > m || hi < m || hi-lo <= 0 {
		t.Fatalf("interval [%v,%v] should bracket the median %v", lo, hi, m)
	}
}

func TestConfigFlag(t *testing.T) {
	var c configs
	if err := c.Set("stock=./a -n=1"); err != nil || len(c) != 1 || c[0].Name != "stock" || len(c[0].Argv) != 2 {
		t.Fatalf("bad parse: %v %+v", err, c)
	}
	if err := c.Set("bad"); err == nil {
		t.Fatal("expected an error for a config without a command")
	}
}
