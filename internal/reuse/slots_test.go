package reuse

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/slotgen"
)

const slotProgram = `package main

import (
	"fmt"
	"runtime"
)

func touch(d []byte) {
	if len(d) > 0 {
		d[0] = 7
	}
}

func scribble(d []byte, seed int) {
	for i := 0; i < len(d)/2+1 && i < len(d); i++ {
		d[i] = byte(seed + i + 1)
	}
}

func fill(d []byte, seed int) {
	for i := range d {
		d[i] = byte(seed + i)
	}
}

// ---- eligible: fresh copy, fully overwritten.

type Copying struct{ slots [8][]byte }

func (c *Copying) PutCopy(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Copying) SumCopy(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

// ---- eligible: only part of the value is written; the rest must be zero.

type Partial struct{ slots [8][]byte }

func (c *Partial) PutPartial(i, n int, in []byte) {
	d := make([]byte, n)
	copy(d, in)
	c.slots[i] = d
}

func (c *Partial) HashPartial(i int) int {
	h := len(c.slots[i])
	for k, b := range c.slots[i] {
		h = h*31 + int(b)*(k+1)
	}
	return h
}

func (c *Partial) DumpPartial(i int) string {
	s := ""
	for _, b := range c.slots[i] {
		s += fmt.Sprint(int(b), ",")
	}
	return s
}

// ---- eligible: an out-of-range index must still panic at the store, after
// the statement in between has run.

var ticks int

func bump(d []byte) { ticks += len(d) + 1 }

type Ordered struct{ slots [8][]byte }

func (c *Ordered) PutOrdered(i, n int, in []byte) {
	d := make([]byte, n)
	copy(d, in)
	c.slots[i] = d
}

func (c *Ordered) LenOrdered(i int) int { return len(c.slots[i]) }

func tryOrdered(c *Ordered, i, n int, in []byte) (msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	c.PutOrdered(i, n, in)
	return "ok"
}

// ---- eligible: a package-level table.

var table [4][]byte

func PutTable(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	table[i] = d
}

func SumTable(i int) int { return len(table[i]) }

// ---- rejected: a reader returns the slot.

type Returning struct{ slots [8][]byte }

func (c *Returning) PutRet(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Returning) GetRet(i int) []byte { return c.slots[i] }

// ---- rejected: capacity of a slot is observed.

type Capped struct{ slots [8][]byte }

func (c *Capped) PutCap(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Capped) CapCap(i int) int { return cap(c.slots[i]) }

// ---- rejected: the old value is used after a call that replaces it.

type Surviving struct{ slots [8][]byte }

func (c *Surviving) PutSurv(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Surviving) ReplaceSurv(i int, in []byte) int {
	old := c.slots[i]
	c.PutSurv(i, in)
	t := 0
	for _, b := range old {
		t += int(b)
	}
	return t
}

// ---- rejected: borrowed input.

type Borrowing struct{ slots [8][]byte }

func (c *Borrowing) PutBorrow(i int, in []byte) { c.slots[i] = in }

func (c *Borrowing) LenBorrow(i int) int { return len(c.slots[i]) }

// ---- rejected: a call between allocation and store may panic.

type Bumping struct{ slots [8][]byte }

func (c *Bumping) PutBump(i, n int) {
	d := make([]byte, n)
	bump(d)
	c.slots[i] = d
}

func (c *Bumping) LenBump(i int) int { return len(c.slots[i]) }

// ---- rejected: a call between allocation and store reads the container.

type Reading struct{ slots [8][]byte }

func (c *Reading) mix(d []byte, i int) {
	for k := range d {
		if len(c.slots[i]) > k {
			d[k] = c.slots[i][k] + 1
		}
	}
}

func (c *Reading) PutRead(i, n int) {
	d := make([]byte, n)
	c.mix(d, i)
	c.slots[i] = d
}

func (c *Reading) DumpRead(i int) string {
	s := ""
	for _, b := range c.slots[i] {
		s += fmt.Sprint(int(b), ",")
	}
	return s
}

func sizes() []int {
	var s []int
	for r := 0; r < 400; r++ {
		n := (r * 7) % 13
		switch {
		case r%97 == 0:
			n = 200 // beyond the retention bound
		case r%31 == 0:
			n = 0
		}
		s = append(s, n)
	}
	return s
}

func payload(n, r int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r*3 + i)
	}
	return b
}

func main() {
	var cp Copying
	var pa Partial
	var rt Returning
	var cg Capped
	var sv Surviving
	var bw Borrowing
	var rd Reading
	var bp Bumping
	var m1, m2 runtime.MemStats
	ss := sizes()
	var ins [][]byte
	for r, n := range ss {
		ins = append(ins, payload(n, r))
	}
	runtime.GC()
	runtime.ReadMemStats(&m1)
	for r, in := range ins {
		cp.PutCopy(r%8, in)
		PutTable(r%4, in)
	}
	runtime.ReadMemStats(&m2)
	fmt.Println("allocs", m2.Mallocs-m1.Mallocs)
	total := 0
	for i := 0; i < 8; i++ {
		total += cp.SumCopy(i)
	}
	fmt.Println("copy", total, SumTable(0), SumTable(3))
	var part []string
	hash := 0
	for r, n := range ss {
		pa.PutPartial(r%8, n, ins[r][:len(ins[r])/2])
		hash = hash*17 + pa.HashPartial(r%8)
		if r%50 == 0 {
			part = append(part, pa.DumpPartial(r%8))
		}
	}
	fmt.Println("partial", hash, part)
	var od Ordered
	var msgs []string
	for r, n := range ss[:40] {
		idx := r % 8
		if r%9 == 4 {
			idx = 8 + r%3 // out of range
		}
		if r%11 == 5 {
			n = -1 // negative length panics in make, before the store
		}
		msgs = append(msgs, tryOrdered(&od, idx, n, ins[r]))
	}
	fmt.Println("ordered", ticks, msgs, od.LenOrdered(0))
	for r, in := range ins {
		rt.PutRet(r%8, in)
		cg.PutCap(r%8, in)
		bw.PutBorrow(r%8, in)
	}
	fmt.Println("returned", len(rt.GetRet(2)), "cap", cg.CapCap(2), cg.CapCap(5), "borrow", bw.LenBorrow(3))
	surv := 0
	for r, in := range ins {
		surv += sv.ReplaceSurv(r%8, in)
	}
	fmt.Println("surviving", surv)
	for r, n := range ss {
		rd.PutRead(r%8, n)
	}
	bp.PutBump(0, 3)
	fmt.Println("bump", bp.LenBump(0), ticks)
	fmt.Println("reading", rd.DumpRead(1), rd.DumpRead(6))
}
`

