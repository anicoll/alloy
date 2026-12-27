package own_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A mutation switches off one rule of the checker. Some test must notice.
type mutation struct {
	name, file, old, new string
}

var mutations = []mutation{
	{"read under an exclusive borrow", "conflicts.go", "case flow.Read, flow.Borrow:\n\t\treturn l.mut", "case flow.Read, flow.Borrow:\n\t\treturn false"},
	{"write under a borrow", "conflicts.go", "return !l.past && !b.throughRef(l.place, len(p.Proj))", "return false"},
	{"move under a borrow", "conflicts.go", "len(p.Proj))\n\t}\n\treturn true", "len(p.Proj))\n\t}\n\treturn false"},
	{"any index is the same", "conflicts.go", "x, y := a.Proj[i], b.Proj[i]", "x, y := a.Proj[i], b.Proj[i]\n\t\tif x.Kind == mir.ProjIndex {\n\t\t\treturn false\n\t\t}"},
	{"operands of one aggregate", "conflicts.go", "or(extra, b.value(s, st))", "_ = b.value"},
	{"other arguments of a call", "conflicts.go", "or(others, set)\n\t\t\t}", "_ = set\n\t\t\t}"},
	{"one value twice in a call", "conflicts.go", "(l.mut || m.mut) && overlap", "false && overlap"},
	{"two-phase borrow", "conflicts.go", "b.access(s, held, others, l.place, flow.BorrowMut, where)", "_ = where"},
	{"return of a local reference", "conflicts.go", "b.returnsLocal(l, pos)\n\t\t}", "_ = pos\n\t\t}"},
	{"borrow outliving its source", "conflicts.go", "if a == flow.Dead {", "if a == flow.Dead {\n\t\treturn\n\t}\n\tif false {"},
	{"moves in one branch", "moves.go", "a := s.uninit.Or(o.uninit)", "a := false"},
	{"moved parts", "moves.go", "if !s.uninit.Has(i) {\n\t\t\tcontinue", "if true {\n\t\t\tcontinue"},
	{"move of a whole value", "moves.go", "if s.uninit.Has(l) {\n\t\treturn l", "if false {\n\t\treturn l"},
	{"move out of a capture", "moves.go", "if capturedIn(c.f, p) && ", "if false && "},
	{"move out of a borrow", "moves.go", "j.Kind == mir.ProjDeref && t.Kind == types.Ref:", "false:"},
	{"move of an element", "moves.go", "j.Kind == mir.ProjIndex && t.Kind != types.Array:", "false:"},
	{"loans meet at a join", "loans.go", "if b != nil && s.of[i].Or(b) {", "if b != nil && false && s.of[i].Or(b) {"},
	{"loan of a Ref", "loans.go", "case *mir.Ref:\n\t\tif b.reborrow(s, r.Place, out) {\n\t\t\tbreak\n\t\t}\n\t\tout.Set(b.site[a])", "case *mir.Ref:\n\t\tif b.reborrow(s, r.Place, out) {\n\t\t\tbreak\n\t\t}"},
	{"loan of a window", "loans.go", "case *mir.Window:\n\t\tif b.reborrow(s, r.Place, out) {\n\t\t\tbreak\n\t\t}\n\t\tout.Set(b.site[a])", "case *mir.Window:\n\t\tif b.reborrow(s, r.Place, out) {\n\t\t\tbreak\n\t\t}"},
	{"loans of parameters", "loans.go", "s.of[l.param].Set(i)", "_ = i"},
	{"changing closure is exclusive", "loans.go", "l.mut = true\n\t\t\t\t}", "}"},
	{"changing closure in a value", "loans.go", "carriesFunc(t) && c.changer(l.place)", "t.Kind == types.Func && c.changer(l.place)"},
	{"copies of a value with a changing closure", "loans.go", "carriesFunc(t) && hasRef(t)", "t.Kind == types.Ref && carriesFunc(t)"},
	{"changing closure through a &mut", "funcs.go", "if r.Mut && set[s.Dst.Local] && ", "if false && "},
	{"changing closure through a window", "funcs.go", "windowType(t) && carriesFunc(t) || ", ""},
	{"changing closure in the tasks of the library", "funcs.go", "task = task || set[l] &&", "task = task || false &&"},
	{"a func that is stored", "funcs.go", "return !stored", "return false"},
	{"changing closure in a changed argument", "funcs.go", "takesFunc(f.PlaceType(o.Place)) {", "false {"},
	{"changing closure into a method", "funcs.go", "(g.IsClosure || c.thunk[g.Sym])", "g.IsClosure"},
	{"changing closure through what a marked value holds", "funcs.go", "\t\t\tc.mark(f, o.Place.Local)\n\t\t}\n\t}\n\ttask", "\t\t}\n\t}\n\ttask"},
	{"the list that a window is of", "loans.go", "return b.writable(s.at[l])", "return nil"},
	{"elements of a window", "loans.go", "return b.within(s, p.Local)\n\t}\n\treturn s.of", "return b.set()\n\t}\n\treturn s.of"},
	{"copies of a changing closure", "loans.go", "b.relend(s)", "_ = b.relend"},
	{"assignment takes the loans", "loans.go", "s.of[l] = in.Clone()", "_ = l"},
	{"store into a field", "loans.go", "\t\ts.of[l].Or(in)\n\t}\n}", "\t}\n}"},
	{"a borrow of itself", "loans.go", "b.selfBorrow(l, in, pos)\n", "_ = pos\n"},
	{"a borrow of itself through a reference", "loans.go", "b.selfBorrow(t, d.in, d.pos)\n", "_ = pos\n"},
	{"store outliving the function", "loans.go", "if external >= 0 {", "if false {"},
	{"store through a reference", "loans.go", "b.loans[i].view == nil && b.holds[t]", "false && b.holds[t]"},
	{"store through a window", "loans.go", "case b.window[t] || b.loose[t]:\n\t\t\tb.reach(s, on, d, seen)", "case b.window[t] || b.loose[t]:"},
	{"store through a &mut in a value", "loans.go", "default:\n\t\t\tb.through(s, on, d, seen)", "default:"},
	{"what came with a &mut", "loans.go", "e.in.Clear(j)", "_ = j"},
	{"store into a window", "loans.go", "on != nil {\n\t\t\tb.reach(s, on, deposit{in: in, pos: pos},", "on != nil && len(on) < 0 {\n\t\t\tb.reach(s, on, deposit{in: in, pos: pos},"},
	{"a task stores into an argument", "loans.go", "b.stores(s, nil, nil, operands(st.Args), st.Pos)", "_ = operands"},
	{"borrow in a task result", "loans.go", "len(g.Elems) == 1 && b.opType(&g.Elems[0]).Kind == types.RawPtr", "false"},
	{"callee stores into an argument", "loans.go", "d.in != nil && !d.in.Empty()", "false"},
	{"borrow in a call result", "loans.go", "b.store(s, st.Dst, all, at, st.Pos)", "_ = at"},
	{"closure handed back by a call", "loans.go", "case ot.Mut: // replace and the like hand back what was there\n\t\t\t\t\t\tor(all, b.contents(s, o))", "case ot.Mut:"},
	{"tasks hold borrows", "loans.go", "or(s.of[st.Holder], b.operand(s, &st.Args[i]))", "_ = i"},
	{"tasks hold them until the scope ends", "loans.go", "b.sticky[s.Holder] = true", "b.sticky[s.Holder] = false"},
	{"environment pointers", "loans.go", "if fv, ok := a.X.(*mir.FuncVal); ok && mark(fv.Env) {", "if fv, ok := a.X.(*mir.FuncVal); ok && false && mark(fv.Env) {"},
	{"window headers", "loans.go", "ok && windowHeader(in) && len(a.Dst.Proj) == 0", "ok && false && windowHeader(in)"},
	{"a reference to a reference", "loans.go", "out.Set(b.site[a])\n\t\tor(out, s.of[r.Place.Local])\n\tcase *mir.Window:", "out.Set(b.site[a])\n\tcase *mir.Window:"},
	{"a kept borrowing closure", "stored.go", "b.report(pos, \"cannot store or give away a closure that borrows\",", "_ = pos\n\t\t_ = (\"x\" +"},
	{"stored in a struct or enum literal", "loans.go", "ok && storage(g.Type) {", "ok && false && storage(g.Type) {"},
	{"stored by assignment", "loans.go", "ok && b.intoStorage(st.Dst) {", "ok && false && b.intoStorage(st.Dst) {"},
	{"stored by a call", "loans.go", "b.keeps(s, &st.Args[i], st.Pos)\n\t\t}", "_ = i\n\t\t}"},
	{"stored through a raw pointer", "loans.go", "b.keeps(s, &in.Args[1], st.Pos)", "_ = in"},
	{"func values of a parameter in a closure", "stored.go", "if b.f.IsClosure && !covered.Has(i) {", "if false {"},
	{"drop is a use of what it borrows", "live.go", "case a == flow.Drop && !lv.drops[p.Local]:", "case a == flow.Drop:"},
	{"drop methods see borrows", "live.go", "if t.Named.DropFn != \"\" {\n\t\t\treturn true\n\t\t}\n\t\tfor _, f", "for _, f"},
	{"a closure's drop sees borrows", "live.go", "case types.Func:\n\t\treturn true", "case types.Func:\n\t\treturn false"},
	{"replaced through a mutable borrow", "live.go", "ok && r.Mut {\n\t\t\t\t\t\tnot(r.Place.Local)", "ok && false {\n\t\t\t\t\t\tnot(r.Place.Local)"},
	{"what a parameter borrows", "loans.go", "if t := f.Locals[i].Type; t.Kind == types.Ref && hasRef(t.Elem) {", "if false {"},
	{"a reborrow borrows what the reference does", "loans.go", "or(out, b.operand(s, &mir.Operand{Kind: mir.OpCopy, Place: mir.Place{Local: p.Local, Proj: p.Proj[:i]}}))", "_ = i"},
	{"what is stored behind a parameter", "loans.go", "set.Or(d.in)\n\t\t\t\ts.of[p].Or(d.in)", "s.of[p].Or(d.in)"},
	{"what is stored behind a parameter stays", "conflicts.go", "done = check(set, p)", "_ = set"},
	{"a &mut inside a parameter", "lends.go", "lendsOn(t, true) || ", ""},
	{"a &mut inside an argument", "loans.go", "if !lendsOn(t, true) {", "if true {"},
	{"funcs in a parameter", "lends.go", "ok = false // callers", "ok = ok // callers"},
	{"a closure behind a field", "funcs.go", "|| t.Named.View &&", "|| false &&"},
	{"a clone that borrows", "lends.go", "f.Lends.Result[0]&hir.Itself != 0", "false"},
	{"stored through a &mut behind a parameter", "loans.go", "if lendsOn(t, d.deep) {\n\t\t\t\t\tbehind", "if false {\n\t\t\t\t\tbehind"},
	{"one part of a parameter stored through another", "lends.go", "(b.part(l) == hir.Itself || mixes(b.f.Locals[p].Type))", "b.part(l) == hir.Itself"},
	{"a method of an interface value may store its receiver", "loans.go", "|| b.method[c.Ptr.Place.Local]", ""},
	{"a value assigned whole to what it borrows", "loans.go", "b.selfBorrow(st.Dst.Local, v, st.Pos)", "_ = v"},
	{"windows that are swapped", "loans.go", "!(next[d] && b.f.Locals[d].Name == \"\") {", "false && next[d] {"},
	{"windows from a function", "loans.go", "!g.Lends.Written {", "false {"},
	{"the list of a window from a function", "loans.go", "case local && b.loose[l.place.Local]:", "case false:"},
	{"what is beside a window", "loans.go", "b.window[o.Place.Local] && lendsOn(b.opType(o), false) {", "b.window[o.Place.Local] || true {"},
	{"a copy of a changing closure from a call", "lends.go", "b.changer(o.Place) && carriesFunc(t)", "false"},
	{"found: the result", "lends.go", "b.find(&f.Lends.Result[l.param-1], b.part(l))", "_ = f"},
	{"found: an argument itself or what it borrows", "lends.go", "\treturn hir.Itself\n}", "\treturn hir.Inside\n}"},
	{"found: what is stored", "lends.go", "b.find(&b.f.Lends.Store[p-1][l.param-1], b.part(l))", "_ = p"},
	{"found: again for the callers", "lends.go", "if !queued[g] {", "if false {"},
	{"a store of a local", "lends.go", "ok = ok && b.far(l)", "_ = l"},
	{"a store of an argument in itself", "lends.go", "ok = false // itself", "_ = l"},
	{"a store into a captured variable", "lends.go", "ok := !b.f.IsClosure || p != env", "ok := true"},
	{"changers in tasks", "funcs.go", "task = task || has(&s.Args[i])", "task = task || false && has(&s.Args[i])"},
	{"changers as arguments", "funcs.go", "c.mark(g, mir.LocalID(i+1))", "_ = i"},
	{"exclusive captures", "funcs.go", "from = has(&r.Env) || changesEnv(r.Env.Type)", "from = has(&r.Env)"},
}

