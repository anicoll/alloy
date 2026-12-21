// Package frontend translates Go source into the ownership model's
// instruction set using golang.org/x/tools/go/ssa.
//
// The translation is deliberately conservative. Each function is lowered to
// a straight-line sequence of model instructions; allocations are proposed
// for release at the end of the scope in which they were created, so the
// model checks that proposal against every admitted goroutine schedule.
// Constructs the model cannot express (branches, loops, dynamic calls,
// unsupported builtins, non-constant channel capacities, ...) are recorded
// in Program.Unsupported and the verdict fails closed.
package frontend

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/model"
)

// Translate converts Go source code into a model.Program, proposing
// release at the end of each allocating scope.
func Translate(src map[string]string) (*model.Program, []string) {
	return TranslateWithPlans(src, nil)
}

// TranslateWithPlans converts Go source code into a model.Program and
// then applies the analyser's release plans: for each plan that maps
// onto a unique modelled allocation and unique release anchors, the
// scope-end release of that allocation is replaced by OpRelease
// instructions at the plan's release points (in whichever function the
// analyser names). Plans that cannot be mapped uniquely are not
// applied; the outcome is recorded in Program.PlanOutcomes and the
// scope-end proposal remains.
func TranslateWithPlans(src map[string]string, plans []model.ReleasePlan) (*model.Program, []string) {
	var unsupported []string
	empty := func(msgs []string) (*model.Program, []string) {
		return &model.Program{
			Functions:   []model.Func{},
			Channels:    []model.ChanDecl{},
			Groups:      []model.GroupDecl{},
			Unsupported: msgs,
		}, msgs
	}

	tmpDir, err := os.MkdirTemp("", "go-model-frontend-*")
	if err != nil {
		return empty([]string{fmt.Sprintf("failed to create temp dir: %v", err)})
	}
	defer os.RemoveAll(tmpDir)

	// Write the source files deterministically.
	names := make([]string, 0, len(src))
	for name := range src {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, filename := range names {
		path := filepath.Join(tmpDir, filename)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			unsupported = append(unsupported, fmt.Sprintf("mkdir %s: %v", filepath.Dir(path), err))
			continue
		}
		if err := os.WriteFile(path, []byte(src[filename]), 0644); err != nil {
			unsupported = append(unsupported, fmt.Sprintf("write %s: %v", filename, err))
			continue
		}
	}

	const goMod = "module test\n\ngo 1.21\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goMod), 0644); err != nil {
		unsupported = append(unsupported, fmt.Sprintf("write go.mod: %v", err))
	}

	cfg := &packages.Config{
		Mode:  packages.LoadAllSyntax,
		Dir:   tmpDir,
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return empty(append(unsupported, fmt.Sprintf("packages.Load: %v", err)))
	}
	if len(pkgs) == 0 {
		return empty(append(unsupported, "no packages matched"))
	}
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			unsupported = append(unsupported, e.Error())
		}
	}
	if len(unsupported) > 0 {
		// The temp directory's name differs on every run.
		for i := range unsupported {
			unsupported[i] = strings.ReplaceAll(unsupported[i], tmpDir+string(filepath.Separator), "")
		}
		sort.Strings(unsupported)
		return empty(unsupported)
	}

	ssaProg, ssaPkgs := ssautil.Packages(pkgs, ssa.InstantiateGenerics)
	if ssaProg == nil {
		return empty(append(unsupported, "ssautil.Packages returned no program"))
	}
	ssaProg.Build()

	tr := newTranslator(pkgs[0].Fset, ssaPkgs)
	tr.plans = plans
	prog := tr.translate()
	if len(tr.unsupported) > 0 {
		prog.Unsupported = tr.unsupported
	}
	return prog, tr.unsupported
}

type identityKind int

const (
	identGroup identityKind = iota + 1
	identChan
)

// identity is one program-level WaitGroup or channel identity. The model
// resolves SINCE/WAIT/ADD/SEND/RECEIVE by this canonical name, so every SSA
// value denoting the same identity must resolve to the same *identity.
type identity struct {
	kind identityKind
	name string
	cap  int // channel buffer capacity
}

// fieldKey identifies one struct field by its root SSA value and the
// full field path from that root. Channel and WaitGroup fields are
// identities in their own right: `w.done <- 1` synchronises on the
// field, not on the struct. The path matters because the SSA builder
// emits a fresh FieldAddr for every selection on every access, so
// keying on the immediate FieldAddr.X would split one logical field
// (nested or embedded) into several identities.
type fieldKey struct {
	base ssa.Value
	path string
}

// fieldKeyOf canonicalises a FieldAddr through the whole address chain
// (nested FieldAddrs and pointer derefs) to a (root, path) key. It
// reports false for a chain it cannot canonicalise; callers must fail
// closed (skip seeding, return no identity) rather than mint a
// per-access identity.
func (t *translator) fieldKeyOf(fa *ssa.FieldAddr) (fieldKey, bool) {
	path := []int{fa.Field}
	x := ssa.Value(fa.X)
	for {
		switch v := x.(type) {
		case *ssa.FieldAddr:
			path = append(path, v.Field)
			x = v.X
		case *ssa.UnOp:
			if v.Op != token.MUL {
				return fieldKey{}, false
			}
			x = v.X
		default:
			// Path is collected leaf-first; reverse it so the
			// path runs root-to-leaf (outermost field first).
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			var sb strings.Builder
			for i, f := range path {
				if i > 0 {
					sb.WriteByte('.')
				}
				fmt.Fprintf(&sb, "%d", f)
			}
			return fieldKey{base: t.resolveRoot(v), path: sb.String()}, true
		}
	}
}

// decomposeAddress walks v through derefs and field selections and
// returns its root and the field path from that root ("" when v is a
// plain value). It reports false for a chain it cannot canonicalise.
func (t *translator) decomposeAddress(v ssa.Value) (ssa.Value, string, bool) {
	var path []int
	for {
		switch x := v.(type) {
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return nil, "", false
			}
			v = x.X
		case *ssa.FieldAddr:
			path = append(path, x.Field)
			v = x.X
		default:
			// Root-to-leaf order, as in fieldKeyOf.
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			var sb strings.Builder
			for i, f := range path {
				if i > 0 {
					sb.WriteByte('.')
				}
				fmt.Fprintf(&sb, "%d", f)
			}
			return t.resolveRoot(v), sb.String(), true
		}
	}
}

// resolveRoot follows alloc initialisation stores (a parameter or
// argument copied into a heap cell) to the ultimate root value, so
// field identities rooted at a parameter copy alias the parameter's.
func (t *translator) resolveRoot(v ssa.Value) ssa.Value {
	seen := map[ssa.Value]bool{}
	for {
		next, ok := t.allocInit[v]
		if !ok || next == nil || seen[v] {
			return v
		}
		seen[v] = true
		v = next
	}
}

// translator holds the cross-function state for one translation.
type translator struct {
	fset        *token.FileSet
	rootPkgs    []*ssa.Package
	funcs       []*ssa.Function
	funcSet     map[*ssa.Function]bool
	namers      map[*ssa.Function]*namer
	idents      map[ssa.Value]*identity
	fieldIdents map[fieldKey]*identity
	// allocInit records, per Alloc, the first value stored into it: a
	// parameter copied into a heap cell initialises from the parameter.
	allocInit   map[ssa.Value]ssa.Value
	byName      map[string]*identity
	unsupported []string
	seenUnsup   map[string]bool
	// currentFn names the function being translated, for attributing
	// unsupported shapes per function (#92 CC-011 localisation).
	currentFn string
	byFunc    map[string][]string
	plans     []model.ReleasePlan
	// fnRecords records, per translated function, the anchors and
	// allocation names plan application needs.
	fnRecords []*fnRecord
}

