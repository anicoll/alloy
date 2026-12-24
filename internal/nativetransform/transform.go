// Package nativetransform provides source-to-source transformation for
// native execution shadow instrumentation.
//
// The transformer rewrites Go source code to route allocation, access,
// and release operations through the nativeshadow runtime. This provides
// an independent source of evidence for lifetime verification, separate
// from the model-based shadow simulator.
//
// Instrumentation rules:
//
//   - A package-level tracker variable is declared and initialized with
//     nativeshadow.NewTracker().
//   - After each assignment whose right-hand side is an allocation
//     (make/new/composite literal), an Allocate(site, pos, value) call
//     is inserted to register the dynamic instance.
//   - Before each statement that reads through a tracked variable, a
//     LoadValue(value, pos) call is inserted. Statements that write
//     through a tracked variable (element/field/pointee assignment)
//     get a StoreValue(value, pos) call.
//   - Before each statement that leaves a scope (return, break, continue,
//     goto, panic) and at the end of each scope, a release is inserted for
//     the tracked variables declared in that scope (see exits.go).
//
// The instrumentation never introduces synchronization; the stock GC
// remains responsible for physical reclamation.
package nativetransform

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"golang.org/x/tools/go/ast/astutil"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/internal/allocid"
)

// TransformOptions controls the transformation behavior.
type TransformOptions struct {
	// TrackerPkg is the import path of the nativeshadow runtime.
	TrackerPkg string
	// TrackerVar is the name of the tracker variable to use.
	TrackerVar string
	// Filename labels source positions (e.g. "worker.go"); empty leaves them bare.
	Filename string
	// Plan is the analyser's proposed release plan. When set, planned
	// allocations are released at the proposed points instead of at scope
	// exit, so the native trace validates the plan itself. Access
	// instrumentation never consults it.
	Plan []PlannedRelease
	// PlanMutate moves only the proposed releases: "before" places each
	// release immediately before the statement containing the proposed
	// point instead of after it (a seeded incorrect plan). One of
	// nativeshadow.PlanFaults makes the tracker release the wrong object, and
	// "after-call-N" is explained in aftercall.go. Other values do nothing here.
	PlanMutate string
	// Appends is the generation plan: what the analysis claims about each
	// `x = append(x, ...)` statement. Without it appends are still
	// observed (in place, grown, replaced) but no claim is checked.
	Appends []PlannedAppend
	// Slots is the slot plan (issue #76): what the analysis claims about
	// each `container[i] = v` statement. SlotReads names the statements that
	// read a slot into a variable, and SlotGetters the functions whose
	// result is slot content, so the variables they fill are observed as
	// surviving readers. Without them stores are still observed.
	Slots       []PlannedSlot
	SlotReads   []PlannedSlotRead
	SlotGetters []string
	// Leaving lists the expressions whose reference goes where the tracker
	// does not follow it, and the bare returns that hand one over in a named
	// result, per file name. The caller reports each as a gap (see places.go).
	Leaving map[string]map[Span]bool
}

// PlannedSlot is the analysis's claim about one store into a container slot.
type PlannedSlot struct {
	File string
	Line int
	// Col is the column of the store's index bracket; 0 binds nothing.
	Col  int
	Root string
	// RetirePrevious claims the replaced value is dead: the instrumentation
	// retires it, so a surviving reader is caught at its next access.
	RetirePrevious bool
}

// PlannedSlotRead is a statement that loads a slot into a variable.
type PlannedSlotRead struct {
	File string
	Line int
	Root string
}

// PlannedAppend is the analysis's claim about one append statement.
type PlannedAppend struct {
	File string
	Line int
	// Col is the column of the append call's opening parenthesis; 0 binds
	// nothing.
	Col int
	// Class is the expected storage behaviour (append_in_place,
	// append_replaces_storage); empty for append_may_replace_storage.
	Class string
	// RetirePrevious claims the replaced generation is dead: the
	// instrumentation retires it when the append moved to new storage.
	RetirePrevious bool
	// Unconditional retires the generation behind the old header whatever
	// the append did: a seeded incorrect plan.
	Unconditional bool
}

// PlannedRelease is one analyser-proposed release: the allocation site and
// the point after which the allocation may be released. AllocLine is in the
// file named File (base name), ReleaseLine in ReleaseFile; Function is the analyser's function name for
// both, so a plan whose release lies in another function is ambiguous.
type PlannedRelease struct {
	File string
	// ReleaseFile is the base name of the file holding ReleaseLine; empty
	// means File.
	ReleaseFile string
	AllocLine   int
	// AllocCol is the allocation's column (0 = unknown). When several
	// allocation statements share a line it keeps a plan from binding to
	// the wrong one; a statement that lies wholly on the line and does not
	// cover the column is skipped.
	AllocCol    int
	ReleaseLine int
	AllocFunc   string
	ReleaseFunc string
	Site        string // analyser site id, for diagnostics
	Rule        string // candidate rule: strategy and the conditions the analyser proved
	// AtBlockEnd places the release at the closing brace of the block that
	// ends on ReleaseLine, rather than after the statement spanning it.
	AtBlockEnd bool
	// Region names the region plan the allocation belongs to. The
	// instrumented program declares the membership to the tracker, which
	// then emits region events (create, allocate, release, reset) derived
	// from the plan's own allocations and releases.
	Region string
}

// DefaultOptions returns default transformation options.
func DefaultOptions() TransformOptions {
	return TransformOptions{
		TrackerPkg: "github.com/anicoll/alloy/pkg/nativeshadow",
		TrackerVar: "__alloy_shadow",
	}
}

// TransformResult contains the result of a transformation.
type TransformResult struct {
	// Code is the transformed source code.
	Code []byte
	// Imports lists the imports that were added.
	Imports []string
	// Errors lists any transformation errors.
	Errors []error
	// Unsupported lists constructs the instrumentation does not observe,
	// so reports can name verification gaps instead of implying coverage.
	Unsupported []string
	// Unobserved counts the entries of Unsupported for code the walker
	// skips altogether (see unobserved.go) or whose lifetimes it cannot check
	// (see adopt).
	Unobserved int
	// Stats is the approximate, syntactic instrumentation coverage.
	Stats Stats
	// Plan reports how the analyser's release plan mapped onto statements.
	Plan PlanReport
}

// PlanReport summarises release-plan mapping. Ambiguous mappings are
// excluded from validated coverage and fall back to scope-exit releases.
type PlanReport struct {
	Mapped    int      `json:"mapped"`
	Ambiguous int      `json:"ambiguous"`
	Gaps      []string `json:"gaps,omitempty"`
}

// Stats counts static sites and how many the instrumentation covered.
// The counts are syntactic (no type information), so they are approximate.
type Stats struct {
	AllocSites         int `json:"alloc_sites"`
	AllocInstrumented  int `json:"alloc_instrumented"`
	AccessSites        int `json:"access_sites"`
	AccessInstrumented int `json:"access_instrumented"`
}

// Transform parses and transforms Go source code into instrumented code. The
// file must be a whole package; see TransformPackage.
func Transform(src []byte, opts TransformOptions) *TransformResult {
	return TransformPackage([]SourceFile{{Name: opts.Filename, Src: src}}, opts)[0]
}

// result renders the transformed file and collects its report.
func (t *transformer) result(src []byte) *TransformResult {
	code, err := t.render()
	if err != nil {
		return &TransformResult{
			Errors: []error{fmt.Errorf("render: %w", err)},
		}
	}

	unobserved := unobservedGaps(src, t.opts.Filename, t.unscoped)
	return &TransformResult{
		Code:        code,
		Imports:     t.importList(),
		Unsupported: append(t.unsupported, unobserved...),
		Unobserved:  len(unobserved) + t.unchecked,
		Stats:       t.stats,
		Plan:        t.planReport,
	}
}

// render prints the instrumented file without its free comments: inserted
// statements have no positions, so free comments drift into them and can
// misplace a compiler directive (CF-001). With no comment list the printer
// still prints each declaration's doc comment, so directives are kept there.
// A //go: directive standing alone is moved to the next declaration, and the
// file-level ones are written by hand. An embed that cannot be carried over
// is an error: dropping it would silently leave the variable empty.
func (t *transformer) render() ([]byte, error) {
	docs := map[*ast.CommentGroup]bool{t.file.Doc: true}
	ast.Inspect(t.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			docs[n.Doc] = true
		case *ast.GenDecl:
			docs[n.Doc] = true
		case *ast.ValueSpec:
			docs[n.Doc] = true
		case *ast.TypeSpec:
			docs[n.Doc] = true
		case *ast.Field:
			docs[n.Doc] = true
		}
		return true
	})
	var head, tail bytes.Buffer
	// Last first: each group is put in front of what the declaration has.
	for _, g := range slices.Backward(t.file.Comments) {
		if docs[g] {
			continue
		}
		var moved []*ast.Comment
		embed := false
		for _, c := range g.List {
			switch {
			case !strings.HasPrefix(c.Text, "//go:"), strings.HasPrefix(c.Text, "//go:linkname "):
			case strings.HasPrefix(c.Text, "//go:build "), strings.HasPrefix(c.Text, "//go:debug "):
				// Only meaningful above the package clause.
				if c.Pos() < t.file.Package {
					fmt.Fprintf(&head, "%s\n\n", c.Text)
				}
			default:
				moved = append(moved, c)
				embed = embed || strings.HasPrefix(c.Text, "//go:embed ")
			}
		}
		if len(moved) == 0 {
			continue
		}
		doc := t.declAfter(g)
		if doc == nil {
			if embed {
				return nil, fmt.Errorf("%s: cannot keep a //go:embed directive in instrumented output", t.fset.Position(g.Pos()))
			}
			continue
		}
		if *doc != nil {
			moved = append(moved, (*doc).List...)
		}
		*doc = &ast.CommentGroup{List: moved}
	}
	for _, g := range t.file.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:linkname ") && !docs[g] {
				fmt.Fprintf(&tail, "\n%s\n", c.Text)
			}
		}
	}
	t.file.Comments = nil
	buf := bytes.NewBuffer(head.Bytes())
	if err := format.Node(buf, t.fset, t.file); err != nil {
		return nil, err
	}
	buf.Write(tail.Bytes())
	return buf.Bytes(), nil
}

// declAfter returns the doc comment slot of the package-level declaration, or
// grouped var spec, that follows g; nil when g is inside a function or ends
// the file.
func (t *transformer) declAfter(g *ast.CommentGroup) **ast.CommentGroup {
	source := t.fset.File(t.file.Package)
	for _, d := range t.file.Decls {
		// Declarations the instrumentation added are not in the source.
		if !d.Pos().IsValid() || t.fset.File(d.Pos()) != source || d.End() <= g.Pos() {
			continue
		}
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Pos() >= g.End() {
				return &d.Doc
			}
			return nil
		case *ast.GenDecl:
			if d.Pos() >= g.End() {
				return &d.Doc
			}
			for _, spec := range d.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok && vs.Pos() >= g.End() {
					return &vs.Doc
				}
			}
			return nil
		}
	}
	return nil
}

