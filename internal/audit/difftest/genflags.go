package difftest

import (
	"fmt"
	"math/rand"
	"strings"
)

// Flag profiles (issue #120): one generated program family per enabled
// `golife reuse` transformation, run differentially (stock against the
// rewrite) with that transformation's flag. Each program is a fixed shape
// that the transformation accepts when the body is benign, plus a body of
// independently removable statements drawn from a benign pool and a
// retaining pool. Retaining statements make the site ineligible; a sound
// transformer declines it, an unsound one changes the output.
//
// The retaining pool includes the shapes behind the #120 P0s: an alias chain
// longer than the old eight-round cap (keep9), a pointer map key stored by a
// callee (remember) or inline, and a value passed in two argument positions
// (twice).

// FlagProfile describes one generated family.
type FlagProfile struct {
	Name  string
	Flags []string
	// Targets are the expressions the body statements act on; one is chosen
	// per statement.
	Targets []string
	// Index is the loop variable in scope at the body.
	Index string
	pools stmtPools
	frame func(body string) string
}

type stmtPools struct{ benign, retain []string }

// FlagProfiles lists the families in a fixed order.
var FlagProfiles = []*FlagProfile{
	{Name: "bytes", Flags: nil, Targets: []string{"buf"}, Index: "i", pools: bytePools, frame: frameBytes},
	{Name: "typed", Flags: []string{"-typed", "-typed-escape=false"}, Targets: []string{"node"}, Index: "i", pools: nodePools, frame: frameTyped},
	{Name: "growth", Flags: []string{"-growth"}, Targets: []string{"g"}, Index: "i", pools: bytePools, frame: frameGrowth},
	{Name: "slots", Flags: []string{"-slots"}, Targets: []string{"c.slots[i%4]"}, Index: "i", pools: bytePools, frame: frameSlots},
	{Name: "regions", Flags: []string{"-regions"}, Targets: []string{"a", "b"}, Index: "i", pools: bytePools, frame: frameRegions},
	{Name: "combined", Flags: []string{"-typed", "-growth", "-slots", "-regions"}, Targets: []string{"buf", "g", "a", "b"}, Index: "i", pools: bytePools, frame: frameCombined},
}

// FlagProfileByName returns the profile or nil.
func FlagProfileByName(name string) *FlagProfile {
	for _, p := range FlagProfiles {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// FlagProgram is one generated program of a flag profile.
type FlagProgram struct {
	Profile *FlagProfile
	Seed    int64
	Body    []string
}

// GenerateFlag builds a program; retainBias in [0,1] is the share of body
// statements drawn from the retaining pool.
func GenerateFlag(prof *FlagProfile, seed int64, retainBias float64) *FlagProgram {
	r := rand.New(rand.NewSource(seed))
	p := &FlagProgram{Profile: prof, Seed: seed}
	n := 1 + r.Intn(4)
	for k := 0; k < n; k++ {
		pool := prof.pools.benign
		if r.Float64() < retainBias {
			pool = prof.pools.retain
		}
		t := pool[r.Intn(len(pool))]
		x := prof.Targets[r.Intn(len(prof.Targets))]
		s := strings.ReplaceAll(t, "$X", x)
		s = strings.ReplaceAll(s, "$K", prof.Index)
		p.Body = append(p.Body, s)
	}
	return p
}

// Render returns the program source.
func (p *FlagProgram) Render() string {
	var b strings.Builder
	for _, s := range p.Body {
		fmt.Fprintf(&b, "\t\t%s\n", s)
	}
	return p.Profile.frame(b.String())
}

// MinimiseFlag deletes body statements while pred holds.
func MinimiseFlag(p *FlagProgram, pred func(src string) bool) *FlagProgram {
	cur := &FlagProgram{Profile: p.Profile, Seed: p.Seed, Body: append([]string{}, p.Body...)}
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(cur.Body); i++ {
			cand := &FlagProgram{Profile: p.Profile, Seed: p.Seed, Body: append(append([]string{}, cur.Body[:i]...), cur.Body[i+1:]...)}
			if pred(cand.Render()) {
				cur = cand
				changed = true
				i--
			}
		}
	}
	return cur
}

var bytePools = stmtPools{
	benign: []string{
		"read($X)",
		"use($X[0])",
		"fill($X, $K)",
		"copy($X, src[$K%len(src):])",
		"$X[len($X)-1] = byte($K + 1)",
		"{\n\t\t\ttmp := $X[:len($X)/2]\n\t\t\tread(tmp)\n\t\t}",
		"out = append(out, string($X))",
		"read(id($X))",
		"readBoth($X, $X)",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\tuse(ifc.([]byte)[0])\n\t\t}",
		"for j := range $X {\n\t\t\tuse($X[j])\n\t\t}",
		"{\n\t\t\th := $X\n\t\t\tfor len(h) > 0 {\n\t\t\t\tuse(h[0])\n\t\t\t\th = h[1:]\n\t\t\t}\n\t\t}",
		"if $K%2 == 0 {\n\t\t\tread($X)\n\t\t} else {\n\t\t\tuse($X[1])\n\t\t}",
	},
	retain: []string{
		"sink = $X",
		"kept = append(kept, $X)",
		"gm[$K] = $X",
		"keep($X)",
		"keep9($X)",
		"remember($X)",
		"seen[&$X[0]] = true",
		"twice($X, $X)",
		"ch <- $X",
		"fns = append(fns, func() byte { return $X[0] })",
		"ss = append(ss, S{p: $X})",
		"res = $X[:2]",
		"read(prev)\n\t\tprev = $X",
		"if $K%2 == 0 {\n\t\t\tkept = append(kept, $X[1:])\n\t\t}",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\tsinkI = ifc\n\t\t}",
		"wg.Add(1)\n\t\tgo func(p []byte) {\n\t\t\tdefer wg.Done()\n\t\t\ts := 0\n\t\t\tfor _, c := range p {\n\t\t\t\ts += int(c)\n\t\t\t}\n\t\t\tgch <- s\n\t\t}($X)",
		"defer read($X)",
	},
}