func newTranslator(fset *token.FileSet, rootPkgs []*ssa.Package) *translator {
	t := &translator{
		fset:        fset,
		rootPkgs:    rootPkgs,
		funcSet:     map[*ssa.Function]bool{},
		namers:      map[*ssa.Function]*namer{},
		idents:      map[ssa.Value]*identity{},
		fieldIdents: map[fieldKey]*identity{},
		allocInit:   map[ssa.Value]ssa.Value{},
		byName:      map[string]*identity{},
		seenUnsup:   map[string]bool{},
		byFunc:      map[string][]string{},
	}
	for _, sp := range rootPkgs {
		if sp == nil || sp.Pkg == nil {
			continue
		}
		for _, name := range sortedMemberNames(sp) {
			fn, ok := sp.Members[name].(*ssa.Function)
			if !ok || fn.Blocks == nil {
				continue
			}
			// Generic origins have no dynamic instances; their
			// instantiations are discovered via call sites below.
			if fn.TypeParams() != nil && fn.Origin() == nil {
				continue
			}
			fname := fn.Name()
			if fname == "init" || strings.HasPrefix(fname, "init#") {
				continue
			}
			t.funcs = append(t.funcs, fn)
			t.funcSet[fn] = true
		}
	}
	// Discover further modelled functions reachable from the initial
	// set: closure bodies referenced by MakeClosure, generic
	// instantiations and methods referenced as static callees (none
	// of which are package members). Discovery is transitive.
	queue := append([]*ssa.Function{}, t.funcs...)
	for len(queue) > 0 {
		fn := queue[0]
		queue = queue[1:]
		add := func(cf *ssa.Function) {
			if cf == nil || cf.Blocks == nil || t.funcSet[cf] {
				return
			}
			if cf.TypeParams() != nil && cf.Origin() == nil {
				return // generic origin; instantiations are discovered instead
			}
			t.funcs = append(t.funcs, cf)
			t.funcSet[cf] = true
			queue = append(queue, cf)
		}
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				switch in := instr.(type) {
				case *ssa.MakeClosure:
					if cf, ok := in.Fn.(*ssa.Function); ok {
						add(cf)
					}
				case *ssa.Call:
					add(in.Call.StaticCallee())
				case *ssa.Go:
					add(in.Call.StaticCallee())
				case *ssa.Defer:
					add(in.Call.StaticCallee())
				}
			}
		}
	}
	sort.SliceStable(t.funcs, func(i, j int) bool {
		if t.funcs[i].Name() != t.funcs[j].Name() {
			return t.funcs[i].Name() < t.funcs[j].Name()
		}
		return t.funcs[i].Pos() < t.funcs[j].Pos()
	})
	for _, fn := range t.funcs {
		t.namers[fn] = newNamer(fn)
	}
	return t
}

func sortedMemberNames(sp *ssa.Package) []string {
	names := make([]string, 0, len(sp.Members))
	for name := range sp.Members {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (t *translator) addUnsupported(msg string) {
	if t.seenUnsup[msg] {
		return
	}
	t.seenUnsup[msg] = true
	t.unsupported = append(t.unsupported, msg)
	t.byFunc[t.currentFn] = append(t.byFunc[t.currentFn], msg)
}

func (t *translator) addIdentity(v ssa.Value, kind identityKind, base string, cap int) *identity {
	if id, ok := t.idents[v]; ok && id != nil {
		return id
	}
	id := t.newIdentity(kind, base, cap)
	t.idents[v] = id
	return id
}

// newIdentity allocates a fresh identity with a unique name derived from
// base, registering it in byName so translate() emits its declaration.
func (t *translator) newIdentity(kind identityKind, base string, cap int) *identity {
	name := base
	if _, taken := t.byName[name]; taken {
		for i := 2; ; i++ {
			cand := fmt.Sprintf("%s#%d", base, i)
			if _, used := t.byName[cand]; !used {
				name = cand
				break
			}
		}
	}
	id := &identity{kind: kind, name: name, cap: cap}
	t.byName[name] = id
	return id
}

func (t *translator) translate() *model.Program {
	t.seedGlobals()
	t.seedAllocsAndChans()
	t.resolveParams()

	prog := &model.Program{
		Functions: []model.Func{},
		Channels:  []model.ChanDecl{},
		Groups:    []model.GroupDecl{},
	}
	declNames := make([]string, 0, len(t.byName))
	for name := range t.byName {
		declNames = append(declNames, name)
	}
	sort.Strings(declNames)
	for _, name := range declNames {
		id := t.byName[name]
		switch id.kind {
		case identGroup:
			prog.Groups = append(prog.Groups, model.GroupDecl{Name: id.name})
		case identChan:
			prog.Channels = append(prog.Channels, model.ChanDecl{Name: id.name, Cap: id.cap})
		}
	}

	hasMain := false
	for _, fn := range t.funcs {
		if fn.Name() == "main" {
			hasMain = true
		}
		t.currentFn = fn.Name()
		if mf := t.translateFunction(fn); mf != nil {
			prog.Functions = append(prog.Functions, *mf)
		}
	}
	t.currentFn = ""
	if !hasMain {
		t.addUnsupported("program has no main function")
	}
	prog.Unsupported = t.unsupported
	prog.UnsupportedByFunc = t.byFunc
	if len(t.plans) > 0 {
		prog.PlanOutcomes = t.applyPlans(prog)
	}
	return prog
}

func (t *translator) seedGlobals() {
	for _, sp := range t.rootPkgs {
		if sp == nil || sp.Pkg == nil {
			continue
		}
		for _, name := range sortedMemberNames(sp) {
			g, ok := sp.Members[name].(*ssa.Global)
			if !ok {
				continue
			}
			elem := pointerElem(g.Type())
			if elem == nil {
				continue
			}
			switch {
			case isWaitGroupValue(elem):
				t.addIdentity(g, identGroup, g.Name(), 0)
			case isChanType(elem):
				t.addIdentity(g, identChan, g.Name(), 0)
			}
		}
	}
}

func (t *translator) seedAllocsAndChans() {
	// First pass: record each Alloc's initialising store, so field
	// identities rooted at a parameter copy resolve to the parameter.
	for _, fn := range t.funcs {
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				if st, ok := instr.(*ssa.Store); ok {
					if al, ok := st.Addr.(*ssa.Alloc); ok {
						if _, seen := t.allocInit[al]; !seen {
							t.allocInit[al] = st.Val
						}
					}
				}
			}
		}
	}
	for _, fn := range t.funcs {
		nm := t.namers[fn]
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				switch in := instr.(type) {
				case *ssa.Alloc:
					elem := pointerElem(in.Type())
					if elem == nil {
						continue
					}
					base := fn.Name() + "." + nm.nameOf(in)
					switch {
					case isWaitGroupValue(elem):
						t.addIdentity(in, identGroup, base, 0)
					case isChanType(elem):
						t.addIdentity(in, identChan, base, 0)
					}
				case *ssa.MakeChan:
					cap := 0
					if in.Size != nil {
						if c, ok := constInt(in.Size); ok {
							cap = c
						}
					}
					base := fn.Name() + "." + nm.nameOf(in)
					t.addIdentity(in, identChan, base, cap)
				case *ssa.FieldAddr:
					// A channel or WaitGroup struct field is an
					// identity of its own, keyed by (root, path)
					// so every load/address of the same field
					// resolves to one canonical name. Capacity is
					// unknown at the field, so it is modelled
					// unbuffered, as with a non-constant MakeChan.
					elem := pointerElem(in.Type())
					var kind identityKind
					switch {
					case isChanType(elem):
						kind = identChan
					case isWaitGroupValue(elem):
						kind = identGroup
					default:
						continue
					}
					key, ok := t.fieldKeyOf(in)
					if !ok {
						continue // uncanonicalisable chain: fail closed
					}
					switch key.base.(type) {
					case *ssa.Parameter, *ssa.FreeVar:
						// Bound bases: propagateFieldIdents aliases
						// the caller's field identity onto them.
						// Seeding here would mint a second identity
						// for the same field.
						continue
					}
					if _, ok := t.fieldIdents[key]; !ok {
						t.fieldIdents[key] = t.newIdentity(kind, fmt.Sprintf("%s.%s.field%s", fn.Name(), nm.nameOf(key.base), key.path), 0)
					}
				}
			}
		}
	}
}

// paramUse is one parameter/free-var -> bound value identity use.
type paramUse struct {
	param ssa.Value
	label string
	arg   ssa.Value
}