// transformer holds the state for a single file transformation.
type transformer struct {
	fset *token.FileSet
	file *ast.File
	// files lists the transformers of every file of the package, this one
	// included.
	files []*transformer
	opts  TransformOptions
	errs  []error
	// tracked records, per function-literal scope stack, which variable
	// names currently hold storage that was allocated in this function.
	tracked map[string]bool
	// alias records tracked names that borrow storage owned elsewhere
	// (parameters, subslices, plain copies). They are observed for
	// accesses but never released at scope exit.
	alias     map[string]bool
	spawnN    int
	chanTempN int
	// appendHandled records the append calls the instrumentation observes,
	// so every other append can be reported as a gap.
	appendHandled map[*ast.CallExpr]bool
	appendSeq     int
	slotSeq       int
	allAppends    []*ast.CallExpr
	// pendingGoTemps holds argument copies for a lowered named go call; the
	// spawn's pre statements emit them before the go statement.
	pendingGoTemps []ast.Stmt
	stats          Stats
	// allocFuncs names functions of the package that return storage they
	// allocate, so their callers own (and Allocate) the result.
	allocFuncs map[string]bool
	planFunc   string
	// chanVars names variables known to be channels (made with make(chan),
	// declared or passed with a channel type).
	chanVars map[string]bool
	// funcBody is the function body block (released by emitScopeRelease);
	// blocks tracks, per open block, the tracked variables it declares, so
	// each is released where it goes out of scope (see exits.go).
	funcBody *ast.BlockStmt
	blocks   []*blockScope
	// funcType is the type of the current function declaration, and
	// isMethod whether it has a receiver.
	funcType *ast.FuncType
	isMethod bool
	names    nameScopes
	// sources records, per variable, the variables its storage may have been
	// copied from; owns the variables an allocation was assigned to; and
	// deferUsed the names a defer statement of the function mentions.
	sources   map[string]map[string]bool
	owns      map[string]bool
	deferUsed map[*ast.BlockStmt]map[string]bool
	// at is the statement being instrumented.
	at token.Pos
	// grown lists, per variable, where an append may give it new storage.
	grown map[string][]ast.Expr
	// enterLit, enterLoop and enterSwitch say what the next block opened is
	// the body of.
	enterLit               *ast.FuncLit
	enterLoop, enterSwitch bool
	// planByAlloc maps allocation line -> planned releases for this file.
	planByAlloc map[int][]PlannedRelease
	// planVars maps a variable to its pending planned releases in the
	// current function; planDone records emitted ones.
	planVars   map[string][]PlannedRelease
	planDone   map[PlannedRelease]bool
	planOwned  map[string]bool
	planReport PlanReport
	planMoved  int // releases that the seeded plan "before" moved
	// planGapSeen dedupes planGap reports for one plan.
	planGapSeen map[PlannedRelease]bool
	// planUnbindable marks plans that proved ambiguous: once an
	// unknown-column plan bound to a second allocation, no later
	// allocation on the line may bind it either.
	planUnbindable map[PlannedRelease]bool
	// calleePlans holds cross-function plans registered under the
	// callee parameter that receives the allocated variable, seeded
	// into planVars when that function is transformed. crossHandled
	// marks plans prescanCrossPlans bound (or gapped) so bindPlan
	// does not gap them a second time; crossBound marks only the
	// bound ones, whose caller scope-exit release is suppressed.
	calleePlans  map[declKey]map[string][]PlannedRelease
	crossHandled map[PlannedRelease]bool
	crossBound   map[PlannedRelease]bool
	// planReturnFuncs names functions that return a value allocated
	// under a bound cross-function plan: call results from them
	// inherit the plan's ownership, so their scope-exit release is
	// suppressed.
	planReturnFuncs map[declKey]bool
	unsupported     []string
	// globalTracked records which variable names are tracked at the package level.
	// This includes global variables that are assigned from allocation expressions.
	globalTracked map[string]bool
	// scopedGlobals are the globalTracked names assigned an allocation at the
	// top level of a function: the scope-exit policy releases their storage at
	// the end of that function.
	scopedGlobals map[string]bool
	// leaving names, per original expression, the runtime function it is
	// routed through (see places.go).
	leaving map[ast.Expr]string
	// growing gives, per append, how many elements it adds.
	growing map[*ast.CallExpr]ast.Expr
	// conditional lists what to record just before the right operand of a &&
	// or || is evaluated.
	conditional map[*ast.BinaryExpr][]ast.Stmt
	// runtime is set once the file calls the runtime package directly.
	runtime bool
	// packageTracked is globalTracked without the names of locals.
	packageTracked map[string]bool
	// scopedPackage is scopedGlobals without the names of locals.
	scopedPackage map[string]bool
	// locals describes the variables of each scoped function, by unique name;
	// scope is the entry of the function being transformed, nil when it is
	// not scoped (clauses.go). unscoped holds the reason for each function
	// that has clauses but is not, by its index in the file. waived names the
	// variables adopt reported and unchecked counts those reports.
	locals    map[*ast.FuncDecl]map[string]*local
	scope     map[string]*local
	unscoped  map[int]string
	waived    map[string]bool
	unchecked int
	// returned names, per variable, those whose storage it may hold through a
	// call or a variable that is not tracked, and borrows the variables that
	// are assigned call results.
	returned map[string]map[string]bool
	borrows  map[string]bool
	// replacing holds the blocks that stand for one statement: see replaced.
	replacing map[ast.Stmt]bool
	// declared counts the variables of each name in the function.
	declared map[string]int
	// drops holds the releases placed at each `v = nil`: see guardDrops.
	drops map[string][]*ast.BlockStmt
	// ends is where the nodes of the scoped functions end in the source:
	// ast.Node.End is computed from names, and unique names are longer.
	ends map[ast.Node]token.Pos
	// stamps are the receive stamps selectRecv puts in clause bodies.
	stamps map[ast.Stmt]bool
}

// collectAppends lists every builtin append call before the tree changes.
func (t *transformer) collectAppends() {
	t.appendHandled = map[*ast.CallExpr]bool{}
	ast.Inspect(t.file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "append" && len(c.Args) >= 1 {
				t.allAppends = append(t.allAppends, c)
			}
		}
		return true
	})
}

// reportUntrackedAppends records a gap for each append whose storage
// generations the instrumentation does not observe, so a clean native run is
// never read as covering them.
func (t *transformer) reportUntrackedAppends() {
	for _, c := range t.allAppends {
		if !t.appendHandled[c] {
			t.noteUnsupported(c, "append: storage generation not tracked (only `x = append(x, ...)` on a variable is observed)")
		}
	}
}

// appendAssign recognises `x = append(x, ...)` on a plain variable.
func appendAssign(s *ast.AssignStmt) (string, *ast.CallExpr, bool) {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return "", nil, false
	}
	lhs, ok := s.Lhs[0].(*ast.Ident)
	if !ok {
		return "", nil, false
	}
	call, ok := s.Rhs[0].(*ast.CallExpr)
	if !ok {
		return "", nil, false
	}
	fn, ok := call.Fun.(*ast.Ident)
	if !ok || fn.Name != "append" || len(call.Args) < 1 {
		return "", nil, false
	}
	first, ok := call.Args[0].(*ast.Ident)
	if !ok || first.Name != lhs.Name {
		return "", nil, false
	}
	return lhs.Name, call, true
}

// plannedAppend finds the generation plan for one append call.
func (t *transformer) plannedAppend(call *ast.CallExpr) *PlannedAppend {
	at := t.fset.Position(call.Lparen)
	for i := range t.opts.Appends {
		if p := &t.opts.Appends[i]; p.File == t.opts.Filename && p.Line == at.Line && p.Col == at.Column {
			return p
		}
	}
	return nil
}

// appendObservation instruments one `x = append(x, ...)`: the old header is
// saved before the statement and compared with the result after it.
func (t *transformer) appendObservation(s *ast.AssignStmt, name string, call *ast.CallExpr) (pre, post []ast.Stmt) {
	t.appendHandled[call] = true
	t.appendSeq++
	old := fmt.Sprintf("__alloy_app%d", t.appendSeq)
	pos := t.stringLiteral(t.positionString(s.Pos()))
	pre = append(pre, &ast.AssignStmt{Lhs: []ast.Expr{t.ident(old)}, Tok: token.DEFINE, Rhs: []ast.Expr{t.ident(name)}})
	class := ""
	plan := t.plannedAppend(call)
	if plan != nil {
		class = plan.Class
	}
	if !t.tracked[name] {
		t.adopt(s, name, false)
	}
	owned := "true"
	if t.alias[name] {
		owned = "false"
	}
	post = append(post, &ast.ExprStmt{X: t.trackerCall("ObserveAppend", []ast.Expr{
		t.ident(old), t.ident(name), t.stringLiteral(class), pos, t.ident(owned),
	})})
	if t.inPackage(name, s.Pos()) {
		post = append(post, &ast.ExprStmt{X: t.trackerCall("OwnPackage", []ast.Expr{t.ident(name), t.stringLiteral(name), pos})})
	}
	if plan != nil && plan.RetirePrevious {
		m := "RetireIfReplaced"
		args := []ast.Expr{t.ident(old), t.ident(name), pos}
		if plan.Unconditional {
			m, args = "RetireGeneration", []ast.Expr{t.ident(old), pos}
		}
		post = append(post, &ast.ExprStmt{X: t.trackerCall(m, args)})
	}
	if len(t.borrows) > 0 {
		grown := t.stringLiteral("append@" + t.positionString(s.Pos()))
		post = append(post, &ast.ExprStmt{X: t.trackerCall("Moved", []ast.Expr{t.ident(name), t.variableKey(name), grown})})
	}
	t.tracked[name] = true
	return pre, post
}

// collectGlobalTracked scans all functions to identify global variables that are
// assigned from allocation expressions.
func (t *transformer) collectGlobalTracked() {
	for _, decl := range t.file.Decls {
		if decl, ok := decl.(*ast.FuncDecl); ok {
			if decl.Body != nil {
				t.scanBlockForGlobalTracked(decl.Body)
			}
		}
	}
}

// scanBlockForGlobalTracked scans a block statement for global variable assignments.
func (t *transformer) scanBlockForGlobalTracked(block *ast.BlockStmt) {
	for _, stmt := range block.List {
		if assignStmt, ok := stmt.(*ast.AssignStmt); ok {
			// Check if this is an assignment from an allocation.
			if t.stmtContainsAllocation(assignStmt) {
				// Mark the assigned variables as globally tracked.
				for i, lhs := range assignStmt.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok && !assignsArray(assignStmt, i) {
						t.globalTracked[ident.Name] = true
						if !t.isLocal(ident) {
							t.packageTracked[ident.Name] = true
						}
					}
				}
			}
		}
	}
}

// addTrackerDecl adds a package-level tracker variable declaration. Exactly
// one file of a package may hold it.
func (t *transformer) addTrackerDecl() {
	// var __alloy_shadow = nativeshadow.NewTracker()
	trackerVar := &ast.Ident{
		Name: t.opts.TrackerVar,
	}

	trackerPkg := &ast.Ident{
		Name: "nativeshadow",
	}

	newTracker := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X: trackerPkg,
			Sel: &ast.Ident{
				Name: "NewTracker",
			},
		},
	}

	decl := &ast.GenDecl{
		Tok: token.VAR,
		Specs: []ast.Spec{
			&ast.ValueSpec{
				Names:  []*ast.Ident{trackerVar},
				Values: []ast.Expr{t.seeded(newTracker)},
			},
		},
	}

	// Insert the declaration after the import.
	t.file.Decls = append(t.file.Decls, decl)
}

// transformFuncDecl transforms a function declaration.
func (t *transformer) transformFuncDecl(fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}
	t.tracked = map[string]bool{}
	t.alias = map[string]bool{}
	t.planVars = map[string][]PlannedRelease{}
	t.planOwned = map[string]bool{}
	decl := declKey(fn.Name.Name)
	if fn.Recv != nil {
		decl = declKey("method:" + fn.Name.Name)
	}
	for param, ps := range t.calleePlans[decl] {
		t.planVars[param] = append(t.planVars[param], ps...)
		t.planOwned[param] = true
	}
	t.planFunc = fn.Name.Name
	t.scope = t.locals[fn]
	t.waived = map[string]bool{}
	t.drops = map[string][]*ast.BlockStmt{}
	if t.scope != nil {
		defer func(all, scoped map[string]bool) { t.globalTracked, t.scopedGlobals = all, scoped }(t.globalTracked, t.scopedGlobals)
		t.globalTracked, t.scopedGlobals = t.packageTracked, t.scopedPackage
	}
	t.funcBody = fn.Body
	t.blocks = nil
	t.funcType, t.isMethod = fn.Type, fn.Recv != nil
	t.sources = map[string]map[string]bool{}
	t.returned = map[string]map[string]bool{}
	t.borrows = t.borrowers(fn.Body)
	t.declared = t.names.declarations(fn)
	t.owns = map[string]bool{}
	t.deferUsed = deferredUses(fn.Body)
	t.grown = t.grownBy(fn.Body)
	// Track parameters that hold allocated storage (they may receive
	// tracked values from the caller).
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			// Channels are synchronization objects, tracked by happens-before
			// (see isChanMake), not heap payloads with an identity.
			isChan := noStorageType(field.Type)
			for _, name := range field.Names {
				if name.Name != "_" && !isChan {
					t.tracked[name.Name] = true
					t.alias[name.Name] = true
				}
			}
		}
	}
	t.prescanCarriedAliases(fn.Body)
	t.transformBlockStmt(fn.Body)
	t.guardDrops()
	t.finishPlan(fn)
	t.emitScopeRelease(fn.Body)

	// If this is the main function, add violation reporting at the end.
	if fn.Name.Name == "main" && fn.Recv == nil {
		t.addViolationReporting(fn.Body)
	}
}

// ReportSentinel is the last line the instrumented program prints once its
// event and violation report is complete. A run without it never reported:
// a missing report must never be read as "no violations".
const ReportSentinel = "ALLOY NATIVE REPORT COMPLETE"

// addViolationReporting emits a once-only report function and defers it from
// main, so the report is produced on return, panic and (through the
// os.Exit rewrite below) os.Exit.
func (t *transformer) addViolationReporting(block *ast.BlockStmt) {
	t.addImport("fmt")
	t.addImport("sync")
	tv := t.opts.TrackerVar
	src := fmt.Sprintf(`package p
var __alloy_report_once sync.Once
func __alloy_report() {
	__alloy_report_once.Do(func() {
		%[1]s.Finish()
		for _, ev := range %[1]s.Events() { fmt.Printf("ALLOY EVENT: %%d %%d %%s %%d %%s\n", ev.Seq, ev.Goroutine, ev.Kind, ev.ObjectID, ev.Pos) }
		for _, g := range %[1]s.Gaps() { fmt.Printf("ALLOY GAP: %%s\n", g) }
		for _, v := range %[1]s.Violations() { fmt.Printf("ALLOY LIFETIME VIOLATION: %%s - %%s\n", v.Code, v.Message) }
		fmt.Println(%[2]q)
	})
}
`, tv, ReportSentinel)
	f, err := parser.ParseFile(t.fset, "alloy_report.go", src, 0)
	if err != nil {
		panic("nativetransform: report template: " + err.Error())
	}
	t.file.Decls = append(t.file.Decls, f.Decls...)
	block.List = append([]ast.Stmt{&ast.DeferStmt{Call: &ast.CallExpr{Fun: t.ident("__alloy_report")}}}, block.List...)
	declared := false
	for _, f := range t.files {
		declared = f.rewriteOSExit(declared) || declared
	}
}

