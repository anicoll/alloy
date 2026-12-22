// Package harness measures a holdout v2 workload. It is measurement code:
// it is never a transformation target.
package harness

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/bits"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Workload is one loaded workload. Op processes input i and writes its
// output to w. The sequence of bytes written depends only on i.
type Workload interface {
	Inputs() int
	Op(i int, w io.Writer) error
}

// Loader builds a workload in the given mode ("stock" or "hand").
type Loader func(mode, data string) (Workload, error)

// Spec describes a workload's command line defaults.
type Spec struct {
	Name   string
	Data   string // default dataset path, relative to the module directory
	Ops    int
	Warmup int
	Load   Loader
}

// Result is the JSON document a runner prints.
type Result struct {
	Workload      string  `json:"workload"`
	Mode          string  `json:"mode"`
	Ops           int     `json:"ops"`
	Warmup        int     `json:"warmup"`
	Checksum      string  `json:"checksum"`
	OutputBytes   int64   `json:"output_bytes"`
	WallNS        int64   `json:"wall_ns"`
	CPUNS         int64   `json:"cpu_ns"`
	CPUNSPerOp    float64 `json:"cpu_ns_per_op"`
	P50NS         int64   `json:"p50_ns"`
	P90NS         int64   `json:"p90_ns"`
	P99NS         int64   `json:"p99_ns"`
	P999NS        int64   `json:"p999_ns"`
	AllocsPerOp   float64 `json:"allocs_per_op"`
	BytesPerOp    float64 `json:"bytes_per_op"`
	PeakRSSBytes  int64   `json:"peak_rss_bytes"`
	LiveHeapBytes uint64  `json:"live_heap_bytes"`
	GCCycles      uint32  `json:"gc_cycles"`
	GCCPUSeconds  float64 `json:"gc_cpu_seconds"`
	GoVersion     string  `json:"go_version"`
	GOMAXPROCS    int     `json:"gomaxprocs"`
}

// Main parses flags, runs the workload and prints a Result.
func Main(s Spec) {
	mode := flag.String("mode", "stock", "stock or hand")
	data := flag.String("data", s.Data, "dataset path")
	ops := flag.Int("ops", s.Ops, "measured operations")
	warmup := flag.Int("warmup", s.Warmup, "unmeasured operations run first")
	flag.Parse()
	r, err := Run(s, *mode, *data, *ops, *warmup)
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(r)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, s.Name+":", err)
		os.Exit(1)
	}
}

type counter struct{ n int64 }

func (c *counter) Write(p []byte) (int, error) { c.n += int64(len(p)); return len(p), nil }