// collectUses records parameter and free-var identity uses at call,
// spawn and closure-creation sites so identity propagation can name
// every synchronization identity at each site.
func (t *translator) collectUses(cc *ssa.CallCommon, uses *[]paramUse) {
	callee, effArgs, effParams := effectiveCallee(cc)
	if callee == nil || !t.funcSet[callee] {
		return
	}
	for i, arg := range effArgs {
		if i >= len(effParams) {
			break
		}
		if _, ok := valueIdentityKind(effParams[i].Type()); !ok {
			continue
		}
		*uses = append(*uses, paramUse{param: effParams[i], label: callee.Name() + "." + effParams[i].Name(), arg: arg})
	}
}

// resolveParams propagates channel and WaitGroup identities across call,
// spawn and closure-capture sites so that a parameter or free variable
// uses the canonical identity name of the value bound at every site.
// Conflicting or unresolved identities fail closed.
func (t *translator) resolveParams() {
	var uses []paramUse
	for _, fn := range t.funcs {
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				switch in := instr.(type) {
				case *ssa.Call:
					t.collectUses(&in.Call, &uses)
				case *ssa.Go:
					t.collectUses(&in.Call, &uses)
				case *ssa.Defer:
					t.collectUses(&in.Call, &uses)
				case *ssa.MakeClosure:
					callee, ok := in.Fn.(*ssa.Function)
					if !ok || callee == nil || !t.funcSet[callee] {
						continue
					}
					for i, fv := range callee.FreeVars {
						if i >= len(in.Bindings) {
							break
						}
						if _, ok := valueIdentityKind(fv.Type()); !ok {
							continue
						}
						uses = append(uses, paramUse{param: fv, label: callee.Name() + "." + fv.Name(), arg: in.Bindings[i]})
					}
				}
			}
		}
	}

	for changed := true; changed; {
		changed = false
		for _, use := range uses {
			cand := t.identOf(use.arg)
			if cand == nil {
				continue
			}
			cur := t.idents[use.param]
			switch {
			case cur == nil:
				t.idents[use.param] = cand
				changed = true
			case cur != cand:
				t.addUnsupported(fmt.Sprintf("parameter %s receives multiple synchronization identities", use.label))
			}
		}
	}

	t.propagateFieldIdents()

	for _, fn := range t.funcs {
		nm := t.namers[fn]
		values := make([]ssa.Value, 0, len(fn.FreeVars)+len(fn.Params))
		for _, fv := range fn.FreeVars {
			values = append(values, fv)
		}
		for _, p := range fn.Params {
			values = append(values, p)
		}
		for _, v := range values {
			kind, ok := valueIdentityKind(v.Type())
			if !ok || t.idents[v] != nil {
				continue
			}
			base := fn.Name() + "." + nm.nameOf(v)
			t.addIdentity(v, kind, base, 0)
		}
	}
}

// collectBindings records every parameter/free-var binding at call,
// spawn, defer and closure-creation sites, regardless of type. Field
// identity propagation needs struct-typed bindings, which collectUses
// skips.
func (t *translator) collectBindings(cc *ssa.CallCommon, bindings *[]paramUse) {
	callee, effArgs, effParams := effectiveCallee(cc)
	if callee == nil {
		return
	}
	for i, arg := range effArgs {
		if i >= len(effParams) {
			break
		}
		*bindings = append(*bindings, paramUse{param: effParams[i], label: callee.Name() + "." + effParams[i].Name(), arg: arg})
	}
}