func slotRewrite(t *testing.T, dir string) (*Result, *slotgen.Report) {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := slotgen.Analyse(prog, "test")
	rep.Switch = &slotgen.Switch{State: slotgen.StateUnsafe} // slot reuse is off without it
	res, err := Transform(prog.Packages, Options{Slots: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	return res, rep
}

func slotSite(res *Result, fn string) *Site {
	for i := range res.Sites {
		if res.Sites[i].Kind == "slot" && res.Sites[i].Function == fn {
			return &res.Sites[i]
		}
	}
	return nil
}

// The rewrite changes where a replaced value lives and nothing else: every
// observable result matches the original program for sizes that grow, shrink,
// hit zero and exceed the retention bound; stores whose readers, capacity,
// ownership or in-between statements could see the difference are rejected
// with a reason and keep ordinary allocation.
func TestSlotReusePreservesBehaviourAndRejectsObservers(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, slotProgram)
	original := runProgram(t, dir, "")
	if strings.Contains(original, "panic") {
		t.Fatalf("the program itself failed:\n%s", original)
	}
	res, _ := slotRewrite(t, dir)
	for _, fn := range []string{"PutCopy", "PutTable", "PutPartial", "PutOrdered"} {
		if s := slotSite(res, fn); s == nil || !s.Transformed {
			t.Fatalf("%s must be transformed: %+v", fn, s)
		}
	}
	rejected := map[string]string{
		"PutRet":    "reader_returns_alias",
		"PutCap":    "capacity_observable",
		"PutSurv":   "surviving_reader",
		"PutBorrow": "stored_value_borrowed",
		"PutRead":   "read the container",
		"PutBump":   "may panic",
	}
	for fn, want := range rejected {
		s := slotSite(res, fn)
		if s == nil || s.Transformed || !strings.Contains(s.Reason, want) {
			t.Errorf("%s must be rejected citing %q: %+v", fn, want, s)
		}
	}
	rewritten := runProgram(t, dir, overlayFor(t, res))
	for _, key := range []string{"copy", "partial", "ordered", "returned", "surviving", "reading"} {
		if a, b := line(original, key), line(rewritten, key); a == "" || a != b {
			t.Errorf("%s differs:\n  original:  %.300s\n  rewritten: %.300s", key, a, b)
		}
	}
	var before, after int
	fmt.Sscanf(line(original, "allocs"), "allocs %d", &before)
	fmt.Sscanf(line(rewritten, "allocs"), "allocs %d", &after)
	// A reused value keeps the capacity of a fresh make (its length), so a
	// slot is reusable only by a value that is not longer than the previous
	// one; the saving is smaller than when the old capacity was kept.
	if before == 0 || after*10 > before*9 {
		t.Errorf("per-slot reuse must remove allocations of the eligible stores: %d before, %d after", before, after)
	}
	t.Logf("allocations %d -> %d", before, after)
}

// Stale bytes beyond a reused value's length never leak into a later,
// longer value: the new value starts zeroed unless the copy overwrites it.
func TestSlotReuseZeroesStaleBytes(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, slotProgram)
	res, _ := slotRewrite(t, dir)
	for _, src := range res.Files {
		text := string(src)
		if !strings.Contains(text, "clear(d)") {
			t.Errorf("a partially written value must be cleared before use:\n%s", text)
		}
		if strings.Count(text, "clear(d)") != 2 {
			t.Errorf("only the two partially written stores need clearing, the copy overwrites the rest: %d clears", strings.Count(text, "clear(d)"))
		}
		if !strings.Contains(text, "<= alloyReuseMaxRetain") {
			t.Errorf("reuse must be bounded:\n%s", text)
		}
		if !strings.Contains(text, "uint(i) < uint(len(c.slots))") {
			t.Errorf("the peek must be bounds guarded so panics keep their order:\n%s", text)
		}
	}
}

