// Command regioncohort is a synthetic workload of an iteration cohort: each
// operation builds three short-lived, pointer-free scratch buffers that
// share one iteration (issue #46 §8). It is the case `golife reuse -regions`
// targets; the stock mode is the only mode, the transformed variants are
// produced by golife.
package main

import (
	"flag"
	"fmt"
	"runtime"
	"sort"
	"time"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(n, size int) int {
	total := 0
	for r := 0; r < n; r++ {
		a := make([]byte, size)
		b := make([]byte, size/2+1)
		c := make([]byte, 64)
		fill(a, byte(r))
		fill(b, byte(r+1))
		fill(c, byte(r+2))
		total += sum(a) + sum(b)*3 + sum(c)*5
	}
	return total
}

// runHand is the manual reuse reference: the three scratch buffers are
// allocated once and cleared per operation (zero-initialisation preserved).
func runHand(n, size int) int {
	a := make([]byte, size)
	b := make([]byte, size/2+1)
	c := make([]byte, 64)
	total := 0
	for r := 0; r < n; r++ {
		clear(a)
		clear(b)
		clear(c)
		fill(a, byte(r))
		fill(b, byte(r+1))
		fill(c, byte(r+2))
		total += sum(a) + sum(b)*3 + sum(c)*5
	}
	return total
}

func main() {
	n := flag.Int("n", 200000, "operations")
	size := flag.Int("size", 1024, "size of the largest buffer")
	mode := flag.String("mode", "stock", "stock, or hand (manual reuse reference)")
	flag.Parse()
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	// Tail latency: time batches of 100 operations.
	const batch = 100
	var lat []time.Duration
	got := 0
	start := time.Now()
	for done := 0; done < *n; done += batch {
		t0 := time.Now()
		if *mode == "hand" {
			got += runHand(batch, *size)
		} else {
			got += run(batch, *size)
		}
		lat = append(lat, time.Since(t0))
	}
	el := time.Since(start)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	runtime.ReadMemStats(&m1)
	runtime.GC()
	var m2 runtime.MemStats
	runtime.ReadMemStats(&m2)
	fmt.Printf("n=%d  %v  checksum=%d allocs/op=%.2f bytes/op=%.1f gcs=%d drainedHeap=%dB batchP50=%v batchP99=%v batchMax=%v\n", *n, el.Round(time.Microsecond), got,
		float64(m1.Mallocs-m0.Mallocs)/float64(*n), float64(m1.TotalAlloc-m0.TotalAlloc)/float64(*n), m1.NumGC-m0.NumGC, m2.HeapAlloc, lat[len(lat)/2], lat[len(lat)*99/100], lat[len(lat)-1])
}
