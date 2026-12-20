// Package reuse is the restricted automatic transformation experiment of
// issue #20 §6: a source-to-source rewrite that turns a per-iteration
// byte-buffer allocation into reuse of one retained buffer.
//
// It rewrites only
//
//	for ... { buf := make([]byte, n); ... }
//
// where the transformer itself proves, from syntax and types, that buf
// never outlives the iteration: it is only indexed, resliced into
// non-retaining callees, copied, measured or ranged over. Everything else is
// left as ordinary Go allocation and reported with the reason it was
// rejected. The stock garbage collector is retained; nothing is freed.
//
// Semantics preserved: zero-initialisation (cleared on reuse unless the next
// statement provably overwrites every byte), length, capacity (storage is
// resliced with a full slice expression), non-nil-ness, the single
// evaluation of the length expression, and the panic behaviour of invalid
// lengths (those take the original make). Reuse is bounded: lengths above
// MaxRetain fall back to a plain make and are never retained.
package reuse

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/format"
	"go/scanner"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/slotgen"
)

// DefaultMaxRetain bounds the buffer a rewritten loop keeps alive.
const DefaultMaxRetain = 1 << 20

// Options configures the transformation.
type Options struct {
	// MaxRetain is the largest length served from reused storage.
	MaxRetain int
	// TrustIOContract accepts a buffer passed as the sole argument of a
	// Read or Write method of signature func([]byte) (int, error), on the
	// documented io.Reader / io.Writer rule that implementations must not
	// retain it. This is a contract assumption, not a proof; sites that rely
	// on it are marked in Site.Assumption.
	TrustIOContract bool

	// Plans, when set, makes the transformation consume analyser-generated
	// reclamation plans for lifetime eligibility instead of the built-in
	// legacy escape rules. Structural and semantic checks (shape of the
	// allocation, length type, zero-initialisation, retention bound,
	// fallback) remain the backend's own.
	Plans *reclaim.Set
	// AcceptAssumptions lists assumption codes a conditional plan may rely
	// on (for example "io_no_retain"). A conditional plan with any other
	// assumption is declined.
	AcceptAssumptions []string
	// Regions, when set, lets iteration cohorts that the region analysis
	// proved eligible (pointer-free, confined to one iteration, no escape)
	// share one reusable slab, carved per allocation and reset every
	// iteration, instead of one retained buffer per allocation.
	Regions *region.Report
	// Growth enables the growth-storage transformation (issue #75): a
	// `var buf []byte` declared in a loop body and only grown by
	// `buf = append(buf, ...)` becomes one buffer retained across
	// iterations, reset each iteration and dropped above MaxRetain.
	Growth bool
	// Appends, when set with Growth, makes the append analysis the source of
	// lifetime eligibility (the previous storage generation is dead, the
	// result does not escape, capacity is not observed). Without it the
	// backend's own use rules decide alone.
	Appends *appendgen.Report
	// Slots, when set, enables per-slot reuse (issue #76): a fresh
	// `make([]byte, n)` stored into a fixed-size container slot reuses the
	// slot's previous storage when the slot analysis finds the store
	// eligible. The analysis is the only authority; there is no legacy
	// engine for this.
	Slots *slotgen.Report
	// Typed, when set, enables typed reuse (issue #78): a struct allocation
	// or a make of a pointer-containing element type in a loop body that the
	// typed plan authorises is reset by assignment instead of reallocated.
	// The plans are the only authority; there is no legacy engine.
	Typed *reclaim.Set
	// StackAllocated, when set, reports whether the stock compiler keeps the
	// allocation in the source range off the heap; typed reuse skips such
	// sites, because only benefit beyond stock Go counts.
	StackAllocated func(from, to token.Position) bool
	// TypedSeed injects one deliberate fault into the typed rewrite so a
	// verification run can show the fault is detected (issue #78 section 9).
	// It is a verification tool: a seeded program is wrong on purpose. One of
	// SeedForceLifetime, SeedNoFieldClear, SeedNoReset, SeedNoBufferClear,
	// SeedUncapped, SeedKeepNilChecked or SeedReuseEmpty.
	TypedSeed string

	// assumeNoReentry skips the re-entry proof. Tests of the io contract use
	// it: the contract's calls are interface Writes, which the proof declines.
	// It is not reachable from the command line.
	assumeNoReentry bool
}

// Seeded typed faults.
const (
	// SeedForceLifetime transforms sites whose plan declined reuse for a
	// lifetime reason (a surviving alias, an escaping interior pointer).
	SeedForceLifetime = "force_lifetime"
	// SeedNoFieldClear keeps a slice field's backing array without clearing
	// it: references and values stay in capacity.
	SeedNoFieldClear = "no_field_clear"
	// SeedNoReset omits the whole-value reset of a record.
	SeedNoReset = "no_reset"
	// SeedNoBufferClear omits clearing the retained backing array of a
	// typed slice before reuse.
	SeedNoBufferClear = "no_buffer_clear"
	// SeedUncapped hands out the retained array with its full capacity.
	SeedUncapped = "uncapped"
	// SeedKeepNilChecked keeps a slice field whose nil-ness is observed.
	SeedKeepNilChecked = "keep_nil_checked"
	// SeedReuseEmpty reuses storage for a zero-length slice, which must
	// stay a distinct non-nil empty value.
	SeedReuseEmpty = "reuse_empty"
)

// Site is one candidate allocation and what happened to it.
type Site struct {
	Position    string `json:"position"` // file:line:col of the make
	Function    string `json:"function"`
	Var         string `json:"var"`
	Transformed bool   `json:"transformed"`
	ClearElided bool   `json:"clear_elided,omitempty"`
	Reason      string `json:"reason,omitempty"` // why rejected
	// Assumption names an unproved premise the transformation relies on.
	Assumption  string `json:"assumption,omitempty"`
	StaticBytes int64  `json:"static_bytes,omitempty"`
	// PlanID is the reclamation plan that authorised the site (plan engine).
	PlanID string `json:"plan_id,omitempty"`
	// Engine is "plan" or "legacy": which component decided lifetime eligibility.
	Engine string `json:"engine,omitempty"`
	// Region is the cohort region plan whose slab backs the allocation.
	Region string `json:"region,omitempty"`
	// Kind is "growth" for a growth-storage site, "typed_record" or
	// "typed_slice" for a typed site; empty for a make site.
	Kind string `json:"kind,omitempty"`
	// RetainedFields lists the slice fields of a typed record whose backing
	// arrays are kept (cleared) across iterations.
	RetainedFields []string `json:"retained_fields,omitempty"`
}