// rewriteOSExit routes os.Exit through the report: os.Exit skips deferred
// calls, so a program that exits that way would otherwise never report. It
// reports whether the file had such a call. The first file that does declares
// the wrapper; later ones (declared is true) only keep their import in use.
func (t *transformer) rewriteOSExit(declared bool) bool {
	osName := ""
	for _, imp := range t.file.Imports {
		if imp.Path.Value == `"os"` {
			osName = "os"
			if imp.Name != nil {
				osName = imp.Name.Name
			}
		}
	}
	if osName == "" || osName == "_" || osName == "." {
		return false
	}
	used := false
	ast.Inspect(t.file, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Exit" {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == osName {
				c.Fun = t.ident("__alloy_exit")
				used = true
			}
		}
		return true
	})
	if !used {
		return false
	}
	src := "func __alloy_exit(code int) { __alloy_report(); " + osName + ".Exit(code) }"
	if declared {
		src = "var _ = " + osName + ".Exit"
	}
	f, err := parser.ParseFile(t.fset, "alloy_exit.go", "package p\n"+src+"\n", 0)
	if err != nil {
		panic("nativetransform: exit template: " + err.Error())
	}
	t.file.Decls = append(t.file.Decls, f.Decls...)
	return true
}

// transformBlockStmt transforms a block statement, instrumenting each
// statement that accesses or allocates tracked storage.
func (t *transformer) transformBlockStmt(block *ast.BlockStmt) *ast.BlockStmt {
	if block == nil {
		return nil
	}

	var newStmts []ast.Stmt
	t.openBlock(block)
	defer func(at token.Pos) { t.at = at }(t.at)

	for _, stmt := range block.List {
		if t.scope != nil && t.stamps[stmt] {
			newStmts = append(newStmts, stmt)
			continue
		}
		if stmt.Pos().IsValid() {
			t.at = stmt.Pos()
		}
		planBefore, planAfter := t.planReleases(stmt)
		newStmts = append(newStmts, planBefore...)
		switch s := stmt.(type) {
		case *ast.RangeStmt:
			if id, ok := storageOperand(s.X).(*ast.Ident); ok && t.names.rangesStorage(id) {
				newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("ObservePlaced", []ast.Expr{
					t.ident(id.Name), t.stringLiteral(t.positionString(s.Pos())),
				})})
			}
		case *ast.AssignStmt, *ast.ExprStmt, *ast.IncDecStmt, *ast.SendStmt, *ast.GoStmt, *ast.DeferStmt, *ast.ReturnStmt, *ast.DeclStmt:
			// The statements inside other ones come one by one, or are gaps.
			newStmts = append(newStmts, t.placeEvents(s)...)
			newStmts = append(newStmts, t.leaveNamed(s)...)
		}
		pre, post := t.syncAround(stmt)
		newStmts = append(newStmts, pre...)
		before := len(newStmts)
		_ = before
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			// Assigning nil to a tracked variable drops the program's own
			// reference: a logical release point, emitted before the
			// assignment while the old value is still observable.
			for _, v := range t.nilAssigned(s) {
				newStmts = append(newStmts, t.recordDrop(v, s.Pos(), t.nilRelease(v, s))...)
			}
			// For assignments, transform the statement first, then emit tracking
			// after the assignment so it records the actual access.
			var appendPost []ast.Stmt
			if name, call, ok := appendAssign(s); ok {
				var appendPre []ast.Stmt
				appendPre, appendPost = t.appendObservation(s, name, call)
				newStmts = append(newStmts, appendPre...)
			}
			var slotPre, slotPost []ast.Stmt
			if ps := t.plannedSlot(s); ps != nil {
				slotPre, slotPost = t.slotStore(s, ps)
				newStmts = append(newStmts, slotPre...)
			}
			newStmts = append(newStmts, t.replaced(s))
			newStmts = append(newStmts, appendPost...)
			newStmts = append(newStmts, t.moved(s)...)
			newStmts = append(newStmts, slotPost...)
			newStmts = append(newStmts, t.slotRead(s)...)
			t.noteAliases(s)
			t.noteSources(s)
			t.noteReturned(s)

			// For assignments, only inspect the RHS for reads (not the LHS,
			// which is a write target). Emit tracking for reads and writes.
			if reads := t.rhsReadVars(s); len(reads) > 0 {
				for _, v := range reads {
					pos := t.positionString(s.Pos())
					call := t.trackerCall("LoadValue", []ast.Expr{
						t.ident(v),
						t.stringLiteral(pos),
					})
					newStmts = append(newStmts, &ast.ExprStmt{X: call})
				}
			}
			if writes := t.writtenTracked(s); len(writes) > 0 {
				for _, v := range writes {
					pos := t.positionString(s.Pos())
					call := t.trackerCall("StoreValue", []ast.Expr{
						t.ident(v),
						t.stringLiteral(pos),
					})
					newStmts = append(newStmts, &ast.ExprStmt{X: call})
				}
			}

			// If this statement contains an allocation, register the identity
			// and mark the assigned variables as tracked.
			if t.stmtContainsAllocation(s) {
				for _, lhs := range t.assignTarget(s) {
					if ident, ok := lhs.(*ast.Ident); ok {
						value := t.rhsFor(s, ident)
						if value == nil && len(s.Rhs) == 1 {
							value = s.Rhs[0]
						}
						if !t.registers(value, s, ident.Name) {
							continue
						}
						owned := t.tracked[ident.Name] && !t.alias[ident.Name]
						// Mark this variable as tracked.
						t.tracked[ident.Name] = true
						t.owns[ident.Name] = true
						if s.Tok == token.DEFINE {
							t.noteDecl(ident.Name)
						}
						t.bindPlan(s, ident.Name, t.rhsFor(s, ident))
						rhs := t.rhsFor(s, ident)
						if rhs == nil && len(s.Rhs) == 1 {
							rhs = s.Rhs[0]
						}
						if call, ok := rhs.(*ast.CallExpr); ok && t.returnsPlanStorage(call.Fun) {
							t.planOwned[ident.Name] = true
						}

						pos := t.positionString(s.Pos())
						// Site identity comes from the allocation
						// expression for this variable, so a tuple
						// assignment registers each make separately.
						sitePos := s.Pos()
						if rhs := t.rhsFor(s, ident); rhs != nil {
							sitePos = rhs.Pos()
						} else if len(s.Rhs) == 1 {
							sitePos = s.Rhs[0].Pos()
						}
						call := t.trackerCall("Allocate", []ast.Expr{
							t.stringLiteral(t.sitePositionString(sitePos)),
							t.stringLiteral(pos),
							ident,
						})
						for _, rp := range t.planVars[ident.Name] {
							if rp.Region != "" {
								// Keyed by the same site identity
								// Allocate registers below, so the
								// tracker's region lookup matches.
								newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("MapRegion", []ast.Expr{t.stringLiteral(t.sitePositionString(sitePos)), t.stringLiteral(rp.Region)})})
								break
							}
						}
						waive := t.adopt(s, ident.Name, owned)
						newStmts = append(newStmts, &ast.ExprStmt{X: call})
						newStmts = append(newStmts, t.assigned(ident.Name)...)
						newStmts = append(newStmts, t.foreignResult(rhs, ident.Name, s.Pos())...)
						if t.inPackage(ident.Name, s.Pos()) {
							newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("OwnPackage", []ast.Expr{t.ident(ident.Name), t.stringLiteral(ident.Name), t.stringLiteral("")})})
						}
						newStmts = append(newStmts, t.ruleStmts(ident.Name)...)
						newStmts = append(newStmts, waive...)
					}
				}
			}
		case *ast.DeclStmt:
			// var x = make(...) / var x = f() binds an allocation like :=.
			newStmts = append(newStmts, t.transformStmt(s))
			newStmts = append(newStmts, t.declAllocations(s)...)
			for _, init := range initialValues(s) {
				newStmts = append(newStmts, t.moved(init)...)
				t.noteInitial(init)
			}
		case *ast.LabeledStmt:
			newStmts = append(newStmts, t.labeled(s)...)
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			// For compound statements, do not emit tracking for the compound
			// statement itself. Instead, recurse into the body and instrument
			// each statement. This ensures that tracking calls are only emitted
			// for accesses that actually execute.
			if init, ok := headerInit(s).(*ast.AssignStmt); ok {
				t.noteInitial(init)
			}
			if rs, ok := s.(*ast.RangeStmt); ok {
				// Ranging over a tracked slice reads its storage.
				x := rs.X
				for {
					switch e := x.(type) {
					case *ast.SliceExpr:
						x = e.X
						continue
					case *ast.ParenExpr:
						x = e.X
						continue
					}
					break
				}
				if id, ok := x.(*ast.Ident); ok && t.observes(id.Name) {
					newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("ObserveValue", []ast.Expr{
						t.ident(id.Name), t.stringLiteral(t.positionString(rs.Pos())),
					})})
				}
			}
			newStmts = append(newStmts, t.transformStmt(s))
		default:
			if b, ok := s.(*ast.BlockStmt); ok && t.scope != nil {
				newStmts = append(newStmts, t.transformBlockStmt(b))
				break
			}
			// For simple statements (ExprStmt, etc.), emit tracking before the
			// statement, then transform the statement.
			if reads := t.storageAccessVars(s); len(reads) > 0 {
				for _, v := range reads {
					pos := t.positionString(s.Pos())
					call := t.trackerCall("LoadValue", []ast.Expr{
						t.ident(v),
						t.stringLiteral(pos),
					})
					newStmts = append(newStmts, &ast.ExprStmt{X: call})
				}
			}
			if writes := t.writtenTracked(s); len(writes) > 0 {
				for _, v := range writes {
					pos := t.positionString(s.Pos())
					call := t.trackerCall("StoreValue", []ast.Expr{
						t.ident(v),
						t.stringLiteral(pos),
					})
					newStmts = append(newStmts, &ast.ExprStmt{X: call})
				}
			}

			// Transform the statement.
			newStmts = append(newStmts, t.exitReleases(s)...)
			newStmts = append(newStmts, t.transformStmt(s))
		}
		newStmts = append(newStmts, post...)
		newStmts = append(newStmts, planAfter...)
	}

	newStmts = t.planBlockEndReleases(newStmts, block)
	if block != t.funcBody {
		newStmts = t.closeList(block.List, newStmts)
		newStmts = t.releaseBlockLocals(newStmts, block)
	}
	t.blocks = t.blocks[:len(t.blocks)-1]
	block.List = newStmts
	return block
}

// planBlockEndReleases emits planned releases whose proposed point is the
// closing brace of this block: the plan for an iteration-scoped allocation
// whose loop body ends in a compound statement (if, switch, nested loop),
// which has no simple final statement to release after. They are placed at
// the end of the block, before a trailing return or branch.
func (t *transformer) planBlockEndReleases(stmts []ast.Stmt, block *ast.BlockStmt) []ast.Stmt {
	if block.Rbrace == token.NoPos || !block.Lbrace.IsValid() {
		return stmts // a clause has no closing brace
	}
	if n := len(stmts); n > 0 {
		switch stmts[n-1].(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
		default:
			if isTerminating(stmts[n-1], "") {
				return stmts // never reached: finishPlan reports the plan
			}
		}
	}
	end := t.fset.Position(block.Rbrace).Line
	names := make([]string, 0, len(t.planVars))
	for v := range t.planVars {
		names = append(names, v)
	}
	sort.Strings(names)
	var rel []ast.Stmt
	for _, v := range names {
		for _, p := range t.planVars[v] {
			if t.planDone[p] || p.ReleaseLine != end || !p.AtBlockEnd {
				continue
			}
			t.planDone[p] = true
			t.planReport.Mapped++
			rel = append(rel, &ast.ExprStmt{X: t.trackerCall("ReleaseValue", []ast.Expr{
				t.ident(v), t.stringLiteral(t.positionString(block.Rbrace)),
			})})
		}
	}
	if len(rel) == 0 {
		return stmts
	}
	return placeReleases(stmts, rel)
}

