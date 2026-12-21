package reuse

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

// compileAndRun builds dir (optionally with an overlay) and returns the
// combined output of running it.
func runProgram(t *testing.T, dir, overlay string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "prog")
	args := []string{"build", "-o", bin}
	if overlay != "" {
		args = append(args, "-overlay", overlay)
	}
	args = append(args, ".")
	build := testexec.Command("go", args...)
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}
	out, _ := testexec.Command(bin).CombinedOutput()
	return string(out)
}

func writeModule(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module reusecase\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func transform(t *testing.T, dir string, opts Options) *Result {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadAllSyntax, Dir: dir}, ".")
	if err != nil || len(pkgs) != 1 || len(pkgs[0].Errors) > 0 {
		t.Fatalf("load: %v %v", err, pkgs)
	}
	res, err := Transform(pkgs, opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// overlayFor writes the rewritten files and returns an overlay file.
func overlayFor(t *testing.T, res *Result) string {
	t.Helper()
	rep := map[string]string{}
	for p, src := range res.Files {
		dst := filepath.Join(t.TempDir(), filepath.Base(p))
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
		rep[p] = dst
	}
	data, _ := json.Marshal(map[string]map[string]string{"Replace": rep})
	path := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func siteByVar(res *Result, name string) *Site {
	for i := range res.Sites {
		if res.Sites[i].Var == name {
			return &res.Sites[i]
		}
	}
	return nil
}

const positive = `package main

import (
	"bytes"
	"fmt"
)

var sink int

func consume(b []byte) {
	for _, c := range b {
		sink += int(c)
	}
}

// copy + consume: the example from the issue.
func p1(messages [][]byte) {
	for _, message := range messages {
		pcopy := make([]byte, len(message))
		copy(pcopy, message)
		consume(pcopy)
	}
}

// Zero-initialisation is observable: each fresh buffer must read as zero
// even though the previous iteration filled the reused storage.
func p2() {
	for i := 0; i < 3; i++ {
		pzero := make([]byte, 8)
		s := 0
		for _, c := range pzero {
			s += int(c)
		}
		fmt.Println("zero", s)
		for j := range pzero {
			pzero[j] = 0xff
		}
	}
}

// len, cap and nil-ness, including the empty buffer.
func p3() {
	for _, n := range []int{4, 0, 9, 0} {
		pshape := make([]byte, n)
		fmt.Println("shape", len(pshape), cap(pshape), pshape == nil)
	}
}

// An invalid length panics exactly like make.
func p4() {
	defer func() { fmt.Println("recovered:", recover()) }()
	for _, n := range []int{3, -1, 2} {
		pneg := make([]byte, n)
		fmt.Println("neg", len(pneg))
	}
}

// Lengths above the retention bound fall back to ordinary allocation.
func p5() {
	for _, n := range []int{10, 100, 10, 1000, 5} {
		pbig := make([]byte, n)
		pbig[n-1] = 7
		fmt.Println("big", len(pbig), cap(pbig), pbig[n-1], pbig[0])
	}
}

// Resliced views passed to non-retaining callees, string conversion,
// bytes.Equal, range, and an element write.
func p6() {
	for i := 0; i < 3; i++ {
		pview := make([]byte, 6)
		pview[i] = byte('a' + i)
		consume(pview[:3])
		fmt.Println("view", string(pview[:3]) == string(pview[:3]), bytes.Equal(pview, pview), len(pview))
	}
}

// A loop inside a function literal and a labeled loop.
func p7() {
	f := func() {
		for i := 0; i < 2; i++ {
			plit := make([]byte, 3)
			plit[0] = byte(i)
			consume(plit)
		}
	}
	f()
	f()
outer:
	for i := 0; i < 3; i++ {
		plab := make([]byte, 2)
		if i == 1 {
			continue outer
		}
		consume(plab)
	}
}

func main() {
	p1([][]byte{[]byte("hello"), []byte("world!!"), []byte("x"), nil})
	p2()
	p3()
	p4()
	p5()
	p6()
	p7()
	fmt.Println("sink", sink)
}
`

func TestTransformPreservesBehaviour(t *testing.T) {
	dir := writeModule(t, positive)
	res := transform(t, dir, Options{MaxRetain: 16})
	for _, v := range []string{"pcopy", "pzero", "pshape", "pneg", "pbig", "pview", "plit", "plab"} {
		if s := siteByVar(res, v); s == nil || !s.Transformed {
			t.Fatalf("expected %s transformed, got %+v", v, s)
		}
	}
	if s := siteByVar(res, "pcopy"); !s.ClearElided {
		t.Fatalf("zeroing should be elided for copy(buf, src) with len(src): %+v", s)
	}
	if s := siteByVar(res, "pzero"); s.ClearElided {
		t.Fatalf("zeroing must not be elided when the buffer is read first")
	}
	want := runProgram(t, dir, "")
	got := runProgram(t, dir, overlayFor(t, res))
	if want != got {
		t.Fatalf("behaviour changed\n--- stock ---\n%s\n--- transformed ---\n%s", want, got)
	}
	if !strings.Contains(want, "recovered: runtime error: makeslice: len out of range") {
		t.Fatalf("test program no longer exercises the panic path:\n%s", want)
	}
}

const negative = `package main

import "fmt"

var global []byte
var all [][]byte
var keep []byte

func retain(b []byte) { keep = b }

type sink interface{ Put([]byte) }
type store struct{}

func (store) Put(b []byte) { keep = b }

func use(b []byte) { fmt.Println(len(b)) }

func n1() {
	for i := 0; i < 2; i++ {
		nglobal := make([]byte, 4)
		global = nglobal
	}
}
func n2() {
	for i := 0; i < 2; i++ {
		nappend := make([]byte, 4)
		all = append(all, nappend)
	}
}
func n3() []byte {
	var r []byte
	for i := 0; i < 2; i++ {
		nret := make([]byte, 4)
		r = nret
		return r
	}
	return r
}
func n4() {
	for i := 0; i < 2; i++ {
		nclos := make([]byte, 4)
		f := func() { use(nclos) }
		f()
	}
}
func n5() {
	done := make(chan bool)
	for i := 0; i < 2; i++ {
		ngo := make([]byte, 4)
		go func() { use(ngo); done <- true }()
		<-done
	}
}
func n6() {
	for i := 0; i < 2; i++ {
		ncallee := make([]byte, 4)
		retain(ncallee)
	}
}
func n7() {
	var s sink = store{}
	for i := 0; i < 2; i++ {
		niface := make([]byte, 4)
		s.Put(niface)
	}
}
func n8() {
	ch := make(chan []byte, 4)
	for i := 0; i < 2; i++ {
		nsend := make([]byte, 4)
		ch <- nsend
	}
}
func n9() {
	for i := 0; i < 2; i++ {
		nalias := make([]byte, 4)
		x := nalias
		use(x)
	}
}
func n10() {
	for i := 0; i < 2; i++ {
		naddr := make([]byte, 4)
		p := &naddr[1]
		*p = 1
	}
}
func n11() {
	for i := 0; i < 2; i++ {
		nreassign := make([]byte, 4)
		nreassign = nreassign[:2]
		use(nreassign)
	}
}
func n12() {
	for i := 0; i < 2; i++ {
		ncap := make([]byte, 4, 8)
		use(ncap)
	}
}
func n13() {
	for i := 0; i < 2; i++ {
		nslice := make([]byte, 4)
		global = nslice[1:]
	}
}
func n14() {
	for i := 0; i < 2; i++ {
		nvar := make([]byte, 4)
		use(nvar)
		fmt.Println(nvar)
	}
}

func main() {
	n1(); n2(); n3(); n4(); n5(); n6(); n7(); n8(); n9(); n10(); n11(); n12(); n13(); n14()
	fmt.Println(len(global), len(all), len(keep))
}
`

func TestTransformRejectsEscapingBuffers(t *testing.T) {
	dir := writeModule(t, negative)
	res := transform(t, dir, Options{})
	want := map[string]string{
		"nglobal":   "assigned to another variable",
		"nappend":   "appended by reference",
		"nret":      "assigned to another variable",
		"nclos":     "function literal",
		"ngo":       "function literal",
		"ncallee":   "may retain",
		"niface":    "not statically known",
		"nsend":     "sent on a channel",
		"nalias":    "assigned to another variable",
		"naddr":     "address",
		"nreassign": "reassigned",
		"ncap":      "capacity",
		"nslice":    "reslice",
		"nvar":      "variadic",
	}
	for v, why := range want {
		s := siteByVar(res, v)
		if s == nil {
			t.Errorf("%s: no site reported", v)
			continue
		}
		if s.Transformed || !strings.Contains(s.Reason, why) {
			t.Errorf("%s: want rejected with %q, got %+v", v, why, s)
		}
	}
	if len(res.Files) != 0 {
		t.Fatalf("nothing should be rewritten, got %d files", len(res.Files))
	}
}

const contract = `package main

import (
	"bytes"
	"fmt"
	"io"
)

type counter struct{ n, sum int }

func (c *counter) Write(p []byte) (int, error) {
	c.n += len(p)
	for _, b := range p {
		c.sum += int(b)
	}
	return len(p), nil
}

func w1(w io.Writer, blocks [][]byte) {
	for _, blk := range blocks {
		cw := make([]byte, len(blk))
		copy(cw, blk)
		w.Write(cw)
	}
}

func w2(blocks [][]byte, out *bytes.Buffer) {
	for _, blk := range blocks {
		cconcrete := make([]byte, len(blk))
		copy(cconcrete, blk)
		out.Write(cconcrete)
	}
}

func readAll(r io.Reader, sizes []int64) int {
	total := 0
	for _, n := range sizes {
		cread := make([]byte, n)
		got, _ := io.ReadFull(r, cread)
		total += got + int(cread[len(cread)-1])
	}
	return total
}

func widths() {
	for _, n := range []uint32{3, 0, 7} {
		cu32 := make([]byte, n)
		if n > 0 {
			cu32[len(cu32)/2] = 9
		}
		fmt.Println("u32", len(cu32), cap(cu32))
	}
}

func main() {
	blocks := [][]byte{[]byte("abc"), []byte("defgh"), []byte("i")}
	c := &counter{}
	w1(c, blocks)
	var buf bytes.Buffer
	w2(blocks, &buf)
	fmt.Println(c.n, c.sum, buf.String())
	fmt.Println(readAll(bytes.NewReader([]byte("0123456789abcdef")), []int64{4, 5, 3}))
	widths()
}
`

func TestTrustIOContractIsOptInAndMarked(t *testing.T) {
	dir := writeModule(t, contract)

	off := transform(t, dir, Options{})
	// bytes.Buffer.Write copies, which the transformer proves from its body.
	if s := siteByVar(off, "cconcrete"); s == nil || !s.Transformed || s.Assumption != "" {
		t.Fatalf("cconcrete is provable without the contract: %+v", s)
	}
	for _, v := range []string{"cw", "cread"} {
		if s := siteByVar(off, v); s == nil || s.Transformed {
			t.Fatalf("%s must be rejected without the contract: %+v", v, s)
		}
	}
	if s := siteByVar(off, "cu32"); s == nil || !s.Transformed || s.Assumption != "" {
		t.Fatalf("an unsigned-width length needs no assumption: %+v", s)
	}

	on := transform(t, dir, Options{TrustIOContract: true, assumeNoReentry: true})
	for _, v := range []string{"cw", "cread"} {
		s := siteByVar(on, v)
		if s == nil || !s.Transformed || s.Assumption == "" {
			t.Fatalf("%s should be transformed and marked as assuming the contract: %+v", v, s)
		}
	}
	if s := siteByVar(on, "cu32"); s.Assumption != "" {
		t.Fatalf("an unrelated site must not be marked: %+v", s)
	}
	want := runProgram(t, dir, "")
	got := runProgram(t, dir, overlayFor(t, on))
	if want != got {
		t.Fatalf("behaviour changed\n--- stock ---\n%s\n--- transformed ---\n%s", want, got)
	}
}

// planTransform runs the plan-driven engine over the module in dir.
func planTransform(t *testing.T, dir string, accept ...string) *Result {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(prog.Packages, Options{MaxRetain: 16, Plans: reclaim.Build(prog, "test"), AcceptAssumptions: accept, assumeNoReentry: len(accept) > 0})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// The plan-driven backend must preserve behaviour on the same program the
// legacy transformer is tested with: lifetime eligibility comes from the
// analyser's plans, while zero-init, len/cap, nil-ness, evaluation order,
// panics and retention remain the backend's own.
func TestPlanEngineTransformsAndPreservesBehaviour(t *testing.T) {
	dir := writeModule(t, positive)
	res := planTransform(t, dir)
	for _, v := range []string{"pcopy", "pzero", "pshape", "pneg", "pbig", "pview", "plit", "plab"} {
		s := siteByVar(res, v)
		if s == nil || !s.Transformed {
			t.Fatalf("plan engine should transform %s: %+v", v, s)
		}
		if s.Engine != "plan" || s.PlanID == "" {
			t.Fatalf("%s must record the authorising plan: %+v", v, s)
		}
	}
	if s := siteByVar(res, "pcopy"); !s.ClearElided {
		t.Fatalf("the backend's own overwrite check must still elide zeroing: %+v", s)
	}
	if s := siteByVar(res, "pzero"); s.ClearElided {
		t.Fatal("zeroing must remain when the buffer is read first")
	}
	want := runProgram(t, dir, "")
	got := runProgram(t, dir, overlayFor(t, res))
	if want != got {
		t.Fatalf("behaviour changed\n--- stock ---\n%s\n--- transformed ---\n%s", want, got)
	}
}

// Escaping shapes must be declined when eligibility comes from plans. Three
// shapes the legacy transformer conservatively declined are lifetime-safe
// (a local alias, a pointer to one element, re-slicing back into the same
// variable): the plan engine tracks them as aliases of one allocation and
// gains them, which must not change behaviour.
func TestPlanEngineDeclinesEscapingBuffersAndGainsAliasShapes(t *testing.T) {
	dir := writeModule(t, negative)
	res := planTransform(t, dir)
	for _, v := range []string{"nglobal", "nappend", "nret", "nclos", "ngo", "ncallee", "niface", "nsend", "ncap", "nslice", "nvar"} {
		s := siteByVar(res, v)
		if s == nil {
			t.Errorf("%s: no site reported", v)
			continue
		}
		if s.Transformed {
			t.Errorf("%s must not be transformed: %+v", v, s)
		}
	}
	for _, v := range []string{"nalias", "naddr", "nreassign"} {
		if s := siteByVar(res, v); s == nil || !s.Transformed {
			t.Errorf("%s is lifetime-safe and should be gained by the plan engine: %+v", v, s)
		}
	}
	want := runProgram(t, dir, "")
	if got := runProgram(t, dir, overlayFor(t, res)); got != want {
		t.Fatalf("behaviour changed\n--- stock ---\n%s\n--- transformed ---\n%s", want, got)
	}
}

// A conditional plan is declined unless its assumption is accepted, and an
// accepted assumption is recorded on the site.
func TestPlanEngineRequiresAcceptanceOfAssumptions(t *testing.T) {
	dir := writeModule(t, contract)
	off := planTransform(t, dir)
	for _, v := range []string{"cw", "cread"} {
		if s := siteByVar(off, v); s == nil || s.Transformed || !strings.Contains(s.Reason, "io_no_retain") {
			t.Fatalf("%s must be declined for its unaccepted assumption: %+v", v, s)
		}
	}
	on := planTransform(t, dir, "io_no_retain")
	for _, v := range []string{"cw", "cread"} {
		if s := siteByVar(on, v); s == nil || !s.Transformed || s.Assumption == "" {
			t.Fatalf("%s should transform with the assumption recorded: %+v", v, s)
		}
	}
	want := runProgram(t, dir, "")
	if got := runProgram(t, dir, overlayFor(t, on)); got != want {
		t.Fatalf("behaviour changed\n%s\n%s", want, got)
	}
}

// #92 closeout RPT-014: a site rejected after the plan engine recorded an
// assumption must not carry it; it reads as an assumption that was relied on.
func TestRejectedSiteCarriesNoAssumption(t *testing.T) {
	dir := writeModule(t, `package main

import (
	"bytes"
	"io"
)

type again struct{ w io.Writer }

func (a *again) Write(p []byte) (int, error) {
	emit(a.w, []string{"x"})
	return len(p), nil
}

func emit(w io.Writer, msgs []string) {
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
}

func main() {
	var b bytes.Buffer
	emit(&again{w: &b}, []string{"aa", "bb"})
}
`)
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadAllSyntax, Dir: dir}, ".")
	if err != nil || len(pkgs) != 1 {
		t.Fatalf("load: %v", err)
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(pkgs, Options{Plans: reclaim.Build(prog, "test"), TrustIOContract: true, AcceptAssumptions: []string{"io_no_retain"}})
	if err != nil {
		t.Fatal(err)
	}
	s := siteByVar(res, "buf")
	if s == nil || s.Transformed {
		t.Fatalf("fixture must reject the re-entrant site, got %+v", s)
	}
	for _, s := range res.Sites {
		if !s.Transformed && s.Assumption != "" {
			t.Errorf("rejected site %s carries assumption %q", s.Position, s.Assumption)
		}
	}
}