// unnoticed are the rules no test tells apart yet. A mutation outside this
// list that nothing notices fails TestMutations.
var unnoticed = map[string]bool{
	// No program is known that gets this far.
	"funcs in a parameter":                     true,
	"stored through a &mut behind a parameter": true,
	"windows from a function":                  true,
}

// TestMutationsApply keeps the list in step with the checker.
func TestMutationsApply(t *testing.T) {
	for _, m := range mutations {
		src, err := os.ReadFile(m.file)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(src), m.old); n != 1 {
			t.Errorf("%s: the text to replace is in %s %d times, want once", m.name, m.file, n)
		}
	}
}

// TestMutations runs the checker's tests and the programs that must be
// rejected against each mutation. It takes an hour or so of one CPU, so it
// runs only with ALLOY_MUTATE set, to "all" or to part of a mutation's name.
func TestMutations(t *testing.T) {
	which := os.Getenv("ALLOY_MUTATE")
	if which == "" {
		t.Skip("set ALLOY_MUTATE=all")
	}
	root := t.TempDir()
	err := filepath.WalkDir("..", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("..", p)
		if e.IsDir() {
			return os.MkdirAll(filepath.Join(root, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(root, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	// ALLOY_MUTATE_BUILD=dir builds a compiler with each mutation instead,
	// for finding a program that tells it from the real one.
	out := os.Getenv("ALLOY_MUTATE_BUILD")
	for _, m := range mutations {
		if which != "all" && !strings.Contains(m.name, which) {
			continue
		}
		t.Run(m.name, func(t *testing.T) {
			file := filepath.Join(root, "own", m.file)
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			defer os.WriteFile(file, src, 0o644)
			mutated := strings.Replace(string(src), m.old, m.new, 1)
			if err := os.WriteFile(file, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			build := exec.Command("go", "build", "./own")
			build.Dir = root
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("the mutation does not compile:\n%s", out)
			}
			if out != "" {
				build := exec.Command("go", "build", "-o", filepath.Join(out, strings.ReplaceAll(m.name, " ", "_")), "./cmd/alloyc")
				build.Dir = root
				if o, err := build.CombinedOutput(); err != nil {
					t.Fatalf("%s", o)
				}
				return
			}
			// Cheap tests first.
			for _, args := range [][]string{
				{"test", "-count=1", "-timeout", "10m", "-skip", "Mutation", "./own"},
				{"test", "-count=1", "-timeout", "10m", "-run", "TestCorpus/fail|TestLendMistakes|TestViewMistakes", "./tests"},
			} {
				cmd := exec.Command("go", args...)
				cmd.Dir = root
				if _, err := cmd.CombinedOutput(); err != nil {
					if unnoticed[m.name] {
						t.Logf("now noticed, take it off the list: %s", m.name)
					}
					return
				}
			}
			if !unnoticed[m.name] {
				t.Errorf("no test notices: %s", m.name)
			}
		})
	}
}