// releaseBlockLocals releases, at the end of a nested block, the owned
// allocations it declared (each loop iteration's instance is distinct), and
// removes them from function scope so the function-level release does not
// refer to a variable that is out of scope. A block that ends by leaving
// needs nothing here: exitReleases already released before that statement.
func (t *transformer) releaseBlockLocals(stmts []ast.Stmt, block *ast.BlockStmt) []ast.Stmt {
	leaves := len(stmts) > 0 && isExit(stmts[len(stmts)-1])
	var rel []ast.Stmt
	for _, v := range t.blocks[len(t.blocks)-1].decls {
		if !leaves && t.tracked[v] && !t.alias[v] && !t.planOwned[v] {
			rel = append(rel, t.scopeRelease(v, block, block.Rbrace, t.holdersOutside(v, t.blocks[len(t.blocks)-1])))
		}
		delete(t.tracked, v)
	}
	if len(rel) == 0 {
		return stmts
	}
	return placeReleases(stmts, rel)
}

// rhsReadVars returns the names of tracked variables that are read in the
// right-hand side of an assignment (not the LHS, which is a write target).
func (t *transformer) rhsReadVars(stmt ast.Stmt) []string {
	assignStmt, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assignStmt.Lhs) == 0 {
		return nil
	}

	// Only inspect the RHS for reads.
	var vars []string
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.SelectorExpr:
			ast.Inspect(n.X, visit) // a field is not the variable of that name
			return false
		case *ast.CompositeLit:
			// A key that is a name is a field or a constant index, unless
			// the literal is a map.
			if literalKind(n.Type) != "map" {
				for _, e := range n.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						if _, name := kv.Key.(*ast.Ident); name {
							e = kv.Value
						}
					}
					ast.Inspect(e, visit)
				}
				return false
			}
		case *ast.Ident:
			if t.observes(n.Name) {
				vars = append(vars, n.Name)
			}
		}
		return true
	}
	for _, rhs := range assignStmt.Rhs {
		ast.Inspect(rhs, visit)
	}
	return vars
}

// transformStmt transforms a statement, recursing into nested blocks.
func (t *transformer) transformStmt(stmt ast.Stmt) ast.Stmt {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		return t.transformAssignStmt(s)
	case *ast.ExprStmt:
		return s
	case *ast.ReturnStmt:
		return t.transformReturnStmt(s)
	case *ast.IfStmt:
		return t.transformIfStmt(s)
	case *ast.ForStmt:
		return t.transformForStmt(s)
	case *ast.RangeStmt:
		return t.transformRangeStmt(s)
	case *ast.DeferStmt:
		return t.transformDeferStmt(s)
	case *ast.GoStmt:
		return t.transformGoStmt(s)
	case *ast.SendStmt:
		return s
	case *ast.IncDecStmt:
		return s
	case *ast.DeclStmt:
		return t.transformDeclStmt(s)
	case *ast.SwitchStmt:
		return t.transformSwitchStmt(s)
	case *ast.SelectStmt:
		return t.transformSelectStmt(s)
	case *ast.TypeSwitchStmt:
		t.transformClauses(s.Body)
		return s
	case *ast.BlockStmt:
		return t.transformBlockStmt(s)
	}
	return stmt
}

// transformAssignStmt transforms an assignment statement.
func (t *transformer) transformAssignStmt(stmt *ast.AssignStmt) ast.Stmt {
	return stmt
}

// transformReturnStmt transforms a return statement.
func (t *transformer) transformReturnStmt(stmt *ast.ReturnStmt) ast.Stmt {
	return stmt
}

// transformIfStmt transforms an if statement.
func (t *transformer) transformIfStmt(stmt *ast.IfStmt) ast.Stmt {
	if stmt.Init != nil {
		t.transformStmt(stmt.Init)
	}
	if stmt.Cond != nil {
		t.transformExpr(stmt.Cond)
	}
	if stmt.Body != nil {
		t.transformBlockStmt(stmt.Body)
	}
	if stmt.Else != nil {
		if els, ok := stmt.Else.(*ast.IfStmt); ok {
			t.transformStmt(els)
		} else {
			t.transformStmt(stmt.Else)
		}
	}
	return stmt
}

// transformForStmt transforms a for statement.
func (t *transformer) transformForStmt(stmt *ast.ForStmt) ast.Stmt {
	if stmt.Init != nil {
		t.transformStmt(stmt.Init)
	}
	if stmt.Cond != nil {
		t.transformExpr(stmt.Cond)
	}
	if stmt.Post != nil {
		t.transformStmt(stmt.Post)
	}
	if stmt.Body != nil {
		t.enterLoop = true
		t.transformBlockStmt(stmt.Body)
	}
	return stmt
}

// transformRangeStmt transforms a range statement.
func (t *transformer) transformRangeStmt(stmt *ast.RangeStmt) ast.Stmt {
	if stmt.Body == nil {
		return stmt
	}
	t.enterLoop = true
	t.transformBlockStmt(stmt.Body)
	// Every iteration of a range over a channel is a receive: stamp the
	// channel at the top of each iteration. The operand's type is unknown
	// here and ChanRecv ignores non-channels, so any ranged operand is
	// stamped; a call result is evaluated once into a temporary first.
	var wrap []ast.Stmt
	x := stmt.X
	if _, lit := x.(*ast.BasicLit); !lit && !isPlainOperand(x) {
		t.chanTempN++
		tmp := fmt.Sprintf("__alloy_ch%d", t.chanTempN)
		wrap = append(wrap, &ast.AssignStmt{Lhs: []ast.Expr{t.ident(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{x}})
		stmt.X = t.ident(tmp)
		x = stmt.X
	}
	switch x.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		acq := &ast.ExprStmt{X: t.trackerCall("ChanRecv", []ast.Expr{
			x, t.stringLiteral(t.positionString(stmt.Pos())),
		})}
		stmt.Body.List = append([]ast.Stmt{acq}, stmt.Body.List...)
	}
	if wrap != nil {
		return &ast.BlockStmt{List: append(wrap, stmt)}
	}
	return stmt
}

// transformDeferStmt transforms a defer statement.
func (t *transformer) transformDeferStmt(stmt *ast.DeferStmt) ast.Stmt {
	if stmt.Call.Fun != nil {
		t.transformExpr(stmt.Call.Fun)
	}
	for _, arg := range stmt.Call.Args {
		t.transformExpr(arg)
	}
	return stmt
}

// transformGoStmt transforms a go statement.
func (t *transformer) transformGoStmt(stmt *ast.GoStmt) ast.Stmt {
	if stmt.Call.Fun != nil {
		t.transformExpr(stmt.Call.Fun)
	}
	for _, arg := range stmt.Call.Args {
		t.transformExpr(arg)
	}
	return stmt
}

// transformSendStmt transforms a send statement.
func (t *transformer) transformSendStmt(stmt *ast.SendStmt) ast.Stmt {
	return stmt
}

// transformIncDecStmt transforms an increment/decrement statement.
func (t *transformer) transformIncDecStmt(stmt *ast.IncDecStmt) ast.Stmt {
	return stmt
}

// transformDeclStmt transforms a declaration statement.
func (t *transformer) transformDeclStmt(stmt *ast.DeclStmt) ast.Stmt {
	return stmt
}

// transformSwitchStmt transforms a switch statement.
func (t *transformer) transformSwitchStmt(stmt *ast.SwitchStmt) ast.Stmt {
	if stmt.Init != nil {
		t.transformStmt(stmt.Init)
	}
	if stmt.Tag != nil {
		t.transformExpr(stmt.Tag)
	}
	t.transformClauses(stmt.Body)
	return stmt
}

// transformSelectStmt transforms a select statement.
func (t *transformer) transformSelectStmt(stmt *ast.SelectStmt) ast.Stmt {
	t.transformClauses(stmt.Body)
	return stmt
}

// transformExpr transforms an expression.
func (t *transformer) transformExpr(expr ast.Expr) ast.Expr {
	return expr
}

// isAllocationExpr checks if an expression is an allocation.
func (t *transformer) isAllocationExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		if fun, ok := e.Fun.(*ast.Ident); ok {
			if fun.Name == "make" || fun.Name == "new" {
				return true
			}
		}
	case *ast.CompositeLit:
		return true
	}
	return false
}

// stmtContainsAllocation reports whether a statement contains an allocation.
// An array literal that is the whole value of the statement is not one: it has
// no storage identity. Inside another expression, such as a call argument, it
// counts, because the result may be storage built from it.
func (t *transformer) stmtContainsAllocation(stmt ast.Stmt) bool {
	var values []ast.Expr
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		for _, r := range s.Rhs {
			values = append(values, unparen(r))
		}
	case *ast.ExprStmt:
		values = []ast.Expr{unparen(s.X)}
	}
	var allocFound bool
	ast.Inspect(stmt, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if fun, ok := call.Fun.(*ast.Ident); ok {
				if t.allocFuncs[fun.Name] {
					allocFound = true
					return false
				}
				if (fun.Name == "make" && !isChanMake(call)) || fun.Name == "new" {
					allocFound = true
					return false
				}
			}
		}
		if lit, ok := n.(*ast.CompositeLit); ok {
			if slices.Contains(values, ast.Expr(lit)) && arrayLiteral(lit) {
				return true // what its elements allocate still counts
			}
			allocFound = true
			return false
		}
		return true
	})
	return allocFound
}

// assignTarget returns the left-hand side expressions of an assignment.
func (t *transformer) assignTarget(stmt ast.Stmt) []ast.Expr {
	var targets []ast.Expr
	if assignStmt, ok := stmt.(*ast.AssignStmt); ok {
		for _, lhs := range assignStmt.Lhs {
			// Skip blank identifiers (_).
			if ident, ok := lhs.(*ast.Ident); ok && ident.Name == "_" {
				continue
			}
			targets = append(targets, lhs)
		}
	}
	return targets
}

// readVars returns the names of variables that are read in the statement.
func (t *transformer) readVars(stmt ast.Stmt) []string {
	var reads []string
	ast.Inspect(stmt, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if ident, ok := n.(*ast.Ident); ok {
			// Check both per-function and package-level tracking.
			if t.observes(ident.Name) {
				reads = append(reads, ident.Name)
			}
		}
		return true
	})
	return reads
}

