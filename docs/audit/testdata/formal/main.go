// Command formal is an independent executable reference semantics for the
// ownership model of docs/audit/formal-model.md, plus a bounded differential
// check of internal/model.Verify against it.
//
//	go run ./docs/audit/testdata/formal [-n 300000] [-seed 1]
//
// Reference semantics (section 2 of the report): objects are retired by
// RELEASE; any READ/WRITE/RELEASE through a name bound to a retired object is
// a stale access. The explorer enumerates EVERY interleaving of the
// goroutines (blocking send/recv/wait honoured) over immutable states, so the
// verdict "unsafe" means some schedule reaches a stale access. Programs are
// drawn from the IR fragment internal/model accepts (no heap stores, no
// reuse). Verify must report use_after_free/double_release whenever the
// reference says unsafe (soundness) and must not when the reference says safe
// in every schedule (precision, informational).
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"sort"
	"strings"

	"github.com/anicoll/alloy/internal/model"
)

type gor struct {
	fn   int
	pc   int
	env  map[string]int
	done bool
}
type st struct {
	rel  map[int]bool
	gs   []gor
	buf  []int
	wg   int
	next int
}

func (s st) clone() st {
	n := st{rel: map[int]bool{}, buf: append([]int{}, s.buf...), wg: s.wg, next: s.next}
	for k, v := range s.rel {
		n.rel[k] = v
	}
	for _, g := range s.gs {
		e := map[string]int{}
		for k, v := range g.env {
			e[k] = v
		}
		n.gs = append(n.gs, gor{g.fn, g.pc, e, g.done})
	}
	return n
}
func (s st) key() string {
	var b strings.Builder
	var r []int
	for k := range s.rel {
		r = append(r, k)
	}
	sort.Ints(r)
	fmt.Fprint(&b, r, s.buf, s.wg, "|")
	for _, g := range s.gs {
		ns := []string{}
		for k, v := range g.env {
			ns = append(ns, fmt.Sprint(k, "=", v))
		}
		sort.Strings(ns)
		fmt.Fprint(&b, g.fn, ".", g.pc, g.done, ns, ";")
	}
	return b.String()
}

const chanCap = 1

// unsafeRef: does any schedule perform a stale access?
func unsafeRef(fns []model.Func) bool {
	seen := map[string]bool{}
	var dfs func(s st) bool
	dfs = func(s st) bool {
		k := s.key()
		if seen[k] {
			return false
		}
		seen[k] = true
		for i := range s.gs {
			g := s.gs[i]
			if g.done || g.pc >= len(fns[g.fn].Instrs) {
				continue
			}
			in := fns[g.fn].Instrs[g.pc]
			switch in.Op {
			case model.OpSend:
				if len(s.buf) >= chanCap {
					continue
				}
			case model.OpReceive:
				if len(s.buf) == 0 {
					continue
				}
			case model.OpWait:
				if s.wg > 0 {
					continue
				}
			}
			n := s.clone()
			ng := &n.gs[i]
			ng.pc++
			switch in.Op {
			case model.OpAlloc:
				n.next++
				ng.env[in.Name] = n.next
			case model.OpAlias:
				if o, ok := ng.env[in.Ptr]; ok {
					ng.env[in.Name] = o
				}
			case model.OpRead, model.OpWrite:
				if o, ok := ng.env[in.Ptr]; ok && n.rel[o] {
					return true
				}
			case model.OpRelease:
				if o, ok := ng.env[in.Ptr]; ok {
					if n.rel[o] {
						return true
					}
					n.rel[o] = true
				}
			case model.OpSend:
				if o, ok := ng.env[in.Ptr]; ok {
					n.buf = append(n.buf, o)
				}
			case model.OpReceive:
				ng.env[in.Name] = n.buf[0]
				n.buf = n.buf[1:]
			case model.OpAdd:
				n.wg += in.Param
			case model.OpSignal:
				if n.wg > 0 {
					n.wg--
				}
			case model.OpSpawn:
				e := map[string]int{}
				for j, p := range fns[1].Params {
					if o, ok := ng.env[in.Args[j]]; ok {
						e[p] = o
					}
				}
				n.gs = append(n.gs, gor{fn: 1, env: e})
			}
			if dfs(n) {
				return true
			}
		}
		return false
	}
	return dfs(st{rel: map[int]bool{}, gs: []gor{{fn: 0, env: map[string]int{}}}})
}