// propagateFieldIdents aliases struct-field identities across bindings:
// when a parameter or free variable is bound to a value whose fields
// carry channel/WaitGroup identities, the parameter's same-index fields
// denote the same identities. A field bound to two different identities
// fails closed. Unbound bases keep no field identity and fail closed
// at the send/receive/call site.
func (t *translator) propagateFieldIdents() {
	var bindings []paramUse
	for _, fn := range t.funcs {
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				switch in := instr.(type) {
				case *ssa.Call:
					t.collectBindings(&in.Call, &bindings)
				case *ssa.Go:
					t.collectBindings(&in.Call, &bindings)
				case *ssa.Defer:
					t.collectBindings(&in.Call, &bindings)
				case *ssa.MakeClosure:
					callee, ok := in.Fn.(*ssa.Function)
					if !ok || callee == nil || !t.funcSet[callee] {
						continue
					}
					for i, fv := range callee.FreeVars {
						if i >= len(in.Bindings) {
							break
						}
						bindings = append(bindings, paramUse{param: fv, label: callee.Name() + "." + fv.Name(), arg: in.Bindings[i]})
					}
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, use := range bindings {
			argRoot, argPath, ok := t.decomposeAddress(use.arg)
			if !ok {
				continue
			}
			for key, id := range t.fieldIdents {
				if key.base != argRoot {
					continue
				}
				// The callee's parameter denotes the field below
				// the argument's own path: a by-value sub-struct
				// argument shifts the path. Only keys under that
				// prefix alias onto the parameter.
				suffix := key.path
				if argPath != "" {
					if key.path != argPath && !strings.HasPrefix(key.path, argPath+".") {
						continue
					}
					suffix = strings.TrimPrefix(key.path, argPath)
					suffix = strings.TrimPrefix(suffix, ".")
					if suffix == "" {
						continue // the argument itself, not a field of it
					}
				}
				alias := fieldKey{base: t.resolveRoot(canonicalBase(use.param)), path: suffix}
				switch cur, ok := t.fieldIdents[alias]; {
				case !ok:
					t.fieldIdents[alias] = id
					changed = true
				case cur != id:
					t.addUnsupported(fmt.Sprintf("struct field via %s receives multiple synchronization identities", use.label))
				}
			}
		}
	}
}

// canonicalBase unwraps pointer dereferences so field identities are
// keyed by the underlying SSA value: the SSA builder emits a fresh
// UnOp(MUL) for each load of a local, so keying on the raw FieldAddr.X
// would give every access its own identity.
func canonicalBase(v ssa.Value) ssa.Value {
	for {
		u, ok := v.(*ssa.UnOp)
		if !ok || u.Op != token.MUL {
			return v
		}
		v = u.X
	}
}

// identOf resolves the canonical synchronization identity denoted by v, if
// any. It looks through loads/conversions and pointer identities, and
// through loads of struct fields: a send, receive or WaitGroup call on
// `w.done` / `w.wg` denotes the field identity seeded for (base, field).
func (t *translator) identOf(v ssa.Value) *identity {
	if v == nil {
		return nil
	}
	if id, ok := t.idents[v]; ok {
		return id
	}
	switch x := v.(type) {
	case *ssa.UnOp:
		if x.Op == token.MUL {
			return t.identOf(x.X)
		}
	case *ssa.ChangeType:
		return t.identOf(x.X)
	case *ssa.Convert:
		return t.identOf(x.X)
	case *ssa.ChangeInterface:
		return t.identOf(x.X)
	case *ssa.FieldAddr:
		// A load of the field (UnOp MUL) recurses into this case.
		key, ok := t.fieldKeyOf(x)
		if !ok {
			return nil // uncanonicalisable chain: fail closed
		}
		return t.fieldIdents[key]
	}
	return nil
}

// effectiveCallee resolves a call-like instruction to its callee and
// effective argument/parameter values. For a closure value the
// MakeClosure bindings precede the explicit arguments and the
// callee's free variables precede its parameters, matching the
// ordering used for model Func.Params.
func effectiveCallee(cc *ssa.CallCommon) (*ssa.Function, []ssa.Value, []ssa.Value) {
	if mc, ok := cc.Value.(*ssa.MakeClosure); ok {
		if cf, ok := mc.Fn.(*ssa.Function); ok && cf != nil {
			args := append(append([]ssa.Value{}, mc.Bindings...), cc.Args...)
			params := make([]ssa.Value, 0, len(cf.FreeVars)+len(cf.Params))
			for _, fv := range cf.FreeVars {
				params = append(params, fv)
			}
			for _, p := range cf.Params {
				params = append(params, p)
			}
			return cf, args, params
		}
		return nil, cc.Args, nil
	}
	callee := cc.StaticCallee()
	if callee == nil {
		return nil, cc.Args, nil
	}
	params := make([]ssa.Value, 0, len(callee.Params))
	for _, p := range callee.Params {
		params = append(params, p)
	}
	return callee, cc.Args, params
}

func (t *translator) isWaitGroupMethod(callee *ssa.Function) bool {
	if callee == nil || callee.Signature == nil {
		return false
	}
	recv := callee.Signature.Recv()
	return recv != nil && isWaitGroupRef(recv.Type())
}

// linearBlocks returns the reachable blocks in execution order when control
// flow is a single straight-line chain, and false if the function branches
// or loops.
func linearBlocks(fn *ssa.Function) ([]*ssa.BasicBlock, bool) {
	if len(fn.Blocks) == 0 {
		return nil, false
	}
	var out []*ssa.BasicBlock
	seen := map[*ssa.BasicBlock]bool{}
	b := fn.Blocks[0]
	for b != nil {
		if seen[b] {
			return out, false // loop
		}
		seen[b] = true
		out = append(out, b)
		switch len(b.Succs) {
		case 0:
			return out, true
		case 1:
			b = b.Succs[0]
		default:
			return out, false // branch
		}
	}
	return out, true
}

// planAnchor records where a plan release may be inserted: idx is the
// insertion point just after the model instructions emitted for one SSA
// instruction, and ptr is the frame-local name denoting the released
// object at that point ("" when the instruction does not determine one).
type planAnchor struct {
	idx int
	ptr string
}

// fnRecord is the per-function data plan application needs after
// translation: modelled allocation names by position, release anchors,
// and where the scope-end releases begin.
type fnRecord struct {
	name          string
	fn            *model.Func
	allocs        map[string][]string
	anchors       map[string]planAnchor
	scopeEndStart int
	// aliasRoot maps a frame name to the root name denoting its object:
	// an allocation name for local objects, a parameter/free-var name
	// for transferred objects, or the name itself for call results.
	aliasRoot map[string]string
	params    map[string]bool
	// callResults names bound by OpCall results: their object origin is
	// opaque at the caller, so anchor validation accepts them.
	callResults map[string]bool
}

// rootOf resolves a frame name through the alias chain.
func (r *fnRecord) rootOf(name string) string {
	seen := map[string]bool{}
	for {
		root, ok := r.aliasRoot[name]
		if !ok || root == name || seen[name] {
			return name
		}
		seen[name] = true
		name = root
	}
}

func (t *translator) finishFunction(fn *ssa.Function, ft *fnTranslator) *model.Func {
	mf := &model.Func{
		Name:   fn.Name(),
		Params: ft.params,
		Instrs: ft.instrs,
		Pos:    t.posOf(fn.Pos()),
	}
	t.fnRecords = append(t.fnRecords, &fnRecord{
		name:          fn.Name(),
		fn:            mf,
		allocs:        ft.allocs,
		anchors:       ft.anchors,
		scopeEndStart: ft.scopeEndStart,
		aliasRoot:     ft.aliasRoot,
		params:        ft.paramsSet,
		callResults:   ft.callResults,
	})
	return mf
}

func (t *translator) translateFunction(fn *ssa.Function) *model.Func {
	blocks, ok := linearBlocks(fn)
	if !ok {
		if hasLoop(fn) {
			t.addUnsupported(fmt.Sprintf("%s: non-straight-line control flow", fn.Name()))
			return nil
		}
		return t.translateBranched(fn)
	}

	ft := t.newFnTranslator(fn)

	for _, b := range blocks {
		for _, instr := range b.Instrs {
			ft.translateInstr(instr)
			ft.recordAnchor(instr)
		}
	}
	if len(ft.defers) > 0 {
		t.addUnsupported(fmt.Sprintf("%s: deferred call not executed", fn.Name()))
	}

	// Propose reclamation of every object allocated in this function at the
	// end of its enclosing scope, in reverse allocation order.
	ft.scopeEndStart = len(ft.instrs)
	for i := len(ft.localObjects) - 1; i >= 0; i-- {
		ft.emit(model.Instr{
			Op:  model.OpRelease,
			Ptr: ft.localObjects[i],
			Pos: t.posOf(fn.Pos()),
		})
	}

	return t.finishFunction(fn, ft)
}

func (t *translator) newFnTranslator(fn *ssa.Function) *fnTranslator {
	ft := &fnTranslator{
		t:             t,
		fn:            fn,
		nm:            t.namers[fn],
		objects:       map[string]bool{},
		sliceBaseName: map[*ssa.Alloc]string{},
		allocs:        map[string][]string{},
		anchors:       map[string]planAnchor{},
		aliasRoot:     map[string]string{},
		paramsSet:     map[string]bool{},
		callResults:   map[string]bool{},
	}
	for _, fv := range fn.FreeVars {
		fvname := ft.nm.nameOf(fv)
		ft.params = append(ft.params, fvname)
		ft.paramsSet[fvname] = true
		ft.aliasRoot[fvname] = fvname
		if t.identOf(fv) == nil && isObjectType(fv.Type()) {
			ft.objects[fvname] = true
		}
	}
	for _, p := range fn.Params {
		pname := ft.nm.nameOf(p)
		ft.params = append(ft.params, pname)
		ft.paramsSet[pname] = true
		ft.aliasRoot[pname] = pname
		if t.identOf(p) == nil && isObjectType(p.Type()) {
			ft.objects[pname] = true
		}
	}
	return ft
}

// reachableBlocks returns blocks reachable from the entry block.
func reachableBlocks(fn *ssa.Function) map[*ssa.BasicBlock]bool {
	seen := map[*ssa.BasicBlock]bool{}
	if len(fn.Blocks) == 0 {
		return seen
	}
	stack := []*ssa.BasicBlock{fn.Blocks[0]}
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[b] {
			continue
		}
		seen[b] = true
		stack = append(stack, b.Succs...)
	}
	return seen
}

// hasLoop reports whether any block in fn can reach itself.
func hasLoop(fn *ssa.Function) bool {
	for _, b := range fn.Blocks {
		seen := map[*ssa.BasicBlock]bool{}
		stack := append([]*ssa.BasicBlock{}, b.Succs...)
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if cur == b {
				return true
			}
			if seen[cur] {
				continue
			}
			seen[cur] = true
			stack = append(stack, cur.Succs...)
		}
	}
	return false
}

// translateBranched translates an acyclic multi-block function: each
// reachable block is laid out in slice order and Jump/If terminators
// become OpJump/OpBranch with patched instruction-index targets.
// Loops remain unsupported (hasLoop gate in translateFunction).
func (t *translator) translateBranched(fn *ssa.Function) *model.Func {
	ft := t.newFnTranslator(fn)
	reachable := reachableBlocks(fn)
	blockStart := map[*ssa.BasicBlock]int{}
	type patch struct {
		idx       int
		succ      *ssa.BasicBlock
		succFalse *ssa.BasicBlock
		branch    bool
	}
	var patches []patch

	for _, b := range fn.Blocks {
		if !reachable[b] {
			continue
		}
		blockStart[b] = len(ft.instrs)
		for _, instr := range b.Instrs {
			pos := t.posOf(instr.Pos())
			switch in := instr.(type) {
			case *ssa.Jump:
				idx := len(ft.instrs)
				ft.emit(model.Instr{Op: model.OpJump, Pos: pos})
				patches = append(patches, patch{idx: idx, succ: in.Block().Succs[0], succFalse: in.Block().Succs[0]})
			case *ssa.If:
				idx := len(ft.instrs)
				ft.emit(model.Instr{Op: model.OpBranch, Pos: pos})
				patches = append(patches, patch{idx: idx, succ: in.Block().Succs[0], succFalse: in.Block().Succs[1], branch: true})
			case *ssa.Return:
				ft.translateReturn(in, pos, true)
				ft.recordAnchor(instr)
			default:
				ft.translateInstr(instr)
				ft.recordAnchor(instr)
			}
		}
	}
	for _, p := range patches {
		ft.instrs[p.idx].Target = blockStart[p.succ]
		if p.branch {
			ft.instrs[p.idx].TargetFalse = blockStart[p.succFalse]
		}
	}
	if len(ft.defers) > 0 {
		t.addUnsupported(fmt.Sprintf("%s: deferred call not executed", fn.Name()))
	}
	ft.scopeEndStart = len(ft.instrs)
	for i := len(ft.localObjects) - 1; i >= 0; i-- {
		ft.emit(model.Instr{
			Op:  model.OpRelease,
			Ptr: ft.localObjects[i],
			Pos: t.posOf(fn.Pos()),
		})
	}
	return t.finishFunction(fn, ft)
}

