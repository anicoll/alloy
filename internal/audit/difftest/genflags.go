package difftest

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// Flag profiles (issue #120): generated program families for the enabled
// `golife reuse` transformations and the language features decision.md §6
// names (generics, method values, reflection). Each program is run
// differentially, stock against the rewrite. A program is a frame, with one
// or more allocations its transformation accepts when the body is benign,
// plus a body of independently removable statements. Statements come from a
// benign pool and a retaining pool. A retaining statement makes a reuse
// observable: a sound transformer declines the site, an unsound one changes
// the output.
//
// Every generated program is free of data races and deterministic under
// stock Go: a goroutine that outlives its iteration waits for the gate that
// finish opens, after the last write of the main goroutine.

// target is an expression body statements act on, with its statement pools.
type target struct {
	Expr  string
	pools *stmtPools
}

// stmtPools hold the statements for one kind of target. A benign statement
// leaves the rewrite applicable; a near one keeps nothing either but uses a
// form the transformer declines (a closure, a joined goroutine, boxing);
// a retaining one keeps a reference past the iteration and reads it after a
// wrong reuse would have changed it. A variable that holds only the latest
// reference is therefore read before it is overwritten: read once at the end
// it would show the last iteration's storage, which nothing overwrites.
// TestRetainingStatementsAreObservable checks this statement by statement.
type stmtPools struct{ benign, near, retain []string }

// Mix is the share of body statements drawn from each non-benign pool.
type Mix struct{ Near, Retain float64 }

// FlagMix is the mix a seed uses, in rotation: all benign, mostly retention,
// near-eligible, some of each.
func FlagMix(seed int64) Mix {
	return []Mix{{0, 0}, {0, 0.7}, {0.4, 0}, {0.2, 0.3}}[seed%4]
}

// frameVars are the parts of a frame the seed varies.
type frameVars struct {
	Len    string // length expression of the per-iteration buffer
	Off    string // source offset expression
	Grow   string // number of appended elements
	Iters  int
	Nested bool // the loop runs inside an outer loop
	Twice  bool // the function is called twice: a second generation of storage
	Split  bool // frameCombined: the typed values live in an outer loop
}

// FlagProfile describes one generated family.
type FlagProfile struct {
	Name  string
	Flags []string
	// Must, when set, is the pool one statement of every body is drawn from,
	// so that each program of the family has the feature it is named for.
	Must    *stmtPools
	Targets []target
	parts   []string // prelude parts beyond the byte part
	// mustAfter lets the Must statement run after the loop instead of in it.
	mustAfter bool
	frame     func(v frameVars, body, after string) string
}

var combinedFlags = []string{"-typed", "-typed-escape=false", "-growth", "-slots", "-regions"}

// FlagProfiles lists the families in a fixed order.
var FlagProfiles = []*FlagProfile{
	{Name: "bytes", Targets: []target{{"buf", &bytePools}}, frame: frameBytes},
	{Name: "typed", Flags: []string{"-typed", "-typed-escape=false"}, Targets: []target{{"node", &nodePools}, {"val", &nodeFieldPools}}, parts: []string{"node"}, frame: frameTyped},
	{Name: "typedslices", Flags: []string{"-typed", "-typed-escape=false"}, Targets: []target{{"recs", &recPools}}, parts: []string{"rec"}, frame: frameTypedSlices},
	{Name: "growth", Flags: []string{"-growth"}, Targets: []target{{"g", &bytePools}, {"z", &emptyPools}}, frame: frameGrowth},
	{Name: "slots", Flags: []string{"-slots"}, Targets: []target{{"c.slots[i%4]", &bytePools}, {"c", &slotPools}}, parts: []string{"slot"}, frame: frameSlots},
	{Name: "regions", Flags: []string{"-regions"}, Targets: []target{{"a", &bytePools}, {"b", &bytePools}}, frame: frameRegions},
	{Name: "generics", Flags: []string{"-typed", "-typed-escape=false"}, Must: &genericPools, Targets: []target{{"buf", &bytePools}}, parts: []string{"generic"}, frame: frameGenerics},
	{Name: "methodvalues", Must: &methodPools, mustAfter: true, Targets: []target{{"buf", &bytePools}}, parts: []string{"method"}, frame: frameAux},
	{Name: "reflection", Must: &reflectPools, mustAfter: true, Targets: []target{{"buf", &bytePools}}, parts: []string{"reflect"}, frame: frameAux},
	{Name: "combined", Flags: combinedFlags, Targets: []target{
		{"buf", &bytePools}, {"g", &bytePools}, {"a", &bytePools}, {"b", &bytePools}, {"node", &nodePools}, {"val", &nodeFieldPools}, {"recs", &recPools}, {"c.slots[i%4]", &bytePools}, {"c", &slotPools},
	}, parts: []string{"node", "rec", "slot"}, frame: frameCombined},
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
	Vars    frameVars
	Body    []string
	// After statements run once after the loop, on a buffer of their own
	// (frameAux only).
	After []string
	// Retained lists the target of each statement from a retaining pool;
	// Feature is the target of the Must statement when it is in the loop.
	Retained []string
	Feature  string
}

var (
	// No choice only grows for as long as the shortest loop runs: a length
	// above every earlier one is a fresh allocation, and nothing is reused.
	lenChoices  = []string{"8 - (i*3)%5", "9 - i%6", "3 + (i*7)%11", "16"}
	offChoices  = []string{"i%7", "(i*3)%7", "0"}
	growChoices = []string{"3 + i%4", "8 - i%5", "5"}
)

