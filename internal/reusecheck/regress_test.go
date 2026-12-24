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

/* Like a reader that swaps its buffer when it is full. The report is false. */
type chunks struct {
	b    *buf
	r, w int
}

func (c *chunks) next(in io.Reader, n int) ([]byte, error) {
	if c.r == c.w {
		pool.Put(c.b)
		c.b = pool.Get().(*buf)
		c.r, c.w = 0, 0
	}
	if len(c.b.b)-c.w < n {
		old := c.b
		c.b = pool.Get().(*buf)
		copy(c.b.b, old.b[c.r:c.w])
		pool.Put(old)
	}
	k, err := io.ReadAtLeast(in, c.b.b[c.w:], n)
	c.w += k
	return c.b.b[:n], err
}

func (c *chunks) until(in io.Reader, stop byte) error {
	for {
		x, err := c.next(in, 1)
		if err != nil || x[0] == stop { // maybe use_after_put
			return err
		}
	}
}

func readChunks(c *chunks, in io.Reader) error {
	if err := c.until(in, 1); err != nil {
		return err
	}
	return c.until(in, 2) // gap
}

func take(n int) *[]byte {
	if n > 64 {
		b := make([]byte, n)
		return &b
	}
	return slices.Get().(*[]byte)
}

func give(b *[]byte) {
	if cap(*b) <= 64 {
		slices.Put(b)
	}
}

type reader struct {
	b    *[]byte
	r, w int
}

func (c *reader) next(in io.Reader, n int) (byte, error) {
	if c.r == c.w {
		give(c.b)
		c.b = take(n)
		c.r, c.w = 0, 0
	}
	k, err := io.ReadAtLeast(in, (*c.b)[c.w:], n)
	c.w += k
	return (*c.b)[0], err
}

func (c *reader) until(in io.Reader, stop byte) error {
	for {
		x, err := c.next(in, int(stop))
		if err != nil || x == stop {
			return err
		}
	}
}

func readTwice(c *reader, in io.Reader) error {
	if err := c.until(in, 1); err != nil {
		return err
	}
	return c.until(in, 2)
}

type window struct{ b []byte }

func (w *window) refill(in io.Reader) error {
	slices.Put(&w.b) // gap
	w.b = *slices.Get().(*[]byte)
	_, err := io.ReadFull(in, w.b)
	return err
}

func refillTwice(w *window, in io.Reader) error {
	if err := w.refill(in); err != nil {
		return err
	}
	return w.refill(in)
}

var slices = sync.Pool{New: func() any { b := make([]byte, 64); return &b }}

/* In the functions with both, b is not the one that goes back. */
type both struct{ a, b *buf }

func getBuf() *buf  { return pool.Get().(*buf) }
func putBuf(b *buf) { pool.Put(b) }

func copyOfBoth() {
	s := both{a: getBuf(), b: getBuf()}
	u := s
	putBuf(u.a)
	u.b.b = nil // maybe use_after_put
}

func makeBoth() both { return both{a: getBuf(), b: getBuf()} }

func resultBoth() {
	s := makeBoth()
	putBuf(s.a)
	s.b.b = nil // maybe use_after_put
}

func paramBoth(s both) {
	putBuf(s.a)
	s.b.b = nil // maybe use_after_put
}

func eitherWay(turn bool) (*buf, *buf) {
	x, y := getBuf(), getBuf()
	if turn {
		return y, x
	}
	return x, y
}

func twoResults(turn bool) {
	a, b := eitherWay(turn)
	putBuf(a)
	b.b = nil // maybe use_after_put
}

func arrayOfBoth() {
	var x, y *buf
	for i, v := range [2]*buf{getBuf(), getBuf()} {
		if i == 0 {
			x = v
		} else {
			y = v
		}
	}
	putBuf(x)
	y.b = nil // maybe use_after_put
}

type owner struct{ s both }