type fnTranslator struct {
	t            *translator
	fn           *ssa.Function
	nm           *namer
	params       []string
	instrs       []model.Instr
	objects      map[string]bool
	localObjects []string
	// sliceBaseName maps a make-slice backing Alloc to the first slice value
	// emitted as an allocation (additional slices of the same backing store
	// alias it).
	sliceBaseName map[*ssa.Alloc]string
	defers        []*ssa.Defer
	// allocs maps a modelled allocation position to the frame name it
	// binds; anchors maps an SSA instruction position to its insertion
	// point and release operand. Both feed plan application.
	allocs        map[string][]string
	anchors       map[string]planAnchor
	scopeEndStart int
	aliasRoot     map[string]string
	paramsSet     map[string]bool
	callResults   map[string]bool
}

func (ft *fnTranslator) recordAlloc(pos, name string) {
	ft.allocs[pos] = append(ft.allocs[pos], name)
}

// recordAnchor remembers, for the SSA instruction just translated, the
// insertion point after its model instructions and the name denoting
// the released object there. Conflicting anchors at one position fail
// closed (ptr cleared).
func (ft *fnTranslator) recordAnchor(instr ssa.Instruction) {
	pos := ft.t.posOf(instr.Pos())
	if pos == "" {
		return
	}
	a := planAnchor{idx: len(ft.instrs), ptr: ft.releasePtr(instr)}
	if prev, ok := ft.anchors[pos]; ok && prev.ptr != "" && a.ptr != "" && prev.ptr != a.ptr {
		a.ptr = "" // two distinct operands at one position: ambiguous
	}
	ft.anchors[pos] = a
}

// releasePtr resolves the frame-local name of the object a release
// after instr would denote: the base of a load/store, or the sole
// object-typed argument of a call. Anything else is unmappable.
func (ft *fnTranslator) releasePtr(instr ssa.Instruction) string {
	switch in := instr.(type) {
	case *ssa.UnOp:
		if in.Op == token.MUL {
			return ft.addrBaseName(in.X)
		}
	case *ssa.Store:
		return ft.addrBaseName(in.Addr)
	case *ssa.Call:
		found := ""
		for _, a := range in.Call.Args {
			if !isObjectType(a.Type()) {
				continue
			}
			name := ft.valueRef(a)
			if !ft.objects[name] {
				continue
			}
			if found != "" && found != name {
				return "" // several distinct objects: ambiguous
			}
			found = name
		}
		return found
	}
	return ""
}

func (ft *fnTranslator) emit(in model.Instr) {
	// A local that is rebound to another identity no longer denotes its own
	// allocation: releasing it at scope end would release the other object
	// a second time.
	switch in.Op {
	case model.OpAlias, model.OpMove, model.OpReceive, model.OpCall:
		for i, n := range ft.localObjects {
			if n == in.Name {
				ft.localObjects = append(ft.localObjects[:i], ft.localObjects[i+1:]...)
				break
			}
		}
	}
	// Alias roots for plan-anchor validation: an alias denotes its
	// source's root; a call result is opaque (its origin is in the
	// callee); an allocation denotes itself.
	switch in.Op {
	case model.OpAlloc:
		ft.aliasRoot[in.Name] = in.Name
	case model.OpAlias, model.OpMove, model.OpReceive:
		if in.Name != "" && in.Ptr != "" {
			root := in.Ptr
			if r, ok := ft.aliasRoot[in.Ptr]; ok {
				root = r
			}
			ft.aliasRoot[in.Name] = root
		}
	case model.OpCall:
		if in.Name != "" {
			ft.callResults[in.Name] = true
			ft.aliasRoot[in.Name] = in.Name
		}
	}
	ft.instrs = append(ft.instrs, in)
}

func (ft *fnTranslator) emitAll(list []model.Instr) {
	for _, in := range list {
		ft.emit(in)
	}
}

func (t *translator) posOf(p token.Pos) string {
	if t.fset == nil || p == token.NoPos {
		return ""
	}
	pos := t.fset.Position(p)
	if !pos.IsValid() {
		return ""
	}
	// Column included: lifetime.modelcheck joins on (basename, line,
	// column), so two modelled allocations on one line are distinct
	// static sites instead of one basename:line key (#118 B7).
	if pos.Column > 0 {
		return fmt.Sprintf("%s:%d:%d", filepath.Base(pos.Filename), pos.Line, pos.Column)
	}
	return fmt.Sprintf("%s:%d", filepath.Base(pos.Filename), pos.Line)
}

func (ft *fnTranslator) translateInstr(instr ssa.Instruction) {
	t := ft.t
	pos := t.posOf(instr.Pos())

	switch in := instr.(type) {
	case *ssa.Alloc:
		elem := pointerElem(in.Type())
		if isWaitGroupValue(elem) || isChanType(elem) {
			return // synchronization identity, declared separately
		}
		if in.Comment == "makeslice" {
			return // emitted as an object at its Slice
		}
		name := ft.nm.nameOf(in)
		ft.emit(model.Instr{Op: model.OpAlloc, Name: name, Pos: pos})
		ft.recordAlloc(pos, name)
		ft.localObjects = append(ft.localObjects, name)
		ft.objects[name] = true
	case *ssa.Slice:
		ft.translateSlice(in, pos)
	case *ssa.MakeSlice:
		if isObjectType(in.Type()) {
			name := ft.nm.nameOf(in)
			ft.emit(model.Instr{Op: model.OpAlloc, Name: name, Pos: pos})
			ft.recordAlloc(pos, name)
			ft.localObjects = append(ft.localObjects, name)
			ft.objects[name] = true
		}
	case *ssa.MakeChan:
		if in.Size != nil {
			if _, ok := constInt(in.Size); !ok {
				t.addUnsupported(fmt.Sprintf("%s: non-constant channel capacity", ft.fn.Name()))
			}
		}
		// channel identity declared during seeding
	case *ssa.Call:
		sig := in.Call.Signature()
		resultName := ""
		if sig != nil && sig.Results().Len() >= 1 {
			// For tuple results this names the tuple value; Extract
			// instructions below bind the single object component.
			resultName = ft.nm.nameOf(in)
		}
		ft.emitAll(ft.translateCommonCall(&in.Call, resultName, pos))
	case *ssa.Go:
		ft.translateGo(in, pos)
	case *ssa.Defer:
		ft.defers = append(ft.defers, in)
	case *ssa.RunDefers:
		for i := len(ft.defers) - 1; i >= 0; i-- {
			d := ft.defers[i]
			ft.emitAll(ft.translateCommonCall(&d.Call, "", t.posOf(d.Pos())))
		}
		ft.defers = nil
	case *ssa.Return:
		ft.translateReturn(in, pos, false)
	case *ssa.Send:
		cid := t.identOf(in.Chan)
		if cid == nil {
			t.addUnsupported(fmt.Sprintf("%s: send to unknown channel identity", ft.fn.Name()))
			return
		}
		if !isObjectType(in.X.Type()) {
			return // scalar send: no ownership transfer to model
		}
		ft.emit(model.Instr{Op: model.OpSend, Chan: cid.name, Ptr: ft.valueRef(in.X), Pos: pos})
	case *ssa.UnOp:
		ft.translateUnOp(in, pos)
	case *ssa.Store:
		ft.translateStore(in, pos)
	case *ssa.Panic:
		ft.emit(model.Instr{Op: model.OpPanic, Pos: pos})
	case *ssa.MakeClosure:
		if cf, ok := in.Fn.(*ssa.Function); !ok || cf == nil || !t.funcSet[cf] {
			t.addUnsupported(fmt.Sprintf("%s: closure over unmodelled function", ft.fn.Name()))
		}
		// No instruction: direct go/call/defer of this closure value
		// resolves its bindings at the call site (effectiveCallee).
	case *ssa.ChangeType:
		if t.identOf(in.X) == nil && isObjectType(in.Type()) {
			name := ft.nm.nameOf(in)
			ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: ft.valueRef(in.X), Pos: pos})
			ft.objects[name] = true
		}
	case *ssa.MakeInterface:
		ft.translateBoxing(in.X, in, pos)
	case *ssa.ChangeInterface:
		ft.translateBoxing(in.X, in, pos)
	case *ssa.Convert:
		ft.translateBoxing(in.X, in, pos)
	case *ssa.TypeAssert:
		ft.translateBoxing(in.X, in, pos)
	case *ssa.Extract:
		if isObjectType(in.Type()) {
			bound := false
			if call, ok := in.Tuple.(*ssa.Call); ok {
				if callee := call.Call.StaticCallee(); callee != nil && t.funcSet[callee] {
					if idx, ok2 := singleObjectResult(in.Tuple.Type()); ok2 && idx == in.Index {
						name := ft.nm.nameOf(in)
						ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: ft.valueRef(in.Tuple), Pos: pos})
						ft.objects[name] = true
						bound = true
					}
				}
			}
			if !bound {
				t.addUnsupported(fmt.Sprintf("%s: tuple extract of object from unmodelled or multi-object call", ft.fn.Name()))
			}
		}
		// Scalar extracts have no ownership effect.
	case *ssa.Phi:
		if isObjectType(in.Type()) {
			name := ft.nm.nameOf(in)
			ref := ""
			okPhi := true
			for _, e := range in.Edges {
				if c, isConst := e.(*ssa.Const); isConst && c.IsNil() {
					continue
				}
				r := ft.valueRef(e)
				if r == "" {
					okPhi = false
					break
				}
				if ref == "" {
					ref = r
				} else if ref != r {
					okPhi = false
					break
				}
			}
			if okPhi && ref != "" {
				ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: ref, Pos: pos})
				ft.objects[name] = true
			} else {
				t.addUnsupported(fmt.Sprintf("%s: phi merging distinct object values", ft.fn.Name()))
			}
		}
		// Scalar phis have no ownership effect.
	case *ssa.Jump, *ssa.BinOp, *ssa.IndexAddr, *ssa.FieldAddr, *ssa.DebugRef, *ssa.If:
		// Pure control/scalar/address computation: no ownership effect.
		// Branching blocks were already rejected by linearBlocks.
	default:
		t.addUnsupported(fmt.Sprintf("%s: unsupported instruction %T", ft.fn.Name(), instr))
	}
}