// Result is the outcome over a set of packages.
type Result struct {
	// Files maps an original file path to its rewritten source. Only
	// changed files are present.
	Files map[string][]byte
	Sites []Site
}

// Transform analyses the typed packages and rewrites eligible allocations.
func Transform(pkgs []*packages.Package, opts Options) (*Result, error) {
	if opts.MaxRetain <= 0 {
		opts.MaxRetain = DefaultMaxRetain
	}
	res := &Result{Files: map[string][]byte{}}
	a := &analyzer{pkgs: pkgs, opts: opts, decls: map[*types.Func]*funcDecl{}, memo: map[paramKey]int{}, trustMemo: map[paramKey]bool{}, shadow: map[*packages.Package]map[string]bool{}}
	a.indexDecls()
	for _, pkg := range pkgs {
		for i, file := range pkg.Syntax {
			if i >= len(pkg.CompiledGoFiles) {
				continue
			}
			path := pkg.CompiledGoFiles[i]
			src, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			out, sites, err := a.transformFile(pkg, file, path, src)
			if err != nil {
				return nil, err
			}
			res.Sites = append(res.Sites, sites...)
			if out != nil {
				res.Files[path] = out
			}
		}
	}
	return res, nil
}

type funcDecl struct {
	pkg  *packages.Package
	decl *ast.FuncDecl
}

type paramKey struct {
	fn  *types.Func
	idx int
}

const (
	memoUnknown = iota
	memoInProgress
	memoSafe
	memoUnsafe
)

type analyzer struct {
	pkgs  []*packages.Package
	opts  Options
	decls map[*types.Func]*funcDecl
	memo  map[paramKey]int
	// trusted counts applications of the io contract; trustMemo records
	// memoised parameter results that depended on it.
	trusted   int
	trustMemo map[paramKey]bool
	// strictObserve rejects any use that can observe what reuse changes:
	// capacity, nil-ness and reslicing beyond the length (growth analysis).
	strictObserve bool
	// skip lists statements checkUses must not inspect (the append
	// assignments the growth analysis has already validated).
	skip map[ast.Node]bool
	// planIndex maps a plan set to its plans keyed by exact allocation
	// position ("file:line:col"). Several plans at one key are generic
	// instantiations (or other copies) of one source allocation.
	planIndex map[*reclaim.Set]map[string][]*reclaim.Plan
	// shadow memoises, per package, the predeclared identifiers the package
	// redeclares somewhere.
	shadow map[*packages.Package]map[string]bool
}

// indexDecls records every function with a body in the loaded packages,
// including dependencies, so callee bodies can be inspected.
func (a *analyzer) indexDecls() {
	seen := map[*packages.Package]bool{}
	var visit func(p *packages.Package)
	visit = func(p *packages.Package) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
					if obj, ok := p.TypesInfo.Defs[fd.Name].(*types.Func); ok {
						a.decls[obj] = &funcDecl{pkg: p, decl: fd}
					}
				}
			}
		}
		for _, imp := range p.Imports {
			visit(imp)
		}
	}
	for _, p := range a.pkgs {
		visit(p)
	}
}

// edit replaces src[start:end].
type edit struct {
	start, end int
	text       string
}