// defaultVars is the frame hand-written cases use.
var defaultVars = frameVars{Len: lenChoices[0], Off: offChoices[0], Grow: growChoices[0], Iters: 9, Split: true}

// GenerateFlag builds the program a seed names.
func GenerateFlag(prof *FlagProfile, seed int64) *FlagProgram {
	return generateFlag(prof, seed, FlagMix(seed))
}

func generateFlag(prof *FlagProfile, seed int64, mix Mix) *FlagProgram {
	r := rand.New(rand.NewSource(seed))
	p := &FlagProgram{Profile: prof, Seed: seed, Vars: frameVars{
		Len:    lenChoices[r.Intn(len(lenChoices))],
		Off:    offChoices[r.Intn(len(offChoices))],
		Grow:   growChoices[r.Intn(len(growChoices))],
		Iters:  5 + r.Intn(8),
		Nested: r.Intn(4) == 0,
		Twice:  r.Intn(3) == 0,
		Split:  seed/4%4 != 3, // three in four, for each mix
	}}
	n := 1 + r.Intn(4)
	must := -1
	if prof.Must != nil {
		must = r.Intn(n)
	}
	after := prof.mustAfter && (mix == Mix{} || r.Intn(2) == 0)
	for k := 0; k < n; k++ {
		t := prof.Targets[r.Intn(len(prof.Targets))]
		pools := t.pools
		if k == must {
			pools = prof.Must
		}
		pool := pools.benign
		retained := false
		switch x := r.Float64(); {
		case x < mix.Retain:
			pool = pools.retain
			retained = true
		case x < mix.Retain+mix.Near && len(pools.near) > 0:
			pool = pools.near
		}
		text := pool[r.Intn(len(pool))]
		if k == must && after {
			p.After = append(p.After, strings.ReplaceAll(text, "$X", "last"))
			continue
		}
		if retained {
			p.Retained = append(p.Retained, t.Expr)
		}
		if k == must {
			p.Feature = t.Expr
		}
		p.Body = append(p.Body, strings.ReplaceAll(text, "$X", t.Expr))
	}
	return p
}

// Render returns the program source.
func (p *FlagProgram) Render() string {
	v := p.Vars
	if v.Iters == 0 {
		v = defaultVars
	}
	var b strings.Builder
	for _, s := range p.Body {
		fmt.Fprintf(&b, "\t\t%s\n", s)
	}
	parts := append([]string{}, p.Profile.parts...)
	for _, d := range onDemand {
		if strings.Contains(b.String(), d.token) {
			parts = append(parts, d.part)
		}
	}
	return prelude(parts) + p.Profile.frame(v, b.String(), strings.Join(p.After, "\n\t\t"))
}

// MinimiseFlag deletes body statements while pred holds.
func MinimiseFlag(p *FlagProgram, pred func(src string) bool) *FlagProgram {
	cur := *p
	cur.Body = append([]string{}, p.Body...)
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(cur.Body); i++ {
			cand := cur
			cand.Body = append(append([]string{}, cur.Body[:i]...), cur.Body[i+1:]...)
			if pred(cand.Render()) {
				cur = cand
				changed = true
				i--
			}
		}
		if len(cur.After) > 0 {
			cand := cur
			cand.After = nil
			if pred(cand.Render()) {
				cur = cand
				changed = true
			}
		}
	}
	return &cur
}

// gatedGo hands $X to a goroutine that reads it only after finish opens the
// gate: a reader that certainly outlives the iteration, without a race.
const gatedGo = "wg.Add(1)\n\t\tgo func(p []byte) {\n\t\t\tdefer wg.Done()\n\t\t\t<-gate\n\t\t\ts := 0\n\t\t\tfor _, c := range p {\n\t\t\t\ts += int(c)\n\t\t\t}\n\t\t\tgch <- s\n\t\t}($X)"

// bytePools act on a non-empty []byte of at least three elements.
var bytePools = stmtPools{
	benign: []string{
		"read($X)",
		"use($X[0])",
		"fill($X, i)",
		"copy($X, src[i%len(src):])",
		"$X[len($X)-1] = byte(i + 1)",
		"{\n\t\t\ttmp := $X[:len($X)/2]\n\t\t\tread(tmp)\n\t\t}",
		"out = append(out, string($X))",
		"read(id($X))",
		"readBoth($X, $X)",
		"for j := range $X {\n\t\t\tuse($X[j])\n\t\t}",
		"{\n\t\t\th := $X\n\t\t\tfor len(h) > 0 {\n\t\t\t\tuse(h[0])\n\t\t\t\th = h[1:]\n\t\t\t}\n\t\t}",
		"if i%2 == 0 {\n\t\t\tread($X)\n\t\t} else {\n\t\t\tuse($X[1])\n\t\t}",
		"if i%3 == 1 {\n\t\t\tread($X)\n\t\t\tcontinue\n\t\t}",
	},
	near: []string{
		"use(byte(cap($X)))",
		"{\n\t\t\ty := append($X[:len($X):len($X)], byte(i))\n\t\t\tread(y)\n\t\t\tread($X)\n\t\t}",
		"{\n\t\t\ty := append($X, byte(i+1))\n\t\t\ty[0]++\n\t\t\tread(y)\n\t\t}",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\tuse(ifc.([]byte)[0])\n\t\t}",
		"{\n\t\t\tdone := make(chan int)\n\t\t\tgo func(p []byte) { done <- int(p[0]) }($X)\n\t\t\tuse(byte(<-done))\n\t\t}",
		"func() { use($X[1]) }()",
	},
	retain: []string{
		"read(sink)\n\t\tsink = $X",
		"kept = append(kept, $X)",
		"gm[i] = $X",
		"keep($X)",
		"keep9($X)",
		"remember($X)",
		"seen[&$X[0]] = true",
		"twice($X, $X)",
		"ch <- $X",
		"fns = append(fns, func() byte { return $X[0] })",
		"{\n\t\t\tx := $X\n\t\t\tfns = append(fns, func() byte { return x[0] ^ x[len(x)-1]*3 })\n\t\t}",
		"ss = append(ss, S{p: $X})",
		"read(res)\n\t\tres = $X[:2]",
		"read(prev)\n\t\tprev = $X",
		"if i%2 == 0 {\n\t\t\tkept = append(kept, $X[1:])\n\t\t}",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\tif s, ok := sinkI.([]byte); ok {\n\t\t\t\tread(s)\n\t\t\t}\n\t\t\tsinkI = ifc\n\t\t}",
		gatedGo,
		"defer read($X)",
		"func() {\n\t\t\tdefer func() {\n\t\t\t\tif r := recover(); r != nil {\n\t\t\t\t\tkept = append(kept, r.([]byte))\n\t\t\t\t}\n\t\t\t}()\n\t\t\tpanic($X)\n\t\t}()",
		"ptrs = append(ptrs, &$X[1])",
		"arr[i%3] = $X",
	},
}

