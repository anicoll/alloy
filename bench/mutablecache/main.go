// Command mutablecache is a deterministic synthetic workload
// representing long-lived mutable-cache ownership (issue #9 §5). The
// stock mode allocates a fresh value for every put into a map; the
// hand-reuse mode keeps fixed slots and reuses their value buffers.
// Both must produce the same checksum over the retained entries.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"
)

const (
	cacheSlots = 1024
	valueLen   = 64
)

func fill(v []byte, seed int) {
	for i := range v {
		v[i] = byte(seed + i)
	}
}

func checksumMap(m map[int][]byte) int {
	total := 0
	for _, v := range m {
		total += len(v)
		for _, b := range v {
			total += int(b)
		}
	}
	return total
}

func runStock(n int) int {
	cache := make(map[int][]byte, cacheSlots)
	for i := 0; i < n; i++ {
		id := i % cacheSlots
		v := make([]byte, valueLen)
		fill(v, i)
		cache[id] = v
	}
	return checksumMap(cache)
}

type handCache struct {
	vals [cacheSlots][]byte
	used [cacheSlots]bool
}

func (c *handCache) put(id, seed int) {
	if c.vals[id] == nil {
		c.vals[id] = make([]byte, valueLen)
	}
	fill(c.vals[id], seed)
	c.used[id] = true
}

func (c *handCache) checksum() int {
	total := 0
	for id, used := range c.used {
		if !used {
			continue
		}
		total += len(c.vals[id])
		for _, b := range c.vals[id] {
			total += int(b)
		}
	}
	return total
}

func runHandReuse(n int) int {
	var cache handCache
	for i := 0; i < n; i++ {
		cache.put(i%cacheSlots, i)
	}
	return cache.checksum()
}

func report(name string, n int, fn func() int) {
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	start := time.Now()
	got := fn()
	elapsed := time.Since(start)
	runtime.ReadMemStats(&m1)
	fmt.Printf("%-12s n=%d  %v  %.0f ops/s  checksum=%d  heapAlloc=%dB allocs/op=%.2f bytes/op=%.1f\n",
		name, n, elapsed.Round(time.Microsecond), float64(n)/elapsed.Seconds(), got,
		m1.HeapAlloc, float64(m1.Mallocs-m0.Mallocs)/float64(n),
		float64(m1.TotalAlloc-m0.TotalAlloc)/float64(n))
}

func main() {
	n := flag.Int("n", 200000, "puts per mode")
	mode := flag.String("mode", "both", "stock, hand-reuse, or both")
	flag.Parse()
	fmt.Printf("workload=mutablecache go=%s gomaxprocs=%d gogc=%s slots=%d valueLen=%d\n",
		runtime.Version(), runtime.GOMAXPROCS(0), envOr("GOGC", "default"), cacheSlots, valueLen)
	switch *mode {
	case "stock":
		report("stock", *n, func() int { return runStock(*n) })
	case "hand-reuse":
		report("hand-reuse", *n, func() int { return runHandReuse(*n) })
	case "both":
		report("stock", *n, func() int { return runStock(*n) })
		report("hand-reuse", *n, func() int { return runHandReuse(*n) })
	default:
		panic("invalid -mode")
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
