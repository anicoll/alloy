// Command appendgrow is a set of append-heavy workloads for the growth
// reuse evaluation (issue #75 §10). Each workload builds one buffer per
// operation by append and consumes it. The stock variants are the only
// source; `golife reuse -growth` produces the generation-aware variant and
// -mode hand is the manual reuse reference.
//
// Workloads:
//
//	concat      predictable final size: a fixed number of fixed-size parts
//	encoder     unpredictable growth: records until a pseudo-random limit
//	logline     repeated line construction with plain appends
//	loghelper   the same line built with strconv.Append* helpers
//	retained    negative control: the previous operation's buffer is kept
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"sort"
	"strconv"
	"time"
)

func checksum(b []byte) int {
	t := len(b)
	for i, c := range b {
		t += int(c) * (i%7 + 1)
	}
	return t
}

var part = []byte("0123456789abcdefghijklmnopqrstuv")

// concat: 24 parts of 32 bytes per operation (768 bytes, known in advance).
func concat(n int) int {
	total := 0
	for r := 0; r < n; r++ {
		var buf []byte
		for p := 0; p < 24; p++ {
			buf = append(buf, part...)
		}
		total += checksum(buf)
	}
	return total
}

// encoder: record lengths follow a linear congruential generator, so the
// final size (about 0.5 to 6 KiB) is not predictable from the input.
func encoder(n int) int {
	total := 0
	state := uint32(12345)
	for r := 0; r < n; r++ {
		state = state*1664525 + 1013904223
		limit := 512 + int(state>>20)%6144
		var buf []byte
		for len(buf) < limit {
			state = state*1664525 + 1013904223
			rec := int(state>>24)%48 + 8
			buf = append(buf, part[:rec%len(part)+1]...)
			buf = append(buf, '\n')
		}
		total += checksum(buf)
	}
	return total
}

// logline: one line per operation with plain appends only.
func logline(n int) int {
	total := 0
	for r := 0; r < n; r++ {
		var buf []byte
		buf = append(buf, "level=info "...)
		buf = append(buf, "msg=request "...)
		for f := 0; f < 6; f++ {
			buf = append(buf, "key"...)
			buf = append(buf, byte('0'+f))
			buf = append(buf, '=')
			buf = append(buf, part[:8+f]...)
			buf = append(buf, ' ')
		}
		total += checksum(buf)
	}
	return total
}

// loghelper: the same line, numbers formatted with strconv.Append*.
func loghelper(n int) int {
	total := 0
	for r := 0; r < n; r++ {
		var buf []byte
		buf = append(buf, "level=info "...)
		for f := 0; f < 6; f++ {
			buf = append(buf, "key"...)
			buf = strconv.AppendInt(buf, int64(r+f), 10)
			buf = append(buf, ' ')
		}
		total += checksum(buf)
	}
	return total
}

var last []byte

// retained: each operation's buffer is kept for the next one.
func retained(n int) int {
	total := 0
	for r := 0; r < n; r++ {
		var buf []byte
		for p := 0; p < 24; p++ {
			buf = append(buf, part...)
		}
		total += checksum(buf) + len(last)
		last = buf
	}
	return total
}

// hand is the manual reference: one buffer allocated once, reset per
// operation, bounded like the generated code.
func hand(workload string, n int) int {
	total := 0
	var buf []byte
	state := uint32(12345)
	for r := 0; r < n; r++ {
		if cap(buf) > 1<<20 {
			buf = nil
		}
		buf = buf[:0]
		switch workload {
		case "concat":
			for p := 0; p < 24; p++ {
				buf = append(buf, part...)
			}
		case "encoder":
			state = state*1664525 + 1013904223
			limit := 512 + int(state>>20)%6144
			for len(buf) < limit {
				state = state*1664525 + 1013904223
				rec := int(state>>24)%48 + 8
				buf = append(buf, part[:rec%len(part)+1]...)
				buf = append(buf, '\n')
			}
		case "logline":
			buf = append(buf, "level=info "...)
			buf = append(buf, "msg=request "...)
			for f := 0; f < 6; f++ {
				buf = append(buf, "key"...)
				buf = append(buf, byte('0'+f))
				buf = append(buf, '=')
				buf = append(buf, part[:8+f]...)
				buf = append(buf, ' ')
			}
		case "loghelper":
			buf = append(buf, "level=info "...)
			for f := 0; f < 6; f++ {
				buf = append(buf, "key"...)
				buf = strconv.AppendInt(buf, int64(r+f), 10)
				buf = append(buf, ' ')
			}
		}
		total += checksum(buf)
	}
	return total
}

func main() {
	n := flag.Int("n", 200000, "operations")
	workload := flag.String("workload", "concat", "concat, encoder, logline, loghelper or retained")
	mode := flag.String("mode", "stock", "stock, or hand (manual reuse reference)")
	memprofile := flag.String("memprofile", "", "write an exact (rate 1) allocation profile and skip measurement")
	flag.Parse()
	run := map[string]func(int) int{"concat": concat, "encoder": encoder, "logline": logline, "loghelper": loghelper, "retained": retained}[*workload]
	if run == nil {
		fmt.Fprintln(os.Stderr, "unknown workload")
		os.Exit(2)
	}
	if *memprofile != "" {
		runtime.MemProfileRate = 1
		run(2000)
		f, err := os.Create(*memprofile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		runtime.GC()
		if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		f.Close()
		return
	}
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	const batch = 100
	var lat []time.Duration
	got := 0
	start := time.Now()
	for done := 0; done < *n; done += batch {
		t0 := time.Now()
		if *mode == "hand" {
			got += hand(*workload, batch)
		} else {
			got += run(batch)
		}
		lat = append(lat, time.Since(t0))
	}
	el := time.Since(start)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	runtime.ReadMemStats(&m1)
	fmt.Printf("workload=%s mode=%s n=%d %v checksum=%d allocs/op=%.2f bytes/op=%.1f gcs=%d heapSys=%dKiB batchP50=%v batchP99=%v\n",
		*workload, *mode, *n, el.Round(time.Microsecond), got,
		float64(m1.Mallocs-m0.Mallocs)/float64(*n), float64(m1.TotalAlloc-m0.TotalAlloc)/float64(*n), m1.NumGC-m0.NumGC,
		m1.HeapSys/1024, lat[len(lat)/2], lat[len(lat)*99/100])
}
