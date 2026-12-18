// Command bytepipeline is a standalone synthetic workload for golife
// measurement work: the same payload processed sequentially, by direct
// spawn with scalar output, and by channel transfer of the payload.
//
// It is a workload runner, not a Go benchmark: it prints wall time and
// heap figures per mode so paired trials can be recorded externally
// (design §06). Deterministic sizes; no network.
package main

import (
	"flag"
	"fmt"
	"runtime"
	"time"
)

func build(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

func checksum(p []byte) byte {
	var v byte
	for _, x := range p {
		v += x
	}
	return v
}

func consume(p []byte, out chan<- byte) {
	v := checksum(p)
	out <- v
}

func runSequential(n, size int) byte {
	var total byte
	for i := 0; i < n; i++ {
		total += checksum(build(size))
	}
	return total
}

func runSpawn(n, size int) byte {
	out := make(chan byte, n)
	for i := 0; i < n; i++ {
		go consume(build(size), out)
	}
	var total byte
	for i := 0; i < n; i++ {
		total += <-out
	}
	return total
}

func runChannel(n, size int) byte {
	jobs := make(chan []byte)
	out := make(chan byte)
	done := make(chan struct{})
	workers := 4
	for w := 0; w < workers; w++ {
		go func() {
			for p := range jobs {
				out <- checksum(p)
			}
			done <- struct{}{}
		}()
	}
	go func() {
		for i := 0; i < n; i++ {
			jobs <- build(size)
		}
		close(jobs)
	}()
	var total byte
	for i := 0; i < n; i++ {
		total += <-out
	}
	for w := 0; w < workers; w++ {
		<-done
	}
	return total
}

func main() {
	n := flag.Int("n", 20000, "payloads per mode")
	size := flag.Int("size", 4096, "payload bytes")
	flag.Parse()

	for _, mode := range []struct {
		name string
		fn   func(int, int) byte
	}{
		{"sequential", runSequential},
		{"spawn-scalar-out", runSpawn},
		{"channel-transfer", runChannel},
	} {
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		start := time.Now()
		total := mode.fn(*n, *size)
		elapsed := time.Since(start)
		runtime.ReadMemStats(&m1)
		fmt.Printf("%-18s n=%d size=%d  %v  %.0f ops/s  checksum=%d  heapAlloc=%dB totalAlloc=%dB\n",
			mode.name, *n, *size, elapsed.Round(time.Microsecond),
			float64(*n)/elapsed.Seconds(), total, m1.HeapAlloc, m1.TotalAlloc-m0.TotalAlloc)
	}
}
