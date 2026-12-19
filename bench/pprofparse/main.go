// Command pprofparse is the pinned public Go workload: it parses a
// deterministic pprof profile with github.com/google/pprof/profile at the
// version pinned in go.mod. All hot allocations are inside the library, so
// it measures what ownership analysis of the application alone can see; the
// workload code itself offers no reuse pattern, and only the stock and
// GC-tuned configurations apply.
package main

import (
	"flag"
	"fmt"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/bench/internal/measure"
)

func buildProfile(seed int64) []byte {
	r := measure.NewRand(seed)
	p := &profile.Profile{
		SampleType: []*profile.ValueType{{Type: "alloc_objects", Unit: "count"}, {Type: "alloc_space", Unit: "bytes"}},
		PeriodType: &profile.ValueType{Type: "space", Unit: "bytes"}, Period: 524288,
	}
	var fns []*profile.Function
	for i := 0; i < 120; i++ {
		fn := &profile.Function{ID: uint64(i + 1), Name: fmt.Sprintf("example.com/pkg%d.Func%d", i%12, i), Filename: fmt.Sprintf("file%d.go", i%30)}
		fns = append(fns, fn)
		p.Function = append(p.Function, fn)
	}
	var locs []*profile.Location
	for i := 0; i < 300; i++ {
		loc := &profile.Location{ID: uint64(i + 1), Address: 0x400000 + uint64(i)*16, Line: []profile.Line{{Function: fns[r.Next()%uint64(len(fns))], Line: int64(1 + r.Next()%400)}}}
		locs = append(locs, loc)
		p.Location = append(p.Location, loc)
	}
	for i := 0; i < 1500; i++ {
		s := &profile.Sample{Value: []int64{int64(1 + r.Next()%100), int64(16 + r.Next()%65536)}}
		for d := 0; d < 3+int(r.Next()%10); d++ {
			s.Location = append(s.Location, locs[r.Next()%uint64(len(locs))])
		}
		p.Sample = append(p.Sample, s)
	}
	var buf bytesBuffer
	if err := p.Write(&buf); err != nil {
		panic(err)
	}
	return buf.b
}

type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }

func main() {
	f := measure.Register()
	flag.Parse()
	if f.Mode != "stock" {
		panic("pprofparse has no hand-reuse variant: its allocations are inside the library")
	}
	data := buildProfile(f.Seed)
	measure.Run("pprofparse", f, func(int) {
		p, err := profile.ParseData(data)
		if err != nil {
			panic(err)
		}
		var total int64
		for _, s := range p.Sample {
			total += s.Value[1]
		}
		measure.Mix(uint64(total) + uint64(len(p.Location)))
	})
}
