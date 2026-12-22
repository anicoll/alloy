package stats

import (
	"math"
	"testing"
)

func near(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.9f, want %.9f", name, got, want)
	}
}

// Values from a printed t table (two-sided 95%).
func TestTQuantileTable(t *testing.T) {
	for df, want := range map[int]float64{1: 12.706205, 2: 4.302653, 9: 2.262157, 19: 2.093024, 30: 2.042272, 1000: 1.962339} {
		near(t, "t", TQuantile975(df), want, 1e-5)
	}
}

// Ten d_i at ln 0.85 + 0.02 and ten at ln 0.85 - 0.02: mean ln 0.85,
// sd 0.02*sqrt(20/19), so the half width is 2.093024*0.02/sqrt(19) =
// 0.00960346. The bounds are 0.85*exp(∓0.00960346).
func TestLogIntervalByHand(t *testing.T) {
	var d []float64
	for i := range 20 {
		d = append(d, math.Log(0.85)+0.02*float64(1-2*(i%2)))
	}
	got, err := LogInterval(d)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "estimate", got.Estimate, 0.85, 1e-12)
	near(t, "lo", got.Lo, 0.841876, 1e-6)
	near(t, "hi", got.Hi, 0.858202, 1e-6)
}

// Ratios 1, 2, 4: mean ln 2, sd ln 2, half width 4.302653*ln2/sqrt(3) =
// 1.721873.
func TestRatiosByHand(t *testing.T) {
	got, err := Ratios([]float64{1, 4, 12}, []float64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	near(t, "estimate", got.Estimate, 2, 1e-12)
	near(t, "lo", got.Lo, 2*math.Exp(-1.721873), 1e-5)
	near(t, "hi", got.Hi, 2*math.Exp(1.721873), 1e-4)
}

func TestUndefinedRatios(t *testing.T) {
	if _, err := Ratios([]float64{0, 1}, []float64{1, 1}); err == nil {
		t.Error("zero metric accepted")
	}
	if _, err := LogInterval([]float64{1}); err == nil {
		t.Error("single value accepted")
	}
}