// emptyPools act on a []byte that may be nil or empty.
var emptyPools = stmtPools{
	benign: []string{
		"read($X)",
		"use(byte(len($X)))",
		"if $X == nil {\n\t\t\tuse(7)\n\t\t}",
		"out = append(out, string($X))",
	},
	retain: []string{
		"kept = append(kept, $X)",
		"read(sink)\n\t\tsink = $X",
		"if $X == nil {\n\t\t\tuse(9)\n\t\t} else {\n\t\t\tgm[i] = $X\n\t\t}",
	},
}

// methodPools pass the buffer through method values and method expressions.
var methodPools = stmtPools{
	benign: []string{
		"{\n\t\t\tf := acc.sum\n\t\t\tf($X)\n\t\t}",
		"apply(acc.sum, $X)",
		"{\n\t\t\tf := (*account).sum\n\t\t\tf(acc, $X)\n\t\t}",
		"{\n\t\t\tf := box{p: $X}.first\n\t\t\tuse(f())\n\t\t}",
	},
	retain: []string{
		"{\n\t\t\tf := acc.hold\n\t\t\tf($X)\n\t\t}",
		"apply(acc.hold, $X)",
		"{\n\t\t\tf := (*account).hold\n\t\t\tf(acc, $X)\n\t\t}",
		"fns = append(fns, box{p: $X}.first)",
		"fns = append(fns, (&box{p: $X}).last)",
		"defer apply(acc.sum, $X)",
	},
}

// genericPools pass the buffer through generic functions and types.
var genericPools = stmtPools{
	benign: []string{
		"read(idG($X))",
		"{\n\t\t\tvar h holderG[[]byte]\n\t\t\th.set($X)\n\t\t\tread(h.get())\n\t\t}",
		"use(byte(countG($X)))",
		"fillG($X, byte(i+1))",
	},
	near: []string{
		"mapG($X, func(c byte) byte { return c + 1 })",
		"show(v)",
	},
	retain: []string{
		"read(sink)\n\t\tstoreG(&sink, $X)",
		"kept = pushG(kept, $X)",
		"read(held.get())\n\t\theld.set($X)",
		"putG(gm, i, idG($X))",
		"pairs = append(pairs, pairG[T, []byte]{v, $X}.second())",
	},
}

// reflectPools pass the buffer through package reflect.
var reflectPools = stmtPools{
	benign: []string{
		"use(byte(reflect.ValueOf($X).Len()))",
		"use(byte(reflect.ValueOf($X).Index(1).Uint()))",
		"read(reflect.ValueOf($X).Bytes())",
		"reflect.ValueOf($X).Index(0).SetUint(uint64(i + 1))",
		"reflect.Copy(reflect.ValueOf($X), reflect.ValueOf(src))",
		"if reflect.DeepEqual($X, src[:len($X)]) {\n\t\t\tuse(1)\n\t\t}",
	},
	retain: []string{
		"read(sink)\n\t\tsink = reflect.ValueOf($X).Bytes()",
		"rvs = append(rvs, reflect.ValueOf($X))",
		"kept = append(kept, reflect.ValueOf($X).Slice(0, 2).Interface().([]byte))",
		"read(sink)\n\t\treflect.ValueOf(&sink).Elem().Set(reflect.ValueOf($X))",
		"reflect.ValueOf(keep).Call([]reflect.Value{reflect.ValueOf($X)})",
	},
}

// The values body statements put into a slot. For every i a frame uses, they
// differ in each byte from one another, from the frame's own Put and from
// slotTail, so a stale reference to any of them is seen, whatever statement
// ran before.
const (
	slotNew   = "src[i%7+9:i%7+12]"
	slotOther = "src[i%5+6:i%5+9]"
)

