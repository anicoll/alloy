package reusecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

// Functions that once gave a false report, or none. "want" marks a definite
// finding, "maybe" a possible one, and "gap" a call that is not followed.
const regressSource = `package p

import (
	"bytes"
	"io"
	"log"
	"strconv"
	"sync"
)

type buf struct{ b []byte }

var (
	pool = sync.Pool{New: func() any { return new(buf) }}
	sink any
	hook func(*buf)
	out  chan []byte
	quit chan int
)

type keeper interface{ Keep(*buf) }

func unknownFunc() {
	b := pool.Get().(*buf)
	hook(b) // gap
	pool.Put(b)
}

func unknownMethod(k keeper) {
	b := pool.Get().(*buf)
	k.Keep(b) // gap
	pool.Put(b)
}

func unknownRunner(run func(func())) {
	b := pool.Get().(*buf)
	run(func() { b.b = nil }) // gap
	pool.Put(b)
}

func maybePut(done bool) int {
	b := pool.Get().(*buf)
	if done {
		pool.Put(b)
	}
	return len(b.b) // maybe use_after_put
}

func putOnEachWay(done bool) int {
	b := pool.Get().(*buf)
	if done {
		pool.Put(b)
		return 0
	}
	n := len(b.b)
	pool.Put(b)
	return n
}

func putBeforePanic(bad bool) int {
	b := pool.Get().(*buf)
	if bad {
		pool.Put(b)
		panic("bad")
	}
	return len(b.b)
}

func putInRecover() (n int) {
	b := pool.Get().(*buf)
	defer func() {
		if e := recover(); e != nil {
			pool.Put(b)
		}
	}()
	n = len(b.b)
	pool.Put(b)
	return n
}

func sendOrPut() {
	b := pool.Get().(*buf)
	select {
	case out <- b.b:
	case <-quit:
		pool.Put(b)
	}
}

type stream struct{ b []byte }

func (s *stream) Read(p []byte) (int, error) { return copy(p, s.b), io.EOF }

var streams = sync.Pool{New: func() any { return new(stream) }}

func closeStream(r io.Reader) {
	if c, ok := r.(io.Closer); ok {
		c.Close() // gap
	}
	if s, ok := r.(*stream); ok {
		s.b = nil
		streams.Put(s)
	}
}

type response struct {
	body io.Reader
	n    int
}

func (r *response) close() {
	if r.body == nil {
		return
	}
	closeStream(r.body) // gap
	r.body = nil
}

func closeTwice(r *response) {
	if r.n > 3 {
		r.close() // gap
	}
	r.close()
}

type holder struct{ b *buf }

func (h *holder) release() {
	if h.b != nil {
		pool.Put(h.b)
		h.b = nil
	}
}

func releaseTwice() {
	h := &holder{b: pool.Get().(*buf)}
	defer h.release()
	h.release()
}

type swap struct{ b *buf }

func (s *swap) next() {
	old := s.b
	s.b = pool.Get().(*buf)
	pool.Put(old)
}

func swapTwice(s *swap) {
	s.next()
	s.next()
}

/* The elements of a slice are one object, so this report is false. */
func eachItsOwn(n int) {
	var all []*buf
	for range n {
		all = append(all, pool.Get().(*buf))
	}
	for _, b := range all {
		pool.Put(b) // maybe double_put
	}
}

func loggerKeeps() *log.Logger {
	w := buffers.Get().(*bytes.Buffer)
	l := log.New(w, "", 0) // gap
	buffers.Put(w)
	return l // maybe returned_after_put
}

var buffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func appended(n int) []byte {
	b := pool.Get().(*buf)
	x := strconv.AppendInt(b.b[:0], int64(n), 10)
	pool.Put(b)
	return x // maybe returned_after_put
}

func appendedString(n int) string {
	b := pool.Get().(*buf)
	x := string(strconv.AppendInt(b.b[:0], int64(n), 10))
	pool.Put(b)
	return x
}

func kept() {
	b := pool.Get().(*buf)
	sink = b // want escaped_before_put
	pool.Put(b)
}

type names struct{ b []byte }

func (n *names) set(s string) []byte {
	n.b = append(n.b[:0], s...)
	return n.b
}

func setTwice(n *names) string {
	x := string(n.set("alice"))
	return x + string(n.set("bob"))
}

/* The reads stay ahead of the writes, so this report is false. */
func inPlace(x []int) []int {
	orig := x
	x = x[:0] // maybe stale_reuse
	for _, v := range orig {
		if v > 0 {
			x = append(x, v)
		}
	}
	return x
}

/* All elements are one place, so this report is false. */
func otherElement() {
	m := map[string]*buf{}
	m["a"] = pool.Get().(*buf)
	m["b"] = pool.Get().(*buf)
	pool.Put(m["a"])
	m["b"].b = nil // maybe use_after_put
}

func givenAndPut(b *bytes.Buffer, k interface{ Keep([]byte) }) {
	k.Keep(b.Bytes()) // gap
	buffers.Put(b)
}

func givenAndPutByFunc(b *bytes.Buffer, keep func([]byte)) {
	keep(b.Bytes()) // gap
	buffers.Put(b)
}

func putElement(h struct{ all []*buf }) {
	pool.Put(h.all[0]) // gap
	h.all[0].b = nil
}

func twice(yield func(int) bool) {
	yield(1)
	yield(2)
}

func putInGoroutine() int {
	b := pool.Get().(*buf)
	go func() { pool.Put(b); quit <- 1 }() // gap
	<-quit
	return len(b.b)
}

func putInRange() {
	b := pool.Get().(*buf)
	for range twice { // gap
		pool.Put(b)
	}
}
`

func TestRegressions(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module p\n\ngo 1.24\n", "p.go": regressSource} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	rep := Check(prog)
	line := func(pos string) string { return strings.Split(pos[strings.LastIndex(pos, "p.go"):], ":")[1] }
	var got, want []string
	possible := 0
	for _, f := range rep.Findings {
		word := map[string]string{Definite: "want", Possible: "maybe"}[f.Confidence]
		if f.Confidence == Possible {
			possible++
		}
		got = append(got, line(f.Position)+" "+word+" "+f.Code)
	}
	for _, g := range rep.Gaps {
		got = append(got, line(g.Position)+" gap")
	}
	for i, l := range strings.Split(regressSource, "\n") {
		if _, mark, ok := strings.Cut(l, "// "); ok {
			want = append(want, fmt.Sprint(i+1, " ", mark))
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if rep.Result != ResultFindings || rep.Possible != possible {
		t.Errorf("result %s with %d possible, want %s with %d", rep.Result, rep.Possible, ResultFindings, possible)
	}
}