func (ft *fnTranslator) translateReturn(in *ssa.Return, pos string, branched bool) {
	t := ft.t
	results := ft.fn.Signature.Results()
	if results.Len() == 0 {
		// Linear functions return implicitly by running off the end;
		// branched functions need an explicit return per exit block.
		if branched {
			ft.emit(model.Instr{Op: model.OpReturn, Pos: pos})
		}
		return
	}
	if results.Len() == 1 && len(in.Results) == 1 {
		ft.emit(model.Instr{Op: model.OpReturn, Ptr: ft.valueRef(in.Results[0]), Pos: pos})
		return
	}
	// Tuple return: the model binds a single returned object to
	// the caller's result target, so only a tuple with exactly
	// one object-typed component is modelled.
	objIdx, objCount := -1, 0
	for i, r := range in.Results {
		if isObjectType(r.Type()) {
			objCount++
			objIdx = i
		}
	}
	if objCount == 1 {
		ft.emit(model.Instr{Op: model.OpReturn, Ptr: ft.valueRef(in.Results[objIdx]), Pos: pos})
		return
	}
	t.addUnsupported(fmt.Sprintf("%s: multiple return values", ft.fn.Name()))
}

// translateBoxing models boxing a reference into (or out of) an
// interface: the interface value denotes the same object, so the model
// binds the new name to it as an alias. A synchronization identity
// (channel, WaitGroup) boxed into an interface is not tracked; a scalar
// box has no ownership effect.
func (ft *fnTranslator) translateBoxing(src, result ssa.Value, pos string) {
	t := ft.t
	if t.identOf(src) != nil {
		t.addUnsupported(fmt.Sprintf("%s: boxing of synchronization identity into an interface", ft.fn.Name()))
		return
	}
	if isObjectType(src.Type()) {
		name := ft.nm.nameOf(result)
		ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: ft.valueRef(src), Pos: pos})
		ft.objects[name] = true
	}
	// Scalar boxes have no ownership effect.
}

func (ft *fnTranslator) translateSlice(s *ssa.Slice, pos string) {
	if !isObjectType(s.Type()) {
		return // string slicing etc.
	}
	if a, ok := s.X.(*ssa.Alloc); ok && a.Comment == "makeslice" {
		name := ft.nm.nameOf(s)
		if base, done := ft.sliceBaseName[a]; done {
			ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: base, Pos: pos})
		} else {
			ft.emit(model.Instr{Op: model.OpAlloc, Name: name, Pos: pos})
			ft.recordAlloc(pos, name)
			ft.localObjects = append(ft.localObjects, name)
			ft.sliceBaseName[a] = name
		}
		ft.objects[name] = true
		return
	}
	base := ft.valueRef(s.X)
	if base == "" {
		ft.t.addUnsupported(fmt.Sprintf("%s: slice of unnamed value", ft.fn.Name()))
		return
	}
	name := ft.nm.nameOf(s)
	ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: base, Pos: pos})
	ft.objects[name] = true
}

func (ft *fnTranslator) translateUnOp(op *ssa.UnOp, pos string) {
	t := ft.t
	switch op.Op {
	case token.ARROW:
		if op.CommaOk {
			t.addUnsupported(fmt.Sprintf("%s: comma-ok receive", ft.fn.Name()))
			return
		}
		cid := t.identOf(op.X)
		if cid == nil {
			t.addUnsupported(fmt.Sprintf("%s: receive from unknown channel identity", ft.fn.Name()))
			return
		}
		if !isObjectType(op.Type()) {
			return // scalar receive: no ownership transfer to model
		}
		name := ft.nm.nameOf(op)
		ft.emit(model.Instr{Op: model.OpReceive, Chan: cid.name, Name: name, Pos: pos})
		ft.objects[name] = true
	case token.MUL:
		if t.identOf(op.X) != nil {
			return // load of a synchronization identity by pointer
		}
		base := ft.addrBaseName(op.X)
		if base == "" {
			return // scalar load through pointer
		}
		ft.emit(model.Instr{Op: model.OpRead, Ptr: base, Pos: pos})
		if isObjectType(op.Type()) {
			name := ft.nm.nameOf(op)
			ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: base, Pos: pos})
			ft.objects[name] = true
		}
	default:
		// arithmetic/bitwise scalar ops have no ownership effect
	}
}

func (ft *fnTranslator) translateStore(st *ssa.Store, pos string) {
	t := ft.t
	if fa, ok := st.Addr.(*ssa.FieldAddr); ok {
		// Storing a channel or WaitGroup value into its own struct
		// field binds the value to the field identity, which sends,
		// receives and WaitGroup calls already resolve to.
		if key, ok := t.fieldKeyOf(fa); ok {
			if _, isField := t.fieldIdents[key]; isField && t.identOf(st.Val) != nil {
				return
			}
		}
	}
	if t.identOf(st.Val) != nil {
		t.addUnsupported(fmt.Sprintf("%s: store of synchronization identity into memory", ft.fn.Name()))
		return
	}
	switch addr := st.Addr.(type) {
	case *ssa.Alloc:
		if t.identOf(addr) != nil {
			t.addUnsupported(fmt.Sprintf("%s: store to synchronization object", ft.fn.Name()))
			return
		}
		if !isObjectType(st.Val.Type()) {
			return // scalar assignment
		}
		name := ft.nm.nameOf(addr)
		ft.emit(model.Instr{Op: model.OpAlias, Name: name, Ptr: ft.valueRef(st.Val), Pos: pos})
		ft.objects[name] = true
	case *ssa.IndexAddr, *ssa.FieldAddr:
		base := ft.addrBaseName(st.Addr)
		if base == "" {
			if !isObjectType(st.Val.Type()) {
				return // scalar store to untracked local
			}
			t.addUnsupported(fmt.Sprintf("%s: object store through untracked address", ft.fn.Name()))
			return
		}
		ft.emit(model.Instr{Op: model.OpWrite, Ptr: base, Pos: pos})
	case *ssa.Global:
		if isObjectType(st.Val.Type()) {
			t.addUnsupported(fmt.Sprintf("%s: store of object into global", ft.fn.Name()))
		}
	default:
		if isObjectType(st.Val.Type()) {
			t.addUnsupported(fmt.Sprintf("%s: store through unsupported address %T", ft.fn.Name(), st.Addr))
		}
	}
}

