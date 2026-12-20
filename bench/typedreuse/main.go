// Command typedreuse is the typed-reuse evaluation corpus (issue #78 §10).
// Every operation is a batch of 100 loop iterations, so the allocation under
// test sits in a loop body; latency percentiles are per batch and the
// counters are per batch (divide by 100 for per iteration).
//
// Stage A, simple records decoded into a loop-local destination: scalars,
// strings, slices, pointers. Stage B, aggregates: nested records with a
// child slice and map, and a typed slice of pointer-containing elements.
// Modes: stock (as written) and hand (manual typed reuse: one hoisted
// variable reset by assignment, slice capacity kept and cleared). The
// generated variant is the stock source rewritten by golife reuse -typed.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"runtime"

	"github.com/anicoll/alloy/bench/internal/measure"
)

const batch = 100

type recScalar struct {
	A, B, C int
	D       float64
	E       bool
}

type recStrings struct{ Name, Title, Text string }

type recSlices struct {
	IDs   []int
	Names []string
}

type label struct{ S string }

type recPtrs struct {
	Next  *recScalar
	Label *label
}

type remark struct {
	Author string
	Text   string
	Score  *int
}

type doc struct {
	ID      int
	Title   string
	Remarks []remark
	Meta    map[string]string
}

type node struct {
	Name  string
	Child *remark
	Tags  []string
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func main() {
	f := measure.Register()
	workload := flag.String("workload", "recstrings", "recscalar, recstrings, recslices, recptrs, nested, typedslice or stackrec")
	retention := flag.Bool("retention", false, "print the live heap after the work and a forced collection instead of timing it")
	flag.Parse()
	if f.Mode != "stock" && f.Mode != "hand" {
		panic("mode must be stock or hand")
	}
	hand := f.Mode == "hand"
	r := measure.NewRand(f.Seed)
	var op func(int)
	switch *workload {
	case "recscalar":
		data := mustJSON(recScalar{A: 1, B: 2, C: 3, D: 4.5, E: true})
		op = func(int) { decodeScalar(data, hand) }
	case "recstrings":
		data := mustJSON(recStrings{Name: "a name", Title: "a title", Text: "some deterministic text"})
		op = func(int) { decodeStrings(data, hand) }
	case "recslices":
		data := mustJSON(recSlices{IDs: []int{1, 2, 3, 4, 5, 6, 7, 8}, Names: []string{"a", "b", "c", "d"}})
		op = func(int) { decodeSlices(data, hand) }
	case "recptrs":
		s := recScalar{A: 7}
		data := mustJSON(recPtrs{Next: &s, Label: &label{S: "x"}})
		op = func(int) { decodePtrs(data, hand) }
	case "nested":
		d := doc{ID: int(r.Next() % 1000), Title: "bounded ownership", Meta: map[string]string{"lane": "eval", "kind": "nested"}}
		for i := 0; i < 20; i++ {
			sc := i
			d.Remarks = append(d.Remarks, remark{Author: fmt.Sprintf("user-%d", i%7), Text: "deterministic payload", Score: &sc})
		}
		data := mustJSON(d)
		op = func(int) { decodeNested(data, hand) }
	case "typedslice":
		shared := make([]remark, 8)
		sizes := make([]int, 64)
		for i := range sizes {
			sizes[i] = int(r.Next() % 48)
		}
		op = func(i int) { buildNodes(sizes, shared, i, hand) }
	case "stackrec":
		// Negative control: the record never escapes, so stock Go already
		// keeps it on the stack and there is nothing to reuse.
		op = func(i int) { stackRec(i) }
	default:
		panic("unknown workload " + *workload)
	}
	if *retention {
		// Live heap after the work is done and a forced collection: what the
		// reuse keeps reachable, independent of how many operations ran.
		for i := 0; i < f.Ops; i++ {
			op(i)
		}
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		fmt.Printf("{\"workload\":%q,\"mode\":%q,\"ops\":%d,\"live_after_drain_bytes\":%d,\"heap_inuse_bytes\":%d}\n", *workload, f.Mode, f.Ops, m.HeapAlloc, m.HeapInuse)
		return
	}
	measure.Run(*workload, f, op)
}

func decodeScalar(data []byte, hand bool) {
	if hand {
		var r recScalar
		for k := 0; k < batch; k++ {
			r = recScalar{}
			if err := json.Unmarshal(data, &r); err != nil {
				panic(err)
			}
			measure.Mix(uint64(r.A + r.B + r.C))
		}
		return
	}
	for k := 0; k < batch; k++ {
		var r recScalar
		if err := json.Unmarshal(data, &r); err != nil {
			panic(err)
		}
		measure.Mix(uint64(r.A + r.B + r.C))
	}
}

func decodeStrings(data []byte, hand bool) {
	if hand {
		var r recStrings
		for k := 0; k < batch; k++ {
			r = recStrings{}
			if err := json.Unmarshal(data, &r); err != nil {
				panic(err)
			}
			measure.Mix(uint64(len(r.Name) + len(r.Title) + len(r.Text)))
		}
		return
	}
	for k := 0; k < batch; k++ {
		var r recStrings
		if err := json.Unmarshal(data, &r); err != nil {
			panic(err)
		}
		measure.Mix(uint64(len(r.Name) + len(r.Title) + len(r.Text)))
	}
}

func decodeSlices(data []byte, hand bool) {
	if hand {
		var r recSlices
		for k := 0; k < batch; k++ {
			ids, names := r.IDs, r.Names
			clear(ids[:cap(ids)])
			clear(names[:cap(names)])
			r = recSlices{}
			r.IDs, r.Names = ids[:0], names[:0]
			if err := json.Unmarshal(data, &r); err != nil {
				panic(err)
			}
			measure.Mix(uint64(len(r.IDs) + len(r.Names)))
		}
		return
	}
	for k := 0; k < batch; k++ {
		var r recSlices
		if err := json.Unmarshal(data, &r); err != nil {
			panic(err)
		}
		measure.Mix(uint64(len(r.IDs) + len(r.Names)))
	}
}

func decodePtrs(data []byte, hand bool) {
	if hand {
		var r recPtrs
		for k := 0; k < batch; k++ {
			r = recPtrs{}
			if err := json.Unmarshal(data, &r); err != nil {
				panic(err)
			}
			measure.Mix(uint64(r.Next.A + len(r.Label.S)))
		}
		return
	}
	for k := 0; k < batch; k++ {
		var r recPtrs
		if err := json.Unmarshal(data, &r); err != nil {
			panic(err)
		}
		measure.Mix(uint64(r.Next.A + len(r.Label.S)))
	}
}

func decodeNested(data []byte, hand bool) {
	if hand {
		var d doc
		for k := 0; k < batch; k++ {
			keep := d.Remarks
			clear(keep[:cap(keep)])
			d = doc{}
			d.Remarks = keep[:0]
			if err := json.Unmarshal(data, &d); err != nil {
				panic(err)
			}
			t := d.ID + len(d.Meta)
			for i := range d.Remarks {
				t += len(d.Remarks[i].Author) + len(d.Remarks[i].Text) + *d.Remarks[i].Score
			}
			measure.Mix(uint64(t))
		}
		return
	}
	for k := 0; k < batch; k++ {
		var d doc
		if err := json.Unmarshal(data, &d); err != nil {
			panic(err)
		}
		t := d.ID + len(d.Meta)
		for i := range d.Remarks {
			t += len(d.Remarks[i].Author) + len(d.Remarks[i].Text) + *d.Remarks[i].Score
		}
		measure.Mix(uint64(t))
	}
}

func buildNodes(sizes []int, shared []remark, op int, hand bool) {
	if hand {
		var buf []node
		used := 0
		for k := 0; k < batch; k++ {
			n := sizes[(op*batch+k)%len(sizes)]
			clear(buf[:used])
			used = 0
			var ns []node
			if n > 0 && n <= cap(buf) {
				ns = buf[:n:n]
				used = n
			} else {
				ns = make([]node, n)
				if n > 0 {
					buf, used = ns, n
				}
			}
			t := 0
			for j := range ns {
				ns[j].Name = "n"
				ns[j].Child = &shared[j%len(shared)]
				t += len(ns[j].Name)
			}
			measure.Mix(uint64(len(ns) + t))
		}
		return
	}
	for k := 0; k < batch; k++ {
		n := sizes[(op*batch+k)%len(sizes)]
		ns := make([]node, n)
		t := 0
		for j := range ns {
			ns[j].Name = "n"
			ns[j].Child = &shared[j%len(shared)]
			t += len(ns[j].Name)
		}
		measure.Mix(uint64(len(ns) + t))
	}
}

//go:noinline
func sumRec(r *recScalar) int { return r.A + r.B + r.C }

func stackRec(op int) {
	for k := 0; k < batch; k++ {
		r := &recScalar{A: k, B: op, C: 3}
		measure.Mix(uint64(sumRec(r)))
	}
}
