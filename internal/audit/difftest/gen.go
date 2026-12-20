// Package difftest is audit tooling for issue #92 section 9. It generates
// small deterministic Go programs inside (and just outside) Alloy's
// supported subset, runs golife over them, and checks every analyser
// reclamation decision against an oracle that does not depend on Alloy:
// the program is re-executed with each proposed release point replaced by
// a destructive "poison" of the released backing store; any change in
// observable output proves the decision unsafe.
//
// It is test-only tooling: nothing in the production build imports it.
package difftest

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync"
)

// curProgram carries render options into renderUnit/renderOps (Render is
// not safe for concurrent use on one process: see Program.Render, which
// serialises via renderMu).
var curProgram *Program
var renderMu sync.Mutex

// Op is one node of a generated unit body. Ops are rendered to Go source;
// the tree form lets the minimiser delete nodes.
type Op struct {
	Kind string
	Src  string // buffer name the op reads/uses
	Dst  string // name the op defines, if any
	K    int
	ID   int
	Body []Op
	Else []Op
}

// Unit is one allocation and the operations applied to it.
type Unit struct {
	ID   int
	Len  int
	Cap  int
	Form int // 0 inline allocation, 1 allocation in mk, body in a callee taking the buffer
	Ops  []Op
}

// Program is a generated program.
type Program struct {
	Seed int64
	// Metamorphic variants (issue section 9.3). Wrap adds a lexical scope around
	// each unit body, Noise adds an irrelevant len() read after every top-level
	// op, Trail adds a direct read of the root buffer at the end of each unit.
	Wrap, Noise, Trail bool
	Quiet              bool // no fmt: the checksum is the panic value, so the model checker can see the whole program
	Units              []Unit
}

// OpKinds lists every operation kind the generator can emit.
var OpKinds = []string{
	"read", "write", "alias", "subslice", "reader", "keep", "pass", "branch", "loop",
	"defer", "gojoin", "gochan", "gofire", "append", "copy", "wrapstruct", "mapstore",
	"closure", "iface", "recoverpanic", "reslice", "swapglobal", "forrange", "selectchan",
}

type genState struct {
	r      *rand.Rand
	nextID int
	names  []string // live aliases of the unit buffer
	spawns int      // goroutine hand-offs not yet joined
}

func (g *genState) id() int { g.nextID++; return g.nextID }

func (g *genState) pick() string { return g.names[g.r.Intn(len(g.names))] }

// Generate builds a deterministic program from a seed. profile selects
// the op mix: "simple" (mostly supported shapes), "ambiguous" (adds
// aliasing and escape ops) or "concurrent" (adds goroutine hand-offs).
func Generate(seed int64, profile string) *Program {
	g := &genState{r: rand.New(rand.NewSource(seed))}
	p := &Program{Seed: seed}
	if strings.HasPrefix(profile, "quiet-") {
		p.Quiet = true
		profile = strings.TrimPrefix(profile, "quiet-")
	}
	nUnits := 1 + g.r.Intn(3)
	for i := 0; i < nUnits; i++ {
		u := Unit{ID: i + 1, Len: 16, Cap: 16, Form: g.r.Intn(2)}
		if g.r.Intn(3) == 0 {
			u.Len = 8 + g.r.Intn(8)
		}
		g.names = []string{"b"}
		if u.Form == 1 {
			g.names = []string{"p"}
		}
		g.spawns = 0
		u.Ops = g.ops(profile, 1+g.r.Intn(5), 0)
		for g.spawns > 0 {
			u.Ops = append(u.Ops, Op{Kind: "join", ID: g.id()})
			g.spawns--
		}
		p.Units = append(p.Units, u)
	}
	return p
}

func (g *genState) ops(profile string, n, depth int) []Op {
	var out []Op
	for i := 0; i < n; i++ {
		out = append(out, g.op(profile, depth))
	}
	return out
}

func (g *genState) op(profile string, depth int) Op {
	kinds := []string{"read", "read", "write", "reader", "reader", "pass", "alias", "subslice", "branch", "loop", "forrange", "append", "copy", "reslice"}
	if profile != "simple" {
		kinds = append(kinds, "keep", "defer", "wrapstruct", "mapstore", "closure", "iface", "recoverpanic", "swapglobal")
	}
	if profile != "simple" {
		kinds = append(kinds, "gojoin", "gochan", "gofire", "selectchan")
	}
	if profile == "concurrent" {
		kinds = append(kinds, "gojoin", "gochan", "gofire", "gofire")
	}
	for {
		k := kinds[g.r.Intn(len(kinds))]
		if (k == "branch" || k == "loop") && depth >= 2 {
			continue
		}
		o := Op{Kind: k, ID: g.id(), Src: g.pick(), K: g.r.Intn(8)}
		switch k {
		case "alias", "subslice", "pass", "append", "reslice", "closure", "iface":
			o.Dst = fmt.Sprintf("v%d", o.ID)
			if k == "append" {
				// append may share the backing store when len < cap.
				o.Dst = fmt.Sprintf("v%d", o.ID)
			}
			g.names = append(g.names, o.Dst)
		case "branch":
			saved := append([]string{}, g.names...)
			o.Body = g.ops(profile, 1+g.r.Intn(2), depth+1)
			g.names = append([]string{}, saved...)
			if g.r.Intn(2) == 0 {
				o.Else = g.ops(profile, 1, depth+1)
			}
			g.names = saved
		case "loop":
			saved := append([]string{}, g.names...)
			o.Body = g.ops(profile, 1+g.r.Intn(2), depth+1)
			g.names = saved
		case "gofire", "gochan", "gojoin", "selectchan":
			if k == "gofire" {
				g.spawns++
			}
		}
		return o
	}
}

