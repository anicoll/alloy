package main

import "fmt"

type S struct {
	n    int
	b    []byte
	p    *[]byte
	next *S
	a    [2][]byte
	q    *byte
	x    [4]byte
	l    [][]byte
	m    map[int][]byte
}
type L []L
type Box[T any] struct{ v T }

func (b *Box[T]) Get() T  { return b.v }
func (b *Box[T]) Set(v T) { b.v = v }

var (
	I   int
	gB  []byte
	gPS *S
	gPB *[]byte
)

func id[T any](x T) T      { return x }
func ref[T any](x T) *T    { return &x }
func deref[T any](p *T) T  { return *p }
func set[T any](p *T, v T) { *p = v }
func swap[T any](a, b *T)  { *a, *b = *b, *a }
func pick[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}
func first(x [][]byte) []byte {
	if len(x) > 0 {
		return x[0]
	}
	return nil
}
func fill(b []byte, k int) {
	for i := range b {
		b[i] = byte(k*5 + i + 1)
	}
}
func remake[T any](k *[]T, n int) []T {
	if cap(*k) < n {
		*k = make([]T, n, n+8)
	}
	*k = (*k)[:n]
	clear(*k)
	return (*k)[:n:n]
}

type H struct {
	z, n int
	s, c uint64
}