// slotPools act on the container itself. The last nine retaining statements
// each read a replaced value by a way that is easy to miss; the last benign
// ones and the near ones are the same shapes with the read before the Put.
// The near ones return the value from an accessor or hide the reader itself
// (behind an alias, an interface, a copy, or a store of the whole array), so
// declining them is expected.
// A shape that needs a container of its own (an outer struct, a slice of
// containers, a global array) does not mention $X: building one from *$X
// would add a copy of the container that hides the shape.
var slotPools = stmtPools{
	benign: []string{
		"read($X.slots[(i+1)%4])",
		"use(byte(len($X.slots)))",
		"{\n\t\t\told := $X.slots[i%4]\n\t\t\tread(old)\n\t\t\t$X.Put(i%4, " + slotOther + ")\n\t\t}",
		"{\n\t\t\tin := src[i%7 : i%7+3]\n\t\t\td := make([]byte, len(in))\n\t\t\tcopy(d, in)\n\t\t\t$X.slots[i%4] = d\n\t\t\tread(d)\n\t\t\t$X.Put(i%4, " + slotOther + ")\n\t\t}",
		"{\n\t\t\tp := &$X.slots[i%4][1]\n\t\t\tuse(*p)\n\t\t\t$X.Put(i%4, " + slotOther + ")\n\t\t}",
		"$X.ReadBefore(i%4, func() { $X.Put(i%4, " + slotOther + ") })",
	},
	near: []string{
		"read($X.Get(i % 4))",
		"read($X.slots[i%4])\n\t\ttheCache = $X\n\t\tout = append(out, fmt.Sprint(putStringer(i)))",
		"read(aliasGet($X, i%4))\n\t\t$X.Put(i%4, " + slotOther + ")",
		"{\n\t\t\ttheCache = $X\n\t\t\tvar g slotGetter = cacheGetter{}\n\t\t\tread(g.get(i % 4))\n\t\t\t$X.Put(i%4, " + slotOther + ")\n\t\t}",
		"{\n\t\t\tvar o outerCache\n\t\t\to.c.Put(i%4, src[i%7:i%7+3])\n\t\t\tsnap := o\n\t\t\tread(snap.c.slots[i%4])\n\t\t\to.c.Put(i%4, " + slotOther + ")\n\t\t}",
		"{\n\t\t\txs := make([]Cache, 1)\n\t\t\txs[0].Put(i%4, src[i%7:i%7+3])\n\t\t\tys := append([]Cache(nil), xs...)\n\t\t\tread(ys[0].slots[i%4])\n\t\t\txs[0].Put(i%4, " + slotOther + ")\n\t\t}",
		"{\n\t\t\told := []byte{byte(i + 1), byte(i + 2), byte(i + 3)}\n\t\t\tx := [4][]byte{old}\n\t\t\tgslots = x\n\t\t\tread(old)\n\t\t\tputGlobal(0, " + slotOther + ")\n\t\t}",
	},
	retain: []string{
		"kept = append(kept, $X.Get(i%4))",
		"{\n\t\t\told := *$X\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old.slots[i%4])\n\t\t}",
		"{\n\t\t\told := $X.slots\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old[i%4])\n\t\t}",
		"{\n\t\t\tp := &$X.slots[i%4]\n\t\t\told := *p\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
		"{\n\t\t\told := loadSlot(&$X.slots[i%4])\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
		"{\n\t\t\told := (*cacheView)($X).slots[i%4]\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
		"shelf.c = *$X\n\t\t$X.Put(i%4, " + slotNew + ")\n\t\tread(shelf.c.slots[i%4])",
		"slotPtrs = append(slotPtrs, &$X.slots[i%4])\n\t\tkept = append(kept, *slotPtrs[0])",
		"snaps = append(snaps, *$X)",
		"$X.slots[(i+1)%4] = $X.slots[i%4]",
		// The local that was stored, read after a later Put replaced it.
		// The length is a len(...): a constant one compiles to an array the
		// analysis does not take for a fresh slice, which declines the site.
		"{\n\t\t\tin := src[i%7 : i%7+3]\n\t\t\td := make([]byte, len(in))\n\t\t\tcopy(d, in)\n\t\t\t$X.slots[i%4] = d\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(d)\n\t\t}",
		// An interior pointer that does not outlive the block.
		"{\n\t\t\tp := &$X.slots[i%4][1]\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tuse(*p)\n\t\t}",
		// The Put runs in a callback, between a method's load and its read.
		"$X.ReadAfter(i%4, func() { $X.Put(i%4, " + slotNew + ") })",
		// The Put runs in a String method that fmt calls.
		"{\n\t\t\told := $X.slots[i%4]\n\t\t\ttheCache = $X\n\t\t\tout = append(out, fmt.Sprint(putStringer(i)))\n\t\t\tread(old)\n\t\t}",
		// The accessor takes the container under an alias of its type.
		"{\n\t\t\told := aliasGet($X, i%4)\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
		// The accessor is only ever called through an interface.
		"{\n\t\t\ttheCache = $X\n\t\t\tvar g slotGetter = cacheGetter{}\n\t\t\told := g.get(i % 4)\n\t\t\t$X.Put(i%4, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
		// The copy is of a struct that encloses the container's struct.
		"{\n\t\t\tvar o outerCache\n\t\t\to.c.Put(i%4, src[i%7:i%7+3])\n\t\t\tsnap := o\n\t\t\to.c.Put(i%4, " + slotNew + ")\n\t\t\tread(snap.c.slots[i%4])\n\t\t}",
		// The copy is made by append, with no load of the container.
		"{\n\t\t\txs := make([]Cache, 1)\n\t\t\txs[0].Put(i%4, src[i%7:i%7+3])\n\t\t\tys := append([]Cache(nil), xs...)\n\t\t\txs[0].Put(i%4, " + slotNew + ")\n\t\t\tread(ys[0].slots[i%4])\n\t\t}",
		// A global container is assigned whole, with storage owned elsewhere.
		"{\n\t\t\told := []byte{byte(i + 1), byte(i + 2), byte(i + 3)}\n\t\t\tx := [4][]byte{old}\n\t\t\tgslots = x\n\t\t\tputGlobal(0, " + slotNew + ")\n\t\t\tread(old)\n\t\t}",
	},
}

