package difftest

import (
	"fmt"
	"math/rand"
	"strings"
)

// LoopProgram is a program whose interesting allocation is a per-iteration
// buffer; it targets the real transformer (`golife reuse`) rather than the
// analyser's release points. Each body statement is independently removable
// so the minimiser can work on the line list.
type LoopProgram struct {
	Seed int64
	Body []string
}

// loopStmts is the pool of per-iteration statements. Those that retain,
// carry or publish buf are the ones a sound transformer must refuse to
// reuse storage under. A statement that declares a local has its own block,
// since one program can draw it twice.
var loopStmts = []struct {
	Text   string
	Retain bool
}{
	{"fill(buf, i)", false},
	{"copy(buf, src[i%len(src):])", false},
	{"read(buf)", false},
	{"use(buf[0])", false},
	{"buf[L-1] = byte(i + 1)", false},
	{"for j := 0; j < L/2; j++ {\n\t\t\tbuf[j] = byte(i + j + 1)\n\t\t}", false},
	{"kept = append(kept, buf)", true},
	{"sink = buf", true},
	{"gm[i] = buf", true},
	{"keep(buf)", true},
	{"ch <- buf", true},
	{"fns = append(fns, func() byte { return buf[0] })", true},
	{"ss = append(ss, S{p: buf})", true},
	{"read(prev)\n\t\tprev = buf", true},
	{"res = buf[:2]", true},
	{"wg.Add(1)\n\t\tgo func(b []byte) {\n\t\t\tdefer wg.Done()\n\t\t\t<-gate\n\t\t\ts := 0\n\t\t\tfor _, c := range b {\n\t\t\t\ts += int(c)\n\t\t\t}\n\t\t\tmu.Lock()\n\t\t\tgsum += s\n\t\t\tmu.Unlock()\n\t\t}(buf)", true},
	{"if i%2 == 0 {\n\t\t\tkept = append(kept, buf[1:])\n\t\t}", true},
	{"buf = append(buf, byte(i))\n\t\tuse(buf[len(buf)-1])", false},
	{"{\n\t\t\ttmp := buf[:L/2]\n\t\t\tread(tmp)\n\t\t}", false},
	{"for i2 := range buf {\n\t\t\tuse(buf[i2])\n\t\t}", false},
	{"defer read(buf)", true},
	{"{\n\t\t\tvar ifc interface{} = buf\n\t\t\tuse(ifc.([]byte)[0])\n\t\t}", false},
	{"out = append(out, string(buf))", false},
	{"{\n\t\t\th := buf\n\t\t\tfor len(h) > 0 {\n\t\t\t\tuse(h[0])\n\t\t\t\th = h[1:]\n\t\t\t}\n\t\t}", false},
}

// GenerateLoop builds a loop program; retainBias in [0,1] is the share of
// statements drawn from the retaining pool.
func GenerateLoop(seed int64, retainBias float64) *LoopProgram {
	r := rand.New(rand.NewSource(seed))
	p := &LoopProgram{Seed: seed}
	n := 1 + r.Intn(4)
	for i := 0; i < n; i++ {
		for {
			s := loopStmts[r.Intn(len(loopStmts))]
			if s.Retain && r.Float64() > retainBias {
				continue
			}
			p.Body = append(p.Body, s.Text)
			break
		}
	}
	return p
}

func (p *LoopProgram) Render() string {
	var b strings.Builder
	b.WriteString(`package main

import (
	"fmt"
	"sync"
)

type S struct{ p []byte }

var (
	sum  int
	gsum int
	sink []byte
	kept [][]byte
	gm   = map[int][]byte{}
	fns  []func() byte
	ss   []S
	res  []byte
	out  []string
	mu   sync.Mutex
)

func use(v byte) { mu.Lock(); sum = sum*31 + int(v); mu.Unlock() }
func keep(p []byte) { sink = p }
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

func work(n int, src []byte) {
	var prev []byte
	_ = prev
	var wg sync.WaitGroup
	gate := make(chan struct{}) // opened after the last write: no race
	ch := make(chan []byte, 64)
	for i := 0; i < n; i++ {
		L := 4 + i%5
		buf := make([]byte, L)
		_ = buf
`)
	for _, s := range p.Body {
		fmt.Fprintf(&b, "\t\t%s\n", s)
	}
	b.WriteString(`	}
	close(gate)
	wg.Wait()
	close(ch)
	for c := range ch {
		read(c)
	}
	read(prev)
}

func main() {
	work(7, []byte("abcdefghijklmnopqrstuvwxyz"))
	read(sink)
	for _, k := range kept {
		read(k)
	}
	for k := 0; k < 8; k++ {
		read(gm[k])
	}
	for _, f := range fns {
		use(f())
	}
	for _, s := range ss {
		read(s.p)
	}
	read(res)
	fmt.Println(sum, gsum, len(out))
	for _, o := range out {
		fmt.Printf("%q\n", o)
	}
}
`)
	return b.String()
}