func (h *H) w(v uint64) { h.s = (h.s ^ v) * 1099511628211 }
func (h *H) end(k int) {
	r := recover()
	s := ""
	if r != nil {
		s = "P"
	}
	gB, gPS, gPB = nil, nil, nil
	fmt.Println(k, h.s, I, s)
}
func (h *H) G(b []byte) {
	h.w(uint64(len(b)))
	for _, c := range b {
		h.w(uint64(c))
	}
}
func (h *H) B(b []byte, d int) {
	h.w(uint64(len(b)))
	if b == nil {
		h.w(77)
	}
	for i, c := range b {
		if i > 40 {
			break
		}
		h.w(uint64(c))
	}
}
func (h *H) Y(p *byte, d int) {
	if p != nil {
		h.w(uint64(*p) + 1)
	}
}
func (h *H) PB(p *[]byte, d int) {
	if p != nil {
		h.w(5)
		h.B(*p, d)
	}
}
func (h *H) PPB(p **[]byte, d int) {
	if p != nil {
		h.w(6)
		h.PB(*p, d)
	}
}
func (h *H) PS(p *S, d int) {
	if p == nil {
		return
	}
	h.w(uint64(p.n) + 9)
	h.B(p.b, d)
	h.PB(p.p, d)
	h.B(p.a[0], d)
	h.B(p.a[1], d)
	h.Y(p.q, d)
	h.w(uint64(p.x[0]) + uint64(p.x[1])<<8 + uint64(p.x[2])<<16)
	h.LB(p.l, d)
	h.B(p.m[0], d)
	h.ps1(p.next, d-1)
}
func (h *H) ps1(p *S, d int) {
	if p == nil {
		return
	}
	h.w(uint64(p.n) + 9)
	h.B(p.b, d)
	h.PB(p.p, d)
	h.B(p.a[0], d)
	h.B(p.a[1], d)
	h.Y(p.q, d)
	h.w(uint64(p.x[0]) + uint64(p.x[1])<<8 + uint64(p.x[2])<<16)
	h.LB(p.l, d)
	h.B(p.m[0], d)
	h.ps2(p.next, d-1)
}
func (h *H) ps2(p *S, d int) {
	if p == nil {
		return
	}
	h.w(uint64(p.n) + 9)
	h.B(p.b, d)
	h.PB(p.p, d)
	h.B(p.a[0], d)
	h.B(p.a[1], d)
	h.Y(p.q, d)
	h.w(uint64(p.x[0]) + uint64(p.x[1])<<8 + uint64(p.x[2])<<16)
	h.LB(p.l, d)
	h.B(p.m[0], d)
}
func (h *H) S(p S, d int) { h.PS(&p, d) }
func (h *H) PPS(p **S, d int) {
	if p != nil {
		h.w(8)
		h.PS(*p, d)
	}
}
func (h *H) LS(p []*S, d int) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 6 {
			h.PS(x, d-1)
		}
	}
}
func (h *H) VS(p []S, d int) {
	h.w(uint64(len(p)))
	for i := range p {
		if i < 6 {
			h.PS(&p[i], d-1)
		}
	}
}
func (h *H) LB(p [][]byte, d int) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 6 {
			h.B(x, d)
		}
	}
}
func (h *H) A(p [2][]byte, d int) { h.B(p[0], d); h.B(p[1], d) }
func (h *H) PA(p *[2][]byte, d int) {
	if p != nil {
		h.B(p[0], d)
		h.B(p[1], d)
	}
}
func (h *H) MB(p map[int][]byte, d int) { h.w(uint64(len(p))); h.B(p[0], d) }
func (h *H) MS(p map[int]*S, d int)     { h.w(uint64(len(p))); h.PS(p[0], d) }
func (h *H) LY(p []*byte, d int) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 6 {
			h.Y(x, d)
		}
	}
}
func (h *H) LPB(p []*[]byte, d int) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 6 {
			h.PB(x, d)
		}
	}
}
func (h *H) BX(p Box[[]byte], d int) { h.B(p.v, d) }
func (h *H) PBX(p *Box[[]byte], d int) {
	if p != nil {
		h.B(p.v, d)
	}
}
func (h *H) BS(p Box[*S], d int) { h.PS(p.v, d) }
func (h *H) PBS(p *Box[*S], d int) {
	if p != nil {
		h.PS(p.v, d)
	}
}
func (h *H) A4(p *[4]byte, d int) {
	if p != nil {
		h.w(uint64(p[0]) + uint64(p[1])<<8 + uint64(p[3])<<16)
	}
}
func (h *H) L(p L, d int) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 4 {
			h.l1(x)
		}
	}
}
func (h *H) l1(p L) {
	h.w(uint64(len(p)))
	for i, x := range p {
		if i < 4 {
			h.w(uint64(len(x)))
			for _, y := range x {
				h.w(uint64(len(y)))
			}
		}
	}
}
func (h *H) PL(p *L, d int) {
	if p != nil {
		h.L(*p, d)
	}
}
func (h *H) F(f func() []byte, d int) {
	if f != nil {
		h.B(f(), d)
	}
}
func mkS(k int) *S {
	return &S{n: k, b: mkB(k), p: ref(mkB(k + 1)), next: &S{n: k + 1, b: mkB(k), p: ref(mkB(k)), next: &S{n: k}}, a: [2][]byte{mkB(k + 2), mkB(k + 3)},
		q: &mkB(k)[0], l: [][]byte{mkB(k + 4), mkB(k + 5)}, m: map[int][]byte{0: mkB(k)}}
}
func mkB(k int) []byte { return []byte{byte(k), 1, 2, 3, 4, 5} }
func (h *H) PPPS(p ***S, d int) {
	if p != nil {
		h.PPS(*p, d)
	}
}
func f21h0(p0 []byte) {
	var v1 []byte
	if I == 2 {
		(*ref(deref(ref((&v1))))) = ref(p0)
	} else {
		v2 := (*ref((&gB)))
		_ = v2
	}
}
func f21h1(p0 []byte, p1 []byte, p2 *[]byte, d int) []byte {
	(*id((&gPS))) = ref((*gPS))
	f21h0(f21h1(f21h1((*(*ref((&p1)))), (*p2)[0:], gPB, d-1), pick(I%3 == 0, (*gPB), deref((&p0))), (*ref((&p0))), d-1))
	return p1[:2]
}
func f21h2(p0 []byte, p1 **[]byte, p2 **[]byte, d int) {
	var v4 []byte
	_ = v4
}
func f21h3(p0 []byte) []byte {
	var v6 []byte
	_ = v6
	if len(p0) > 2 && len(gB) > 0 && id(gPS) != nil && id(gPS).p != nil && id(ref(gPB)) != nil && (*id(ref(gPB))) != nil && I > 3 {
	}
	return p0
}
func f21(h *H) {
	var o0 []byte = mkB(108)
	var o1 [][]byte = [][]byte{mkB(75), mkB(8)}
	var g []byte
	var v7 []byte
	if I%3 == 0 {
		var v8 []byte
		_ = v8
	} else {
		if len(v7) > 1 && len(o1) > 1 {
		}
		f21h2(v7, ref((&o0)), ref((&o0)), 1)
	}
	var v9 []byte
	_ = v9
	h.G(g)
	h.B(v7, 2)
}
func cohort() {
	n := 3
	for i := range 4 {
		x := make([]byte, n+i)
		y := make([]byte, n)
		x[0], y[0] = 1, 2
		println(total(x), total(y))
	}
}

func main() { cohort(); run21() }
func run21() { h := &H{z: 6, n: 5}; defer h.end(21); f21(h) }
func total(b []byte) int { t := 0; for _, x := range b { t += int(x) }; return t }