// nodePools act on a record allocated behind a pointer. The typed rewrite
// never keeps a field's array for one (see nodeFieldPools).
var nodePools = stmtPools{
	benign: []string{
		"scanN($X)",
		"$X.data = append($X.data[:0], byte(i), byte(i+1))",
		"$X.tag = \"t\"",
		"useN($X.id * 3)",
		"readN(idN($X))",
		"if i%2 == 0 {\n\t\t\tscanN($X)\n\t\t}",
		"{\n\t\t\tcp := *$X\n\t\t\treadN(&cp)\n\t\t}",
	},
	near: []string{
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\treadN(ifc.(*Node))\n\t\t}",
		"func() { readN($X) }()",
		"{\n\t\t\tdone := make(chan int)\n\t\t\tgo func(n *Node) { done <- n.id }($X)\n\t\t\tuseN(<-done)\n\t\t}",
	},
	retain: []string{
		"readN(sinkN)\n\t\tsinkN = $X",
		"keptN = append(keptN, $X)",
		"gmN[i] = $X",
		"keepN($X)",
		"keepN9($X)",
		"rememberN($X)",
		"seenN[$X] = true",
		"twiceN($X, $X)",
		"readN(prevN)\n\t\tprevN = $X",
		"$X.data = append($X.data, byte(i+3))\n\t\tkept = append(kept, $X.data)",
		"chN <- $X",
		"fnsN = append(fnsN, func() int { return $X.id })",
		"idPtrs = append(idPtrs, &$X.id)",
		"$X.data = append($X.data, byte(i+9))\n\t\tkeptV = append(keptV, *$X)",
		"$X.next = prevN\n\t\tprevN = $X",
		"if i%2 == 0 {\n\t\t\tkeptN = append(keptN, $X)\n\t\t}",
	},
}

// nodeFieldPools act on a record declared by value (var x Node), the one form
// whose slice fields the typed rewrite can keep across iterations. It keeps a
// field's backing array when the field's only uses are length, range and
// element access, here and in the functions the record's address is passed to
// (retainableFields in internal/reuse), so scanN ranges over the field instead
// of passing it on. Each retaining statement but the last three fills the
// array and keeps it, part of it or an address in it, by a use that rule must
// reject.
//
// Without a seed a kept field is always empty: only a decoder can fill one,
// and the re-entry guard declines every loop that calls a decoder. The
// force_fields fault keeps the filled ones.
var nodeFieldPools = stmtPools{
	benign: []string{
		"scanN(&$X)",
		"useN(len($X.data) + $X.id)",
		"for _, c := range $X.data {\n\t\t\tuse(c)\n\t\t}",
		"for j := range $X.data {\n\t\t\t$X.data[j]++\n\t\t}",
		"if len($X.data) > 1 {\n\t\t\tuse($X.data[1])\n\t\t}",
		"$X.data = append($X.data[:0], byte(i), byte(i+1))",
		"$X.data = append($X.data, byte(i+1), byte(i*3+2))\n\t\tread($X.data[1:])",
	},
	near: []string{
		"fillN(&$X, i)\n\t\tscanN(&$X)",
		"if $X.data == nil {\n\t\t\tuse(3)\n\t\t}",
	},
	retain: []string{
		"$X.data = append($X.data, byte(i+3))\n\t\tkept = append(kept, $X.data)",
		"$X.data = append($X.data, byte(i+4), byte(i+5))\n\t\tkept = append(kept, $X.data[1:])",
		"$X.data = append($X.data, byte(i+9))\n\t\tkeptV = append(keptV, $X)",
		"$X.data = append($X.data, byte(i+1), byte(i*3+2))\n\t\tptrs = append(ptrs, &$X.data[0])",
		"$X.data = append($X.data, byte(i+1), byte(i*3+2))\n\t\tptrs = append(ptrs, &($X.data[1]))",
		"{\n\t\t\t$X.data = append($X.data, byte(i+6))\n\t\t\td := $X.data\n\t\t\tread(sink)\n\t\t\tsink = d\n\t\t}",
		"fillN(&$X, i)\n\t\tkept = append(kept, $X.data)",
		"fillN(&$X, i)\n\t\tholdN(&$X)",
		"fillN(&$X, i)\n\t\tkept = append(kept, idN(&$X).data[:1])",
		"keptN = append(keptN, &$X)",
		"idPtrs = append(idPtrs, &$X.id)",
		"fnsN = append(fnsN, func() int { return $X.id })",
	},
}

var recPools = stmtPools{
	benign: []string{
		"readR($X)",
		"$X[0].id = i + 1",
		"$X[len($X)-1].data = append($X[len($X)-1].data[:0], byte(i))",
		"for j := range $X {\n\t\t\t$X[j].tag = \"r\"\n\t\t}",
		"readR($X[:1])",
		"for _, r := range $X {\n\t\t\tuse(byte(r.id + len(r.data)))\n\t\t}",
	},
	near: []string{
		"func() { readR($X) }()",
		"{\n\t\t\ty := append($X, Rec{id: i})\n\t\t\ty[0].id++\n\t\t\treadR(y)\n\t\t}",
		"{\n\t\t\tvar ifc interface{} = $X\n\t\t\treadR(ifc.([]Rec))\n\t\t}",
	},
	retain: []string{
		"keptR = append(keptR, $X)",
		"gmR[i] = $X[1:]",
		"recPtrs = append(recPtrs, &$X[0])",
		"$X[1].data = append($X[1].data, byte(i+5))\n\t\tkept = append(kept, $X[1].data)",
		"keepR($X)",
		"fnsN = append(fnsN, func() int { return $X[0].id })",
		"idPtrs = append(idPtrs, &$X[1].id)",
	},
}