// storageAccessVars returns the names of tracked variables that are used
// in storage access operations (indexing, field access, dereferencing,
// or argument propagation), but not in header comparisons or assignments.
func (t *transformer) storageAccessVars(stmt ast.Stmt) []string {
	var vars []string
	ast.Inspect(stmt, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.IndexExpr:
			// Indexing operation like p[0] or p[x].
			if ident, ok := n.X.(*ast.Ident); ok {
				if t.observes(ident.Name) {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.IndexListExpr:
			// Indexing operation like p[0, 1].
			for _, lx := range n.Indices {
				if ident, ok := lx.(*ast.Ident); ok {
					if t.observes(ident.Name) {
						vars = append(vars, ident.Name)
					}
				}
			}
		case *ast.SelectorExpr:
			// Field access like p.field or pkg.Var.
			if ident, ok := n.X.(*ast.Ident); ok {
				if t.observes(ident.Name) {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.StarExpr:
			// Pointer dereferencing like *p.
			if ident, ok := n.X.(*ast.Ident); ok {
				if t.observes(ident.Name) {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.CallExpr:
			// Check if any tracked variable is passed as an argument.
			for _, arg := range n.Args {
				if ident, ok := arg.(*ast.Ident); ok {
					if t.observes(ident.Name) {
						vars = append(vars, ident.Name)
					}
				}
			}
		}
		return true
	})
	return vars
}

// writtenTracked returns the names of tracked variables that are written
// in the statement (through index, selector, or dereference).
func (t *transformer) writtenTracked(stmt ast.Stmt) []string {
	var writes []string
	if assignStmt, ok := stmt.(*ast.AssignStmt); ok {
		if assignStmt.Tok == token.ASSIGN || assignStmt.Tok == token.DEFINE {
			// For index/selector/dereference assignments, the tracked variable
			// is the base of the access. Bare identifiers on the LHS are
			// rebinding, not storage writes, so they are not included.
			for _, lhs := range assignStmt.Lhs {
				if base := t.storageAccessBase(lhs); base != "" && t.observes(base) {
					writes = append(writes, base)
				}
			}
		}
	}
	return writes
}

// storageAccessBase returns the root identifier of an access expression,
// but only if the expression is an actual storage access (index, selector,
// or dereference). For a bare identifier, it returns "" because a bare
// identifier on the LHS of an assignment is a rebinding, not a storage write.
func (t *transformer) storageAccessBase(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.IndexExpr:
		return t.accessBase(e.X)
	case *ast.IndexListExpr:
		return t.accessBase(e.X)
	case *ast.SelectorExpr:
		return t.accessBase(e.X)
	case *ast.StarExpr:
		return t.accessBase(e.X)
	case *ast.ParenExpr:
		return t.storageAccessBase(e.X)
	}
	return ""
}

// accessBase returns the root identifier of an access expression.
// For example, for "b[0]" it returns "b", and for "s.f" it returns "s".
func (t *transformer) accessBase(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return t.accessBase(e.X)
	case *ast.IndexListExpr:
		return t.accessBase(e.X)
	case *ast.SelectorExpr:
		return t.accessBase(e.X)
	case *ast.StarExpr:
		return t.accessBase(e.X)
	case *ast.ParenExpr:
		return t.accessBase(e.X)
	}
	return ""
}

// emitScopeRelease releases, where a function runs off its end, each owned
// variable of its scope. A function with results, or one that ends by leaving,
// has no such end: exitReleases released before each statement that leaves.
func (t *transformer) emitScopeRelease(block *ast.BlockStmt) {
	if t.funcType.Results != nil || len(block.List) > 0 && isExit(block.List[len(block.List)-1]) {
		return
	}
	var rel []ast.Stmt
	for _, v := range t.sortedTracked() {
		if !t.alias[v] && !t.planOwned[v] && t.functionLevel(v) && t.same(v, block.Rbrace, block.Rbrace) {
			rel = append(rel, t.scopeRelease(v, block, block.Rbrace, nil))
		}
	}
	block.List = placeReleases(block.List, rel)
}

// sortedTracked returns the tracked variable names in sorted order for
// deterministic output.
func (t *transformer) sortedTracked() []string {
	var names []string
	for name := range t.tracked {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// trackerCall creates a call expression to the tracker method.
func (t *transformer) trackerCall(method string, args []ast.Expr) ast.Expr {
	switch method {
	case "Allocate":
		t.stats.AllocInstrumented++
	case "LoadValue", "StoreValue":
		t.stats.AccessInstrumented++
	}
	loose := t.nested()
	if len(args) > 0 {
		id, ok := args[0].(*ast.Ident)
		loose = loose || ok && t.waived[id.Name]
	}
	if loose {
		// Values of any type and origin pass through a nested list: only
		// storage the tracker knows is evidence there.
		switch method {
		case "LoadValue", "StoreValue":
			method = "ObserveValue"
		case "ReleaseValue":
			method = "ReleaseKnown"
		}
	}
	if len(args) > 0 && (method == "LoadValue" || method == "StoreValue" || method == "ObserveValue") {
		if id, ok := args[0].(*ast.Ident); ok && t.inPackage(id.Name, t.at) {
			method += "InPackage"
		}
	}
	tracker := &ast.SelectorExpr{
		X:   t.ident(t.opts.TrackerVar),
		Sel: t.ident(method),
	}
	return &ast.CallExpr{
		Fun:  tracker,
		Args: args,
	}
}

// ident creates an identifier expression.
func (t *transformer) ident(name string) *ast.Ident {
	return ast.NewIdent(name)
}

// stringLiteral creates a string literal expression.
func (t *transformer) stringLiteral(s string) ast.Expr {
	return &ast.BasicLit{
		Kind:  token.STRING,
		Value: strconv.Quote(s),
	}
}

// positionString returns a "file:line" string for the given position.
// It is the event position printed in traces and reports; its
// stability is what report goldens key on.
func (t *transformer) positionString(pos token.Pos) string {
	position := t.fset.Position(pos)
	if !position.IsValid() {
		return "?"
	}
	return fmt.Sprintf("%s:%d", position.Filename, position.Line)
}

// sitePositionString returns the canonical tracker site identity for
// an allocation expression: "file:line:col" (#118 B7). The identity
// keys generations and counts in the tracker, so it must distinguish
// two allocations on one line (e.g. `a, b := make(...), make(...)`)
// and must name the allocation expression itself, not the statement
// that happens to contain it. Event positions keep the file:line
// form above.
func (t *transformer) sitePositionString(pos token.Pos) string {
	position := t.fset.Position(pos)
	if !position.IsValid() {
		return "?"
	}
	return allocid.FromTokenPosition(position, "", "", "", 0).Position()
}

// importList returns the list of imports that were added.
func (t *transformer) importList() []string {
	return nil
}

// addImport adds an import to the file, but only if it's not already imported.
func (t *transformer) addImport(path string) {
	// Check if the import is already present.
	if t.hasImport(path) {
		return
	}

	// The import is added to the file's import declaration.
	importSpec := &ast.ImportSpec{
		Path: &ast.BasicLit{
			Kind:  token.STRING,
			Value: strconv.Quote(path),
		},
	}

	importDecl := &ast.GenDecl{
		Tok: token.IMPORT,
		Specs: []ast.Spec{
			importSpec,
		},
	}

	// Insert the import at the beginning of the file (after package declaration).
	t.file.Decls = append([]ast.Decl{importDecl}, t.file.Decls...)
}

// hasImport checks whether the file already imports the given package.
func (t *transformer) hasImport(path string) bool {
	for _, decl := range t.file.Decls {
		if decl, ok := decl.(*ast.GenDecl); ok && decl.Tok == token.IMPORT {
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.ImportSpec); ok {
					if spec.Path.Value == strconv.Quote(path) {
						return true
					}
				}
			}
		}
	}
	return false
}

// nilAssigned returns tracked variables that the statement assigns nil to.
func (t *transformer) nilAssigned(s *ast.AssignStmt) []string {
	if s.Tok != token.ASSIGN || len(s.Lhs) != len(s.Rhs) {
		return nil
	}
	var out []string
	for i, lhs := range s.Lhs {
		id, ok := lhs.(*ast.Ident)
		rhs, ok2 := s.Rhs[i].(*ast.Ident)
		if ok && ok2 && rhs.Name == "nil" && t.observes(id.Name) {
			out = append(out, id.Name)
		}
	}
	return out
}

// prescanCarriedAliases tracks variables that are assigned (not declared) from
// an allocated variable or a reslice of one. Such a variable is declared
// before the assignment, so a single forward pass would only see it as an
// alias after statements that already read it; in a loop those reads happen
// in the next iteration, which is exactly where a surviving alias matters.
func (t *transformer) prescanCarriedAliases(body *ast.BlockStmt) {
	allocated := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name != "_" && t.isAllocationExpr(as.Rhs[i]) {
				allocated[id.Name] = true
			}
		}
		return true
	})
	carried := map[string]bool{}
	for changed := true; changed; {
		changed = false
		ast.Inspect(body, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != len(as.Rhs) {
				return true
			}
			for i, l := range as.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok || id.Name == "_" || allocated[id.Name] || carried[id.Name] {
					continue
				}
				src := as.Rhs[i]
				if se, ok := src.(*ast.SliceExpr); ok {
					src = se.X
				}
				if sid, ok := src.(*ast.Ident); ok && (allocated[sid.Name] || carried[sid.Name]) {
					carried[id.Name] = true
					changed = true
				}
			}
			return true
		})
	}
	for name := range carried {
		t.tracked[name] = true
		t.alias[name] = true
	}
}

// noteAliases marks `x := y`, `x := y[a:b]` and `x = y` (y tracked) as
// borrowing aliases of y's storage, so later accesses through x are observed.
func (t *transformer) noteAliases(s *ast.AssignStmt) {
	if (s.Tok != token.DEFINE && s.Tok != token.ASSIGN) || len(s.Lhs) != len(s.Rhs) {
		return
	}
	for i, lhs := range s.Lhs {
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" || t.tracked[id.Name] {
			continue
		}
		t.noteCallPropagation(s, s.Rhs[i], id.Name)
		var src ast.Expr = s.Rhs[i]
		// &x[i] / &x.f: an interior pointer into x's storage.
		if u, ok := src.(*ast.UnaryExpr); ok && u.Op == token.AND {
			src = u.X
			for {
				switch e := src.(type) {
				case *ast.IndexExpr:
					src = e.X
					continue
				case *ast.SelectorExpr:
					src = e.X
					continue
				case *ast.ParenExpr:
					src = e.X
					continue
				}
				break
			}
		}
		if se, ok := src.(*ast.SliceExpr); ok {
			src = se.X
		}
		if sid, ok := src.(*ast.Ident); ok && t.observes(sid.Name) {
			t.tracked[id.Name] = true
			t.alias[id.Name] = true
		}
	}
}

// syncAround instruments goroutine spawn and synchronization effects of one
// statement and instruments the bodies of function literals it contains.
// pre statements run before it, post statements after it. Instrumentation
// only records clocks; it never blocks or orders the program.
func (t *transformer) syncAround(stmt ast.Stmt) (pre, post []ast.Stmt) {
	pos := t.stringLiteral(t.positionString(stmt.Pos()))
	call := func(m string, args ...ast.Expr) ast.Stmt {
		return &ast.ExprStmt{X: t.trackerCall(m, args)}
	}
	var spawn string
	var goArgs []ast.Expr
	if g, ok := stmt.(*ast.GoStmt); ok {
		goArgs = g.Call.Args
	}
	// Ownership transfer: handing a tracked value to another goroutine or
	// over a channel is an access of its storage at that point, so a
	// transfer of a released value is caught as access-after-release.
	// Argument accesses are evaluated before the spawn, so they must be
	// recorded before GoSpawn or a callee release looks unordered.
	transferred := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && t.observes(id.Name) {
			pre = append(pre, call("LoadValue", t.ident(id.Name), pos))
		}
	}
	switch s := stmt.(type) {
	case *ast.SendStmt:
		transferred(s.Value)
	case *ast.GoStmt:
		for _, a := range goArgs {
			transferred(a)
		}
	}
	if _, ok := stmt.(*ast.SelectStmt); ok {
		t.noteUnsupported(stmt, "select: channel synchronization not tracked")
	}
	if g, ok := stmt.(*ast.GoStmt); ok {
		if _, isLit := g.Call.Fun.(*ast.FuncLit); !isLit {
			if reason := t.lowerNamedGo(g); reason != "" {
				t.noteUnsupported(stmt, "go statement on a named function: spawn not tracked ("+reason+")")
			}
		}
		if _, isLit := g.Call.Fun.(*ast.FuncLit); isLit {
			t.spawnN++
			spawn = fmt.Sprintf("__alloy_g%d", t.spawnN)
			pre = append(pre, t.pendingGoTemps...)
			t.pendingGoTemps = nil
			pre = append(pre, &ast.AssignStmt{
				Lhs: []ast.Expr{t.ident(spawn)}, Tok: token.DEFINE,
				Rhs: []ast.Expr{t.trackerCall("GoSpawn", nil)},
			})
		}
	}
	t.instrumentFuncLits(stmt, false, func(lit *ast.FuncLit) {
		if g, isGo := stmt.(*ast.GoStmt); isGo && g.Call.Fun == lit && spawn != "" {
			lit.Body.List = append([]ast.Stmt{call("GoStart", t.ident(spawn))}, lit.Body.List...)
		}
	})

	// Synchronization effects of the statement itself. A channel operand
	// that contains a call is evaluated once into a temporary (it is both
	// the operand of the statement and the key of the tracker call).
	chanKey := func(operand *ast.Expr) ast.Expr {
		if !containsCall(*operand) {
			return *operand
		}
		t.chanTempN++
		tmp := fmt.Sprintf("__alloy_ch%d", t.chanTempN)
		pre = append(pre, &ast.AssignStmt{
			Lhs: []ast.Expr{t.ident(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{*operand},
		})
		*operand = t.ident(tmp)
		return t.ident(tmp)
	}
	switch s := stmt.(type) {
	case *ast.SendStmt:
		pre = append(pre, call("ChanSend", chanKey(&s.Chan), pos))
	case *ast.ExprStmt:
		if c, ok := s.X.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "close" && len(c.Args) == 1 {
				pre = append(pre, call("ChanClose", chanKey(&c.Args[0]), pos))
			}
			if key, m := t.syncMethod(c); key != nil {
				switch m {
				case "Done", "Unlock":
					pre = append(pre, call("SyncRelease", key, pos))
				case "RUnlock":
					pre = append(pre, call("SyncRRelease", key, pos))
				case "Wait", "Lock":
					post = append(post, call("SyncAcquire", key, pos))
				case "RLock":
					post = append(post, call("SyncRAcquire", key, pos))
				}
			}
		}
	case *ast.DeferStmt:
		if key, m := t.syncMethod(s.Call); key != nil && (m == "Done" || m == "Unlock" || m == "RUnlock") {
			// Registered after the deferred call, so it runs first (LIFO)
			// and stamps the clock just before the real signal.
			rel := "SyncRelease"
			if m == "RUnlock" {
				rel = "SyncRRelease"
			}
			post = append(post, &ast.DeferStmt{Call: t.trackerCall(rel, []ast.Expr{key, pos}).(*ast.CallExpr)})
		}
	}
	return pre, post
}