func (a *analyzer) transformFile(pkg *packages.Package, file *ast.File, path string, src []byte) ([]byte, []Site, error) {
	fset := pkg.Fset
	info := pkg.TypesInfo
	var sites []Site
	var edits []edit
	used := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			used[id.Name] = true
		}
		return true
	})
	fresh := func(base string) string {
		name := base
		for i := 1; used[name]; i++ {
			name = fmt.Sprintf("%s%d", base, i)
		}
		used[name] = true
		return name
	}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}

	// Functions using goto cannot safely gain declarations before a loop.
	hasGoto := func(body ast.Node) bool {
		found := false
		ast.Inspect(body, func(n ast.Node) bool {
			if b, ok := n.(*ast.BranchStmt); ok && b.Tok == token.GOTO {
				found = true
			}
			return !found
		})
		return found
	}

	needConst := false
	// The constant is package level and every rewritten file of a package
	// declares its own, so the name carries the file's index in the package
	// (file names can sanitise to the same fragment; indices cannot collide).
	constName := fresh("alloyReuseMaxRetain_" + strconv.Itoa(fileIndex(pkg, path)))
	for pkg.Types != nil && pkg.Types.Scope().Lookup(constName) != nil {
		constName = fresh(constName + "_")
	}

	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		fnName := fd.Name.Name
		// declined is the function-wide reason no allocation in it is
		// rewritten: goto forbids new declarations before a loop, and a
		// recursive function would keep one retained buffer per active frame.
		fnDeclined := ""
		if hasGoto(fd.Body) {
			fnDeclined = "function contains goto"
		}
		declined := fnDeclined
		// reentry lazily proves, for the loop being handled, that its body
		// cannot re-enter this function. It runs only for sites that passed
		// every other check, so rejection reasons keep their specifics.
		reentry := func(int, types.Object) string { return "" }

		if a.opts.Slots != nil && fnDeclined == "" {
			sites = append(sites, a.slotSites(pkg, fd, fresh, constName, text, &edits, &needConst)...)
		}

		handleLoop := func(loop ast.Stmt, body *ast.BlockStmt, insertAt int) {
			if a.opts.Typed != nil {
				sites = append(sites, a.typedSites(pkg, fd, loop, body, insertAt, declined, reentry, fresh, text, &edits)...)
			}
			if a.opts.Growth {
				for _, st := range a.growthSites(pkg, fd, body, insertAt, declined, reentry, fresh, constName, text, &edits, &needConst) {
					sites = append(sites, st)
				}
			}
			type pending struct {
				as     *ast.AssignStmt
				call   *ast.CallExpr
				id     *ast.Ident
				elide  bool
				site   Site
				region string
			}
			var todo []*pending
			for i, st := range body.List {
				as, ok := st.(*ast.AssignStmt)
				if !ok || as.Tok != token.DEFINE || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
					continue
				}
				call, ok := as.Rhs[0].(*ast.CallExpr)
				if !ok {
					continue
				}
				if !isBuiltin(info, call.Fun, "make") || len(call.Args) < 1 {
					continue
				}
				if !isByteSlice(info.TypeOf(call)) {
					continue
				}
				id, ok := as.Lhs[0].(*ast.Ident)
				if !ok || id.Name == "_" {
					continue
				}
				pos := fset.Position(call.Lparen) // the analyser anchors makes at the call's parenthesis
				site := Site{Position: fmt.Sprintf("%s:%d:%d", pos.Filename, pos.Line, pos.Column), Function: fnName, Var: id.Name}
				if len(call.Args) != 2 {
					site.Reason = "make with a capacity argument is not supported"
					sites = append(sites, site)
					continue
				}
				if declined != "" {
					site.Reason = declined
					sites = append(sites, site)
					continue
				}
				if b, ok := basic(info.TypeOf(call.Args[1])); !ok || !retainableLengthKind(b.Kind()) {
					site.Reason = "length expression is not of type int, int32, int64, uint, uint32 or uint64"
					sites = append(sites, site)
					continue
				}
				if tv, ok := info.Types[call.Args[1]]; ok && tv.Value != nil {
					if v, exact := constant.Int64Val(constant.ToInt(tv.Value)); exact {
						site.StaticBytes = v
					}
				}
				obj := info.Defs[id]
				if obj == nil {
					continue
				}
				trustedBefore := a.trusted
				if a.opts.Plans != nil {
					site.Engine = "plan"
					why, plan, assumed := a.planEligible(fset, call)
					if plan != nil {
						site.PlanID = plan.AllocationID
					}
					if why != "" {
						site.Reason = why
						sites = append(sites, site)
						continue
					}
					site.Assumption = assumed
				} else if why := a.escapes(pkg, body.List[i+1:], obj); why != "" {
					site.Engine = "legacy"
					site.Reason = why
					sites = append(sites, site)
					continue
				} else {
					site.Engine = "legacy"
				}
				if r := reentry(i, obj); r != "" {
					site.Reason = r
					sites = append(sites, site)
					continue
				}
				if a.opts.Plans == nil && a.trusted != trustedBefore {
					site.Assumption = "io.Reader/io.Writer implementations do not retain the byte slice they are given (documented contract, not proved)"
				}
				elide := false
				if i+1 < len(body.List) {
					elide = overwritesAll(info, body.List[i+1], obj, call.Args[1], text)
				}
				site.ClearElided = elide
				todo = append(todo, &pending{as: as, call: call, id: id, elide: elide, site: site, region: a.cohortOf(fset, call)})
			}
			if len(todo) == 0 {
				return
			}
			// Sites of one eligible cohort share a slab; two sites must
			// never share one retained buffer, so everything else gets its
			// own storage variable.
			cohortCount := map[string]int{}
			for _, p := range todo {
				if p.region != "" {
					cohortCount[p.region]++
				}
			}
			var insert strings.Builder
			slab := map[string]string{}
			offs := map[string]string{}
			var bodyInsert strings.Builder
			for _, p := range todo {
				nName := fresh("alloyReuseN")
				iName := fresh("alloyReuseI")
				lenExpr := text(p.call.Args[1])
				id := p.id
				var b strings.Builder
				fmt.Fprintf(&b, "%s := %s\n", nName, lenExpr)
				fmt.Fprintf(&b, "var %s []byte\n", id.Name)
				zero := func() {
					if !p.elide {
						fmt.Fprintf(&b, "for %s := range %s {\n%s[%s] = 0\n}\n", iName, id.Name, id.Name, iName)
					}
				}
				if p.region != "" && cohortCount[p.region] >= 2 {
					if slab[p.region] == "" {
						slab[p.region] = fresh("alloyRegionSlab")
						offs[p.region] = fresh("alloyRegionOff")
						fmt.Fprintf(&insert, "var %s []byte\n", slab[p.region])
						fmt.Fprintf(&bodyInsert, "%s := 0\n", offs[p.region])
					}
					sl, off, mName, gName := slab[p.region], offs[p.region], fresh("alloyRegionM"), fresh("alloyRegionGrown")
					// A zero length takes the original make: a slice of the
					// (possibly nil) slab would be nil, and make([]byte, 0)
					// is not.
					fmt.Fprintf(&b, "if %s > 0 && %s <= %s {\n", nName, nName, constName)
					fmt.Fprintf(&b, "%s := int(%s)\n", mName, nName)
					fmt.Fprintf(&b, "if %s+%s > %s {\n%s = make([]byte, %s)\n} else {\n", off, mName, constName, id.Name, nName)
					fmt.Fprintf(&b, "if cap(%s) < %s+%s {\n%s := 2 * cap(%s)\nif %s < %s {\n%s = %s\n}\nif %s > %s {\n%s = %s\n}\n%s = make([]byte, %s)\n%s = 0\n}\n",
						sl, off, mName, gName, sl, gName, mName, gName, mName, gName, constName, gName, constName, sl, gName, off)
					fmt.Fprintf(&b, "%s = %s[%s : %s+%s : %s+%s]\n%s += %s\n", id.Name, sl, off, off, mName, off, mName, off, mName)
					zero()
					fmt.Fprintf(&b, "}\n} else {\n%s = make([]byte, %s)\n}", id.Name, nName)
					p.site.Region = p.region
				} else {
					storage := fresh("alloyReuseStorage")
					fmt.Fprintf(&insert, "var %s []byte\n", storage)
					fmt.Fprintf(&b, "if %s >= 0 && %s <= %s {\n", nName, nName, constName)
					fmt.Fprintf(&b, "if %s == nil || cap(%s) < int(%s) {\n%s = make([]byte, %s)\n}\n", storage, storage, nName, storage, nName)
					fmt.Fprintf(&b, "%s = %s[:%s:%s]\n", id.Name, storage, nName, nName)
					zero()
					fmt.Fprintf(&b, "} else {\n%s = make([]byte, %s)\n}", id.Name, nName)
				}
				edits = append(edits, edit{fset.Position(p.as.Pos()).Offset, fset.Position(p.as.End()).Offset, b.String()})
				needConst = true
				p.site.Transformed = true
				sites = append(sites, p.site)
			}
			if bodyInsert.Len() > 0 {
				at := fset.Position(body.Lbrace).Offset + 1
				edits = append(edits, edit{at, at, "\n" + bodyInsert.String()})
			}
			if insert.Len() > 0 {
				edits = append(edits, edit{insertAt, insertAt, insert.String()})
			}
		}

		// One traversal finds every loop (including those in function
		// literals); a labeled loop is anchored at its label so the label
		// still names the loop.
		var stack []ast.Node
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			var body *ast.BlockStmt
			switch l := n.(type) {
			case *ast.ForStmt:
				body = l.Body
			case *ast.RangeStmt:
				body = l.Body
			default:
				return true
			}
			anchor := n
			if len(stack) >= 2 {
				if ls, ok := stack[len(stack)-2].(*ast.LabeledStmt); ok {
					anchor = ls
				}
			}
			loop := n.(ast.Stmt)
			reentry = func(idx int, obj types.Object) string {
				return a.reentryReason(pkg, fd, loop, body, idx, obj)
			}
			handleLoop(loop, body, fset.Position(anchor.Pos()).Offset)
			return true
		})
	}

	if len(edits) == 0 {
		return nil, sites, nil
	}
	// Fail closed on a rewrite the passes cannot compose, or one whose text
	// would not mean what it says.
	why := ""
	if overlapping(edits) {
		why = "rewrites of different passes overlap in the source"
	} else if name := a.shadowedInEdits(pkg, edits); name != "" {
		why = "the rewrite uses the predeclared identifier " + name + ", which this package redeclares"
	}
	if why != "" {
		for i := range sites {
			if sites[i].Transformed {
				sites[i].Transformed = false
				sites[i].ClearElided = false
				sites[i].Region = ""
				sites[i].RetainedFields = nil
				sites[i].Reason = why
			}
		}
		return nil, sites, nil
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := append([]byte{}, src...)
	for _, e := range edits {
		out = append(out[:e.start], append([]byte(e.text), out[e.end:]...)...)
	}
	if needConst {
		out = fmt.Appendf(out, "\n\n// %s bounds the buffer retained by an alloy-generated reuse loop.\nconst %s = %d\n", constName, constName, a.opts.MaxRetain)
	}
	formatted, err := format.Source(out)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: formatting rewritten source: %w", path, err)
	}
	return formatted, sites, nil
}

