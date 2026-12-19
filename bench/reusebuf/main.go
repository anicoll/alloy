// Command reusebuf is the backend-example workload for issue #20: a message
// pipeline whose per-message temporary buffer is the pattern `golife reuse`
// rewrites automatically.
//
// Modes:
//
//	stock       the code as written (the transformation input)
//	hand-reuse  the same loop with a hand-written reusable buffer
//
// The "generated" configuration is the stock source built with the overlay
// that `golife reuse -out` emits; it needs no flag. Each run prints one JSON
// object with throughput, allocation, CPU, RSS and GC measurements.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"syscall"
	"time"
)

var checksum uint64

// consume does a small amount of real work over the buffer without
// retaining it.
func consume(b []byte) {
	h := uint64(1469598103934665603)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	checksum += h
}

// process is the transformation input: one temporary buffer per message.
func process(messages [][]byte) {
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)
		consume(buffer)
	}
}

// processHand is the manual optimisation of process.
func processHand(messages [][]byte) {
	var storage []byte
	for _, message := range messages {
		if cap(storage) < len(message) {
			storage = make([]byte, len(message))
		}
		buffer := storage[:len(message)]

		copy(buffer, message)
		consume(buffer)
	}
}

type result struct {
	Mode        string  `json:"mode"`
	Ops         int     `json:"ops"`
	WallSec     float64 `json:"wall_sec"`
	CPUSec      float64 `json:"cpu_sec"`
	OpsPerSec   float64 `json:"ops_per_sec"`
	CPUNsPerOp  float64 `json:"cpu_ns_per_op"`
	WallNsPerOp float64 `json:"wall_ns_per_op"`
	AllocsPerOp float64 `json:"allocs_per_op"`
	BytesPerOp  float64 `json:"bytes_per_op"`
	PeakRSSKB   int64   `json:"peak_rss_kb"`
	LiveHeapB   uint64  `json:"live_heap_bytes"`
	GCCycles    uint32  `json:"gc_cycles"`
	GCPauseNs   uint64  `json:"gc_pause_total_ns"`
	GCCPUFrac   float64 `json:"gc_cpu_fraction"`
	GCCPUSec    float64 `json:"gc_cpu_sec"`
	Checksum    uint64  `json:"checksum"` // top 52 bits, exact as a JSON number
	GoVersion   string  `json:"go_version"`
	GOMAXPROCS  int     `json:"gomaxprocs"`
	Seed        int64   `json:"seed"`
}

// buildMessages makes a deterministic corpus: sizes 64 B – 8 KiB.
func buildMessages(n int, seed int64) [][]byte {
	x := uint64(seed)*6364136223846793005 + 1442695040888963407
	next := func() uint64 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return x
	}
	msgs := make([][]byte, n)
	for i := range msgs {
		m := make([]byte, 64+int(next()%8128))
		for j := range m {
			m[j] = byte(next())
		}
		msgs[i] = m
	}
	return msgs
}

func cpuSeconds() (float64, int64) {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	cpu := float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6 + float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
	return cpu, int64(ru.Maxrss) // KB on Linux
}

func main() {
	mode := flag.String("mode", "stock", "stock or hand-reuse")
	n := flag.Int("n", 20000, "distinct messages")
	rounds := flag.Int("rounds", 20, "passes over the corpus")
	seed := flag.Int64("seed", 1, "corpus seed")
	flag.Parse()

	var run func([][]byte)
	switch *mode {
	case "stock":
		run = process
	case "hand-reuse":
		run = processHand
	default:
		fmt.Fprintln(os.Stderr, "unknown mode", *mode)
		os.Exit(2)
	}

	msgs := buildMessages(*n, *seed)
	runtime.GC()

	samples := []metrics.Sample{{Name: "/cpu/classes/gc/total:cpu-seconds"}}
	metrics.Read(samples)
	gcCPU0 := samples[0].Value.Float64()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	cpu0, _ := cpuSeconds()
	start := time.Now()
	for r := 0; r < *rounds; r++ {
		run(msgs)
	}
	wall := time.Since(start).Seconds()
	cpu1, rss := cpuSeconds()
	runtime.ReadMemStats(&m1)
	metrics.Read(samples)
	gcCPU := samples[0].Value.Float64() - gcCPU0

	ops := *n * *rounds
	out := result{
		Mode: *mode, Ops: ops, WallSec: wall, CPUSec: cpu1 - cpu0,
		OpsPerSec: float64(ops) / wall, CPUNsPerOp: (cpu1 - cpu0) * 1e9 / float64(ops),
		WallNsPerOp: wall * 1e9 / float64(ops),
		AllocsPerOp: float64(m1.Mallocs-m0.Mallocs) / float64(ops),
		BytesPerOp:  float64(m1.TotalAlloc-m0.TotalAlloc) / float64(ops),
		PeakRSSKB:   rss, LiveHeapB: m1.HeapAlloc,
		GCCycles: m1.NumGC - m0.NumGC, GCPauseNs: m1.PauseTotalNs - m0.PauseTotalNs,
		GCCPUFrac: m1.GCCPUFraction, GCCPUSec: gcCPU,
		Checksum: checksum >> 12, GoVersion: runtime.Version(), GOMAXPROCS: runtime.GOMAXPROCS(0), Seed: *seed,
	}
	enc := json.NewEncoder(os.Stdout)
	_ = enc.Encode(out)
}