// noteUnmodelledSync records a coverage gap for each synchronization
// primitive whose happens-before edges the tracker does not model (CC-007,
// CC-008): a report from such a program may contain false violations (an
// edge the tracker cannot see) and its absence of violations is not evidence.
// This only makes the gap visible; it does not model the primitive.
func (t *transformer) noteUnmodelledSync() {
	// TryLock/TryRLock acquire only on success, which the tracker cannot see.
	tryKinds := map[string]bool{"TryLock": true, "TryRLock": true}
	syncKinds := map[string]bool{"Once": true, "Cond": true, "Map": true, "Pool": true, "OnceFunc": true, "OnceValue": true, "OnceValues": true}
	seen := map[string]bool{}
	// reflect (any import form: plain, aliased, dot or blank) can send,
	// receive, select and call methods by name; name matching cannot find
	// those, so the import itself makes the run incomplete.
	for _, imp := range t.file.Imports {
		if imp.Path.Value == `"reflect"` {
			t.noteUnsupported(imp, "program imports reflect: reflect channel operations and dynamic calls are not modelled")
			break
		}
	}
	ast.Inspect(t.file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if tryKinds[sel.Sel.Name] && !seen[sel.Sel.Name] {
			seen[sel.Sel.Name] = true
			t.noteUnsupported(sel, sel.Sel.Name+": conditional lock acquisition not tracked (a successful "+sel.Sel.Name+" gives no happens-before edge; reports may include false violations)")
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || x.Obj != nil {
			return true
		}
		var name string
		switch {
		case x.Name == "sync" && syncKinds[sel.Sel.Name]:
			name = "sync." + sel.Sel.Name
		case x.Name == "atomic" && t.hasImport("sync/atomic"):
			name = "sync/atomic"
		case x.Name == "context" && t.hasImport("context"):
			name = "context"
		}
		if name != "" && !seen[name] {
			seen[name] = true
			t.noteUnsupported(sel, name+": synchronization not tracked (no happens-before edges are modelled; reports may include false violations)")
		}
		return true
	})
}

// rewriteReceives instruments every receive expression, whatever its
// position (`if <-ch > 0`, `f(<-ch)`, `return <-ch`, `1 + <-ch`), by routing
// it through nativeshadow.Recv/Recv2, which receives and then stamps. An
// uninstrumented receive would leave the per-message send/receive counters
// out of step and pair a later receive with the wrong sender. Receives that
// are select cases cannot be rewritten; their clause body starts with the
// stamp instead (the case ran, so the receive completed). Sends in select
// cases are reported as gaps, and a receive that finds no matching stamped
// send is reported as a gap at run time. It reports whether it rewrote any.
func (t *transformer) rewriteReceives() bool {
	rewritten := false
	skip := map[*ast.UnaryExpr]bool{}
	commaOK := map[*ast.UnaryExpr]bool{}
	isRecv := func(e ast.Expr) *ast.UnaryExpr {
		for {
			p, ok := e.(*ast.ParenExpr)
			if !ok {
				break
			}
			e = p.X
		}
		if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.ARROW {
			return u
		}
		return nil
	}
	astutil.Apply(t.file, func(c *astutil.Cursor) bool {
		switch n := c.Node().(type) {
		case *ast.CommClause:
			switch comm := n.Comm.(type) {
			case *ast.SendStmt:
				t.noteUnsupported(comm, "select send: channel synchronization not tracked")
			case *ast.ExprStmt:
				if u := isRecv(comm.X); u != nil {
					t.selectRecv(n, u, skip)
				}
			case *ast.AssignStmt:
				if len(comm.Rhs) == 1 {
					if u := isRecv(comm.Rhs[0]); u != nil {
						t.selectRecv(n, u, skip)
					}
				}
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == 2 && len(n.Rhs) == 1 {
				if u := isRecv(n.Rhs[0]); u != nil {
					commaOK[u] = true
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) == 2 && len(n.Values) == 1 {
				if u := isRecv(n.Values[0]); u != nil {
					commaOK[u] = true
				}
			}
		case *ast.UnaryExpr:
			if n.Op != token.ARROW || skip[n] {
				return true
			}
			fn := "Recv"
			if commaOK[n] {
				fn = "Recv2"
			}
			rewritten = true
			c.Replace(&ast.CallExpr{
				Fun: &ast.SelectorExpr{X: t.ident("nativeshadow"), Sel: t.ident(fn)},
				Args: []ast.Expr{t.ident(t.opts.TrackerVar), n.X,
					t.stringLiteral(t.positionString(n.Pos()))},
			})
		}
		return true
	}, nil)
	return rewritten
}

// selectRecv stamps a receive that is a select case at the start of the
// clause body, or reports a gap when the operand cannot be re-evaluated.
func (t *transformer) selectRecv(cl *ast.CommClause, u *ast.UnaryExpr, skip map[*ast.UnaryExpr]bool) {
	skip[u] = true
	if containsCall(u.X) {
		t.noteUnsupported(u, "select receive on a computed channel: not tracked")
		return
	}
	stamp := &ast.ExprStmt{X: t.trackerCall("ChanRecv", []ast.Expr{u.X, t.stringLiteral(t.positionString(u.Pos()))})}
	t.stamps[stamp] = true
	cl.Body = append([]ast.Stmt{stamp}, cl.Body...)
}

// rhsFor returns the right-hand operand that defines ident in a tuple
// assignment (`a, b := x, y`), or nil when the pairing is not positional.
func (t *transformer) rhsFor(s *ast.AssignStmt, ident *ast.Ident) ast.Expr {
	if len(s.Lhs) != len(s.Rhs) || len(s.Lhs) < 2 {
		return nil
	}
	for i, l := range s.Lhs {
		if l == ast.Expr(ident) {
			return s.Rhs[i]
		}
	}
	return nil
}

func isPlainOperand(e ast.Expr) bool {
	switch e.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return !containsCall(e)
	}
	return false
}

// containsCall reports whether e contains a call expression (anything that
// may have side effects when evaluated twice).
func containsCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if _, ok := n.(*ast.CallExpr); ok {
			found = true
		}
		return !found
	})
	return found
}

// lowerNamedGo rewrites `go f(a, b)` into a call of a function literal so
// the spawn is tracked like any other goroutine:
//
//	__alloy_aN := a            // arguments evaluated in the parent, as Go does
//	go func() { f(__alloy_aN, ...) }()
//
// It supports only a call of a top-level function declared in this package
// (not shadowed by a tracked variable) whose arguments are literals,
// tracked variables or channel variables. Anything else (method calls, function values,
// computed arguments) is declined: it returns the reason and leaves the
// statement untouched so the caller records a coverage gap.
func (t *transformer) lowerNamedGo(g *ast.GoStmt) string {
	fn, ok := g.Call.Fun.(*ast.Ident)
	if !ok {
		return "not a plain function name"
	}
	if t.observes(fn.Name) || !t.topLevelFunc(fn.Name) {
		return "not a top-level function of this package"
	}
	if g.Call.Ellipsis.IsValid() {
		return "variadic spread argument"
	}
	var temps []ast.Stmt
	args := make([]ast.Expr, len(g.Call.Args))
	for i, a := range g.Call.Args {
		switch e := a.(type) {
		case *ast.BasicLit:
			args[i] = e
		case *ast.Ident:
			switch {
			case e.Name == "nil" || e.Name == "true" || e.Name == "false":
				args[i] = e
			case t.observes(e.Name) || t.chanVars[e.Name]:
				tmp := fmt.Sprintf("__alloy_a%d_%d", t.spawnN+1, i)
				temps = append(temps, &ast.AssignStmt{
					Lhs: []ast.Expr{t.ident(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{e},
				})
				args[i] = t.ident(tmp)
			default:
				return "argument " + e.Name + " is not a tracked variable or channel"
			}
		default:
			return "computed argument"
		}
	}
	// The temporaries must be evaluated in the parent before the spawn.
	t.pendingGoTemps = append(t.pendingGoTemps, temps...)
	lit := &ast.FuncLit{
		Type: &ast.FuncType{Params: &ast.FieldList{}},
		Body: &ast.BlockStmt{List: []ast.Stmt{
			&ast.ExprStmt{X: &ast.CallExpr{Fun: fn, Args: args}},
		}},
	}
	g.Call = &ast.CallExpr{Fun: lit}
	return ""
}

// topLevelFunc reports whether name is a function (not method) declared in
// the package being transformed.
func (t *transformer) topLevelFunc(name string) bool {
	for d := range t.packageDecls() {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == name {
			return true
		}
	}
	return false
}

// syncMethod recognises x.Done/Wait/Lock/Unlock/RLock/RUnlock() on an
// addressable operand and returns &x as the synchronization key.
func (t *transformer) syncMethod(c *ast.CallExpr) (ast.Expr, string) {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, ""
	}
	switch sel.Sel.Name {
	case "Done", "Wait", "Lock", "Unlock", "RLock", "RUnlock":
	default:
		return nil, ""
	}
	if len(c.Args) != 0 {
		return nil, ""
	}
	switch sel.X.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return &ast.UnaryExpr{Op: token.AND, X: sel.X}, sel.Sel.Name
	}
	return nil, ""
}

// isChanMake reports whether call is make(chan ...): channels are
// synchronization objects, tracked by happens-before, not heap payloads.
func isChanMake(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	_, ok := call.Args[0].(*ast.ChanType)
	return ok
}

func (t *transformer) noteUnsupported(n ast.Node, what string) {
	t.unsupported = append(t.unsupported, t.positionString(n.Pos())+": "+originalName(what))
}

// countStaticSites counts allocation and access sites in the untransformed
// file: make/new calls and outermost composite literals, and index, slice
// and dereference expressions. Channel makes are excluded (see isChanMake).
func (t *transformer) countStaticSites() {
	inLit := 0
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && ((id.Name == "make" && !isChanMake(n)) || id.Name == "new") {
				t.stats.AllocSites++
			}
		case *ast.CompositeLit:
			if inLit == 0 {
				t.stats.AllocSites++
			}
			inLit++
			for _, e := range n.Elts {
				ast.Inspect(e, walk)
			}
			inLit--
			return false
		case *ast.IndexExpr, *ast.SliceExpr, *ast.StarExpr:
			t.stats.AccessSites++
		}
		return true
	}
	ast.Inspect(t.file, walk)
}

// declAllocations registers `var x = <allocation>` declarations.
func (t *transformer) declAllocations(d *ast.DeclStmt) []ast.Stmt {
	gd, ok := d.Decl.(*ast.GenDecl)
	if !ok || gd.Tok != token.VAR {
		return nil
	}
	var out []ast.Stmt
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if ok && len(vs.Values) == 0 {
			// `var s []T` starts nil but may grow by append: the variable
			// owns whatever storage it ends up with, released at scope exit.
			at, isSlice := vs.Type.(*ast.ArrayType)
			for _, name := range vs.Names {
				if name.Name == "_" {
					continue
				}
				if isSlice && at.Len == nil {
					t.tracked[name.Name] = true
					t.noteDecl(name.Name)
					t.adopt(name, name.Name, false)
				} else if !t.tracked[name.Name] {
					// `var p *T` may be assigned an allocation later;
					// its scope ends with this block all the same.
					t.noteDecl(name.Name)
				}
			}
			continue
		}
		if !ok || len(vs.Values) != len(vs.Names) {
			continue
		}
		for i, name := range vs.Names {
			if name.Name == "_" || !t.exprAllocates(vs.Values[i]) || !t.registers(vs.Values[i], vs, name.Name) {
				continue
			}
			t.tracked[name.Name] = true
			t.owns[name.Name] = true
			t.noteDecl(name.Name)
			t.bindPlan(vs, name.Name, vs.Values[i])
			if call, ok := vs.Values[i].(*ast.CallExpr); ok && t.returnsPlanStorage(call.Fun) {
				t.planOwned[name.Name] = true
			}
			pos := t.stringLiteral(t.positionString(vs.Pos()))
			site := t.stringLiteral(t.sitePositionString(vs.Values[i].Pos()))
			for _, rp := range t.planVars[name.Name] {
				if rp.Region != "" {
					// Keyed by the same site identity Allocate
					// registers below, as in the AssignStmt path.
					out = append(out, &ast.ExprStmt{X: t.trackerCall("MapRegion", []ast.Expr{site, t.stringLiteral(rp.Region)})})
					break
				}
			}
			waive := t.adopt(vs, name.Name, false)
			out = append(out, &ast.ExprStmt{X: t.trackerCall("Allocate", []ast.Expr{site, pos, t.ident(name.Name)})})
			out = append(out, t.assigned(name.Name)...)
			out = append(out, t.foreignResult(vs.Values[i], name.Name, vs.Pos())...)
			out = append(out, t.ruleStmts(name.Name)...)
			out = append(out, waive...)
		}
	}
	return out
}

// exprAllocates reports whether e is, or directly calls, an allocation.
func (t *transformer) exprAllocates(e ast.Expr) bool {
	return t.stmtContainsAllocation(&ast.ExprStmt{X: e})
}

// collectAllocFuncs finds functions that return storage they allocate:
// a returned make/new/literal, or a returned local assigned from one. Methods
// are left out: allocFuncs is only matched against plain function calls.
func (t *transformer) collectAllocFuncs() {
	for changed := true; changed; {
		changed = false
		for d := range t.packageDecls() {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil || t.allocFuncs[fn.Name.Name] {
				continue
			}
			locals := map[string]bool{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.AssignStmt:
					if len(n.Lhs) == len(n.Rhs) {
						for i, l := range n.Lhs {
							if id, ok := l.(*ast.Ident); ok && t.exprAllocates(n.Rhs[i]) {
								locals[id.Name] = true
							}
						}
					}
				case *ast.ReturnStmt:
					for _, r := range n.Results {
						if id, ok := r.(*ast.Ident); ok && locals[id.Name] || t.exprAllocates(r) {
							if !t.allocFuncs[fn.Name.Name] {
								t.allocFuncs[fn.Name.Name] = true
								changed = true
							}
						}
					}
				}
				return true
			})
		}
	}
}