// overwritesAll reports whether stmt is `copy(v, src)` where the make length
// is exactly len(src) for a side-effect-free src, so every byte of v is
// overwritten before it can be read.
func overwritesAll(info *types.Info, stmt ast.Stmt, v types.Object, length ast.Expr, text func(ast.Node) string) bool {
	es, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok || !isBuiltin(info, call.Fun, "copy") || len(call.Args) != 2 {
		return false
	}
	dst, ok := call.Args[0].(*ast.Ident)
	if !ok || info.Uses[dst] != v {
		return false
	}
	if !pure(call.Args[1]) {
		return false
	}
	lc, ok := length.(*ast.CallExpr)
	if !ok || !isBuiltin(info, lc.Fun, "len") || len(lc.Args) != 1 {
		return false
	}
	return text(lc.Args[0]) == text(call.Args[1])
}

// pure reports whether e is an identifier or selector chain (no calls).
func pure(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return pure(e.X)
	case *ast.ParenExpr:
		return pure(e.X)
	}
	return false
}

// retainableLengthKind lists length types whose range always admits the
// retention-bound constant, so the rewrite's comparisons compile.
func retainableLengthKind(k types.BasicKind) bool {
	switch k {
	case types.Int, types.UntypedInt, types.Int32, types.Int64, types.Uint, types.Uint32, types.Uint64:
		return true
	}
	return false
}

func isBuiltin(info *types.Info, fun ast.Expr, name string) bool {
	id, ok := fun.(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}

func isByteSlice(t types.Type) bool {
	s, ok := t.(*types.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*types.Basic)
	return ok && b.Kind() == types.Uint8
}

func basic(t types.Type) (*types.Basic, bool) {
	if t == nil {
		return nil, false
	}
	b, ok := t.Underlying().(*types.Basic)
	return b, ok
}

// nonRetaining lists library functions known not to retain or alias a
// byte-slice argument beyond the call.
var nonRetaining = map[string]bool{
	"bytes.Equal": true, "bytes.Compare": true, "bytes.Contains": true,
	"bytes.Count": true, "bytes.HasPrefix": true, "bytes.HasSuffix": true,
	"bytes.Index": true, "bytes.IndexByte": true, "bytes.LastIndex": true,
	"bytes.LastIndexByte": true, "bytes.EqualFold": true,
	"hash/crc32.ChecksumIEEE": true, "hash/crc32.Update": true,
	"hash/crc32.Checksum": true, "hash/adler32.Checksum": true,
	"unicode/utf8.Valid": true, "unicode/utf8.RuneCount": true,
}

// escapes returns "" when every use of obj in stmts keeps it local, or the
// reason it was rejected.
func (a *analyzer) escapes(pkg *packages.Package, stmts []ast.Stmt, obj types.Object) string {
	reason := ""
	for _, s := range stmts {
		if r := a.checkUses(pkg, s, obj, 0); r != "" {
			reason = r
			break
		}
	}
	return reason
}

// checkUses inspects every reference to obj under root.
func (a *analyzer) checkUses(pkg *packages.Package, root ast.Node, obj types.Object, depth int) string {
	info := pkg.TypesInfo
	var stack []ast.Node
	reason := ""
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if a.skip[n] {
			return false
		}
		stack = append(stack, n)
		if reason != "" {
			return false
		}
		id, ok := n.(*ast.Ident)
		if !ok || info.Uses[id] != obj {
			return true
		}
		// Captured by a closure, goroutine or defer?
		for _, anc := range stack[:len(stack)-1] {
			if _, ok := anc.(*ast.FuncLit); ok {
				reason = "captured by a function literal"
				return false
			}
		}
		for _, anc := range stack[:len(stack)-1] {
			switch anc.(type) {
			case *ast.GoStmt, *ast.DeferStmt:
				// The call's arguments are evaluated now but the call
				// runs later (or concurrently), after the buffer is reused.
				reason = "used by go/defer"
				return false
			}
		}
		parent := stack[len(stack)-2]
		var grand ast.Node
		if len(stack) >= 3 {
			grand = stack[len(stack)-3]
		}
		reason = a.useOK(pkg, id, parent, grand, stack, depth)
		return reason == ""
	})
	return reason
}