// The analysis is the only authority: withdrawing eligibility stops the
// rewrite even though the shape would pass the backend's own checks.
func TestSlotReuseHonoursTheAnalysisVerdict(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, slotProgram)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := slotgen.Analyse(prog, "test")
	rep.Switch = &slotgen.Switch{State: slotgen.StateUnsafe} // slot reuse is off without it
	for i := range rep.Sites {
		rep.Sites[i].Eligible = nil
	}
	res, err := Transform(prog.Packages, Options{Slots: rep, MaxRetain: 64})
	if err != nil {
		t.Fatal(err)
	}
	s := slotSite(res, "PutCopy")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, "slot analysis declines") {
		t.Fatalf("the analysis verdict must decide: %+v", s)
	}
	if len(res.Files) != 0 {
		t.Errorf("nothing may be rewritten without eligibility: %d files", len(res.Files))
	}
}

// Regression fixtures for the slot findings of the #92 audit. Each is a
// program whose output the old rewrite changed. The rewritten program must
// print what the original prints, and the sites the rewrite could not keep
// identical must be declined with a reason.
func TestSlotAuditRegressions(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	cases := []struct {
		dir         string
		transformed []string // functions that must still be rewritten
		declined    map[string]string
	}{
		// ST-001: reuse restricts the capacity to the length.
		{dir: "st001_reslice_cap", transformed: []string{"Put"}},
		// ST-002: a statement that may panic between make and store.
		{dir: "st002_panic_between", declined: map[string]string{"Put": "may panic"}},
		// ST-003: a nil container panics at the store, after side effects.
		{dir: "st003_nil_container", declined: map[string]string{"Put": "may panic"}},
		// ST-004: reflect and unsafe readers.
		{dir: "st004_reflect_unsafe", declined: map[string]string{"Put": "container_reaches_reflect_or_unsafe"}},
		// CC-004: readers started by wg.Go and time.AfterFunc.
		{dir: "cc004_wg_go", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "cc004_afterfunc", declined: map[string]string{"Put": "concurrent_access_possible"}},
		// Verification attacks on PR #107.
		{dir: "verify_I3", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "verify_I4", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "verify_C", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "verify_A2", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "verify_A3", declined: map[string]string{"Put": "concurrent_access_possible"}},
		{dir: "verify_P1", declined: map[string]string{"Put": "may panic"}},
		{dir: "verify_P2", declined: map[string]string{"Put": "may panic"}},
		{dir: "verify_P3", declined: map[string]string{"Put": "may panic"}},
		{dir: "verify_N1", declined: map[string]string{"Put": "may panic"}},
		// SLOT-FS-001: another store puts foreign storage into the container.
		{dir: "verify_O8", declined: map[string]string{"Put": "container_holds_foreign_storage"}},
		{dir: "verify_O9", declined: map[string]string{"Put": "container_holds_foreign_storage"}},
		{dir: "verify_U1", declined: map[string]string{"Put": "container_reaches_reflect_or_unsafe"}},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "slots_audit", c.dir))
			if err != nil {
				t.Fatal(err)
			}
			original := runProgram(t, dir, "")
			res, _ := slotRewrite(t, dir)
			for _, fn := range c.transformed {
				if s := slotSite(res, fn); s == nil || !s.Transformed {
					t.Errorf("%s must still be transformed: %+v", fn, s)
				}
			}
			for fn, why := range c.declined {
				var found, cited bool
				for _, s := range res.Sites {
					if s.Kind == "slot" && s.Function == fn {
						found = true
						if s.Transformed {
							t.Errorf("%s must be declined: %+v", fn, s)
						}
						cited = cited || strings.Contains(s.Reason, why)
					}
				}
				if !found || !cited {
					t.Errorf("a %s site must be declined citing %q", fn, why)
				}
			}
			overlay := ""
			if len(res.Files) > 0 {
				overlay = overlayFor(t, res)
			}
			if rewritten := runProgram(t, dir, overlay); rewritten != original {
				t.Errorf("output differs\n--- original\n%s--- rewritten\n%s", original, rewritten)
			}
		})
	}
}