func (ft *fnTranslator) translateGo(g *ssa.Go, pos string) {
	t := ft.t
	callee, effArgs, _ := effectiveCallee(&g.Call)
	if callee == nil {
		t.addUnsupported(fmt.Sprintf("%s: dynamic go target", ft.fn.Name()))
		ft.emit(model.Instr{Op: model.OpSpawn, Pos: pos})
		return
	}
	if t.isWaitGroupMethod(callee) {
		t.addUnsupported(fmt.Sprintf("%s: go statement on WaitGroup method", ft.fn.Name()))
		ft.emit(model.Instr{Op: model.OpSpawn, Callee: callee.Name(), Pos: pos})
		return
	}
	if !t.funcSet[callee] {
		t.addUnsupported(fmt.Sprintf("%s: go statement on unmodelled function %s", ft.fn.Name(), callee.String()))
	}
	args := make([]string, 0, len(effArgs))
	for _, a := range effArgs {
		args = append(args, ft.valueRef(a))
	}
	ft.emit(model.Instr{Op: model.OpSpawn, Callee: callee.Name(), Args: args, Pos: pos})
}

func (ft *fnTranslator) translateCommonCall(cc *ssa.CallCommon, resultName, pos string) []model.Instr {
	t := ft.t
	if b, ok := cc.Value.(*ssa.Builtin); ok {
		switch b.Name() {
		case "println", "print", "len", "cap", "complex", "real", "imag", "min", "max":
			return nil
		case "panic":
			return []model.Instr{{Op: model.OpPanic, Pos: pos}}
		default:
			t.addUnsupported(fmt.Sprintf("%s: unsupported builtin %s", ft.fn.Name(), b.Name()))
			return nil
		}
	}

	callee, effArgs, _ := effectiveCallee(cc)
	if callee == nil {
		t.addUnsupported(fmt.Sprintf("%s: dynamic call", ft.fn.Name()))
		return []model.Instr{{Op: model.OpCall, Callee: "<dynamic>", Name: resultName, Pos: pos}}
	}

	if t.isWaitGroupMethod(callee) && len(cc.Args) > 0 {
		id := t.identOf(cc.Args[0])
		if id == nil {
			t.addUnsupported(fmt.Sprintf("%s: WaitGroup operation on unknown identity", ft.fn.Name()))
			return nil
		}
		switch callee.Name() {
		case "Add":
			delta := 0
			if len(cc.Args) < 2 {
				t.addUnsupported(fmt.Sprintf("%s: WaitGroup.Add without delta", ft.fn.Name()))
			} else if d, ok := constInt(cc.Args[1]); ok {
				delta = d
			} else {
				t.addUnsupported(fmt.Sprintf("%s: non-constant WaitGroup.Add delta", ft.fn.Name()))
			}
			return []model.Instr{{Op: model.OpAdd, Ptr: id.name, Param: delta, Pos: pos}}
		case "Done":
			return []model.Instr{{Op: model.OpSignal, Ptr: id.name, Pos: pos}}
		case "Wait":
			return []model.Instr{{Op: model.OpWait, Ptr: id.name, Pos: pos}}
		default:
			t.addUnsupported(fmt.Sprintf("%s: unsupported WaitGroup method %s", ft.fn.Name(), callee.Name()))
			return nil
		}
	}

	if !t.funcSet[callee] {
		t.addUnsupported(fmt.Sprintf("%s: call to unmodelled function %s", ft.fn.Name(), callee.String()))
	}
	args := make([]string, 0, len(effArgs))
	for _, a := range effArgs {
		args = append(args, ft.valueRef(a))
	}
	if resultName != "" {
		if sig := cc.Signature(); sig != nil && sig.Results().Len() == 1 && isObjectType(sig.Results().At(0).Type()) {
			ft.objects[resultName] = true
		}
	}
	return []model.Instr{{Op: model.OpCall, Callee: callee.Name(), Name: resultName, Args: args, Pos: pos}}
}

func (ft *fnTranslator) valueRef(v ssa.Value) string {
	if v == nil {
		return ""
	}
	if id := ft.t.identOf(v); id != nil {
		return id.name
	}
	if c, ok := v.(*ssa.Const); ok {
		if c.Value != nil {
			return c.Value.String()
		}
		return c.String()
	}
	return ft.nm.nameOf(v)
}

func (ft *fnTranslator) addrBaseName(addr ssa.Value) string {
	switch a := addr.(type) {
	case *ssa.IndexAddr:
		return ft.addrBaseName(a.X)
	case *ssa.FieldAddr:
		return ft.addrBaseName(a.X)
	case *ssa.Slice:
		return ft.nm.nameOf(a)
	case *ssa.Alloc:
		return ft.nm.nameOf(a)
	case *ssa.Parameter:
		name := ft.nm.nameOf(a)
		if ft.objects[name] {
			return name
		}
	case *ssa.FreeVar:
		name := ft.nm.nameOf(a)
		if ft.objects[name] {
			return name
		}
	case *ssa.Global:
		return "" // globals are not bound in frame environments
	default:
		if _, ok := a.(*ssa.Const); ok {
			return ""
		}
		name := ft.nm.nameOf(a)
		if ft.objects[name] {
			return name
		}
	}
	return ""
}

// namer assigns a stable, frame-unique name to each SSA value in a function,
// preferring source parameter names and Alloc comments over SSA register
// names.
type namer struct {
	names map[ssa.Value]string
	used  map[string]int
}

func newNamer(fn *ssa.Function) *namer {
	n := &namer{names: map[ssa.Value]string{}, used: map[string]int{}}
	for i, fv := range fn.FreeVars {
		base := fv.Name()
		if base == "" || base == "_" {
			base = fmt.Sprintf("freevar%d", i)
		}
		n.assign(fv, base)
	}
	for i, p := range fn.Params {
		base := p.Name()
		if base == "" || base == "_" {
			base = fmt.Sprintf("arg%d", i)
		}
		n.assign(p, base)
	}
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if a, ok := instr.(*ssa.Alloc); ok {
				n.assign(a, allocBaseName(a))
			}
		}
	}
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			v, ok := instr.(ssa.Value)
			if !ok {
				continue
			}
			if _, done := n.names[v]; done {
				continue
			}
			base := v.Name()
			if base == "" {
				base = fmt.Sprintf("v%d", len(n.names))
			}
			n.assign(v, base)
		}
	}
	return n
}

func (n *namer) assign(v ssa.Value, base string) string {
	if got, ok := n.names[v]; ok {
		return got
	}
	name := base
	if count := n.used[base]; count > 0 {
		name = fmt.Sprintf("%s#%d", base, count)
	}
	n.used[base]++
	n.names[v] = name
	return name
}

func (n *namer) nameOf(v ssa.Value) string {
	if v == nil {
		return ""
	}
	if name, ok := n.names[v]; ok {
		return name
	}
	base := v.Name()
	if base == "" {
		base = fmt.Sprintf("v%d", len(n.names))
	}
	return n.assign(v, base)
}

func allocBaseName(a *ssa.Alloc) string {
	c := a.Comment
	if c != "" && token.IsIdentifier(c) && !isSyntheticAllocComment(c) {
		return c
	}
	if name := a.Name(); name != "" {
		return name
	}
	return "alloc"
}

func isSyntheticAllocComment(c string) bool {
	switch c {
	case "makeslice", "newobject", "varargs", "range", "rest", "defer", "zero":
		return true
	}
	return strings.HasPrefix(c, "$")
}

// singleObjectResult reports the index of the sole object-typed
// component of a tuple type, if exactly one exists.
func singleObjectResult(t types.Type) (int, bool) {
	tup, ok := t.Underlying().(*types.Tuple)
	if !ok {
		return -1, false
	}
	idx, count := -1, 0
	for i := 0; i < tup.Len(); i++ {
		if isObjectType(tup.At(i).Type()) {
			count++
			idx = i
		}
	}
	if count == 1 {
		return idx, true
	}
	return -1, false
}