// Render returns the program source and a map from identifier to the
// static offset of that identifier from the start of the backing store
// (best effort; used by the poisoner).
func (p *Program) Render() string {
	renderMu.Lock()
	defer renderMu.Unlock()
	curProgram = p
	defer func() { curProgram = nil }()
	var b strings.Builder
	helpers := map[string]string{}
	var units strings.Builder
	var calls []string
	for _, u := range p.Units {
		renderUnit(&units, u, helpers)
		calls = append(calls, fmt.Sprintf("\tunit%d()", u.ID))
	}
	if p.Quiet {
		b.WriteString("package main\n\nimport (\n\t\"os\"\n\t\"sync\"\n)\n\n")
	} else {
		b.WriteString("package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"sync\"\n)\n\n")
	}
	b.WriteString("type S struct{ p []byte }\n\n")
	b.WriteString("var sink []byte\nvar gm = map[int][]byte{}\nvar sum int\nvar T = len(os.Args) > 0\nvar F = len(os.Args) > 1000\n\n")
	b.WriteString("func use(v byte) { sum = sum*31 + int(v) }\n\n")
	b.WriteString("var _ sync.WaitGroup\n\n")
	keys := make([]string, 0, len(helpers))
	for k := range helpers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(helpers[k])
		b.WriteString("\n")
	}
	b.WriteString(units.String())
	b.WriteString("func main() {\n")
	b.WriteString(strings.Join(calls, "\n"))
	if p.Quiet {
		b.WriteString("\n\tpanic(sum)\n}\n")
	} else {
		b.WriteString("\n\tfmt.Println(sum)\n}\n")
	}
	return b.String()
}

func renderUnit(w *strings.Builder, u Unit, helpers map[string]string) {
	// A unit that spawns needs a done channel / WaitGroup in scope.
	needs := needsSync(u.Ops)
	decls := ""
	if needs {
		decls = "\tvar wg sync.WaitGroup\n\tdone := make(chan int, 8)\n\tvar gr int\n\t_ = &wg\n\t_ = done\n\t_ = gr\n"
	}
	buf := "b"
	switch u.Form {
	case 0:
		fmt.Fprintf(w, "func unit%d() {\n\tb := make([]byte, %d, %d)\n\tb[0] = %d\n%s", u.ID, u.Len, u.Cap, u.ID, decls)
	default:
		buf = "p"
		fmt.Fprintf(w, "func mk%d() []byte {\n\tb := make([]byte, %d, %d)\n\tb[0] = %d\n\treturn b\n}\n\n", u.ID, u.Len, u.Cap, u.ID)
		fmt.Fprintf(w, "func unit%d() { f%d(mk%d()) }\n\n", u.ID, u.ID, u.ID)
		fmt.Fprintf(w, "func f%d(p []byte) {\n%s", u.ID, decls)
	}
	_ = buf
	if p0 := curProgram; p0 != nil && p0.Wrap {
		w.WriteString("\t{\n")
	}
	renderOps(w, u.Ops, helpers, 1, u)
	if p0 := curProgram; p0 != nil && p0.Trail {
		fmt.Fprintf(w, "\tuse(%s[0])\n", buf)
	}
	if p0 := curProgram; p0 != nil && p0.Wrap {
		w.WriteString("\t}\n")
	}
	if needs {
		w.WriteString("\tuse(byte(gr))\n\twg.Wait()\n\tuse(byte(gr))\n")
	}
	w.WriteString("}\n\n")
}

func needsSync(ops []Op) bool {
	for _, o := range ops {
		switch o.Kind {
		case "gojoin", "gochan", "gofire", "join", "selectchan":
			return true
		}
		if needsSync(o.Body) || needsSync(o.Else) {
			return true
		}
	}
	return false
}