// Run executes warmup, the timed loop and then an untimed pass over every
// input that produces the checksum from the same workload instance.
func Run(s Spec, mode, data string, ops, warmup int) (*Result, error) {
	if mode != "stock" && mode != "hand" {
		return nil, fmt.Errorf("unknown mode %q", mode)
	}
	if ops <= 0 || warmup < 0 {
		return nil, fmt.Errorf("ops must be positive and warmup not negative")
	}
	w, err := s.Load(mode, data)
	if err != nil {
		return nil, err
	}
	n := w.Inputs()
	if n == 0 {
		return nil, fmt.Errorf("empty dataset")
	}
	sink := &counter{}
	for i := range warmup {
		if err := w.Op(i%n, sink); err != nil {
			return nil, err
		}
	}
	hist := new(histogram)
	sink.n = 0
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	gc0 := gcCPU()
	cpu0, err := cpuTime()
	if err != nil {
		return nil, err
	}
	start := time.Now()
	last := start
	for i := range ops {
		if err := w.Op(i%n, sink); err != nil {
			return nil, err
		}
		now := time.Now()
		hist.add(int64(now.Sub(last)))
		last = now
	}
	wall := last.Sub(start)
	cpu1, err := cpuTime()
	if err != nil {
		return nil, err
	}
	runtime.ReadMemStats(&after)
	gc1 := gcCPU()
	rss, err := peakRSS()
	if err != nil {
		return nil, err
	}
	runtime.GC()
	var live runtime.MemStats
	runtime.ReadMemStats(&live)

	// Verification pass: hash every output, and use the per-input lengths to
	// check the byte count seen by the timed loop.
	h := sha256.New()
	lengths := make([]int64, n)
	for i := range n {
		c := &counter{}
		if err := w.Op(i, io.MultiWriter(h, c)); err != nil {
			return nil, err
		}
		lengths[i] = c.n
	}
	var want int64
	for i := range n {
		times := ops / n
		if i < ops%n {
			times++
		}
		want += int64(times) * lengths[i]
	}
	if want != sink.n {
		return nil, fmt.Errorf("timed loop wrote %d bytes, verification implies %d", sink.n, want)
	}
	return &Result{
		Workload:      s.Name,
		Mode:          mode,
		Ops:           ops,
		Warmup:        warmup,
		Checksum:      hex.EncodeToString(h.Sum(nil)),
		OutputBytes:   sink.n,
		WallNS:        int64(wall),
		CPUNS:         int64(cpu1 - cpu0),
		CPUNSPerOp:    float64(cpu1-cpu0) / float64(ops),
		P50NS:         hist.quantile(0.50),
		P90NS:         hist.quantile(0.90),
		P99NS:         hist.quantile(0.99),
		P999NS:        hist.quantile(0.999),
		AllocsPerOp:   float64(after.Mallocs-before.Mallocs) / float64(ops),
		BytesPerOp:    float64(after.TotalAlloc-before.TotalAlloc) / float64(ops),
		PeakRSSBytes:  rss,
		LiveHeapBytes: live.HeapAlloc,
		GCCycles:      after.NumGC - before.NumGC,
		GCCPUSeconds:  gc1 - gc0,
		GoVersion:     runtime.Version(),
		GOMAXPROCS:    runtime.GOMAXPROCS(0),
	}, nil
}

// histogram is a fixed-size log-linear latency histogram (under 0.8% bucket
// width), so that recording latencies does not grow the measured heap.
type histogram struct {
	counts [(64 - subBits) << subBits]uint64
	total  uint64
}

const subBits = 8

func bucket(v uint64) int {
	if v < 1<<subBits {
		return int(v)
	}
	shift := bits.Len64(v) - subBits - 1
	return (shift+1)<<subBits + int(v>>shift) - 1<<subBits
}

// upper is the largest value that falls in bucket b.
func upper(b int) int64 {
	if b < 1<<subBits {
		return int64(b)
	}
	shift := b>>subBits - 1
	return int64(uint64(b&(1<<subBits-1)+1<<subBits+1)<<shift - 1)
}

func (h *histogram) add(v int64) {
	h.counts[bucket(uint64(max(v, 0)))]++
	h.total++
}

// quantile returns the nearest-rank quantile, as a bucket upper bound.
func (h *histogram) quantile(q float64) int64 {
	rank := uint64(q * float64(h.total))
	if float64(rank) < q*float64(h.total) {
		rank++
	}
	var seen uint64
	for b, c := range h.counts {
		seen += c
		if seen >= rank && c > 0 {
			return upper(b)
		}
	}
	return 0
}

func cpuTime() (time.Duration, error) {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		return 0, err
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano()), nil
}

// gcCPU is the runtime's GC CPU estimate without idle-priority marking, which
// only uses otherwise idle processors.
func gcCPU() float64 {
	s := []metrics.Sample{
		{Name: "/cpu/classes/gc/total:cpu-seconds"},
		{Name: "/cpu/classes/gc/mark/idle:cpu-seconds"},
	}
	metrics.Read(s)
	return s[0].Value.Float64() - s[1].Value.Float64()
}

// peakRSS reads VmHWM, which unlike ru_maxrss is reset by exec.
func peakRSS() (int64, error) {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "VmHWM:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return kb * 1024, err
		}
	}
	return 0, fmt.Errorf("VmHWM not found: %w", sc.Err())
}