// Type predicates.

func isWaitGroupValue(t types.Type) bool {
	if t == nil {
		return false
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	obj := n.Obj()
	return obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "sync" && obj.Name() == "WaitGroup"
}

func isWaitGroupPtr(t types.Type) bool {
	if t == nil {
		return false
	}
	p, ok := types.Unalias(t).(*types.Pointer)
	return ok && isWaitGroupValue(p.Elem())
}

func isWaitGroupRef(t types.Type) bool {
	return isWaitGroupPtr(t) || isWaitGroupValue(t)
}

func isChanType(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := types.Unalias(t).Underlying().(*types.Chan)
	return ok
}

func valueIdentityKind(t types.Type) (identityKind, bool) {
	if isWaitGroupRef(t) {
		return identGroup, true
	}
	if isChanType(t) {
		return identChan, true
	}
	return 0, false
}

func pointerElem(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return nil
}

func isObjectType(t types.Type) bool {
	if t == nil || isWaitGroupRef(t) || isChanType(t) {
		return false
	}
	switch types.Unalias(t).Underlying().(type) {
	case *types.Slice, *types.Pointer, *types.Map, *types.Interface:
		return true
	}
	return false
}

func constInt(v ssa.Value) (int, bool) {
	if v == nil {
		return 0, false
	}
	c, ok := v.(*ssa.Const)
	if !ok || c.Value == nil {
		return 0, false
	}
	i, ok := constant.Int64Val(c.Value)
	if !ok {
		return 0, false
	}
	return int(i), true
}

// normalizePlanPos reduces an absolute plan position
// (/path/file.go:12:3) to the frontend form (file.go:12:3).
func normalizePlanPos(p string) string {
	parts := strings.Split(p, ":")
	switch {
	case len(parts) >= 3:
		return filepath.Base(strings.Join(parts[:len(parts)-2], ":")) + ":" + parts[len(parts)-2] + ":" + parts[len(parts)-1]
	case len(parts) == 2:
		return filepath.Base(parts[0]) + ":" + parts[1]
	}
	return p
}

// planFnMatches reports whether planFn (SSA rendering) denotes the
// modelled function recName.
func planFnMatches(recName, planFn string) bool {
	return recName == planFn || strings.HasSuffix(planFn, "."+recName)
}

// anchorDenotes reports whether a release anchor's operand can denote
// the planned allocation. In the allocating function the operand's
// alias root must be the allocation itself. In another function the
// operand must denote a transferred object: a parameter/free-var root
// or a call result (whose origin is opaque at the caller). A local
// allocation root in the release function is a different object.
func anchorDenotes(target, allocRec *fnRecord, allocName, ptr string) bool {
	if target == allocRec {
		return target.rootOf(ptr) == allocName
	}
	root := target.rootOf(ptr)
	return target.params[root] || target.callResults[ptr]
}

// applyPlans inserts analyser release points into the translated
// program, replacing scope-end releases for applied plans. Unmappable
// plans are reported, not guessed. Phase one validates every plan
// against the unmodified translation; phase two inserts all accepted
// releases highest-index-first per function, adjusting OpJump/OpBranch
// targets, so one plan's insertion cannot shift another's anchor.
func (t *translator) applyPlans(prog *model.Program) []model.PlanOutcome {
	var outcomes []model.PlanOutcome
	type insertion struct {
		rec *fnRecord
		idx int
		in  model.Instr
	}
	// inserted dedupes plan releases: two sites can denote the same
	// dynamic object (e.g. an allocation and its closure-capture cell)
	// with identical release points; inserting twice would double-release.
	inserted := map[string]bool{}
	var allInsertions []insertion
	type removal struct {
		rec  *fnRecord
		name string
	}
	var removals []removal
	for _, plan := range t.plans {
		outcome := model.PlanOutcome{AllocationPos: plan.AllocationPos}
		allocPos := normalizePlanPos(plan.AllocationPos)
		var allocRec *fnRecord
		allocNames := 0
		var allocName string
		for _, rec := range t.fnRecords {
			for _, n := range rec.allocs[allocPos] {
				allocRec, allocName, allocNames = rec, n, allocNames+1
			}
		}
		if allocNames != 1 {
			outcome.Reason = fmt.Sprintf("allocation %s modelled %d times, want exactly one", allocPos, allocNames)
			outcomes = append(outcomes, outcome)
			continue
		}
		var insertions []insertion
		failed := ""
		for _, rel := range plan.Releases {
			var target *fnRecord
			matches := 0
			for _, rec := range t.fnRecords {
				if planFnMatches(rec.name, rel.Function) {
					target, matches = rec, matches+1
				}
			}
			if matches != 1 {
				failed = fmt.Sprintf("release function %s matched %d modelled functions, want exactly one", rel.Function, matches)
				break
			}
			anchor, ok := target.anchors[normalizePlanPos(rel.AfterPos)]
			if !ok || anchor.ptr == "" {
				failed = fmt.Sprintf("release after %s in %s has no unique release anchor", rel.AfterPos, rel.Function)
				break
			}
			if !anchorDenotes(target, allocRec, allocName, anchor.ptr) {
				failed = fmt.Sprintf("release after %s in %s denotes %s, not the planned allocation %s", rel.AfterPos, rel.Function, anchor.ptr, allocName)
				break
			}
			insertions = append(insertions, insertion{rec: target, idx: anchor.idx, in: model.Instr{
				Op: model.OpRelease, Ptr: anchor.ptr, Pos: normalizePlanPos(rel.AfterPos), Plan: true,
			}})
		}
		if failed != "" {
			outcome.Reason = failed
			outcomes = append(outcomes, outcome)
			continue
		}
		for _, ins := range insertions {
			key := fmt.Sprintf("%p:%d:%s", ins.rec, ins.idx, ins.in.Ptr)
			if inserted[key] {
				continue
			}
			inserted[key] = true
			allInsertions = append(allInsertions, ins)
		}
		removals = append(removals, removal{rec: allocRec, name: allocName})
		outcome.Applied = true
		outcomes = append(outcomes, outcome)
	}
	// Phase two: insert highest index first per function and shift
	// every control-flow target at or beyond the insertion point.
	byRec := map[*fnRecord][]insertion{}
	for _, ins := range allInsertions {
		byRec[ins.rec] = append(byRec[ins.rec], ins)
	}
	for rec, list := range byRec {
		sort.SliceStable(list, func(i, j int) bool { return list[i].idx > list[j].idx })
		for _, ins := range list {
			if ins.idx > len(rec.fn.Instrs) {
				ins.idx = len(rec.fn.Instrs)
			}
			rec.fn.Instrs = append(rec.fn.Instrs, model.Instr{})
			copy(rec.fn.Instrs[ins.idx+1:], rec.fn.Instrs[ins.idx:])
			rec.fn.Instrs[ins.idx] = ins.in
			for i := range rec.fn.Instrs {
				switch rec.fn.Instrs[i].Op {
				case model.OpJump:
					if rec.fn.Instrs[i].Target >= ins.idx {
						rec.fn.Instrs[i].Target++
					}
				case model.OpBranch:
					if rec.fn.Instrs[i].Target >= ins.idx {
						rec.fn.Instrs[i].Target++
					}
					if rec.fn.Instrs[i].TargetFalse >= ins.idx {
						rec.fn.Instrs[i].TargetFalse++
					}
				}
			}
		}
	}
	// Applied plans replace the model's own scope-end proposal for
	// their allocation: drop its non-plan releases.
	for _, rem := range removals {
		kept := rem.rec.fn.Instrs[:0]
		for _, in := range rem.rec.fn.Instrs {
			if in.Op == model.OpRelease && !in.Plan && in.Ptr == rem.name {
				continue
			}
			kept = append(kept, in)
		}
		rem.rec.fn.Instrs = kept
	}
	// fnRecords hold the mutated instruction slices; prog.Functions was
	// appended before application, so publish the records back.
	prog.Functions = make([]model.Func, 0, len(t.fnRecords))
	for _, rec := range t.fnRecords {
		prog.Functions = append(prog.Functions, *rec.fn)
	}
	return outcomes
}