// bytePrelude is shared by the []byte families. Every retained reference is
// read at the end of main, so retention is observable.
const bytePrelude = `package main

import (
	"fmt"
	"sync"
)

type S struct{ p []byte }

var (
	sum   int
	gsum  int
	sink  []byte
	sinkI interface{}
	kept  [][]byte
	gm    = map[int][]byte{}
	seen  = map[*byte]bool{}
	fns   []func() byte
	ss    []S
	res   []byte
	out   []string
	prev  []byte
	ch    = make(chan []byte, 256)
	gch   = make(chan int, 256)
	wg    sync.WaitGroup
	src   = []byte("abcdefghijklmnopqrstuvwxyz")
)

func use(v byte) { sum = sum*31 + int(v) }
func read(p []byte) {
	for _, c := range p {
		use(c)
	}
}
func fill(p []byte, n int) {
	for j := 0; j < len(p)/2; j++ {
		p[j] = byte(n + j + 1)
	}
}
func id(p []byte) []byte { return p }
func keep(p []byte)      { sink = p }
func keep9(p []byte) {
	r1 := id(p)
	r2 := id(r1)
	r3 := id(r2)
	r4 := id(r3)
	r5 := id(r4)
	r6 := id(r5)
	r7 := id(r6)
	r8 := id(r7)
	r9 := id(r8)
	sink = r9
}
func remember(p []byte) {
	if len(p) > 0 {
		seen[&p[0]] = true
	}
}
func twice(p, q []byte) {
	use(p[0])
	kept = append(kept, q)
}
func readBoth(p, q []byte) {
	read(p)
	use(q[0])
}

func finish() {
	wg.Wait()
	close(gch)
	for s := range gch {
		gsum += s
	}
	close(ch)
	for c := range ch {
		read(c)
	}
	read(prev)
	read(sink)
	if s, ok := sinkI.([]byte); ok {
		read(s)
	}
	for _, k := range kept {
		read(k)
	}
	for k := 0; k < 16; k++ {
		read(gm[k])
	}
	n := 0
	for p := range seen {
		n += int(*p)
	}
	use(byte(n))
	for _, f := range fns {
		use(f())
	}
	for _, s := range ss {
		read(s.p)
	}
	read(res)
	for _, o := range out {
		use(byte(len(o)))
	}
	fmt.Println(sum, gsum)
}
`

func frameBytes(body string) string {
	return bytePrelude + `
func work(n int) {
	for i := 0; i < n; i++ {
		L := 4 + i%5
		buf := make([]byte, L)
		copy(buf, src[i%7:])
` + body + `	}
}

func main() {
	work(9)
	finish()
}
`
}

