// Command slotcache is the evaluation workload for per-slot reuse (issue
// #76 §10). It reproduces mutablecache's shape with a fixed-size array of
// slots held by a struct, so `golife slots` and `golife reuse -slots` can
// analyse it, and adds the workload variants the issue asks for. The stock
// mode is the only source; -mode hand is the manual per-slot reuse
// reference and the generated variant comes from golife.
//
// Workloads: uniform, skewed, hot, variable, oversized, readheavy, and the
// negative controls retained (a reader keeps what Get returned), lockedget
// (a lock-protected Get returns the slot) and worker (a single-owner
// goroutine performs the puts).
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

const slots = 1024

func fill(v []byte, seed int) {
	for i := range v {
		v[i] = byte(seed + i)
	}
}

func sum(v []byte) int {
	t := len(v)
	for _, b := range v {
		t += int(b)
	}
	return t
}

// Cache has read-only readers: its store is eligible.
type Cache struct {
	vals [slots][]byte
}

func (c *Cache) Put(id, n, seed int) {
	v := make([]byte, n)
	fill(v, seed)
	c.vals[id] = v
}

func (c *Cache) Checksum(id int) int { return sum(c.vals[id]) }

func (c *Cache) Total() int {
	t := 0
	for id := range c.vals {
		t += sum(c.vals[id])
	}
	return t
}

// MapCache holds the same values in a map, the shape of the original
// mutablecache workload. Its slots have unbounded identity, so the analysis
// does not rewrite it; mode hand shows what per-key reuse would be worth.
type MapCache struct {
	vals map[int][]byte
}

func (c *MapCache) Put(id, n, seed int) {
	v := make([]byte, n)
	fill(v, seed)
	c.vals[id] = v
}

func (c *MapCache) PutHand(id, n, seed int) {
	old := c.vals[id]
	var v []byte
	if cap(old) > 0 && n <= cap(old) && cap(old) <= 1<<20 {
		v = old[:n]
		clear(v)
	} else {
		v = make([]byte, n)
	}
	fill(v, seed)
	c.vals[id] = v
}

// WCache is a Cache handed to a single-owner worker goroutine: concurrent
// access is possible, so its store is not eligible.
type WCache struct {
	vals [slots][]byte
}

func (c *WCache) Put(id, n, seed int) {
	v := make([]byte, n)
	fill(v, seed)
	c.vals[id] = v
}

func (c *WCache) Checksum(id int) int { return sum(c.vals[id]) }

// HandCache is the manual per-slot reuse reference.
type HandCache struct {
	vals [slots][]byte
}

func (c *HandCache) Put(id, n, seed int) {
	old := c.vals[id]
	var v []byte
	if cap(old) > 0 && n <= cap(old) && cap(old) <= 1<<20 {
		v = old[:n]
		clear(v)
	} else {
		v = make([]byte, n)
	}
	fill(v, seed)
	c.vals[id] = v
}

func (c *HandCache) Checksum(id int) int { return sum(c.vals[id]) }

func (c *HandCache) Total() int {
	t := 0
	for id := range c.vals {
		t += sum(c.vals[id])
	}
	return t
}

// RCache returns slot content to callers: the store is not eligible.
type RCache struct {
	vals [slots][]byte
}

func (c *RCache) Put(id, n, seed int) {
	v := make([]byte, n)
	fill(v, seed)
	c.vals[id] = v
}

func (c *RCache) Get(id int) []byte { return c.vals[id] }

// LCache protects retrieval with a lock but still returns the slot.
type LCache struct {
	mu   sync.RWMutex
	vals [slots][]byte
}

func (c *LCache) Put(id, n, seed int) {
	v := make([]byte, n)
	fill(v, seed)
	c.mu.Lock()
	c.vals[id] = v
	c.mu.Unlock()
}

func (c *LCache) Get(id int) []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.vals[id]
}

type op struct{ id, n, seed int }

// plan builds the deterministic operation sequence.
func plan(workload string, n int) []op {
	ops := make([]op, n)
	state := uint32(7)
	next := func() int {
		state = state*1664525 + 1013904223
		return int(state >> 8)
	}
	for i := range ops {
		o := op{id: i % slots, n: 64, seed: i}
		switch workload {
		case "skewed":
			if next()%10 < 9 {
				o.id = next() % 10
			} else {
				o.id = next() % slots
			}
		case "hot":
			o.id = 3
		case "variable":
			o.id, o.n = next()%slots, 16+next()%241
		case "oversized":
			o.id = next() % slots
			if next()%200 == 0 {
				o.n = 8192
			}
		}
		ops[i] = o
	}
	return ops
}