// preludePart is a slice of the shared declarations with the reads finish
// performs on them, so that every retained reference is observed.
type preludePart struct{ imports, decls, finish string }

var preludeParts = map[string]preludePart{
	"byte": {
		decls: `
type S struct{ p []byte }

var (
	sum   int
	gsum  int
	sink  []byte
	sinkI interface{}
	kept  [][]byte
	arr   [3][]byte
	gm    = map[int][]byte{}
	seen  = map[*byte]bool{}
	ptrs  []*byte
	fns   []func() byte
	ss    []S
	res   []byte
	out   []string
	prev  []byte
	ch    = make(chan []byte, 1024)
	gch   = make(chan int, 1024)
	gate  = make(chan struct{})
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
func keep(p []byte) {
	read(sink)
	sink = p
}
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
	read(sink)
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
`,
		finish: `	close(gate)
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
	for _, k := range arr {
		read(k)
	}
	for k := 0; k < 64; k++ {
		read(gm[k])
	}
	n := 0
	for p := range seen {
		n += int(*p)
	}
	use(byte(n))
	use(byte(len(seen)))
	for _, p := range ptrs {
		use(*p)
	}
	for _, f := range fns {
		use(f())
	}
	for _, s := range ss {
		read(s.p)
	}
	read(res)
	for _, o := range out {
		read([]byte(o))
	}
`},
	"node": {
		decls: `
type Node struct {
	id   int
	data []byte
	tag  string
	next *Node
}

var (
	sinkN *Node
	prevN *Node
	keptN []*Node
	keptV []Node
	gmN   = map[int]*Node{}
	seenN = map[*Node]bool{}
	chN   = make(chan *Node, 1024)
)

func useN(v int) { sum = sum*31 + v }
func readN(n *Node) {
	if n == nil {
		return
	}
	scanN(n)
}

// scanN uses no field in a way that stops the rewrite from keeping its array.
func scanN(n *Node) {
	useN(n.id)
	for _, c := range n.data {
		use(c)
	}
	useN(len(n.tag))
	if n.next != nil {
		useN(n.next.id)
	}
}
func fillN(n *Node, k int) { n.data = append(n.data, byte(k+1), byte(k*3+2)) }
func holdN(n *Node)        { kept = append(kept, n.data) }
func idN(n *Node) *Node { return n }
func keepN(n *Node) {
	readN(sinkN)
	sinkN = n
}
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
	readN(sinkN)
	sinkN = r9
}
func rememberN(n *Node) { seenN[n] = true }
func twiceN(p, q *Node) {
	useN(p.id)
	keptN = append(keptN, q)
}
`,
		finish: `	close(chN)
	for c := range chN {
		readN(c)
	}
	readN(sinkN)
	readN(prevN)
	for _, k := range keptN {
		readN(k)
	}
	for k := range keptV {
		readN(&keptV[k])
	}
	for k := 0; k < 64; k++ {
		readN(gmN[k])
	}
	t := 0
	for k := range seenN {
		t += k.id
	}
	useN(t)
	useN(len(seenN))
`},
	"rec": {
		decls: `
type Rec struct {
	id   int
	data []byte
	tag  string
}

var (
	keptR   [][]Rec
	recPtrs []*Rec
	gmR     = map[int][]Rec{}
)

func readR(rs []Rec) {
	for _, r := range rs {
		sum = sum*31 + r.id
		read(r.data)
		use(byte(len(r.tag)))
	}
}
func keepR(rs []Rec) { keptR = append(keptR, rs[:1]) }
`,
		finish: `	for _, k := range keptR {
		readR(k)
	}
	for _, p := range recPtrs {
		readR([]Rec{*p})
	}
	for k := 0; k < 64; k++ {
		readR(gmR[k])
	}
`},
	"ints": { // shared by node and rec
		decls: `
var (
	fnsN   []func() int
	idPtrs []*int
)
`,
		finish: `	for _, f := range fnsN {
		sum = sum*31 + f()
	}
	for _, p := range idPtrs {
		sum = sum*31 + *p
	}
`},
	"slot": {
		decls: `
type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
`},
	// The slot analysis reasons about every use of the container type in the
	// program, so these are declared only when a body statement needs them.
	"slotget": {decls: "\nfunc (c *Cache) Get(i int) []byte { return c.slots[i] }\n"},
	"slotptrs": {
		decls:  "\nvar slotPtrs []*[]byte\n",
		finish: "\tfor _, p := range slotPtrs {\n\t\tread(*p)\n\t}\n",
	},
	"snaps": {
		decls: "\nvar snaps []Cache\n",
		// Indexed, not ranged by value: copying the array here would itself
		// block the site and hide what the body statement does.
		finish: "\tfor k := range snaps {\n\t\tfor j := range snaps[k].slots {\n\t\t\tread(snaps[k].slots[j])\n\t\t}\n\t}\n",
	},
	"loadslot":  {decls: "\nfunc loadSlot(p *[]byte) []byte { return *p }\n"},
	"cacheview": {decls: "\ntype cacheView Cache\n"},
	"shelf":     {decls: "\nvar shelf struct{ c Cache }\n"},
	"readafter": {decls: `
func (c *Cache) ReadAfter(i int, f func()) {
	old := c.slots[i]
	f()
	read(old)
}
`},
	"readbefore": {decls: `
func (c *Cache) ReadBefore(i int, f func()) {
	old := c.slots[i]
	read(old)
	f()
}
`},
	// putStringer and cacheGetter reach the container through theCache: a
	// field holding it would show the container to fmt or to the interface
	// conversion, which declines the site for another reason.
	"thecache": {decls: "\nvar theCache *Cache\n"},
	"putstringer": {decls: `
type putStringer int

func (p putStringer) String() string {
	i := int(p)
	theCache.Put(i%4, ` + slotNew + `)
	return "x"
}
`},
	"slotgetter": {decls: `
type slotGetter interface{ get(i int) []byte }
type cacheGetter struct{}

func (cacheGetter) get(i int) []byte { return theCache.slots[i] }
`},
	"aliasget": {decls: `
type cacheAlias = Cache

func aliasGet(c *cacheAlias, i int) []byte { return c.slots[i] }
`},
	"outercache": {decls: "\ntype outerCache struct{ c Cache }\n"},
	"gslots": {decls: `
var gslots [4][]byte

func putGlobal(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	gslots[i] = d
}
`},
	"method": {
		decls: `
type account struct{ held [][]byte }

func (a *account) sum(p []byte)  { read(p) }
func (a *account) hold(p []byte) { a.held = append(a.held, p) }

type box struct{ p []byte }

func (b box) first() byte { return b.p[0] }
func (b *box) last() byte { return b.p[len(b.p)-1] }

func apply(f func([]byte), p []byte) { f(p) }

var acc = &account{}
`,
		finish: `	for _, p := range acc.held {
		read(p)
	}
`},
	"generic": {
		decls: `
type holderG[E any] struct{ v E }

func (h *holderG[E]) set(v E) { h.v = v }
func (h *holderG[E]) get() E  { return h.v }

type pairG[A, B any] struct {
	a A
	b B
}

func (p pairG[A, B]) second() B { return p.b }

func idG[E any](v E) E               { return v }
func storeG[E any](p *E, v E)        { *p = v }
func pushG[E any](s []E, v E) []E    { return append(s, v) }
func putG[E any](m map[int]E, k int, v E) { m[k] = v }
func countG[E comparable](s []E) (n int) {
	var z E
	for _, v := range s {
		if v == z {
			n++
		}
	}
	return n
}
func fillG[E any](s []E, v E) {
	for i := range s[1:] {
		s[i] = v
	}
}
func mapG[E any](s []E, f func(E) E) {
	for i := range s {
		s[i] = f(s[i])
	}
}

type recG[E any] struct {
	v    E
	data []byte
}

func show(v any) { out = append(out, fmt.Sprint(v)) }

var (
	held  holderG[[]byte]
	pairs [][]byte
)
`,
		finish: `	read(held.get())
	for _, p := range pairs {
		read(p)
	}
`},
	"reflect": {
		imports: "\t\"reflect\"\n",
		decls:   "\nvar rvs []reflect.Value\n",
		finish: `	for _, v := range rvs {
		read(v.Bytes())
	}
`},
}