// noteCallPropagation reports identity that may flow through a call result
// (the callee might return a view of a tracked argument), which the
// instrumentation cannot follow without type and callee information.
func (t *transformer) noteCallPropagation(s ast.Stmt, rhs ast.Expr, lhs string) {
	call, ok := rhs.(*ast.CallExpr)
	if !ok {
		return
	}
	switch f := call.Fun.(type) {
	case *ast.Ident:
		switch f.Name {
		case "len", "cap", "make", "new", "copy", "string", "int", "byte", "uint8", "float64":
			return
		}
		if t.allocFuncs[f.Name] {
			return
		}
	case *ast.ArrayType, *ast.ParenExpr:
		return
	}
	for _, a := range call.Args {
		if sl, ok := a.(*ast.SliceExpr); ok {
			a = sl.X
		}
		if id, ok := a.(*ast.Ident); ok && t.observes(id.Name) {
			t.noteUnsupported(s, "identity propagation through call result assigned to "+lhs+" not tracked (argument "+id.Name+")")
			return
		}
	}
}

// declKey disambiguates methods from plain functions in the native
// transformer's cross-function plan bookkeeping.
type declKey string

// returnsPlanStorage reports whether a call target returns storage
// allocated under a bound cross-function plan.
func (t *transformer) returnsPlanStorage(fun ast.Expr) bool {
	switch f := fun.(type) {
	case *ast.Ident:
		return t.planReturnFuncs[declKey(f.Name)]
	case *ast.SelectorExpr:
		return t.planReturnFuncs[declKey("method:"+f.Sel.Name)]
	}
	return false
}

// shortFuncName reduces an SSA function rendering
// (example.com/pkg.launch, pkg.(*T).run) to the FuncDecl name.
func shortFuncName(fn string) string {
	if i := strings.LastIndex(fn, "."); i >= 0 {
		return fn[i+1:]
	}
	return fn
}

// prescanCrossPlans binds cross-function plans to callee parameters.
// A plan whose release lies in a different function is placed in the
// callee only when every call site passing that parameter position
// passes storage tainted by the planned allocation. Taint is a least
// fixpoint anchored at the planned allocation: a variable is tainted
// only when every assignment to it denotes the planned allocation,
// and a function is returning-tainted only when every return denotes
// it. Anything else
// is a gap: placing a static release in the callee must not release
// unrelated calls or allocation instances. Closures and cross-package
// callees are gapped.
func (t *transformer) prescanCrossPlans() {
	crosses := func(p PlannedRelease) bool {
		return p.File == t.opts.Filename && p.AllocFunc != "" && p.ReleaseFunc != "" && p.AllocFunc != p.ReleaseFunc
	}
	if !slices.ContainsFunc(t.opts.Plan, crosses) {
		return
	}
	// Decl keys disambiguate methods from plain functions: plain
	// functions key by name, unique-named methods by "method:name".
	// Methods sharing a name are ambiguous and never bound; they and
	// repeated init functions get a key no lookup produces, so that the
	// calls they make still count.
	funcs := map[declKey]*ast.FuncDecl{}
	methodCount := map[string]int{}
	for d := range t.packageDecls() {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil && fn.Recv != nil {
			methodCount[fn.Name.Name]++
		}
	}
	for d := range t.packageDecls() {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		key := declKey(fn.Name.Name)
		if fn.Recv != nil {
			key = declKey("method:" + fn.Name.Name)
		}
		if funcs[key] != nil || fn.Recv != nil && methodCount[fn.Name.Name] > 1 {
			key = declKey(fmt.Sprintf("%s#%d", key, fn.Pos()))
		}
		funcs[key] = fn
	}
	if len(funcs) == 0 {
		return
	}
	lookup := func(short, file string) (declKey, bool) {
		for _, key := range []declKey{declKey(short), declKey("method:" + short)} {
			if fn := funcs[key]; fn != nil && t.fset.Position(fn.Pos()).Filename == file {
				return key, true
			}
		}
		return "", false
	}
	paramNames := map[declKey][]string{}
	for k, fn := range funcs {
		if fn.Type.Params != nil {
			for _, field := range fn.Type.Params.List {
				for _, nm := range field.Names {
					paramNames[k] = append(paramNames[k], nm.Name)
				}
			}
		}
	}
	// Call sites per callee, recording the caller declaration.
	type callSite struct {
		caller declKey
		idx    int
		arg    string // "" for a non-identifier argument
	}
	callSites := map[declKey][]callSite{}
	record := func(caller declKey, callee declKey, call *ast.CallExpr) {
		if _, ok := funcs[callee]; !ok {
			return
		}
		for i, arg := range call.Args {
			site := callSite{caller: caller, idx: i}
			if id, ok := arg.(*ast.Ident); ok {
				site.arg = id.Name
			}
			callSites[callee] = append(callSites[callee], site)
		}
	}
	callTarget := func(caller declKey, fun ast.Expr) (declKey, bool) {
		switch f := fun.(type) {
		case *ast.Ident:
			return declKey(f.Name), true
		case *ast.SelectorExpr:
			if methodCount[f.Sel.Name] != 1 {
				return "", false
			}
			return declKey("method:" + f.Sel.Name), true
		}
		return "", false
	}
	for k, fn := range funcs {
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if callee, ok := callTarget(k, x.Fun); ok {
					record(k, callee, x)
				}
			case *ast.GoStmt:
				if callee, ok := callTarget(k, x.Call.Fun); ok {
					record(k, callee, x.Call)
				}
			}
			return true
		})
	}
	// Assignments and returns per declaration, including function
	// literal bodies (name-based taint over-approximates there, and
	// the all-assignments rule keeps it sound).
	type assignRecord struct {
		expr ast.Expr
		line int
	}
	assigns := map[declKey]map[string][]assignRecord{}
	returns := map[declKey][]ast.Expr{}
	for k, fn := range funcs {
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) != len(x.Rhs) {
					return true
				}
				for i, lhs := range x.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
						if assigns[k] == nil {
							assigns[k] = map[string][]assignRecord{}
						}
						assigns[k][id.Name] = append(assigns[k][id.Name], assignRecord{expr: x.Rhs[i], line: t.fset.Position(x.Pos()).Line})
					}
				}
			case *ast.GenDecl:
				if x.Tok != token.VAR {
					return true
				}
				for _, spec := range x.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Values) == len(vs.Names) {
						for i, name := range vs.Names {
							if name.Name != "_" {
								if assigns[k] == nil {
									assigns[k] = map[string][]assignRecord{}
								}
								assigns[k][name.Name] = append(assigns[k][name.Name], assignRecord{expr: vs.Values[i], line: t.fset.Position(vs.Pos()).Line})
							}
						}
					}
				}
			case *ast.ReturnStmt:
				returns[k] = append(returns[k], x.Results...)
			}
			return true
		})
	}
	// identityFuncs: functions whose every return is the same
	// parameter (pass-through helpers).
	identityFuncs := map[declKey]map[int]bool{}
	for k, res := range returns {
		if len(res) == 0 {
			continue
		}
		idx := -1
		for _, r := range res {
			id, ok := r.(*ast.Ident)
			if !ok {
				idx = -2
				break
			}
			found := -1
			for i, pn := range paramNames[k] {
				if pn == id.Name {
					found = i
					break
				}
			}
			if found < 0 || (idx >= 0 && idx != found) {
				idx = -2
				break
			}
			idx = found
		}
		if idx >= 0 {
			identityFuncs[k] = map[int]bool{idx: true}
		}
	}

	for _, p := range t.opts.Plan {
		if !crosses(p) {
			continue
		}
		allocKey, ok := lookup(shortFuncName(p.AllocFunc), p.File)
		if !ok {
			t.planGap(p, "release lies in a different function ("+p.ReleaseFunc+") than the allocation")
			t.crossHandled[p] = true
			continue
		}
		varName, nCand := t.crossAllocVar(funcs[allocKey], p)
		if nCand == 0 {
			// No allocation statement bindPlan would see (e.g. a
			// synthetic alloc for `var w worker`): leave the plan
			// untouched, as before the prescan existed.
			continue
		}
		if nCand != 1 {
			t.planGap(p, "cross-function release: allocation variable on line "+strconv.Itoa(p.AllocLine)+" not uniquely identified")
			t.crossHandled[p] = true
			continue
		}
		releaseFile := p.ReleaseFile
		if releaseFile == "" {
			releaseFile = p.File
		}
		callee, ok := lookup(shortFuncName(p.ReleaseFunc), releaseFile)
		if !ok {
			t.planGap(p, "cross-function release: release function "+p.ReleaseFunc+" is not a function in this package")
			t.crossHandled[p] = true
			continue
		}
		// Least fixpoint anchored at the planned allocation: a
		// variable is tainted only when every assignment to it
		// denotes the planned allocation, and a function is
		// returning-tainted only when every return denotes it.
		// Starting from empty sets means self-sustaining cycles
		// (x = y; y = x) never become tainted.
		tainted := map[declKey]map[string]bool{}
		returning := map[declKey]bool{}
		var denotes func(e ast.Expr, k declKey, seen map[declKey]bool) bool
		denotes = func(e ast.Expr, k declKey, seen map[declKey]bool) bool {
			switch s := e.(type) {
			case *ast.Ident:
				return tainted[k][s.Name]
			case *ast.SliceExpr:
				return denotes(s.X, k, seen)
			case *ast.ParenExpr:
				return denotes(s.X, k, seen)
			case *ast.CallExpr:
				calleeKey, ok := callTarget(k, s.Fun)
				if !ok || seen[calleeKey] {
					return false
				}
				if returning[calleeKey] {
					return true
				}
				if identityFuncs[calleeKey] == nil {
					return false
				}
				seen[calleeKey] = true
				for i, a := range s.Args {
					if identityFuncs[calleeKey][i] && denotes(a, k, seen) {
						return true
					}
				}
			}
			return false
		}
		for changed := true; changed; {
			changed = false
			for k, vars := range assigns {
				for v, rhss := range vars {
					if tainted[k][v] {
						continue
					}
					all := true
					for _, rec := range rhss {
						if k == allocKey && v == varName && rec.line == p.AllocLine && t.stmtContainsAllocation(&ast.ExprStmt{X: rec.expr}) {
							continue // the planned allocation itself
						}
						if !denotes(rec.expr, k, map[declKey]bool{}) {
							all = false
							break
						}
					}
					if all && len(rhss) > 0 {
						if tainted[k] == nil {
							tainted[k] = map[string]bool{}
						}
						tainted[k][v] = true
						changed = true
					}
				}
			}
			for k, res := range returns {
				if returning[k] || len(res) == 0 {
					continue
				}
				all := true
				for _, r := range res {
					if !denotes(r, k, map[declKey]bool{}) {
						all = false
						break
					}
				}
				if all {
					returning[k] = true
					changed = true
				}
			}
		}
		// A parameter position qualifies when every call site passing
		// that position passes a tainted variable. A position that
		// ever receives anything else would make a static release
		// release unrelated calls.
		byIdx := map[int]bool{}
		for _, site := range callSites[callee] {
			byIdx[site.idx] = true
		}
		var found []string
		for idx := range byIdx {
			ok := true
			for _, site := range callSites[callee] {
				if site.idx == idx && (site.arg == "" || !tainted[site.caller][site.arg]) {
					ok = false
				}
			}
			if ok && idx < len(paramNames[callee]) {
				found = append(found, paramNames[callee][idx])
			}
		}
		if len(found) != 1 {
			t.planGap(p, "cross-function release: planned storage reaches "+shortFuncName(p.ReleaseFunc)+" at "+strconv.Itoa(len(found))+" unambiguous parameter positions, want exactly one")
			t.crossHandled[p] = true
			continue
		}
		byParam, ok := t.calleePlans[callee]
		if !ok {
			byParam = map[string][]PlannedRelease{}
			t.calleePlans[callee] = byParam
		}
		byParam[found[0]] = append(byParam[found[0]], p)
		t.crossHandled[p] = true
		t.crossBound[p] = true
		for f := range returning {
			t.planReturnFuncs[f] = true
		}
	}
}