// run executes the workload against the chosen cache and returns a checksum.
func run(workload, mode string, ops []op) (int, func() int) {
	reads := 1
	if workload == "readheavy" {
		reads = 9
	}
	switch workload {
	case "retained":
		var c RCache
		var kept [][]byte
		t := 0
		for k, o := range ops {
			c.Put(o.id, o.n, o.seed)
			if k%16 == 0 {
				kept = append(kept, c.Get(o.id)) // a reader keeps the slot's value
			}
			t += sum(c.Get(o.id))
		}
		for _, v := range kept {
			t += sum(v) // the kept values must be unchanged by later puts
		}
		return t, func() int { runtime.KeepAlive(&c); return len(kept) }
	case "mapcache":
		c := MapCache{vals: make(map[int][]byte, slots)}
		t := 0
		for _, o := range ops {
			if mode == "hand" {
				c.PutHand(o.id, o.n, o.seed)
			} else {
				c.Put(o.id, o.n, o.seed)
			}
			t += sum(c.vals[o.id])
		}
		return t, func() int { runtime.KeepAlive(&c); return 0 }
	case "lockedget":
		var c LCache
		t := 0
		for _, o := range ops {
			c.Put(o.id, o.n, o.seed)
			t += sum(c.Get(o.id))
		}
		return t, func() int { runtime.KeepAlive(&c); return 0 }
	case "worker":
		var c WCache
		ch := make(chan op)
		done := make(chan int)
		go func() {
			t := 0
			for o := range ch {
				c.Put(o.id, o.n, o.seed)
				t += c.Checksum(o.id)
			}
			done <- t
		}()
		for _, o := range ops {
			ch <- o
		}
		close(ch)
		t := <-done
		return t, func() int { runtime.KeepAlive(&c); return 0 }
	}
	if mode == "hand" {
		var c HandCache
		t := 0
		for _, o := range ops {
			c.Put(o.id, o.n, o.seed)
			for r := 0; r < reads; r++ {
				t += c.Checksum((o.id + r) % slots)
			}
		}
		t += c.Total()
		return t, func() int { runtime.KeepAlive(&c); return 0 }
	}
	var c Cache
	t := 0
	for _, o := range ops {
		c.Put(o.id, o.n, o.seed)
		for r := 0; r < reads; r++ {
			t += c.Checksum((o.id + r) % slots)
		}
	}
	t += c.Total()
	return t, func() int { runtime.KeepAlive(&c); return 0 }
}

// peakRSS reads the process high-water mark (Linux); 0 elsewhere.
func peakRSS() int {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmHWM:") {
			var kb int
			fmt.Sscanf(strings.TrimSpace(strings.TrimPrefix(l, "VmHWM:")), "%d", &kb)
			return kb
		}
	}
	return 0
}

func main() {
	n := flag.Int("n", 200000, "puts")
	workload := flag.String("workload", "uniform", "uniform, skewed, hot, variable, oversized, readheavy, mapcache, retained, lockedget or worker")
	mode := flag.String("mode", "stock", "stock, or hand (manual per-slot reuse reference)")
	flag.Parse()
	ops := plan(*workload, *n)
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	start := time.Now()
	got, live := run(*workload, *mode, ops)
	el := time.Since(start)
	runtime.ReadMemStats(&m1)
	// Live heap after drain: the cache is still reachable, everything else
	// has been collected.
	runtime.GC()
	var m2 runtime.MemStats
	runtime.ReadMemStats(&m2)
	live()
	fmt.Printf("workload=%s mode=%s n=%d %v ns/op=%.0f checksum=%d allocs/op=%.3f bytes/op=%.1f gcs=%d liveAfterDrain=%dKiB heapSys=%dKiB peakRSS=%dKiB\n",
		*workload, *mode, *n, el.Round(time.Microsecond), float64(el.Nanoseconds())/float64(*n), got,
		float64(m1.Mallocs-m0.Mallocs)/float64(*n), float64(m1.TotalAlloc-m0.TotalAlloc)/float64(*n), m1.NumGC-m0.NumGC,
		m2.HeapAlloc/1024, m1.HeapSys/1024, peakRSS())
}