// onDemand maps a token of a body statement to the part that declares it.
var onDemand = []struct{ token, part string }{
	{".Get(", "slotget"}, {"slotPtrs", "slotptrs"}, {"snaps", "snaps"},
	{"loadSlot(", "loadslot"}, {"cacheView", "cacheview"}, {"shelf.", "shelf"},
	{".ReadAfter(", "readafter"}, {".ReadBefore(", "readbefore"}, {"theCache", "thecache"},
	{"putStringer(", "putstringer"}, {"slotGetter", "slotgetter"}, {"aliasGet(", "aliasget"},
	{"outerCache", "outercache"}, {"gslots", "gslots"},
}

// prelude returns the file header, declarations and finish for the parts.
func prelude(parts []string) string {
	want := map[string]bool{}
	for _, p := range parts {
		want[p] = true
	}
	want["ints"] = want["node"] || want["rec"]
	names := []string{}
	for n, ok := range want {
		if ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	names = append([]string{"byte"}, names...)
	var imports, decls, finish strings.Builder
	for _, n := range names {
		p := preludeParts[n]
		imports.WriteString(p.imports)
		decls.WriteString(p.decls)
		finish.WriteString(p.finish)
	}
	return "package main\n\nimport (\n\t\"fmt\"\n" + imports.String() + "\t\"sync\"\n)\n" + decls.String() +
		"\nfunc finish() {\n" + finish.String() + "\tfmt.Println(sum, gsum)\n}\n"
}

// loop wraps the per-iteration statements and calls to the enclosing
// function as the frame variant asks.
func (v frameVars) work(sig, call, setup, iter, body, tail string) string {
	open, close := "", ""
	if v.Nested {
		open, close = "\tfor rep := 0; rep < 2; rep++ {\n", "\t}\n"
	}
	calls := "\t" + call + "\n"
	if v.Twice {
		calls += calls
	}
	return "\nfunc " + sig + " {\n" + setup + open + "\tfor i := 0; i < n; i++ {\n" + iter + body + "\t}\n" + close + tail + "}\n\nfunc main() {\n" + calls + "\tfinish()\n}\n"
}

func (v frameVars) call(fn string) string { return fmt.Sprintf("%s(%d)", fn, v.Iters) }

func (v frameVars) bufDecl(name string) string {
	return fmt.Sprintf("\t\t%s := make([]byte, %s)\n\t\tcopy(%s, src[%s:])\n", name, v.Len, name, v.Off)
}

func (v frameVars) growDecl(name, count string) string {
	return fmt.Sprintf("\t\tvar %s []byte\n\t\tfor j := 0; j < %s; j++ {\n\t\t\t%s = append(%s, src[(i+j)%%len(src)])\n\t\t}\n", name, count, name, name)
}

// regionDecl declares two sibling buffers. Each is read while it must still be
// zero, and then every byte is set to a value that depends on the iteration,
// so a stale reference to any part of either is seen.
const regionDecl = `		m := 8 + i%5
		a := make([]byte, m)
		b := make([]byte, m+3)
		read(a)
		read(b)
		for j := range a {
			a[j] = byte(i*16 + j + 1)
		}
		for j := range b {
			b[j] = byte(200 - i*16 - j)
		}
`

func frameBytes(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "", v.bufDecl("buf"), body, "")
}