// typedStmts is the pool for typed (pointer-containing record) loop programs,
// the target of `golife reuse -typed`.
var typedStmts = []struct {
	Text   string
	Retain bool
}{
	{"node.tag = \"t\"", false},
	{"node.data = make([]byte, i+1)", false},
	{"node.data = append(node.data, byte(i))", false},
	{"readN(node)", false},
	{"useN(node.id)", false},
	{"node.id += 3", false},
	{"node.next = prev", true},
	{"keptN = append(keptN, node)", true},
	{"sinkN = node", true},
	{"gmN[i] = node", true},
	{"keepN(node)", true},
	{"prev = node", true},
	{"fnsN = append(fnsN, func() int { return node.id })", true},
	{"keptD = append(keptD, node.data)", true},
	{"ssN = append(ssN, W{n: node})", true},
	{"ch <- node", true},
	{"wg.Add(1)\n\t\tgo func(n *Node) {\n\t\t\tdefer wg.Done()\n\t\t\t<-gate\n\t\t\tmu.Lock()\n\t\t\tgsum += n.id + len(n.data)\n\t\t\tmu.Unlock()\n\t\t}(node)", true},
	{"{\n\t\t\tp2 := &node.data\n\t\t\tkeptP = append(keptP, p2)\n\t\t}", true},
}

// TypedProgram is a loop whose per-iteration object is a *Node (or Node).
type TypedProgram struct {
	Seed int64
	Form int // 0 &Node{}, 1 new(Node), 2 var node Node
	Body []string
}

// GenerateTyped builds a typed loop program.
func GenerateTyped(seed int64, retainBias float64) *TypedProgram {
	r := rand.New(rand.NewSource(seed))
	p := &TypedProgram{Seed: seed, Form: r.Intn(3)}
	n := 1 + r.Intn(4)
	for i := 0; i < n; i++ {
		for {
			s := typedStmts[r.Intn(len(typedStmts))]
			if s.Retain && r.Float64() > retainBias {
				continue
			}
			p.Body = append(p.Body, s.Text)
			break
		}
	}
	return p
}

func (p *TypedProgram) Render() string {
	var b strings.Builder
	b.WriteString(`package main

import (
	"fmt"
	"sync"
)

type Node struct {
	id   int
	next *Node
	data []byte
	tag  string
}

type W struct{ n *Node }

var (
	sum   int
	gsum  int
	sinkN *Node
	keptN []*Node
	keptD [][]byte
	keptP []*[]byte
	gmN   = map[int]*Node{}
	fnsN  []func() int
	ssN   []W
	mu    sync.Mutex
)

func useN(v int) { mu.Lock(); sum = sum*31 + v; mu.Unlock() }
func keepN(n *Node) { sinkN = n }
func readN(n *Node) {
	useN(n.id)
	useN(len(n.data))
	useN(len(n.tag))
	if n.next != nil {
		useN(n.next.id)
	}
}

func work(n int) {
	var prev *Node
	var wg sync.WaitGroup
	gate := make(chan struct{}) // opened after the last write: no race
	ch := make(chan *Node, 64)
	for i := 0; i < n; i++ {
`)
	switch p.Form {
	case 0:
		b.WriteString("\t\tnode := &Node{id: i}\n")
	case 1:
		b.WriteString("\t\tnode := new(Node)\n\t\tnode.id = i\n")
	default:
		b.WriteString("\t\tvar nodeV Node\n\t\tnode := &nodeV\n\t\tnode.id = i\n")
	}
	b.WriteString("\t\t_ = node\n")
	for _, s := range p.Body {
		fmt.Fprintf(&b, "\t\t%s\n", s)
	}
	b.WriteString(`	}
	close(gate)
	wg.Wait()
	close(ch)
	for c := range ch {
		readN(c)
	}
	if prev != nil {
		readN(prev)
	}
}

func main() {
	work(6)
	if sinkN != nil {
		readN(sinkN)
	}
	for _, k := range keptN {
		readN(k)
	}
	for k := 0; k < 8; k++ {
		if g := gmN[k]; g != nil {
			readN(g)
		}
	}
	for _, f := range fnsN {
		useN(f())
	}
	for _, d := range keptD {
		useN(len(d))
	}
	for _, p := range keptP {
		useN(len(*p))
	}
	for _, s := range ssN {
		readN(s.n)
	}
	fmt.Println(sum, gsum)
}
`)
	return b.String()
}