func gen(r *rand.Rand) []model.Func {
	nm := []string{"a", "b", "x"}
	pick := func(s []string) string { return s[r.Intn(len(s))] }
	var main []model.Instr
	main = append(main, model.Instr{Op: model.OpAlloc, Name: "a"})
	for i, n := 0, 1+r.Intn(5); i < n; i++ {
		switch r.Intn(11) {
		case 0:
			main = append(main, model.Instr{Op: model.OpAlias, Name: pick(nm), Ptr: pick(nm)})
		case 1:
			main = append(main, model.Instr{Op: model.OpRead, Ptr: pick(nm)})
		case 2:
			main = append(main, model.Instr{Op: model.OpWrite, Ptr: pick(nm)})
		case 3, 4:
			main = append(main, model.Instr{Op: model.OpRelease, Ptr: pick(nm)})
		case 5, 6:
			main = append(main, model.Instr{Op: model.OpSpawn, Callee: "w", Args: []string{pick(nm)}})
		case 7:
			main = append(main, model.Instr{Op: model.OpSend, Chan: "ch", Ptr: pick(nm)})
		case 8:
			main = append(main, model.Instr{Op: model.OpReceive, Chan: "ch", Name: pick(nm)})
		case 9:
			main = append(main, model.Instr{Op: model.OpAdd, Ptr: "wg", Param: 1})
		case 10:
			main = append(main, model.Instr{Op: model.OpWait, Ptr: "wg"})
		}
	}
	var w []model.Instr
	wn := []string{"p", "q"}
	for i, n := 0, r.Intn(4); i < n; i++ {
		switch r.Intn(6) {
		case 0, 1:
			w = append(w, model.Instr{Op: model.OpRead, Ptr: pick(wn)})
		case 2:
			w = append(w, model.Instr{Op: model.OpRelease, Ptr: "p"})
		case 3:
			w = append(w, model.Instr{Op: model.OpSend, Chan: "ch", Ptr: "p"})
		case 4:
			w = append(w, model.Instr{Op: model.OpSignal, Ptr: "wg"})
		case 5:
			w = append(w, model.Instr{Op: model.OpReceive, Chan: "ch", Name: "q"})
		}
	}
	return []model.Func{{Name: "main", Instrs: main}, {Name: "w", Params: []string{"p"}, Instrs: w}}
}

func main() {
	n := flag.Int("n", 300000, "programs")
	seed := flag.Int64("seed", 1, "seed")
	flag.Parse()
	r := rand.New(rand.NewSource(*seed))
	var total, unsafeN, incomplete, missed, spurious int
	var ex []string
	for i := 0; i < *n; i++ {
		fns := gen(r)
		prog := &model.Program{Functions: fns,
			Channels: []model.ChanDecl{{Name: "ch", Cap: chanCap}},
			Groups:   []model.GroupDecl{{Name: "wg"}}}
		u := unsafeRef(fns)
		v := model.Verify(prog, model.Options{})
		total++
		if u {
			unsafeN++
		}
		if !v.Complete {
			incomplete++
			continue
		}
		found := false
		for _, e := range v.Errors {
			if e.Code == "use_after_free" || e.Code == "double_release" {
				found = true
			}
		}
		if u && !found {
			missed++
			if len(ex) < 3 {
				ex = append(ex, fmt.Sprintf("MISSED %+v", fns))
			}
		}
		if !u && found {
			spurious++
			if len(ex) < 6 {
				ex = append(ex, fmt.Sprintf("SPURIOUS %+v", fns))
			}
		}
	}
	fmt.Printf("programs=%d refUnsafe=%d verifyIncomplete(skipped)=%d missedUAF=%d spuriousUAF=%d\n", total, unsafeN, incomplete, missed, spurious)
	for _, e := range ex {
		fmt.Println(e)
	}
}