// frameTyped has one record behind a pointer and one declared by value: only
// the second can keep the array of its slice field.
func frameTyped(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "", recordDecl+"\t\tscanN(node)\n\t\tscanN(&val)\n", body, "")
}

const recordDecl = "\t\tnode := &Node{id: i}\n\t\tvar val Node\n\t\tval.id = i*3 + 1\n"

func frameTypedSlices(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "", "\t\trecs := make([]Rec, 2+(i*3)%4)\n\t\treadR(recs)\n\t\tfor j := range recs {\n\t\t\trecs[j].id = i*7 + j + 1\n\t\t}\n", body, "")
}

func frameGrowth(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "", v.growDecl("g", v.Grow)+v.growDecl("z", "(i+2)%3"), body+"\t\tuse(byte(len(z)))\n", "")
}

func frameSlots(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "\tc := &Cache{}\n", "\t\tc.Put(i%4, src[i%5:i%5+3+(i*3)%7])\n", body, slotTail)
}

// slotTail replaces every slot once more, so that a reference to a slot's last
// value is stale too, and then reads the container. The new values are shorter
// than any other: one that did not fit would get fresh storage.
const slotTail = "\tfor k := range c.slots {\n\t\tc.Put(k, src[20-k:22-k])\n\t}\n\tfor k := range c.slots {\n\t\tread(c.slots[k])\n\t}\n"

// frameRegions has a third sibling that no body statement names, so that a
// cohort still forms beside a buffer that is declined.
func frameRegions(v frameVars, body, after string) string {
	return v.work("work(n int)", v.call("work"), "", regionDecl+
		"\t\tw := make([]byte, m/2)\n\t\tread(w)\n\t\tcopy(w, src[i%9:])\n", body+"\t\tread(w)\n", "")
}

// frameAux is the bytes frame with the feature statement either in the loop,
// on its buffer, or after it, on a buffer of its own. In the loop the
// re-entry proof declines the whole loop for any call through a method value
// or package reflect, so only the second placement can exercise a rewrite.
func frameAux(v frameVars, body, after string) string {
	tail := ""
	if after != "" {
		tail = "\t{\n\t\ti := n\n\t\tlast := make([]byte, 5+i%4)\n\t\tcopy(last, src[i%7:])\n\t\t" + after + "\n\t}\n"
	}
	return v.work("work(n int)", v.call("work"), "", v.bufDecl("buf"), body+"\t\tread(buf)\n", tail)
}

// frameGenerics allocates inside a generic function with two
// instantiations, which share one rewrite.
func frameGenerics(v frameVars, body, after string) string {
	calls := fmt.Sprintf("work(%d, 7)\n\twork(%d, \"seven\")", v.Iters, v.Iters-2)
	return v.work("work[T any](n int, v T)", calls, "", v.bufDecl("buf")+
		"\t\taux := make([]byte, 5+i%4)\n\t\tread(aux)\n\t\tfill(aux, i)\n\t\trec := &recG[T]{v: v}\n\t\tread(rec.data)\n\t\trec.data = append(rec.data, byte(i))\n", body+"\t\tread(aux)\n\t\tread(rec.data)\n", "")
}

// frameCombined has the storage of every rewrite. One loop holds all of it, or,
// split, an outer loop holds the typed values and an inner one the rest: a
// cohort takes in every allocation confined to its loop, and the region
// analysis declines one with a member that contains pointers, so the flat form
// never has one. Reused storage lasts for one run of the loop it is declared
// before, so the inner loop has the frame's full iteration count. Its i
// continues where the last run stopped: each iteration has its own, below 64.
func frameCombined(v frameVars, body, after string) string {
	typed := recordDecl + "\t\trecs := make([]Rec, 2+(i*2)%3)\n\t\tfor j := range recs {\n\t\t\trecs[j].id = i*7 + j + 1\n\t\t}\n"
	bytes := v.bufDecl("buf") + v.growDecl("g", v.Grow) + regionDecl
	put := "\t\tc.Put(i%4, src[i%5:i%5+3+(i*3)%7])\n"
	iter, call := bytes+typed+put, v.call("work")
	if v.Split {
		iter = typed + fmt.Sprintf("\t\tfor i, end := i*%d, i*%[1]d+%[1]d; i < end; i++ {\n", v.Iters) + bytes + put
		body += "\t\t}\n"
		call = "work(4)"
	}
	return v.work("work(n int)", call, "\tc := &Cache{}\n", iter, body+"\t\tscanN(node)\n\t\tscanN(&val)\n\t\treadR(recs)\n", slotTail)
}