func frameGrowth(body string) string {
	return bytePrelude + `
func work(n int) {
	for i := 0; i < n; i++ {
		var g []byte
		for j := 0; j < 3+i%4; j++ {
			g = append(g, src[(i+j)%len(src)])
		}
` + body + `	}
}

func main() {
	work(9)
	finish()
}
`
}

func frameSlots(body string) string {
	return bytePrelude + `
type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func main() {
	c := &Cache{}
	for i := 0; i < 12; i++ {
		c.Put(i%4, src[i%5:i%5+3+i%4])
` + body + `	}
	for k := range c.slots {
		read(c.slots[k])
	}
	finish()
}
`
}

func frameRegions(body string) string {
	return bytePrelude + `
func work(n int) {
	for i := 0; i < n; i++ {
		m := 8 + i%5
		a := make([]byte, m)
		b := make([]byte, m+3)
		a[0] = byte('a' + i)
		b[0] = byte(i + 1)
` + body + `	}
}

func main() {
	work(9)
	finish()
}
`
}

func frameCombined(body string) string {
	return bytePrelude + `
func work(n int) {
	for i := 0; i < n; i++ {
		L := 4 + i%5
		buf := make([]byte, L)
		copy(buf, src[i%7:])
		var g []byte
		for j := 0; j < 3+i%4; j++ {
			g = append(g, src[(i+j)%len(src)])
		}
		m := 8 + i%5
		a := make([]byte, m)
		b := make([]byte, m+3)
		a[0] = byte('a' + i)
		b[0] = byte(i + 1)
` + body + `	}
}

func main() {
	work(9)
	finish()
}
`
}

var nodePools = stmtPools{
	benign: []string{
		"readN($X)",
		"$X.data = append($X.data[:0], byte($K))",
		"$X.tag = \"t\"",
		"useN($X.id * 3)",
		"readN(idN($X))",
		"if $K%2 == 0 {\n\t\t\treadN($X)\n\t\t}",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\treadN(ifc.(*Node))\n\t\t}",
	},
	retain: []string{
		"sinkN = $X",
		"keptN = append(keptN, $X)",
		"gmN[$K] = $X",
		"keepN($X)",
		"keepN9($X)",
		"rememberN($X)",
		"seenN[$X] = true",
		"twiceN($X, $X)",
		"prevN = $X",
		"keptD = append(keptD, $X.data)",
		"chN <- $X",
		"fnsN = append(fnsN, func() int { return $X.id })",
		"if $K%2 == 0 {\n\t\t\tkeptN = append(keptN, $X)\n\t\t}",
	},
}

func frameTyped(body string) string {
	return `package main

import "fmt"

type Node struct {
	id   int
	data []byte
	tag  string
}

var (
	sum   int
	sinkN *Node
	prevN *Node
	keptN []*Node
	keptD [][]byte
	gmN   = map[int]*Node{}
	seenN = map[*Node]bool{}
	fnsN  []func() int
	chN   = make(chan *Node, 256)
)

func useN(v int) { sum = sum*31 + v }
func readN(n *Node) {
	if n == nil {
		return
	}
	useN(n.id)
	useN(len(n.data))
	useN(len(n.tag))
}
func idN(n *Node) *Node { return n }
func keepN(n *Node)     { sinkN = n }
func keepN9(n *Node) {
	r1 := idN(n)
	r2 := idN(r1)
	r3 := idN(r2)
	r4 := idN(r3)
	r5 := idN(r4)
	r6 := idN(r5)
	r7 := idN(r6)
	r8 := idN(r7)
	r9 := idN(r8)
	sinkN = r9
}
func rememberN(n *Node) { seenN[n] = true }
func twiceN(p, q *Node) {
	useN(p.id)
	keptN = append(keptN, q)
}

func work(n int) {
	for i := 0; i < n; i++ {
		node := &Node{id: i}
		_ = node
` + body + `	}
}

func main() {
	work(9)
	close(chN)
	for c := range chN {
		readN(c)
	}
	readN(sinkN)
	readN(prevN)
	for _, k := range keptN {
		readN(k)
	}
	for _, d := range keptD {
		useN(len(d))
	}
	for k := 0; k < 16; k++ {
		readN(gmN[k])
	}
	t := 0
	for k := range seenN {
		t += k.id
	}
	useN(t)
	for _, f := range fnsN {
		useN(f())
	}
	fmt.Println(sum)
}
`
}