func (a *analyzer) useOK(pkg *packages.Package, id *ast.Ident, parent, grand ast.Node, stack []ast.Node, depth int) string {
	info := pkg.TypesInfo
	switch p := parent.(type) {
	case *ast.IndexExpr:
		if p.X != id {
			return "used as an index"
		}
		// The element's address may be written &(buf[i]) with any number
		// of parentheses.
		for k := len(stack) - 3; k >= 0; k-- {
			if _, ok := stack[k].(*ast.ParenExpr); ok {
				continue
			}
			if u, ok := stack[k].(*ast.UnaryExpr); ok && u.Op == token.AND {
				return "address of an element is taken"
			}
			break
		}
		return ""
	case *ast.RangeStmt:
		if p.X == id {
			return ""
		}
		return "assigned by a range statement"
	case *ast.SliceExpr:
		if p.X != id {
			return "used as a slice bound"
		}
		if a.strictObserve && (p.High != nil || p.Max != nil) {
			return "reslice up to a bound can expose reused capacity"
		}
		// The resliced view must itself be a direct argument of an
		// allowed call or a range expression.
		switch g := grand.(type) {
		case *ast.CallExpr:
			return a.callArgOK(pkg, g, p, depth)
		case *ast.RangeStmt:
			if g.X == p {
				return ""
			}
		}
		return "reslice is stored or escapes"
	case *ast.CallExpr:
		if p.Fun == id {
			return "called as a function"
		}
		return a.callArgOK(pkg, p, id, depth)
	case *ast.BinaryExpr:
		// Comparing with nil observes nil-ness, which the rewrite preserves.
		if p.Op == token.EQL || p.Op == token.NEQ {
			other := p.X
			if other == ast.Expr(id) {
				other = p.Y
			}
			if o, ok := other.(*ast.Ident); ok && o.Name == "nil" {
				if _, isNil := info.Uses[o].(*types.Nil); isNil {
					if a.strictObserve {
						return "nil-ness is observed"
					}
					return ""
				}
			}
		}
		return "compared with a non-nil value"
	case *ast.AssignStmt:
		for _, l := range p.Lhs {
			if l == id {
				return "reassigned"
			}
		}
		return "assigned to another variable"
	case *ast.ReturnStmt:
		return "returned"
	case *ast.SendStmt:
		return "sent on a channel"
	case *ast.CompositeLit, *ast.KeyValueExpr:
		return "stored in a composite literal"
	case *ast.UnaryExpr:
		if p.Op == token.AND {
			return "address taken"
		}
		return "unsupported unary use"
	case *ast.StarExpr:
		return "dereferenced"
	case *ast.TypeAssertExpr, *ast.ParenExpr, *ast.SelectorExpr:
		return "unsupported use"
	case *ast.GoStmt, *ast.DeferStmt:
		return "used by go/defer"
	case *ast.ValueSpec:
		return "assigned to another variable"
	}
	_ = info
	return fmt.Sprintf("unsupported use (%T)", parent)
}

// callArgOK decides whether passing arg (the buffer or a reslice of it) as an
// argument of call keeps it local.
func (a *analyzer) callArgOK(pkg *packages.Package, call *ast.CallExpr, arg ast.Expr, depth int) string {
	info := pkg.TypesInfo
	idx := -1
	for i, x := range call.Args {
		if x == arg {
			idx = i
		}
	}
	if idx < 0 {
		return "argument position unknown"
	}
	// Conversions: string(buf) copies.
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		if b, ok := basic(tv.Type); ok && b.Kind() == types.String {
			return ""
		}
		return "conversion may alias the buffer"
	}
	if id, ok := call.Fun.(*ast.Ident); ok {
		if b, ok := info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "cap":
				if a.strictObserve {
					return "capacity is observed"
				}
				return ""
			case "copy", "len", "clear":
				return ""
			case "append":
				if idx >= 1 && call.Ellipsis != token.NoPos && idx == len(call.Args)-1 {
					return "" // elements are copied
				}
				return "appended by reference"
			}
			return "unsupported builtin " + b.Name()
		}
	}
	if a.opts.TrustIOContract && idx == 0 && len(call.Args) == 1 && isByteSliceIOMethod(info, call.Fun) {
		a.trusted++
		return ""
	}
	fn := calleeFunc(info, call.Fun)
	if fn == nil {
		return "callee is not statically known"
	}
	if sig, ok := fn.Type().(*types.Signature); ok {
		if sig.Variadic() && idx >= sig.Params().Len()-1 {
			return "passed as a variadic argument"
		}
	}
	if nonRetaining[fn.FullName()] || nonRetaining[strings.Replace(fn.FullName(), "(", "", 1)] {
		return ""
	}
	if fn.Pkg() != nil && nonRetaining[fn.Pkg().Path()+"."+fn.Name()] {
		return ""
	}
	if depth > 6 {
		return "call chain too deep"
	}
	if a.paramSafe(fn, idx, depth+1) {
		return ""
	}
	return "callee " + fn.Name() + " may retain the buffer"
}

// isByteSliceIOMethod reports whether fun is a method selector named Read or
// Write with signature func([]byte) (int, error).
func isByteSliceIOMethod(info *types.Info, fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Read" && sel.Sel.Name != "Write") {
		return false
	}
	s, ok := info.Selections[sel]
	if !ok {
		return false
	}
	sig, ok := s.Type().(*types.Signature)
	if !ok || sig.Params().Len() != 1 || sig.Results().Len() != 2 || !isByteSlice(sig.Params().At(0).Type()) {
		return false
	}
	if b, ok := basic(sig.Results().At(0).Type()); !ok || b.Kind() != types.Int {
		return false
	}
	return types.Identical(sig.Results().At(1).Type(), types.Universe.Lookup("error").Type())
}

func calleeFunc(info *types.Info, fun ast.Expr) *types.Func {
	switch f := fun.(type) {
	case *ast.Ident:
		fn, _ := info.Uses[f].(*types.Func)
		return fn
	case *ast.SelectorExpr:
		if sel, ok := info.Selections[f]; ok {
			// A method call: only concrete (non-interface) methods.
			if types.IsInterface(sel.Recv()) {
				return nil
			}
			fn, _ := sel.Obj().(*types.Func)
			if fn != nil {
				// A method promoted from an embedded interface is still an
				// interface call.
				if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil && types.IsInterface(sig.Recv().Type()) {
					return nil
				}
			}
			return fn
		}
		fn, _ := info.Uses[f.Sel].(*types.Func)
		return fn
	case *ast.ParenExpr:
		return calleeFunc(info, f.X)
	case *ast.IndexExpr: // explicit instantiation f[T](...)
		return calleeFunc(info, f.X)
	case *ast.IndexListExpr:
		return calleeFunc(info, f.X)
	}
	return nil
}

// paramSafe reports whether parameter idx of fn never escapes its body.
func (a *analyzer) paramSafe(fn *types.Func, idx, depth int) bool {
	key := paramKey{fn, idx}
	switch a.memo[key] {
	case memoSafe:
		if a.trustMemo[key] {
			a.trusted++
		}
		return true
	case memoUnsafe, memoInProgress:
		return false
	}
	decl := a.decls[fn]
	if decl == nil || decl.decl.Body == nil {
		a.memo[key] = memoUnsafe
		return false
	}
	a.memo[key] = memoInProgress
	trustedBefore := a.trusted
	var param *ast.Ident
	n := 0
	if decl.decl.Type.Params != nil {
		for _, f := range decl.decl.Type.Params.List {
			if len(f.Names) == 0 {
				n++
				continue
			}
			for _, nm := range f.Names {
				if n == idx {
					param = nm
				}
				n++
			}
		}
	}
	if param == nil || param.Name == "_" {
		// An unnamed or blank parameter is never read.
		a.memo[key] = memoSafe
		return true
	}
	obj := decl.pkg.TypesInfo.Defs[param]
	safe := obj != nil && a.checkUses(decl.pkg, decl.decl.Body, obj, depth) == ""
	if safe {
		a.trustMemo[key] = a.trusted != trustedBefore
		a.memo[key] = memoSafe
	} else {
		a.memo[key] = memoUnsafe
	}
	return safe
}