// The peek at the previous value must not dereference a nil link of the
// container path, including embedded pointer fields: the panic belongs to the
// store (ST-003).
func TestSlotPeekGuardsEveryPointerLink(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, `package main

type Inner struct{ slots [4][]byte }
type Outer struct{ *Inner }

func (c *Outer) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Outer) Len(i int) int { return len(c.slots[i]) }

func main() {
	c := &Outer{&Inner{}}
	c.Put(0, []byte("a"))
	_ = c.Len(0)
}
`)
	res, _ := slotRewrite(t, dir)
	if s := slotSite(res, "Put"); s == nil || !s.Transformed {
		t.Fatalf("Put must be transformed: %+v", s)
	}
	for _, src := range res.Files {
		if !strings.Contains(string(src), "c != nil && c.Inner != nil && uint(i)") {
			t.Errorf("every pointer link must be guarded:\n%s", src)
		}
	}
}

// A container filled wholesale from another value holds storage owned
// elsewhere, so no site of it may overwrite what a slot holds.
func TestSlotReuseDeclinesWholeContainerAssignment(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, `package main

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *A) Len(i int) int { return len(c.slots[i]) }

func (c *A) Adopt(o *A) { c.slots = o.slots }

func main() {
	var a, b A
	b.Put(0, []byte("x"))
	a.Adopt(&b)
	a.Put(0, []byte("y"))
	_ = a.Len(0)
}
`)
	res, _ := slotRewrite(t, dir)
	s := slotSite(res, "Put")
	if s == nil || s.Transformed || !strings.Contains(s.Reason, "container_holds_foreign_storage") {
		t.Fatalf("Put must be declined as foreign: %+v", s)
	}
}
