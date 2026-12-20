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
	"go/token"
	"go/types"
	"os"
	"sort"
	"strconv"
	"strings"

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
	a := &analyzer{pkgs: pkgs, opts: opts, decls: map[*types.Func]*funcDecl{}, memo: map[paramKey]int{}, trustMemo: map[paramKey]bool{}}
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
	constName := fresh("alloyReuseMaxRetain")

	for _, d := range file.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		fnName := fd.Name.Name
		gotoFn := hasGoto(fd.Body)

		if a.opts.Slots != nil && !gotoFn {
			sites = append(sites, a.slotSites(pkg, fd, fresh, constName, text, &edits, &needConst)...)
		}

		handleLoop := func(loop ast.Stmt, body *ast.BlockStmt, insertAt int) {
			if a.opts.Typed != nil {
				sites = append(sites, a.typedSites(pkg, fd, loop, body, insertAt, gotoFn, fresh, text, &edits)...)
			}
			if a.opts.Growth {
				for _, st := range a.growthSites(pkg, fd, body, insertAt, gotoFn, fresh, constName, text, &edits, &needConst) {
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
				if gotoFn {
					site.Reason = "function contains goto"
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
					sl, off, mName := slab[p.region], offs[p.region], fresh("alloyRegionM")
					fmt.Fprintf(&b, "if %s >= 0 && %s <= %s {\n", nName, nName, constName)
					fmt.Fprintf(&b, "%s := int(%s)\n", mName, nName)
					fmt.Fprintf(&b, "if %s+%s > %s {\n%s = make([]byte, %s)\n} else {\n", off, mName, constName, id.Name, nName)
					fmt.Fprintf(&b, "if cap(%s) < %s+%s {\ngrown := 2 * cap(%s)\nif grown < %s {\ngrown = %s\n}\nif grown > %s {\ngrown = %s\n}\n%s = make([]byte, grown)\n%s = 0\n}\n",
						sl, off, mName, sl, mName, mName, constName, constName, sl, off)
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
			handleLoop(n.(ast.Stmt), body, fset.Position(anchor.Pos()).Offset)
			return true
		})
	}

	if len(edits) == 0 {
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
			switch anc.(type) {
			case *ast.FuncLit:
				reason = "captured by a function literal"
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
		if u, ok := grand.(*ast.UnaryExpr); ok && u.Op == token.AND {
			return "address of an element is taken"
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
			return fn
		}
		fn, _ := info.Uses[f.Sel].(*types.Func)
		return fn
	case *ast.ParenExpr:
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

// planEligible decides lifetime eligibility from the reclamation plan whose
// allocation lies inside the make call, returning a rejection reason (empty
// when eligible), the plan, and the assumptions relied upon.
func (a *analyzer) planEligible(fset *token.FileSet, call *ast.CallExpr) (string, *reclaim.Plan, string) {
	plan := a.planFor(fset, call)
	if plan == nil {
		return "no reclamation plan covers this allocation", nil, ""
	}
	if plan.Strategy != reclaim.BufferReuse {
		why := "plan strategy is " + string(plan.Strategy)
		if len(plan.Declines) > 0 {
			d := plan.Declines[0]
			why = "plan declines: " + d.Category + "/" + d.Code
			if d.Detail != "" {
				why += " (" + d.Detail + ")"
			}
		}
		return why, plan, ""
	}
	switch plan.Verification.Static {
	case reclaim.StaticSatisfied:
		return "", plan, ""
	case reclaim.StaticConditional:
		var assumed []string
		for _, as := range plan.Assumptions {
			if !a.accepts(as.Code) {
				return "plan is conditional on assumption " + as.Code + ", which is not accepted", plan, ""
			}
			assumed = append(assumed, as.Detail)
		}
		return "", plan, strings.Join(dedupe(assumed), "; ")
	}
	return "plan's static verification is " + plan.Verification.Static, plan, ""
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

// planFor finds the plan whose allocation position lies within the call.
func (a *analyzer) planFor(fset *token.FileSet, call *ast.CallExpr) *reclaim.Plan {
	return planWithin(a.opts.Plans, fset, call.Pos(), call.End())
}

// planWithin finds the plan whose allocation position lies in [from, to].
func planWithin(set *reclaim.Set, fset *token.FileSet, from, to token.Pos) *reclaim.Plan {
	if set == nil {
		return nil
	}
	start, end := fset.Position(from), fset.Position(to)
	for i := range set.Plans {
		p := &set.Plans[i]
		file, line, col, ok := splitPosition(p.Allocation.Position)
		if !ok || file != start.Filename {
			continue
		}
		if (line > start.Line || line == start.Line && col >= start.Column) && (line < end.Line || line == end.Line && col <= end.Column) {
			return p
		}
	}
	return nil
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
// the allocation inside call, or "".
func (a *analyzer) cohortOf(fset *token.FileSet, call *ast.CallExpr) string {
	if a.opts.Regions == nil {
		return ""
	}
	start, end := fset.Position(call.Pos()), fset.Position(call.End())
	for i := range a.opts.Regions.Regions {
		p := &a.opts.Regions.Regions[i]
		if p.Kind != region.KindCohort || p.Properties.Eligibility != region.Eligible || p.Strategy != "region_reuse" {
			continue
		}
		for _, m := range p.Members {
			file, line, col, ok := splitPosition(m.Position)
			if !ok || file != start.Filename {
				continue
			}
			if (line > start.Line || line == start.Line && col >= start.Column) && (line < end.Line || line == end.Line && col <= end.Column) {
				return p.ID
			}
		}
	}
	return ""
}