// planEligible decides lifetime eligibility from the reclamation plans of
// the make call, returning a rejection reason (empty when eligible), the
// first plan, and the assumptions relied upon.
//
// The plans are bound to the call by exact position (the call's opening
// parenthesis, where the analyser anchors a make), never by containment, so a
// nested make cannot lend its plan to the enclosing one. A source allocation
// inside a generic function has one plan per instantiation, all at that
// position; the rewrite is shared by every instantiation, so it is accepted
// only when every plan authorises it.
func (a *analyzer) planEligible(fset *token.FileSet, call *ast.CallExpr) (string, *reclaim.Plan, string) {
	plans := a.plansAt(a.opts.Plans, fset, call.Lparen)
	if len(plans) == 0 {
		return "no reclamation plan covers this allocation", nil, ""
	}
	var assumed []string
	for _, plan := range plans {
		why, as := a.planEligibleOne(plan)
		if why != "" {
			if len(plans) > 1 {
				why = fmt.Sprintf("one of %d plans for this allocation (generic instantiations) declines: %s", len(plans), why)
			}
			return why, plans[0], ""
		}
		if as != "" {
			assumed = append(assumed, as)
		}
	}
	return "", plans[0], strings.Join(dedupe(assumed), "; ")
}

func (a *analyzer) planEligibleOne(plan *reclaim.Plan) (string, string) {
	if plan.Strategy != reclaim.BufferReuse {
		why := "plan strategy is " + string(plan.Strategy)
		if len(plan.Declines) > 0 {
			d := plan.Declines[0]
			why = "plan declines: " + d.Category + "/" + d.Code
			if d.Detail != "" {
				why += " (" + d.Detail + ")"
			}
		}
		return why, ""
	}
	switch plan.Verification.Static {
	case reclaim.StaticSatisfied:
		return "", ""
	case reclaim.StaticConditional:
		var assumed []string
		for _, as := range plan.Assumptions {
			if !a.accepts(as.Code) {
				return "plan is conditional on assumption " + as.Code + ", which is not accepted", ""
			}
			assumed = append(assumed, as.Detail)
		}
		return "", strings.Join(dedupe(assumed), "; ")
	}
	return "plan's static verification is " + plan.Verification.Static, ""
}

func (a *analyzer) accepts(code string) bool {
	for _, c := range a.opts.AcceptAssumptions {
		if c == code {
			return true
		}
	}
	return false
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// plansAt returns every plan whose allocation lies exactly at pos.
func (a *analyzer) plansAt(set *reclaim.Set, fset *token.FileSet, pos token.Pos) []*reclaim.Plan {
	if set == nil || !pos.IsValid() {
		return nil
	}
	idx := a.planIndex[set]
	if idx == nil {
		idx = map[string][]*reclaim.Plan{}
		for i := range set.Plans {
			p := &set.Plans[i]
			idx[p.Allocation.Position] = append(idx[p.Allocation.Position], p)
		}
		if a.planIndex == nil {
			a.planIndex = map[*reclaim.Set]map[string][]*reclaim.Plan{}
		}
		a.planIndex[set] = idx
	}
	return idx[posKey(fset, pos)]
}

// posKey renders a position the way the analysers do: file:line:col.
func posKey(fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

func splitPosition(pos string) (file string, line, col int, ok bool) {
	i := strings.LastIndex(pos, ":")
	if i < 0 {
		return
	}
	j := strings.LastIndex(pos[:i], ":")
	if j < 0 {
		return
	}
	var err1, err2 error
	line, err1 = strconv.Atoi(pos[j+1 : i])
	col, err2 = strconv.Atoi(pos[i+1:])
	return pos[:j], line, col, err1 == nil && err2 == nil
}

// cohortOf returns the ID of the eligible cohort region whose members include
// the allocation at call's opening parenthesis, or "". Membership is by exact
// position. When any region at that position is not an eligible cohort, or
// when several plans share the position (generic instantiations, whose
// regions differ), no shared slab is used: the allocation keeps its own
// retained buffer.
func (a *analyzer) cohortOf(fset *token.FileSet, call *ast.CallExpr) string {
	if a.opts.Regions == nil {
		return ""
	}
	key := posKey(fset, call.Lparen)
	found := ""
	for i := range a.opts.Regions.Regions {
		p := &a.opts.Regions.Regions[i]
		for _, m := range p.Members {
			if m.Position != key || p.Kind != region.KindCohort {
				continue
			}
			if p.Properties.Eligibility != region.Eligible || p.Strategy != "region_reuse" || found != "" {
				return ""
			}
			found = p.ID
		}
	}
	if a.opts.Plans != nil && len(a.plansAt(a.opts.Plans, fset, call.Lparen)) > 1 {
		return ""
	}
	return found
}

// reentryReason is "" when it can be proved that nothing reachable from body
// can re-enter the function that encloses it, and otherwise the reason the
// proof failed. Re-entry matters because a rewritten loop keeps its buffer in
// a variable of the enclosing frame: if the loop's body can run the function
// again, every active frame keeps its own retained buffer and memory grows
// with the recursion depth.
//
// There is no list of known ways back in. A site is accepted only when every
// call from the loop body is one of
//
//   - a builtin or a conversion;
//   - a static call to code in the analysed program whose body is available,
//     whose transitive callees are all of the same kind, and which contains no
//     dynamic call (function value, closure, interface method), no go, defer,
//     select, channel operation or range over a function or channel, and never
//     reaches the enclosing function;
//   - a call to a function of an allowlisted standard-library package (a
//     package that really lives under GOROOT, not one that merely has a
//     dotless path) none of whose parameters or arguments can carry code.
//
// Anything else is retained_across_unproven_call.
func (a *analyzer) reentryReason(pkg *packages.Package, fd *ast.FuncDecl, loop ast.Stmt, body *ast.BlockStmt, idx int, obj types.Object) string {
	if a.opts.assumeNoReentry {
		return ""
	}
	self, _ := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
	if self != nil {
		self = self.Origin()
	}
	p := &proof{a: a, self: self, seen: map[*types.Func]bool{}}
	for _, n := range windowNodes(pkg.TypesInfo, loop, body, idx, obj) {
		if why := p.node(pkg, n); why != "" {
			return "retained_across_unproven_call: " + why
		}
	}
	return ""
}

// windowNodes returns the code that runs while the rewrite retains the buffer
// but the stock program would already have let it die: the whole loop body
// except the statements that lie strictly between the allocation (statement
// idx) and the statement holding the buffer's last use, plus the loop's
// condition and post statement (the back edge). The buffer's last use counts
// uses through anything derived from it (aliases, reslices, ranges). A call in
// an excepted statement runs while the buffer is still needed after the call,
// so the stock program keeps it live there too and the rewrite retains no
// more; such a statement is excepted only if control cannot leave the body
// from inside it (no branch or return), and it starts no goroutine, defer or
// channel operation. The statement of the last use itself stays in the window:
// a callee given the buffer may stop using it and recurse (measured: passing
// the buffer down a recursion keeps one extra buffer per frame).
func windowNodes(info *types.Info, loop ast.Stmt, body *ast.BlockStmt, idx int, obj types.Object) []ast.Node {
	var out []ast.Node
	if f, ok := loop.(*ast.ForStmt); ok {
		if f.Cond != nil {
			out = append(out, f.Cond)
		}
		if f.Post != nil {
			out = append(out, f.Post)
		}
	}
	list := body.List
	if idx < 0 || idx >= len(list) || obj == nil {
		for _, st := range list {
			out = append(out, st)
		}
		return out
	}
	// Everything derived from the buffer.
	derived := map[types.Object]bool{obj: true}
	mentions := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(x ast.Node) bool {
			if id, ok := x.(*ast.Ident); ok && derived[info.Uses[id]] {
				found = true
			}
			return !found
		})
		return found
	}
	for changed := true; changed; {
		changed = false
		for _, st := range list[idx+1:] {
			ast.Inspect(st, func(x ast.Node) bool {
				var lhs []ast.Expr
				var rhs []ast.Node
				switch x := x.(type) {
				case *ast.AssignStmt:
					for _, l := range x.Lhs {
						lhs = append(lhs, l)
					}
					for _, r := range x.Rhs {
						rhs = append(rhs, r)
					}
				case *ast.ValueSpec:
					for _, l := range x.Names {
						lhs = append(lhs, l)
					}
					for _, r := range x.Values {
						rhs = append(rhs, r)
					}
				case *ast.RangeStmt:
					if mentions(x.X) {
						for _, l := range []ast.Expr{x.Key, x.Value} {
							if l != nil {
								lhs = append(lhs, l)
							}
						}
						rhs = append(rhs, x.X)
					}
				}
				hit := false
				for _, r := range rhs {
					hit = hit || mentions(r)
				}
				if !hit {
					return true
				}
				for _, l := range lhs {
					if id, ok := l.(*ast.Ident); ok {
						o := info.Defs[id]
						if o == nil {
							o = info.Uses[id]
						}
						if o != nil && !derived[o] {
							derived[o] = true
							changed = true
						}
					}
				}
				return true
			})
		}
	}
	mentionsDerived := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(x ast.Node) bool {
			if id, ok := x.(*ast.Ident); ok {
				if o := info.Uses[id]; o != nil && derived[o] {
					found = true
				}
			}
			return !found
		})
		return found
	}
	last := idx
	for k := idx + 1; k < len(list); k++ {
		if mentionsDerived(list[k]) {
			last = k
		}
	}
	for k, st := range list {
		if k > idx && k < last && leavesNoExit(st) {
			continue
		}
		out = append(out, st)
	}
	return out
}