// crossAllocVar finds the variable an allocation statement defines,
// mirroring bindPlan's line/column matching. It returns the variable
// and the candidate count (0: no allocation statement; >1: ambiguous).
func (t *transformer) crossAllocVar(fn *ast.FuncDecl, p PlannedRelease) (string, int) {
	var candidates []string
	spanCovers := func(span ast.Node) bool {
		if span == nil || p.AllocCol == 0 {
			return true
		}
		st, en := t.fset.Position(span.Pos()), t.fset.Position(t.end(span))
		return en.Line == st.Line && p.AllocCol >= st.Column && p.AllocCol < en.Column
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			if t.fset.Position(x.Pos()).Line != p.AllocLine || !t.stmtContainsAllocation(x) {
				return true
			}
			for _, lhs := range t.assignTarget(x) {
				ident, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				if spanCovers(t.rhsFor(x, ident)) {
					candidates = append(candidates, ident.Name)
				}
			}
		case *ast.GenDecl:
			if x.Tok != token.VAR {
				return true
			}
			for _, spec := range x.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok || len(vs.Values) != len(vs.Names) || t.fset.Position(vs.Pos()).Line != p.AllocLine {
					continue
				}
				for i, name := range vs.Names {
					if name.Name != "_" && t.exprAllocates(vs.Values[i]) && spanCovers(vs.Values[i]) {
						candidates = append(candidates, name.Name)
					}
				}
			}
		}
		return true
	})
	if len(candidates) != 1 {
		return "", len(candidates)
	}
	return candidates[0], 1
}

// indexPlan selects this file's plan entries by allocation line.
func (t *transformer) indexPlan() {
	t.planByAlloc = map[int][]PlannedRelease{}
	t.planUnbindable = map[PlannedRelease]bool{}
	for _, p := range t.opts.Plan {
		if p.File == t.opts.Filename {
			t.planByAlloc[p.AllocLine] = append(t.planByAlloc[p.AllocLine], p)
		}
	}
}

// bindPlan associates the planned releases of an allocation statement with
// the variable it defines. Called where Allocate is emitted.
func (t *transformer) bindPlan(stmt ast.Node, name string, rhs ast.Expr) {
	line := t.fset.Position(stmt.Pos()).Line
	// Without a column, a plan cannot be told apart from another
	// plan on the same line: fail closed instead of binding every
	// same-line plan to this variable.
	if len(t.planByAlloc[line]) > 1 {
		for _, p := range t.planByAlloc[line] {
			if p.AllocCol == 0 {
				t.planGap(p, "allocation column unknown and several plans share line "+strconv.Itoa(line))
			}
		}
	}
	for _, p := range t.planByAlloc[line] {
		if t.planUnbindable[p] {
			continue // proved ambiguous earlier on this line
		}
		if p.AllocCol == 0 && len(t.planByAlloc[line]) > 1 {
			continue // already reported as ambiguous above
		}
		if p.AllocCol == 0 {
			// One plan, unknown column: if it already bound to a
			// different variable, the line holds several
			// allocation statements and this plan cannot be told
			// apart from the others. Unbind both and fail closed.
			ambiguous := false
			for other, plans := range t.planVars {
				if other == name {
					continue
				}
				for i, q := range plans {
					if q == p {
						t.planVars[other] = append(plans[:i], plans[i+1:]...)
						if len(t.planVars[other]) == 0 {
							delete(t.planVars, other)
							t.planOwned[other] = false
						}
						ambiguous = true
						break
					}
				}
			}
			if ambiguous {
				t.planGap(p, "allocation column unknown and several allocation statements share line "+strconv.Itoa(line))
				if t.planUnbindable == nil {
					t.planUnbindable = map[PlannedRelease]bool{}
				}
				t.planUnbindable[p] = true
				continue
			}
		}
		if p.AllocCol > 0 {
			span := stmt
			if rhs != nil {
				span = rhs // tuple form: the allocation is this operand
			}
			st, en := t.fset.Position(span.Pos()), t.fset.Position(t.end(span))
			if en.Line == st.Line && (p.AllocCol < st.Column || p.AllocCol >= en.Column) {
				continue // another allocation statement on the same line
			}
		}
		if p.AllocFunc != "" && p.ReleaseFunc != "" && p.AllocFunc != p.ReleaseFunc {
			if t.crossBound[p] {
				// Prescan bound this plan to a callee parameter; the
				// release is placed there. Suppress the caller's
				// scope-exit release for this variable.
				t.planOwned[name] = true
			}
			// Gapped cross plans are skipped here (already reported
			// by the prescan) and keep the scope-exit fallback.
			continue
		}
		t.planVars[name] = append(t.planVars[name], p)
		t.planOwned[name] = true
	}
}

func (t *transformer) planGap(p PlannedRelease, why string) {
	if t.planGapSeen == nil {
		t.planGapSeen = map[PlannedRelease]bool{}
	}
	if t.planGapSeen[p] {
		return
	}
	t.planGapSeen[p] = true
	t.planReport.Ambiguous++
	if t.scope != nil {
		t.unchecked++ // the site was allocated but its plan not validated
	}
	t.planReport.Gaps = append(t.planReport.Gaps, fmt.Sprintf("release plan %s: %s; excluded from validated coverage", p.Site, why))
}

// planReleases returns the logical releases to place before and after stmt:
// those whose proposed point lies on a simple statement spanning that line.
// Compound statements are skipped so the release lands on the innermost
// statement; each planned release is emitted once.
func (t *transformer) planReleases(stmt ast.Stmt) (before, after []ast.Stmt) {
	switch stmt.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt,
		*ast.SelectStmt, *ast.BlockStmt, *ast.LabeledStmt, *ast.ReturnStmt, *ast.BranchStmt:
		return nil, nil
	case *ast.ExprStmt:
		if isTerminating(stmt, "") {
			return nil, nil // nothing after a panic runs
		}
	}
	start := t.fset.Position(stmt.Pos()).Line
	end := t.fset.Position(t.end(stmt)).Line
	names := make([]string, 0, len(t.planVars))
	for v := range t.planVars {
		names = append(names, v)
	}
	sort.Strings(names)
	for _, v := range names {
		for _, p := range t.planVars[v] {
			if t.planDone[p] || p.AtBlockEnd || p.ReleaseLine < start || p.ReleaseLine > end {
				continue
			}
			t.planDone[p] = true
			t.planReport.Mapped++
			rel := &ast.ExprStmt{X: t.trackerCall("ReleaseValue", []ast.Expr{
				t.ident(v), t.stringLiteral(t.positionString(stmt.Pos())),
			})}
			if t.opts.PlanMutate == "before" {
				t.planMoved++
				before = append(before, rel)
			} else {
				after = append(after, rel)
			}
		}
	}
	return before, after
}

// finishPlan reports planned releases that never mapped to a statement and
// hands those allocations back to the scope-exit policy so they stay
// observed; they are excluded from validated coverage.
func (t *transformer) finishPlan(fn *ast.FuncDecl) {
	for _, v := range slices.Sorted(maps.Keys(t.planVars)) {
		ps := t.planVars[v]
		ok := true
		for _, p := range ps {
			if !t.planDone[p] {
				ok = false
				t.planDone[p] = true
				t.planGap(p, "proposed release point does not fall on a releasable statement in "+fn.Name.Name)
			}
		}
		if !ok {
			t.planOwned[v] = false
		}
	}
}

// ruleStmts records the analyser's candidate rule on a planned allocation so
// diagnostics can name the rule whose release was invalidated.
func (t *transformer) ruleStmts(name string) []ast.Stmt {
	ps := t.planVars[name]
	if len(ps) == 0 || ps[0].Rule == "" {
		return nil
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("SetRule", []ast.Expr{t.ident(name), t.stringLiteral(ps[0].Rule)})}}
}

// collectChanVars finds variables that are channels: assigned from
// make(chan ...) or declared / passed with a channel type. It is syntactic
// and does not see channels that arrive through other expressions.
func (t *transformer) collectChanVars() {
	t.chanVars = map[string]bool{}
	isChan := func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.ChanType:
			return true
		case *ast.CallExpr:
			if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "make" && isChanMake(e) {
				return true
			}
		}
		return false
	}
	ast.Inspect(t.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					if id, ok := l.(*ast.Ident); ok && isChan(n.Rhs[i]) {
						t.chanVars[id.Name] = true
					}
				}
			}
		case *ast.ValueSpec:
			for i, nm := range n.Names {
				if (n.Type != nil && isChan(n.Type)) || (i < len(n.Values) && isChan(n.Values[i])) {
					t.chanVars[nm.Name] = true
				}
			}
		case *ast.Field:
			if isChan(n.Type) {
				for _, nm := range n.Names {
					t.chanVars[nm.Name] = true
				}
			}
		}
		return true
	})
}

// plannedSlot finds the slot plan for a store.
func (t *transformer) plannedSlot(s *ast.AssignStmt) *PlannedSlot {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil
	}
	ie, ok := s.Lhs[0].(*ast.IndexExpr)
	if !ok {
		return nil
	}
	at := t.fset.Position(ie.Lbrack)
	for i := range t.opts.Slots {
		if p := &t.opts.Slots[i]; p.File == t.opts.Filename && p.Line == at.Line && p.Col == at.Column {
			return p
		}
	}
	return nil
}

// slotStore instruments `X[i] = v`: the index is evaluated once into a
// temporary, the value the slot held is saved before the store, and the
// replacement is reported after it. The stored variable is owned by the
// slot from then on, so it is not released at the end of the function.
func (t *transformer) slotStore(s *ast.AssignStmt, plan *PlannedSlot) (pre, post []ast.Stmt) {
	ie := s.Lhs[0].(*ast.IndexExpr)
	t.slotSeq++
	idx := fmt.Sprintf("__alloy_slot%d", t.slotSeq)
	old := fmt.Sprintf("__alloy_slotold%d", t.slotSeq)
	pre = append(pre,
		&ast.AssignStmt{Lhs: []ast.Expr{t.ident(idx)}, Tok: token.DEFINE, Rhs: []ast.Expr{ie.Index}},
		&ast.AssignStmt{Lhs: []ast.Expr{t.ident(old)}, Tok: token.DEFINE, Rhs: []ast.Expr{&ast.IndexExpr{X: ie.X, Index: t.ident(idx)}}},
	)
	ie.Index = t.ident(idx)
	retire := "false"
	if plan.RetirePrevious {
		retire = "true"
	}
	post = append(post, &ast.ExprStmt{X: t.trackerCall("SlotReplace", []ast.Expr{
		t.stringLiteral(plan.Root),
		&ast.CallExpr{Fun: t.ident("int"), Args: []ast.Expr{t.ident(idx)}},
		t.ident(old),
		&ast.IndexExpr{X: ie.X, Index: t.ident(idx)},
		t.stringLiteral(t.positionString(s.Pos())),
		t.ident(retire),
	})})
	rhs := s.Rhs[0]
	if se, ok := rhs.(*ast.SliceExpr); ok {
		rhs = se.X
	}
	if id, ok := rhs.(*ast.Ident); ok && t.tracked[id.Name] && !t.alias[id.Name] {
		t.planOwned[id.Name] = true
	}
	return pre, post
}

// slotRead instruments a statement that loads a slot (or calls a function
// whose result is slot content) into a variable: the variable becomes a
// tracked alias, so its later accesses are checked, and the read is an event.
func (t *transformer) slotRead(s *ast.AssignStmt) []ast.Stmt {
	if (s.Tok != token.DEFINE && s.Tok != token.ASSIGN) || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil
	}
	id, ok := s.Lhs[0].(*ast.Ident)
	if !ok || id.Name == "_" {
		return nil
	}
	root, index := "", ast.Expr(nil)
	line := t.fset.Position(s.Pos()).Line
	for _, r := range t.opts.SlotReads {
		if r.File == t.opts.Filename && r.Line == line {
			root = r.Root
		}
	}
	switch rhs := s.Rhs[0].(type) {
	case *ast.IndexExpr:
		index = rhs.Index
	case *ast.SliceExpr:
		if ie, ok := rhs.X.(*ast.IndexExpr); ok {
			index = ie.Index
		}
	case *ast.CallExpr:
		name := ""
		switch f := rhs.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			name = f.Sel.Name
		}
		for _, g := range t.opts.SlotGetters {
			if g == name {
				root = "getter:" + name
				if len(rhs.Args) > 0 {
					index = rhs.Args[0]
				}
			}
		}
	}
	if root == "" {
		return nil
	}
	t.tracked[id.Name] = true
	t.alias[id.Name] = true
	var idx ast.Expr = &ast.BasicLit{Kind: token.INT, Value: "-1"}
	if lit, ok := index.(*ast.BasicLit); ok && lit.Kind == token.INT {
		idx = lit
	} else if iid, ok := index.(*ast.Ident); ok {
		idx = &ast.CallExpr{Fun: t.ident("int"), Args: []ast.Expr{iid}}
	}
	return []ast.Stmt{&ast.ExprStmt{X: t.trackerCall("SlotRead", []ast.Expr{
		t.stringLiteral(root), idx, t.ident(id.Name), t.stringLiteral(t.positionString(s.Pos())),
	})}}
}

// noStorageType reports parameter types that cannot carry a tracked
// allocation: channels (synchronization objects) and predeclared scalar
// types, which would otherwise be observed as untracked accesses.
func noStorageType(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ChanType:
		return true
	case *ast.Ident:
		switch x.Name {
		case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "complex64", "complex128", "bool", "string", "byte", "rune":
			return true
		}
	}
	return false
}