func fieldOfBoth(h *owner) {
	h.s = both{a: getBuf(), b: getBuf()} // maybe escaped_before_put
	putBuf(h.s.a)
	h.s.a = nil
	h.s.b.b = nil // maybe use_after_put
}

func holderKept(h *holder, k interface{ Keep(*holder) }) {
	k.Keep(h) // gap
	pool.Put(h.b)
}

func filledHolderKept(h *holder, keep func(*holder)) {
	h.b = pool.Get().(*buf)
	keep(h) // gap
	pool.Put(h.b) // gap
}

func getOrMake() int {
	b, _ := pool.Get().(*buf)
	if b == nil {
		b = new(buf)
	}
	pool.Put(b)
	return len(b.b) // want use_after_put
}

func turned(turn bool) int {
	x, y := getBuf(), getBuf()
	if turn {
		x, y = y, x
	}
	putBuf(x)
	n := len(y.b) // maybe use_after_put
	putBuf(y) // maybe double_put
	return n
}

/* Two buffers that change places are never the same one. */
func swapped(n int) byte {
	front, back := make([]byte, 8), make([]byte, 8)
	for range n {
		front, back = back, front
	}
	w := pool.Get().(*buf)
	w.b = back
	pool.Put(w)
	return front[0] // maybe use_after_put
}

func swappedWrappers(lines []string) {
	cur, next := getBuf(), getBuf()
	for _, l := range lines {
		next.b = append(next.b[:0], l...)
		cur, next = next, cur
	}
	pool.Put(next)
	if n := len(cur.b); n > 0 { // maybe use_after_put
		cur.b[0] = 'x'
	}
}

type double struct{ cur, spare []byte }

func (d *double) turn() { d.cur, d.spare = d.spare, d.cur }

func swappedFields(d *double, n int) byte {
	for range n {
		d.turn()
	}
	w := pool.Get().(*buf)
	w.b = d.spare
	pool.Put(w)
	return d.cur[0]
}

func putHeld(h *holder, b *buf) { pool.Put(h.b) }

func otherArgument(turn bool) {
	x, y := getBuf(), getBuf()
	if turn {
		x, y = y, x
	}
	h := &holder{b: x}
	putHeld(h, y)
	y.b = nil // maybe use_after_put
}

func grown() []byte {
	b := buffers.Get().(*bytes.Buffer)
	b.Reset()
	b.WriteString("alice")
	x := b.Bytes()
	buffers.Put(b)
	return x // want returned_after_put
}

/* Below some depth the places have one name: big is not small. */
type level4 struct{ big, small *buf }
type level3 struct{ l *level4 }
type level2 struct{ l *level3 }
type level1 struct{ l *level2 }
type level0 struct{ l *level1 }

func putSmall(l *level2) {
	l.l.l.big.b = nil
	pool.Put(l.l.l.small)
}
func useBig(l *level2) { l.l.l.big.b = nil }

func deep(l *level0) {
	putSmall(l.l.l)
	useBig(l.l.l) // maybe use_after_put
}

func deeper(l *level0) {
	pool.Put(l.l.l.l.l.small) // gap
}

func putFromMap(m map[string]*buf) {
	pool.Put(m["a"]) // gap
	m["a"].b = nil
}

func putAllOfMap(m map[string]*buf) {
	for _, b := range m {
		pool.Put(b) // maybe double_put // gap
		b.b = nil // maybe use_after_put
	}
}

func inRangeBody(all func(func(*buf) bool)) {
	for b := range all { // gap
		pool.Put(b)
		b.b = nil // want use_after_put
	}
}

func putFromArray(a [2]*buf) {
	pool.Put(a[0])
	a[0].b = nil // maybe use_after_put
}

func (h *holders) at() *buf { return h.all[0] }

type holders struct{ all []*buf }

func putFromAccessor(h *holders) {
	pool.Put(h.at()) // gap
	h.at().b = nil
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
		for _, mark := range strings.Split(l, "// ")[1:] {
			want = append(want, fmt.Sprint(i+1, " ", strings.TrimSpace(mark)))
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