// leavesNoExit reports whether st can neither leave the loop body early nor
// hand control to another goroutine.
func leavesNoExit(st ast.Stmt) bool {
	ok := true
	ast.Inspect(st, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BranchStmt, *ast.ReturnStmt, *ast.GoStmt, *ast.DeferStmt, *ast.SelectStmt, *ast.SendStmt:
			ok = false
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				ok = false
			}
		case *ast.FuncLit:
			// Its returns and branches are its own, and a call to it later is
			// a dynamic call, which the window check rejects.
			return false
		}
		return ok
	})
	return ok
}

type proof struct {
	a    *analyzer
	self *types.Func
	seen map[*types.Func]bool
}

// leafStdlib lists standard-library packages whose functions are leaves for
// this purpose: they compute on their arguments and never call back into
// caller-supplied code unless handed a function or interface value (which the
// argument rule excludes). Kept short on purpose.
var leafStdlib = map[string]bool{
	"bytes": true, "strings": true, "strconv": true, "unicode": true,
	"unicode/utf8": true, "math": true, "math/bits": true,
	"encoding/binary": true, "hash/crc32": true, "hash/adler32": true,
	"sync/atomic": true,
}

var (
	gorootOnce sync.Once
	goroot     string
)

// inGoroot reports whether pkg is a standard-library package: its source
// files live under GOROOT/src. A module whose path has no dot is not.
func inGoroot(pkg *packages.Package) bool {
	gorootOnce.Do(func() {
		if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
			goroot = strings.TrimSpace(string(out))
		}
		if goroot == "" {
			goroot = runtime.GOROOT()
		}
	})
	if goroot == "" || len(pkg.GoFiles) == 0 {
		return false
	}
	src := filepath.Join(goroot, "src") + string(filepath.Separator)
	return strings.HasPrefix(pkg.GoFiles[0], src)
}

func (p *proof) node(pkg *packages.Package, root ast.Node) string {
	info := pkg.TypesInfo
	why := ""
	ast.Inspect(root, func(n ast.Node) bool {
		if why != "" {
			return false
		}
		switch n := n.(type) {
		case *ast.GoStmt:
			why = "go statement"
		case *ast.DeferStmt:
			why = "defer statement"
		case *ast.SelectStmt:
			why = "select statement"
		case *ast.SendStmt:
			why = "channel send"
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				why = "channel receive"
			}
		case *ast.RangeStmt:
			switch info.TypeOf(n.X).Underlying().(type) {
			case *types.Chan:
				why = "range over a channel"
			case *types.Signature:
				why = "range over a function"
			}
		case *ast.CallExpr:
			why = p.call(pkg, n)
		}
		return why == ""
	})
	return why
}