func renderOps(w *strings.Builder, ops []Op, helpers map[string]string, ind int, u Unit) {
	tab := strings.Repeat("\t", ind)
	for _, o := range ops {
		id := o.ID
		switch o.Kind {
		case "read":
			fmt.Fprintf(w, "%suse(%s[0])\n", tab, o.Src)
		case "write":
			fmt.Fprintf(w, "%s%s[0] = byte(%d)\n", tab, o.Src, id)
		case "alias":
			fmt.Fprintf(w, "%s%s := %s\n%s_ = %s\n", tab, o.Dst, o.Src, tab, o.Dst)
		case "subslice":
			fmt.Fprintf(w, "%s%s := %s[0:%d]\n%s_ = %s\n", tab, o.Dst, o.Src, 1+o.K%3, tab, o.Dst)
		case "reslice":
			// Same start, shorter length: stays at offset zero, may be re-extended.
			fmt.Fprintf(w, "%s%s := %s[:1][:1]\n%s_ = %s\n", tab, o.Dst, o.Src, tab, o.Dst)
		case "reader":
			helpers["read"] = "func read(p []byte) { use(p[0]) }\n"
			fmt.Fprintf(w, "%sread(%s)\n", tab, o.Src)
		case "keep":
			helpers["keep"] = "func keep(p []byte) { sink = p }\n"
			fmt.Fprintf(w, "%skeep(%s)\n", tab, o.Src)
		case "pass":
			helpers["pass"] = "func pass(p []byte) []byte { use(p[0]); return p }\n"
			fmt.Fprintf(w, "%s%s := pass(%s)\n%s_ = %s\n", tab, o.Dst, o.Src, tab, o.Dst)
		case "branch":
			fmt.Fprintf(w, "%sif T {\n", tab)
			renderOps(w, o.Body, helpers, ind+1, u)
			if len(o.Else) > 0 {
				fmt.Fprintf(w, "%s} else {\n", tab)
				renderOps(w, o.Else, helpers, ind+1, u)
			}
			fmt.Fprintf(w, "%s}\n", tab)
		case "loop":
			fmt.Fprintf(w, "%sfor i%d := 0; i%d < %d; i%d++ {\n", tab, id, id, 1+o.K%3, id)
			renderOps(w, o.Body, helpers, ind+1, u)
			fmt.Fprintf(w, "%s}\n", tab)
		case "forrange":
			fmt.Fprintf(w, "%sfor _, x%d := range %s[:1] {\n%s\tuse(x%d)\n%s}\n", tab, id, o.Src, tab, id, tab)
		case "defer":
			fmt.Fprintf(w, "%sdefer func() { use(%s[0]) }()\n", tab, o.Src)
		case "gojoin":
			fmt.Fprintf(w, "%swg.Add(1)\n%sgo func() {\n%s\tdefer wg.Done()\n%s\tgr = int(%s[0])\n%s}()\n%swg.Wait()\n", tab, tab, tab, tab, o.Src, tab, tab)
		case "gochan":
			fmt.Fprintf(w, "%sgo func() { done <- int(%s[0]) }()\n%suse(byte(<-done))\n", tab, o.Src, tab)
		case "gofire":
			helpers["consume"] = "func consume(p []byte, done chan<- int) { v := p[0]; done <- int(v) }\n"
			fmt.Fprintf(w, "%sgo consume(%s, done)\n", tab, o.Src)
		case "selectchan":
			fmt.Fprintf(w, "%sselect {\n%scase done <- int(%s[0]):\n%s\tuse(byte(<-done))\n%s}\n", tab, tab, o.Src, tab, tab)
		case "join":
			fmt.Fprintf(w, "%suse(byte(<-done))\n", tab)
		case "append":
			fmt.Fprintf(w, "%s%s := append(%s, byte(%d))\n%s_ = %s\n", tab, o.Dst, o.Src, id, tab, o.Dst)
		case "copy":
			fmt.Fprintf(w, "%s{\n%s\tdst := make([]byte, 4)\n%s\tcopy(dst, %s)\n%s\tuse(dst[0])\n%s}\n", tab, tab, tab, o.Src, tab, tab)
		case "wrapstruct":
			fmt.Fprintf(w, "%s{\n%s\ts := S{p: %s}\n%s\tuse(s.p[0])\n%s}\n", tab, tab, o.Src, tab, tab)
		case "mapstore":
			fmt.Fprintf(w, "%sgm[%d] = %s\n", tab, id, o.Src)
		case "closure":
			fmt.Fprintf(w, "%s%s := %s\n%sfn%d := func() byte { return %s[0] }\n%suse(fn%d())\n%s_ = %s\n", tab, o.Dst, o.Src, tab, id, o.Dst, tab, id, tab, o.Dst)
		case "iface":
			fmt.Fprintf(w, "%s%s := %s\n%svar i%d interface{} = %s\n%suse(i%d.([]byte)[0])\n%s_ = %s\n", tab, o.Dst, o.Src, tab, id, o.Dst, tab, id, tab, o.Dst)
		case "recoverpanic":
			fmt.Fprintf(w, "%sfunc() {\n%s\tdefer func() { _ = recover() }()\n%s\tuse(%s[0])\n%s\tif T {\n%s\t\tpanic(\"x\")\n%s\t}\n%s}()\n", tab, tab, tab, o.Src, tab, tab, tab, tab)
		case "swapglobal":
			fmt.Fprintf(w, "%sif F {\n%s\tsink = %s\n%s}\n", tab, tab, o.Src, tab)
		case "append_unused":
		}
		if p0 := curProgram; p0 != nil && p0.Noise && ind == 1 && o.Src != "" {
			fmt.Fprintf(w, "%s_ = len(%s)\n", tab, o.Src)
		}
	}
}
