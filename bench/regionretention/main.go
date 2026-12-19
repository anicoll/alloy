// Command regionretention measures the retention hazard of a cache-wide region
// on the mutablecache access pattern (issue #46 section 11): the live heap of
// the stock cache is bounded by its slots, while a region that releases
// values only when the cache dies retains every historical value.
package main

import (
	"fmt"
	"runtime"
)

const slots, vlen = 1024, 64

func heap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func main() {
	for _, n := range []int{20000, 200000, 2000000} {
		base := heap()
		cache := make(map[int][]byte, slots)
		for i := 0; i < n; i++ {
			v := make([]byte, vlen)
			v[0] = byte(i)
			cache[i%slots] = v
		}
		stock := heap() - base
		runtime.KeepAlive(cache)
		cache = nil
		base = heap()
		cache2 := make(map[int][]byte, slots)
		var region [][]byte // a cache-wide region releases only when the cache dies
		for i := 0; i < n; i++ {
			v := make([]byte, vlen)
			v[0] = byte(i)
			cache2[i%slots] = v
			region = append(region, v)
		}
		reg := heap() - base
		runtime.KeepAlive(cache2)
		runtime.KeepAlive(region)
		region = nil
		fmt.Printf("n=%d liveStock=%dKB liveCacheWideRegion=%dKB ratio=%.0fx\n", n, stock/1024, reg/1024, float64(reg)/float64(stock))
	}
}
