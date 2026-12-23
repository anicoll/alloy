// Package measure is the shared measurement harness for the issue #20
// workloads: per-operation latency, CPU time, allocation and GC counters,
// peak RSS and runtime/metrics totals, printed as one JSON object that
// bench/pair consumes.
package measure

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"sort"
	"syscall"
	"time"
)

// Result is one run's measurements. Every field is numeric or a label so
// bench/pair can aggregate it.
type Result struct {
	Workload    string  `json:"workload"`
	Mode        string  `json:"mode"`
	Ops         int     `json:"ops"`
	WallSec     float64 `json:"wall_sec"`
	CPUSec      float64 `json:"cpu_sec"`
	OpsPerSec   float64 `json:"ops_per_sec"`
	CPUNsPerOp  float64 `json:"cpu_ns_per_op"`
	WallNsPerOp float64 `json:"wall_ns_per_op"`
	P50Ns       float64 `json:"p50_ns"`
	P99Ns       float64 `json:"p99_ns"`
	P999Ns      float64 `json:"p999_ns"`
	AllocsPerOp float64 `json:"allocs_per_op"`
	BytesPerOp  float64 `json:"bytes_per_op"`
	PeakRSSKB   int64   `json:"peak_rss_kb"`
	LiveHeapB   uint64  `json:"live_heap_bytes"`
	// HeapInUseB is heap spans in use at the end, a steady-state footprint.
	HeapInUseB uint64  `json:"heap_inuse_bytes"`
	GCCycles   uint32  `json:"gc_cycles"`
	GCPauseNs  uint64  `json:"gc_pause_total_ns"`
	GCCPUSec   float64 `json:"gc_cpu_sec"`
	// GCScanB is how much the scannable space (heap, stacks, globals) changed
	// over the run. /gc/scan/total is a gauge, not a running total, so this
	// is NOT the bytes the collector scanned; earlier reports read it so.
	GCScanB uint64 `json:"gc_scan_bytes"`
	// ScannableB is the scannable space at the last collection: the
	// pointer-bearing memory one cycle has to walk.
	ScannableB uint64 `json:"scannable_bytes"`
	AllocBytes uint64 `json:"alloc_bytes_total"`
	AllocObjs  uint64 `json:"alloc_objects_total"`
	Checksum   uint64 `json:"checksum"`
	GoVersion  string `json:"go_version"`
	GOMAXPROCS int    `json:"gomaxprocs"`
	Seed       int64  `json:"seed"`
}

// Flags are the options every workload shares.
type Flags struct {
	Mode       string
	Ops        int
	Seed       int64
	MemProfile string
	MetricsOut string
}

// Register installs the shared flags on the default flag set.
func Register() *Flags {
	f := &Flags{}
	flag.StringVar(&f.Mode, "mode", "stock", "workload variant (stock or hand-reuse)")
	flag.IntVar(&f.Ops, "ops", 200000, "operations to measure")
	flag.Int64Var(&f.Seed, "seed", 1, "input seed")
	flag.StringVar(&f.MemProfile, "memprofile", "", "write an exact (rate 1) allocation profile of a separate run and skip measurement")
	flag.StringVar(&f.MetricsOut, "metrics-out", "", "with -memprofile, also write runtime totals JSON for golife coverage -runtime-metrics")
	return f
}

func cpu() (float64, int64) {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6 + float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6, int64(ru.Maxrss)
}

func scanBytes() uint64 {
	s := []metrics.Sample{{Name: "/gc/scan/total:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64()
}

func totals() (bytes, objs uint64, gcCPU float64) {
	s := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}, {Name: "/gc/heap/allocs:objects"}, {Name: "/cpu/classes/gc/total:cpu-seconds"}}
	metrics.Read(s)
	return s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Float64()
}

// Run measures ops calls of op. With -memprofile it instead runs the loop
// once at MemProfileRate=1 (exact attribution, not a timing run).
func Run(workload string, f *Flags, op func(i int)) {
	if f.MemProfile != "" {
		runtime.MemProfileRate = 1
		b0, o0, _ := totals()
		for i := 0; i < f.Ops; i++ {
			op(i)
		}
		runtime.GC()
		b1, o1, _ := totals()
		out, err := os.Create(f.MemProfile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := pprof.Lookup("allocs").WriteTo(out, 0); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out.Close()
		if f.MetricsOut != "" {
			data, _ := json.Marshal(map[string]uint64{"alloc_bytes_total": b1 - b0, "alloc_objects_total": o1 - o0})
			_ = os.WriteFile(f.MetricsOut, data, 0o644)
		}
		return
	}
	lat := make([]int64, f.Ops)
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	b0, o0, g0 := totals()
	sc0 := scanBytes()
	cpu0, _ := cpu()
	start := time.Now()
	for i := 0; i < f.Ops; i++ {
		t := time.Now()
		op(i)
		lat[i] = int64(time.Since(t))
	}
	wall := time.Since(start).Seconds()
	cpu1, rss := cpu()
	runtime.ReadMemStats(&m1)
	b1, o1, g1 := totals()
	sc1 := scanBytes()
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	q := func(p float64) float64 { return float64(lat[int(p*float64(len(lat)-1))]) }
	n := float64(f.Ops)
	r := Result{
		Workload: workload, Mode: f.Mode, Ops: f.Ops, WallSec: wall, CPUSec: cpu1 - cpu0,
		OpsPerSec: n / wall, CPUNsPerOp: (cpu1 - cpu0) * 1e9 / n, WallNsPerOp: wall * 1e9 / n,
		P50Ns: q(0.5), P99Ns: q(0.99), P999Ns: q(0.999),
		AllocsPerOp: float64(m1.Mallocs-m0.Mallocs) / n, BytesPerOp: float64(m1.TotalAlloc-m0.TotalAlloc) / n,
		PeakRSSKB: rss, LiveHeapB: m1.HeapAlloc, HeapInUseB: m1.HeapInuse,
		GCCycles: m1.NumGC - m0.NumGC, GCPauseNs: m1.PauseTotalNs - m0.PauseTotalNs, GCCPUSec: g1 - g0, GCScanB: sc1 - sc0, ScannableB: sc1,
		AllocBytes: b1 - b0, AllocObjs: o1 - o0,
		GoVersion: runtime.Version(), GOMAXPROCS: runtime.GOMAXPROCS(0), Seed: f.Seed,
	}
	r.Checksum = Sum() >> 12
	_ = json.NewEncoder(os.Stdout).Encode(r)
}

var sum uint64

// Mix folds a value into the workload checksum that bench/pair uses to
// prove every configuration computed the same result.
func Mix(v uint64) { sum = sum*1099511628211 ^ v }

// Reset clears the checksum (for tests).
func Reset() { sum = 0 }

// Sum returns the checksum so far.
func Sum() uint64 { return sum }

// Rand is a small deterministic generator (xorshift64*).
type Rand struct{ x uint64 }

// NewRand seeds a generator.
func NewRand(seed int64) *Rand {
	return &Rand{x: uint64(seed)*6364136223846793005 + 1442695040888963407}
}

// Next returns the next value.
func (r *Rand) Next() uint64 {
	r.x ^= r.x << 13
	r.x ^= r.x >> 7
	r.x ^= r.x << 17
	return r.x
}
