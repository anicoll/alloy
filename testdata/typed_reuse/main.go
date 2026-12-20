package main

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
)

type Record struct {
	ID   int
	Name string
	Data []byte
}

type Entry struct {
	Payload *Record
}

var sink int

//go:noinline
func decode(r *Record, in []byte) {
	r.ID = len(in)
	r.Name = string(in)
	r.Data = in
}

//go:noinline
func consume(r *Record) { sink += r.ID + len(r.Name) + len(r.Data) }

var kept []*Record

// Confined: the record never leaves the iteration.
func Confined(inputs [][]byte) {
	for _, in := range inputs {
		r := &Record{}
		decode(r, in)
		consume(r)
	}
}

// Escapes: the record is retained across iterations.
func Retained(inputs [][]byte) {
	for _, in := range inputs {
		r := &Record{}
		decode(r, in)
		kept = append(kept, r)
	}
}

// TypedSlice: a typed slice confined to the iteration.
func TypedSlice(groups [][]byte) {
	for _, g := range groups {
		items := make([]Record, len(g))
		for i := range items {
			decode(&items[i], g[i:i+1])
		}
		for i := range items {
			consume(&items[i])
		}
	}
}

type Child struct{ Name string }

type Parent struct {
	ID    int
	Child *Child
	Tags  []string
}

var keptChildren []*Child
var keptInts []*int

// ChildEscapes: the record is confined; a child it points to outlives the
// iteration. Resetting the record never touches the child, so the record is
// still reusable.
func ChildEscapes(n int) {
	for i := 0; i < n; i++ {
		p := &Parent{ID: i, Child: &Child{Name: "c"}}
		keptChildren = append(keptChildren, p.Child)
		sink += p.ID
	}
}

// InteriorEscapes: a pointer into the record's own storage survives.
func InteriorEscapes(n int) {
	for i := 0; i < n; i++ {
		p := &Parent{ID: i}
		keptInts = append(keptInts, &p.ID)
	}
}

// Returned: the record leaves through the return value.
func Returned(n int) *Parent {
	var last *Parent
	for i := 0; i < n; i++ {
		last = &Parent{ID: i}
	}
	return last
}

type Guarded struct {
	mu sync.Mutex
	n  int
}

// WithMutex: a record containing a lock is declined.
func WithMutex(n int) {
	for i := 0; i < n; i++ {
		g := &Guarded{}
		g.n = i
		sink += g.n
	}
}

type Pipe struct{ C chan int }

func WithChan(n int) {
	for i := 0; i < n; i++ {
		p := &Pipe{}
		p.C = nil
		sink += len(p.C)
	}
}

type Handle struct{ P *int }

// Finalized: a finalizer is attached to the type elsewhere in the program.
func Finalized(n int) {
	for i := 0; i < n; i++ {
		h := &Handle{}
		if h.P == nil {
			sink++
		}
	}
}

func attach() {
	h := &Handle{}
	runtime.SetFinalizer(h, func(*Handle) {})
}

type Remark struct {
	Author string
	Text   string
}

type Doc struct {
	ID      int
	Title   string
	Remarks []Remark
	Meta    map[string]string
}

// DecodeVar decodes into a variable declared in the loop.
func DecodeVar(inputs [][]byte) {
	for _, in := range inputs {
		var d Doc
		if err := json.Unmarshal(in, &d); err != nil {
			panic(err)
		}
		sink += d.ID + len(d.Remarks) + len(d.Meta)
	}
}

// DecodeLit decodes into a pointer to a literal.
func DecodeLit(inputs [][]byte) {
	for _, in := range inputs {
		d := &Doc{Title: "t"}
		if err := json.Unmarshal(in, d); err != nil {
			panic(err)
		}
		sink += d.ID + len(d.Remarks) + len(d.Title)
	}
}

type Odd struct{ raw []byte }

func (o *Odd) UnmarshalJSON(b []byte) error { o.raw = b; return nil }

type WithOdd struct {
	ID int
	O  Odd
}

// DecodeCustom: the destination has a field with its own UnmarshalJSON,
// which receives a pointer into the record and may keep it.
func DecodeCustom(inputs [][]byte) {
	for _, in := range inputs {
		var w WithOdd
		if err := json.Unmarshal(in, &w); err != nil {
			panic(err)
		}
		sink += w.ID
	}
}

func weigh(d *Doc) int {
	t := 0
	for k, v := range d.Meta {
		t += len(k) + len(v)
	}
	for i := range d.Remarks {
		t += len(d.Remarks[i].Text)
	}
	return t
}

// DecodeThenRange passes the decoded record to a function that ranges over
// its map and slice.
func DecodeThenRange(inputs [][]byte) {
	for _, in := range inputs {
		var d Doc
		if err := json.Unmarshal(in, &d); err != nil {
			panic(err)
		}
		sink += weigh(&d)
	}
}

func main() {
	attach()
	ChildEscapes(2)
	InteriorEscapes(2)
	_ = Returned(2)
	WithMutex(2)
	WithChan(2)
	Finalized(2)
	d := [][]byte{[]byte(`{"ID":1}`)}
	DecodeVar(d)
	DecodeLit(d)
	DecodeCustom(d)
	DecodeThenRange(d)
	in := [][]byte{[]byte("ab"), []byte("c")}
	Confined(in)
	Retained(in)
	TypedSlice(in)
	fmt.Println(sink, len(kept))
}
