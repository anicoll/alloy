package harness

import "testing"

func TestHistogramBuckets(t *testing.T) {
	for _, v := range []uint64{0, 1, 255, 256, 257, 511, 512, 1000, 123456, 1 << 40} {
		u := uint64(upper(bucket(v)))
		if u < v || float64(u-v) > 0.008*float64(v) {
			t.Errorf("value %d: bucket upper bound %d", v, u)
		}
	}
	var h histogram
	for i := range 100 {
		h.add(int64(i + 1))
	}
	if got := h.quantile(0.99); got != 99 {
		t.Errorf("p99 = %d, want 99", got)
	}
}