func (p *proof) call(pkg *packages.Package, call *ast.CallExpr) string {
	info := pkg.TypesInfo
	if tv, ok := info.Types[call.Fun]; ok && (tv.IsType() || tv.IsBuiltin()) {
		return ""
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if _, ok := info.Uses[id].(*types.Builtin); ok {
			return ""
		}
	}
	fn := calleeFunc(info, call.Fun)
	if fn == nil {
		return "a dynamic call (function value, closure or interface method)"
	}
	fn = fn.Origin()
	if fn == p.self {
		return "a call back to the enclosing function"
	}
	if fn.Pkg() == nil {
		return "a call to " + fn.Name() + " with no package"
	}
	if d := p.a.decls[fn]; d != nil && !inGoroot(d.pkg) {
		if p.seen[fn] {
			return ""
		}
		p.seen[fn] = true
		if r := p.node(d.pkg, d.decl.Body); r != "" {
			return r + " (via " + fn.Name() + ")"
		}
		return ""
	}
	// fmt's only callbacks are the String, Error, Format and GoString methods
	// of its operands, so printing values of plain data types runs no user code.
	if fmtPrint[fn.Name()] && fn.Pkg().Path() == "fmt" && p.stdlibIsReal(fn) {
		for _, arg := range call.Args {
			if !plainData(info.TypeOf(arg), 0) {
				return "a call to " + fn.FullName() + " with an operand whose type has methods or holds an interface"
			}
		}
		return ""
	}
	// Outside the analysed program: only allowlisted standard-library code.
	if !leafStdlib[fn.Pkg().Path()] || !p.stdlibIsReal(fn) {
		return "a call to " + fn.FullName() + ", which is not proved not to call back"
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig != nil {
		for i := 0; i < sig.Params().Len(); i++ {
			if carriesCode(sig.Params().At(i).Type()) {
				return "a call to " + fn.FullName() + " with a parameter that can carry code"
			}
		}
	}
	for _, arg := range call.Args {
		if carriesCode(info.TypeOf(arg)) {
			return "a call to " + fn.FullName() + " with an argument that can carry code"
		}
	}
	return ""
}

var fmtPrint = map[string]bool{"Print": true, "Printf": true, "Println": true, "Sprint": true, "Sprintf": true, "Sprintln": true}

// plainData reports whether t is built only from basic types and composites of
// them, with no named type that has methods and no interface, function,
// channel or type parameter anywhere in it.
func plainData(t types.Type, depth int) bool {
	if t == nil || depth > 6 {
		return false
	}
	if n, ok := t.(*types.Named); ok && n.NumMethods() > 0 {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return true
	case *types.Pointer:
		return plainData(u.Elem(), depth+1)
	case *types.Slice:
		return plainData(u.Elem(), depth+1)
	case *types.Array:
		return plainData(u.Elem(), depth+1)
	case *types.Map:
		return plainData(u.Key(), depth+1) && plainData(u.Elem(), depth+1)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if !plainData(u.Field(i).Type(), depth+1) {
				return false
			}
		}
		return true
	}
	return false
}

// stdlibIsReal checks that the allowlisted package path is the standard
// library's, not a module that reuses the path.
func (p *proof) stdlibIsReal(fn *types.Func) bool {
	for _, pk := range p.a.pkgs {
		if q := findPkg(pk, fn.Pkg().Path(), map[*packages.Package]bool{}); q != nil {
			return inGoroot(q)
		}
	}
	return false
}

func findPkg(p *packages.Package, path string, seen map[*packages.Package]bool) *packages.Package {
	if p == nil || seen[p] {
		return nil
	}
	seen[p] = true
	if p.PkgPath == path {
		return p
	}
	for _, imp := range p.Imports {
		if q := findPkg(imp, path, seen); q != nil {
			return q
		}
	}
	return nil
}

// carriesCode reports whether a value of type t can hold something callable:
// a function, an interface, a type parameter, or a composite containing one.
func carriesCode(t types.Type) bool {
	return carriesCodeDepth(t, 0)
}

func carriesCodeDepth(t types.Type, depth int) bool {
	if t == nil {
		return false
	}
	if depth > 6 {
		return true
	}
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Signature, *types.Interface:
		return true
	case *types.Pointer:
		return carriesCodeDepth(u.Elem(), depth+1)
	case *types.Slice:
		return carriesCodeDepth(u.Elem(), depth+1)
	case *types.Array:
		return carriesCodeDepth(u.Elem(), depth+1)
	case *types.Chan:
		return carriesCodeDepth(u.Elem(), depth+1)
	case *types.Map:
		return carriesCodeDepth(u.Key(), depth+1) || carriesCodeDepth(u.Elem(), depth+1)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if carriesCodeDepth(u.Field(i).Type(), depth+1) {
				return true
			}
		}
	}
	return false
}

// edits are the rewrites of one file, from every pass. They must be disjoint:
// two passes editing the same text produce a program that neither intended.
func overlapping(edits []edit) bool {
	sorted := append([]edit{}, edits...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].start < sorted[j].start })
	end := -1
	for _, e := range sorted {
		if e.start < end {
			return true
		}
		if e.end > end {
			end = e.end
		}
	}
	return false
}

// shadowedPredeclared returns the predeclared identifiers that the package
// redeclares anywhere (package level, locals, parameters, imports). The
// rewrites spell cap, int, make, nil and others by name; where one of them
// means something else the rewrite would silently change behaviour.
func (a *analyzer) shadowedPredeclared(pkg *packages.Package) map[string]bool {
	if m, ok := a.shadow[pkg]; ok {
		return m
	}
	m := map[string]bool{}
	for id, obj := range pkg.TypesInfo.Defs {
		if obj == nil || types.Universe.Lookup(id.Name) == nil {
			continue
		}
		switch o := obj.(type) {
		case *types.Var:
			if o.IsField() {
				continue
			}
		case *types.Func:
			if sig, ok := o.Type().(*types.Signature); ok && sig.Recv() != nil {
				continue
			}
		case *types.Label:
			continue
		}
		m[id.Name] = true
	}
	// A file-scope import or dot-import can shadow as well.
	for _, obj := range pkg.TypesInfo.Implicits {
		if pn, ok := obj.(*types.PkgName); ok && types.Universe.Lookup(pn.Name()) != nil {
			m[pn.Name()] = true
		}
	}
	a.shadow[pkg] = m
	return m
}

// shadowedInEdits returns a predeclared identifier that the generated text
// uses and the package redeclares, or "".
func (a *analyzer) shadowedInEdits(pkg *packages.Package, edits []edit) string {
	shadow := a.shadowedPredeclared(pkg)
	if len(shadow) == 0 {
		return ""
	}
	var sc scanner.Scanner
	for _, e := range edits {
		fs := token.NewFileSet()
		f := fs.AddFile("", -1, len(e.text))
		sc.Init(f, []byte(e.text), nil, 0)
		for {
			_, tok, lit := sc.Scan()
			if tok == token.EOF {
				break
			}
			if tok == token.IDENT && shadow[lit] {
				return lit
			}
		}
	}
	return ""
}

// fileIndex is the position of path among the package's compiled files.
func fileIndex(pkg *packages.Package, path string) int {
	for i, f := range pkg.CompiledGoFiles {
		if f == path {
			return i
		}
	}
	return len(pkg.CompiledGoFiles)
}
