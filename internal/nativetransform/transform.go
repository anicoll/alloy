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
//   - Before each return and at the end of each scope, a ReleaseValue
//     call is inserted for the tracked variables declared in that scope.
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
	// point instead of after it (a seeded incorrect plan).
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
}

// PlannedSlot is the analysis's claim about one store into a container slot.
type PlannedSlot struct {
	File string
	Line int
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
// the point after which the allocation may be released. Lines are in the
// file named File (base name); Function is the analyser's function name for
// both, so a plan whose release lies in another function is ambiguous.
type PlannedRelease struct {
	File      string
	AllocLine int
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
	// Released names the sites whose planned release was placed in the
	// output, Unvalidated those with any release that was not. A site in
	// both, or in neither, has not been validated.
	Released    []string `json:"released,omitempty"`
	Unvalidated []string `json:"unvalidated,omitempty"`
}

// Stats counts static sites and how many the instrumentation covered.
// The counts are syntactic (no type information), so they are approximate.
type Stats struct {
	AllocSites         int `json:"alloc_sites"`
	AllocInstrumented  int `json:"alloc_instrumented"`
	AccessSites        int `json:"access_sites"`
	AccessInstrumented int `json:"access_instrumented"`
}

// Transform parses and transforms Go source code into instrumented code.
func Transform(src []byte, opts TransformOptions) *TransformResult {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, opts.Filename, src, parser.ParseComments)
	if err != nil {
		return &TransformResult{
			Errors: []error{fmt.Errorf("parse: %w", err)},
		}
	}

	t := &transformer{
		fset: fset,
		file: file,
		opts: opts,
	}

	t.transform()

	var buf bytes.Buffer
	if err := format.Node(&buf, t.fset, t.file); err != nil {
		return &TransformResult{
			Errors: []error{fmt.Errorf("render: %w", err)},
		}
	}

	return &TransformResult{
		Code:        buf.Bytes(),
		Imports:     t.importList(),
		Unsupported: t.unsupported,
		Stats:       t.stats,
		Plan:        t.planReport,
	}
}

// transformer holds the state for a single file transformation.
type transformer struct {
	fset *token.FileSet
	file *ast.File
	opts TransformOptions
	errs []error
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
	panicSeq      int
	allAppends    []*ast.CallExpr
	// pendingGoTemps holds argument copies for a lowered named go call; the
	// spawn's pre statements emit them before the go statement.
	pendingGoTemps []ast.Stmt
	stats          Stats
	// allocFuncs names functions in this file that return storage they
	// allocate, so their callers own (and Allocate) the result.
	allocFuncs map[string]bool
	planFunc   string
	// chanVars names variables known to be channels (made with make(chan),
	// declared or passed with a channel type).
	chanVars map[string]bool
	// funcBody is the function body block (released by emitScopeRelease);
	// scopes holds, per lexical scope, the names it declares and the outer
	// state they shadow (see scope.go).
	funcBody    *ast.BlockStmt
	scopes      []*scope
	carried     map[string]bool
	returnedObj map[*ast.Object]bool
	gotos       map[*ast.Object]bool
	weak        map[string]bool // shadowing names observed best-effort (scope.go)
	noWrap      *ast.RangeStmt  // a goto target, which a block cannot wrap
	// planByAlloc maps allocation line -> planned releases for this file.
	planByAlloc map[int][]PlannedRelease
	// planVars maps a variable to its pending planned releases in the
	// current function; planDone records emitted ones.
	planVars   map[string][]PlannedRelease
	planDone   map[PlannedRelease]bool
	planOwned  map[string]bool
	planReport PlanReport
	// planGapSeen dedupes planGap reports for one plan.
	planGapSeen map[PlannedRelease]bool
	// planUnbindable marks plans that proved ambiguous: once an
	// unknown-column plan bound to a second allocation, no later
	// allocation on the line may bind it either.
	planUnbindable map[PlannedRelease]bool
	// returned names tracked locals the current function returns: ownership
	// moves to the caller, so they are not released at scope exit.
	returned    map[string]bool
	unsupported []string
	// globalTracked records which variable names are tracked at the package level.
	// This includes global variables that are assigned from allocation expressions.
	globalTracked map[string]bool
}

// transform performs the actual transformation.
func (t *transformer) transform() {
	// Initialize the tracking maps.
	t.tracked = map[string]bool{}
	t.globalTracked = map[string]bool{}
	t.weak = map[string]bool{}

	t.countStaticSites()
	t.collectAppends()
	t.indexPlan()
	t.collectAllocFuncs()
	t.gotos = gotoTargets(t.file)
	t.carried = map[string]bool{}
	t.collectChanVars()
	t.noteUnmodelledSync()
	t.rewriteReceives()

	// Add the import for the nativeshadow package.
	t.addImport(t.opts.TrackerPkg)

	// Add the tracker variable declaration at the package level.
	t.addTrackerDecl()

	// First pass: identify all global variables that are assigned from allocation expressions.
	t.collectGlobalTracked()

	// Second pass: visit all declarations and insert tracking calls.
	for _, decl := range t.file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			t.transformFuncDecl(d)
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				t.transformVarDecl(d)
			}
		}
	}
	t.reportUntrackedAppends()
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

// plannedAppend finds the generation plan for the statement's line.
func (t *transformer) plannedAppend(s ast.Stmt) *PlannedAppend {
	line := t.fset.Position(s.Pos()).Line
	for i := range t.opts.Appends {
		if p := &t.opts.Appends[i]; p.File == t.opts.Filename && p.Line == line {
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
	plan := t.plannedAppend(s)
	if plan != nil {
		class = plan.Class
	}
	owned := "true"
	if t.alias[name] {
		owned = "false"
	}
	post = append(post, &ast.ExprStmt{X: t.trackerCall("ObserveAppend", []ast.Expr{
		t.ident(old), t.ident(name), t.stringLiteral(class), pos, t.ident(owned),
	})})
	if plan != nil && plan.RetirePrevious {
		m := "RetireIfReplaced"
		args := []ast.Expr{t.ident(old), t.ident(name), pos}
		if plan.Unconditional {
			m, args = "RetireGeneration", []ast.Expr{t.ident(old), pos}
		}
		post = append(post, &ast.ExprStmt{X: t.trackerCall(m, args)})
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
				for _, lhs := range assignStmt.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok {
						t.globalTracked[ident.Name] = true
					}
				}
			}
		}
	}
}

// addTrackerDecl adds a package-level tracker variable declaration.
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
				Values: []ast.Expr{newTracker},
			},
		},
	}

	// Insert the declaration after the import.
	t.file.Decls = append(t.file.Decls, decl)
}

// transformVarDecl instruments function literals in a package-level
// variable initializer.
func (t *transformer) transformVarDecl(d *ast.GenDecl) {
	t.tracked = map[string]bool{}
	t.alias = map[string]bool{}
	t.weak = map[string]bool{}
	t.returned = map[string]bool{}
	t.planVars = map[string][]PlannedRelease{}
	t.planOwned = map[string]bool{}
	t.planFunc = ""
	t.funcBody = nil
	t.scopes = nil
	t.carried = map[string]bool{}
	t.returnedObj = nil
	t.instrumentFuncLits(d, nil)
}

// transformFuncDecl transforms a function declaration.
func (t *transformer) transformFuncDecl(fn *ast.FuncDecl) {
	if fn.Body == nil {
		return
	}
	t.tracked = map[string]bool{}
	t.alias = map[string]bool{}
	t.weak = map[string]bool{}
	t.returned = returnedIdents(fn.Body)
	t.planVars = map[string][]PlannedRelease{}
	t.planOwned = map[string]bool{}
	t.planFunc = fn.Name.Name
	t.funcBody = fn.Body
	t.scopes = nil
	t.carried = map[string]bool{}
	t.returnedObj = returnedObjects(fn.Body)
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
	t.finishPlan(fn)
	t.emitScopeRelease(fn.Body)

	// If this is the main function, add violation reporting at the end.
	if fn.Name.Name == "main" {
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
	t.rewriteOSExit()
}

// rewriteOSExit routes os.Exit through the report: os.Exit skips deferred
// calls, so a program that exits that way would otherwise never report.
func (t *transformer) rewriteOSExit() {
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
		return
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
		return
	}
	f, err := parser.ParseFile(t.fset, "alloy_exit.go", "package p\nfunc __alloy_exit(code int) { __alloy_report(); "+osName+".Exit(code) }\n", 0)
	if err != nil {
		panic("nativetransform: exit template: " + err.Error())
	}
	t.file.Decls = append(t.file.Decls, f.Decls...)
}

// transformBlockStmt transforms a block statement, instrumenting each
// statement that accesses or allocates tracked storage.
func (t *transformer) transformBlockStmt(block *ast.BlockStmt) *ast.BlockStmt {
	if block == nil {
		return nil
	}

	t.openScope()
	last := t.lastLine(block.List)
	newStmts := t.instrumentStmts(block.List)
	newStmts = t.planBlockEndReleases(newStmts, block)
	if block == t.funcBody {
		// finishPlan and emitScopeRelease close the function scope.
		t.scopes = t.scopes[:len(t.scopes)-1]
	} else if rel := t.closeScope(block.Rbrace, last); len(rel) > 0 {
		newStmts = placeReleases(newStmts, rel)
	}
	block.List = newStmts
	return block
}

// transformClauses instruments the clauses of a switch, type switch or
// select. Each clause body is its own scope. Case expressions and
// communication statements are not statement lists: their function literals
// are instrumented here, receives are handled by rewriteReceives and select
// sends are reported as gaps there. guard is the variable a type switch
// declares in each clause.
func (t *transformer) transformClauses(body *ast.BlockStmt, guard *ast.Ident) {
	if body == nil {
		return
	}
	for i, clause := range body.List {
		var list *[]ast.Stmt
		end := body.Rbrace
		if i+1 < len(body.List) {
			end = body.List[i+1].Pos()
		}
		switch c := clause.(type) {
		case *ast.CaseClause:
			for _, e := range c.List {
				t.noteHeaderAccess(e)
				t.instrumentFuncLits(e, nil)
			}
			list = &c.Body
		case *ast.CommClause:
			if c.Comm != nil {
				t.instrumentFuncLits(c.Comm, nil)
			}
			list = &c.Body
		default:
			t.noteUnsupported(clause, "unrecognised clause: not instrumented")
			continue
		}
		t.openScope()
		t.declare(guard)
		if c, ok := clause.(*ast.CommClause); ok {
			t.declareStmt(c.Comm)
		}
		last := t.lastLine(*list)
		stmts := t.instrumentStmts(*list)
		if rel := t.closeScope(end, last); len(rel) > 0 {
			stmts = placeReleases(stmts, rel)
		}
		*list = stmts
	}
}

// instrumentStmts instruments one statement list.
func (t *transformer) instrumentStmts(list []ast.Stmt) []ast.Stmt {
	var newStmts []ast.Stmt
	for _, stmt := range list {
		planBefore, planAfter := t.planReleases(stmt)
		newStmts = append(newStmts, planBefore...)
		// A release after a terminating statement never runs and would
		// stop the list from being terminating: it goes just before.
		var lastReleases []ast.Stmt
		if len(planAfter) > 0 && isTerminating(stmt, "") {
			lastReleases, planAfter = planAfter, nil
		}
		start := len(newStmts)
		pre, post := t.syncAround(stmt)
		newStmts = append(newStmts, pre...)
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			// Assigning nil to a tracked variable drops the program's own
			// reference: a logical release point, emitted before the
			// assignment while the old value is still observable.
			for _, v := range t.nilAssigned(s) {
				newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("ReleaseValue", []ast.Expr{
					t.ident(v), t.stringLiteral(t.positionString(s.Pos())),
				})})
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
			declPre, _ := t.declareAssign(s)
			newStmts = append(newStmts, declPre...)
			newStmts = append(newStmts, t.transformStmt(s))
			newStmts = append(newStmts, appendPost...)
			newStmts = append(newStmts, slotPost...)
			newStmts = append(newStmts, t.slotRead(s)...)
			t.noteAliases(s)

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
						// Mark this variable as tracked.
						t.tracked[ident.Name] = true
						t.own(ident.Name)
						t.bindPlan(s, ident.Name, t.rhsFor(s, ident))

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
						newStmts = append(newStmts, &ast.ExprStmt{X: call})
						newStmts = append(newStmts, t.ruleStmts(ident.Name)...)
					}
				}
			}
		case *ast.DeclStmt:
			// var x = make(...) / var x = f() binds an allocation like :=.
			t.declareStmt(s)
			newStmts = append(newStmts, t.transformStmt(s))
			newStmts = append(newStmts, t.declAllocations(s)...)
		case *ast.LabeledStmt:
			newStmts = append(newStmts, t.labeledStmts(s)...)
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt,
			*ast.SelectStmt, *ast.BlockStmt:
			// For compound statements, do not emit tracking for the compound
			// statement itself. Instead, recurse into the body and instrument
			// each statement. This ensures that tracking calls are only emitted
			// for accesses that actually execute.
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
				if id, ok := x.(*ast.Ident); ok && (t.tracked[id.Name] || t.globalTracked[id.Name]) {
					newStmts = append(newStmts, &ast.ExprStmt{X: t.trackerCall("ObserveValue", []ast.Expr{
						t.ident(id.Name), t.stringLiteral(t.positionString(rs.Pos())),
					})})
				}
			}
			// Names declared by the header live as long as the statement.
			t.openScope()
			t.declareStmt(s)
			newStmts = append(newStmts, t.transformStmt(s))
			t.closeScope(s.End(), t.fset.Position(s.End()).Line)
		default:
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
			if len(lastReleases) > 0 {
				newStmts = append(newStmts, t.hoistPanicArg(s)...)
				newStmts = append(newStmts, lastReleases...)
				lastReleases = nil
			}
			newStmts = append(newStmts, t.transformStmt(s))
		}
		newStmts = append(newStmts, lastReleases...)
		newStmts = append(newStmts, post...)
		// Keep the instrumentation's own variables in a block, so that a
		// goto over the statement does not jump over a declaration.
		if chunk := newStmts[start:]; declaresTemp(chunk) {
			newStmts = append(newStmts[:start:start], &ast.BlockStmt{List: append([]ast.Stmt{}, chunk...)})
		}
		newStmts = append(newStmts, planAfter...)
	}
	return newStmts
}

// labeledStmts instruments the statement under a label. A label on a loop,
// switch or select stays on that statement so `break L` and `continue L`
// still compile; any other label moves ahead of the instrumentation so that
// `goto L` runs it too.
func (t *transformer) labeledStmts(s *ast.LabeledStmt) []ast.Stmt {
	inner := s.Stmt
	isTarget := s.Label.Obj != nil && t.gotos[s.Label.Obj]
	if rs, ok := inner.(*ast.RangeStmt); ok && isTarget {
		t.noWrap = rs
	}
	out := t.instrumentStmts([]ast.Stmt{inner})
	switch inner.(type) {
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		for i, st := range out {
			if st == inner {
				if isTarget && i > 0 {
					t.noteUnsupported(s, "labeled statement: goto to this label skips the observation before it")
				}
				out[i] = s
				return out
			}
			// A range over a computed channel is wrapped in a block.
			if b, ok := st.(*ast.BlockStmt); ok && len(b.List) > 0 && b.List[len(b.List)-1] == inner {
				b.List[len(b.List)-1] = s
				return out
			}
		}
		t.noteUnsupported(s, "labeled statement: could not keep the label on its loop")
	}
	s.Stmt = &ast.EmptyStmt{Semicolon: s.Colon}
	return append([]ast.Stmt{s}, out...)
}

// planBlockEndReleases emits planned releases whose proposed point is the
// closing brace of this block: the plan for an iteration-scoped allocation
// whose loop body ends in a compound statement (if, switch, nested loop),
// which has no simple final statement to release after. They are placed at
// the end of the block, before a trailing return or branch.
func (t *transformer) planBlockEndReleases(stmts []ast.Stmt, block *ast.BlockStmt) []ast.Stmt {
	if block.Rbrace == token.NoPos {
		return stmts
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
			t.planReport.Released = append(t.planReport.Released, p.Site)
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

// hoistPanicArg evaluates a panic argument that calls something into a
// temporary, so that a release placed before the panic does not precede the
// accesses the call makes.
func (t *transformer) hoistPanicArg(s ast.Stmt) []ast.Stmt {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	c, ok := es.X.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 || !containsCall(c.Args[0]) {
		return nil
	}
	t.panicSeq++
	tmp := fmt.Sprintf("__alloy_panic%d", t.panicSeq)
	arg := c.Args[0]
	c.Args[0] = t.ident(tmp)
	return []ast.Stmt{&ast.AssignStmt{Lhs: []ast.Expr{t.ident(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{arg}}}
}

// lastLine is the last source line of a statement list.
func (t *transformer) lastLine(list []ast.Stmt) int {
	if len(list) == 0 {
		return 0
	}
	return t.fset.Position(list[len(list)-1].End()).Line
}

// placeReleases puts releases at the end of a scope: before a trailing return
// or branch. After any other terminating statement the end of the scope is
// unreachable, and appending there would stop the statement list from being
// terminating ("missing return"), so nothing is added.
func placeReleases(stmts, rel []ast.Stmt) []ast.Stmt {
	if n := len(stmts); n > 0 {
		switch last := stmts[n-1].(type) {
		case *ast.ReturnStmt, *ast.BranchStmt:
			return append(append(append([]ast.Stmt{}, stmts[:n-1]...), rel...), last)
		default:
			if isTerminating(last, "") {
				return stmts
			}
		}
	}
	return append(stmts, rel...)
}

// isTerminating follows the Go specification's "terminating statements";
// label is the label attached to s, if any.
func isTerminating(s ast.Stmt, label string) bool {
	endsTerminating := func(list []ast.Stmt) bool {
		return len(list) > 0 && isTerminating(list[len(list)-1], "")
	}
	clauses := func(body *ast.BlockStmt, needDefault bool) bool {
		hasDefault := false
		for _, c := range body.List {
			var list []ast.Stmt
			switch c := c.(type) {
			case *ast.CaseClause:
				list, hasDefault = c.Body, hasDefault || c.List == nil
			case *ast.CommClause:
				list = c.Body
			}
			fallsThrough := false
			if n := len(list); n > 0 {
				b, ok := list[n-1].(*ast.BranchStmt)
				fallsThrough = ok && b.Tok == token.FALLTHROUGH
			}
			if hasBreak(list, label, true) || !fallsThrough && !endsTerminating(list) {
				return false
			}
		}
		return hasDefault || !needDefault
	}
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.GOTO
	case *ast.ExprStmt:
		c, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := c.Fun.(*ast.Ident)
		return ok && id.Name == "panic"
	case *ast.BlockStmt:
		return endsTerminating(s.List)
	case *ast.IfStmt:
		return s.Else != nil && isTerminating(s.Body, "") && isTerminating(s.Else, "")
	case *ast.ForStmt:
		return s.Cond == nil && !hasBreak(s.Body.List, label, true)
	case *ast.SwitchStmt:
		return clauses(s.Body, true)
	case *ast.TypeSwitchStmt:
		return clauses(s.Body, true)
	case *ast.SelectStmt:
		return clauses(s.Body, false)
	case *ast.LabeledStmt:
		return isTerminating(s.Stmt, s.Label.Name)
	}
	return false
}

// hasBreak reports whether list breaks out of the enclosing statement: an
// unlabeled break not captured by a nested statement, or `break label`.
func hasBreak(list []ast.Stmt, label string, unlabeled bool) bool {
	found := false
	for _, s := range list {
		ast.Inspect(s, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.BranchStmt:
				if n.Tok == token.BREAK && (n.Label == nil && unlabeled || n.Label != nil && n.Label.Name == label) {
					found = true
				}
			case *ast.ForStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.RangeStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.SwitchStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.TypeSwitchStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			case *ast.SelectStmt:
				found = found || hasBreak(n.Body.List, label, false)
				return false
			}
			return !found
		})
	}
	return found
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
	for _, rhs := range assignStmt.Rhs {
		ast.Inspect(rhs, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if ident, ok := n.(*ast.Ident); ok {
				if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
					vars = append(vars, ident.Name)
				}
			}
			return true
		})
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
		return t.transformTypeSwitchStmt(s)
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
	t.noteHeaderStmt(stmt.Init)
	t.noteHeaderAccess(stmt.Cond)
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
	t.noteHeaderStmt(stmt.Init)
	t.noteHeaderAccess(stmt.Cond)
	t.noteHeaderStmt(stmt.Post)
	if stmt.Body != nil {
		t.transformBlockStmt(stmt.Body)
	}
	return stmt
}

// transformRangeStmt transforms a range statement.
func (t *transformer) transformRangeStmt(stmt *ast.RangeStmt) ast.Stmt {
	if stmt.Body == nil {
		return stmt
	}
	t.transformBlockStmt(stmt.Body)
	// Every iteration of a range over a channel is a receive: stamp the
	// channel at the top of each iteration. The operand's type is unknown
	// here and ChanRecv ignores non-channels, so any ranged operand is
	// stamped; a call result is evaluated once into a temporary first.
	var wrap []ast.Stmt
	x := stmt.X
	_, basic := x.(*ast.BasicLit)
	computed := !basic && !isPlainOperand(x)
	if computed && stmt == t.noWrap {
		t.noteUnsupported(stmt, "range over a computed operand under a goto label: channel receives are not stamped")
	} else if computed {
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
	t.noteHeaderStmt(stmt.Init)
	t.noteHeaderAccess(stmt.Tag)
	t.transformClauses(stmt.Body, nil)
	return stmt
}

// transformTypeSwitchStmt transforms a type switch statement. Its case list
// holds types, and the guard only reads an interface value.
func (t *transformer) transformTypeSwitchStmt(stmt *ast.TypeSwitchStmt) ast.Stmt {
	t.noteHeaderStmt(stmt.Init)
	var guard *ast.Ident
	if as, ok := stmt.Assign.(*ast.AssignStmt); ok && len(as.Lhs) == 1 {
		guard, _ = as.Lhs[0].(*ast.Ident)
	}
	t.transformClauses(stmt.Body, guard)
	return stmt
}

// transformSelectStmt transforms a select statement.
func (t *transformer) transformSelectStmt(stmt *ast.SelectStmt) ast.Stmt {
	t.transformClauses(stmt.Body, nil)
	return stmt
}

// noteHeaderStmt reports what an if/for/switch init or post statement does
// that the instrumentation cannot observe there: it has no statement position
// before or after it.
func (t *transformer) noteHeaderStmt(s ast.Stmt) {
	if s == nil {
		return
	}
	effect := false
	switch s := s.(type) {
	case *ast.SendStmt:
		effect = true
	case *ast.ExprStmt:
		if c, ok := s.X.(*ast.CallExpr); ok {
			id, ok := c.Fun.(*ast.Ident)
			key, _ := t.syncMethod(c)
			effect = ok && id.Name == "close" || key != nil
		}
	case *ast.IncDecStmt:
		effect = t.accessesTracked(s)
	case *ast.AssignStmt:
		effect = t.stmtContainsAllocation(s)
	}
	if effect || t.accessesTracked(s) {
		t.noteUnsupported(s, "init or post statement: its synchronization, allocation or access is not observed")
	}
}

// noteHeaderAccess reports a storage access in a condition, tag or case
// expression, which is evaluated where no tracker call can be placed.
func (t *transformer) noteHeaderAccess(e ast.Expr) {
	if e != nil && t.accessesTracked(e) {
		t.noteUnsupported(e, "statement header: storage access in a condition or case expression is not observed")
	}
}

// accessesTracked reports whether n reads or writes through a tracked
// variable or passes one to a call other than len and cap.
func (t *transformer) accessesTracked(n ast.Node) bool {
	found := false
	tracked := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && (t.tracked[id.Name] || t.globalTracked[id.Name]) {
			found = true
		}
	}
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.IndexExpr:
			tracked(n.X)
		case *ast.SelectorExpr:
			tracked(n.X)
		case *ast.StarExpr:
			tracked(n.X)
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "len" || id.Name == "cap") {
				return true
			}
			for _, a := range n.Args {
				tracked(a)
			}
		}
		return !found
	})
	return found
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
func (t *transformer) stmtContainsAllocation(stmt ast.Stmt) bool {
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
		if _, ok := n.(*ast.CompositeLit); ok {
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
			if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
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
				if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.IndexListExpr:
			// Indexing operation like p[0, 1].
			for _, lx := range n.Indices {
				if ident, ok := lx.(*ast.Ident); ok {
					if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
						vars = append(vars, ident.Name)
					}
				}
			}
		case *ast.SelectorExpr:
			// Field access like p.field or pkg.Var.
			if ident, ok := n.X.(*ast.Ident); ok {
				if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.StarExpr:
			// Pointer dereferencing like *p.
			if ident, ok := n.X.(*ast.Ident); ok {
				if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
					vars = append(vars, ident.Name)
				}
			}
		case *ast.CallExpr:
			// Check if any tracked variable is passed as an argument.
			for _, arg := range n.Args {
				if ident, ok := arg.(*ast.Ident); ok {
					if t.tracked[ident.Name] || t.globalTracked[ident.Name] {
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
				if base := t.storageAccessBase(lhs); base != "" && (t.tracked[base] || t.globalTracked[base]) {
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

// emitScopeRelease inserts a ReleaseValue call for each tracked variable
// declared in the block, before the block's terminating statements.
func (t *transformer) emitScopeRelease(block *ast.BlockStmt) {
	if block == nil || len(t.tracked) == 0 {
		return
	}

	// Find the insertion point: before the last statement if it's a
	// return/branch, otherwise at the end.
	releaseStmts := make([]ast.Stmt, 0, len(t.tracked))
	for _, v := range t.sortedTracked() {
		if t.alias[v] || t.returned[v] || t.planOwned[v] {
			continue
		}
		pos := t.positionString(block.End())
		call := t.trackerCall("ReleaseValue", []ast.Expr{
			t.ident(v),
			t.stringLiteral(pos),
		})
		releaseStmts = append(releaseStmts, &ast.ExprStmt{X: call})
	}

	if len(releaseStmts) > 0 {
		block.List = placeReleases(block.List, releaseStmts)
	}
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
		// A weak name may hold storage nobody registered: only an access
		// to tracked storage is evidence.
		if id, ok := args[0].(*ast.Ident); ok && t.weak[id.Name] {
			method = "ObserveValue"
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
		if ok && ok2 && rhs.Name == "nil" && !t.weak[id.Name] && (t.tracked[id.Name] || t.globalTracked[id.Name]) {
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
		t.carried[name] = true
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
		if sid, ok := src.(*ast.Ident); ok && (t.tracked[sid.Name] || t.globalTracked[sid.Name]) {
			t.tracked[id.Name] = true
			t.alias[id.Name] = true
			if t.weak[sid.Name] {
				t.weak[id.Name] = true
			}
		}
	}
}

// instrumentFuncLits instruments the bodies of the outermost function
// literals in n. It does not descend into nested statement lists or labeled
// statements: those are instrumented by their own pass, and a second visit
// would stamp every synchronization twice.
func (t *transformer) instrumentFuncLits(n ast.Node, done func(*ast.FuncLit)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt, *ast.LabeledStmt:
			return false
		case *ast.FuncLit:
			t.openScope()
			for _, fields := range []*ast.FieldList{n.Type.Params, n.Type.Results} {
				if fields == nil {
					continue
				}
				for _, f := range fields.List {
					for _, nm := range f.Names {
						t.declare(nm)
						// Parameters borrow the caller's storage.
						if fields == n.Type.Params && nm.Name != "_" && !noStorageType(f.Type) {
							t.tracked[nm.Name], t.alias[nm.Name] = true, true
						}
					}
				}
			}
			t.transformBlockStmt(n.Body)
			// Parameters are aliases: nothing to release, only restore.
			t.closeScope(n.End(), t.fset.Position(n.End()).Line)
			if done != nil {
				done(n)
			}
			return false
		}
		return true
	})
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
	t.instrumentFuncLits(stmt, func(lit *ast.FuncLit) {
		if g, isGo := stmt.(*ast.GoStmt); isGo && g.Call.Fun == lit && spawn != "" {
			lit.Body.List = append([]ast.Stmt{call("GoStart", t.ident(spawn))}, lit.Body.List...)
		}
	})

	// Ownership transfer: handing a tracked value to another goroutine or
	// over a channel is an access of its storage at that point, so a
	// transfer of a released value is caught as access-after-release.
	transferred := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok && (t.tracked[id.Name] || t.globalTracked[id.Name]) {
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
		if id, ok := s.Call.Fun.(*ast.Ident); ok && id.Name == "close" && len(s.Call.Args) == 1 {
			// Registered after the deferred close, so it stamps first.
			post = append(post, &ast.DeferStmt{Call: t.trackerCall("ChanClose", []ast.Expr{chanKey(&s.Call.Args[0]), pos}).(*ast.CallExpr)})
		}
		if key, m := t.syncMethod(s.Call); key != nil && (m == "Wait" || m == "Lock" || m == "RLock") {
			t.noteUnsupported(s, "deferred "+m+": synchronization not tracked")
		} else if key != nil {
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
// send is reported as a gap at run time.
func (t *transformer) rewriteReceives() {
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
			c.Replace(&ast.CallExpr{
				Fun: &ast.SelectorExpr{X: t.ident("nativeshadow"), Sel: t.ident(fn)},
				Args: []ast.Expr{t.ident(t.opts.TrackerVar), n.X,
					t.stringLiteral(t.positionString(n.Pos()))},
			})
		}
		return true
	}, nil)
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
// It supports only a call of a top-level function declared in this file
// (not shadowed by a tracked variable) whose arguments are literals,
// tracked variables or channel variables. Anything else (method calls, function values,
// computed arguments) is declined: it returns the reason and leaves the
// statement untouched so the caller records a coverage gap.
func (t *transformer) lowerNamedGo(g *ast.GoStmt) string {
	fn, ok := g.Call.Fun.(*ast.Ident)
	if !ok {
		return "not a plain function name"
	}
	if t.tracked[fn.Name] || t.globalTracked[fn.Name] || !t.topLevelFunc(fn.Name) {
		return "not a top-level function of this file"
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
			case t.tracked[e.Name] || t.globalTracked[e.Name] || t.chanVars[e.Name]:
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
// the file being transformed.
func (t *transformer) topLevelFunc(name string) bool {
	for _, d := range t.file.Decls {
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
	t.unsupported = append(t.unsupported, t.positionString(n.Pos())+": "+what)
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
			if at, isSlice := vs.Type.(*ast.ArrayType); isSlice && at.Len == nil {
				for _, name := range vs.Names {
					if name.Name != "_" {
						t.tracked[name.Name] = true
					}
				}
			}
			continue
		}
		if !ok || len(vs.Values) != len(vs.Names) {
			continue
		}
		for i, name := range vs.Names {
			if name.Name == "_" || !t.exprAllocates(vs.Values[i]) {
				continue
			}
			t.tracked[name.Name] = true
			t.own(name.Name)
			t.bindPlan(vs, name.Name, vs.Values[i])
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
			out = append(out, &ast.ExprStmt{X: t.trackerCall("Allocate", []ast.Expr{site, pos, t.ident(name.Name)})})
			out = append(out, t.ruleStmts(name.Name)...)
		}
	}
	return out
}

// exprAllocates reports whether e is, or directly calls, an allocation.
func (t *transformer) exprAllocates(e ast.Expr) bool {
	return t.stmtContainsAllocation(&ast.ExprStmt{X: e})
}

// collectAllocFuncs finds functions that return storage they allocate:
// a returned make/new/literal, or a returned local assigned from one.
func (t *transformer) collectAllocFuncs() {
	t.allocFuncs = map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, d := range t.file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || t.allocFuncs[fn.Name.Name] {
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

// returnedIdents lists identifiers returned directly by body (not by
// nested function literals).
func returnedIdents(body *ast.BlockStmt) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				if id, ok := r.(*ast.Ident); ok {
					out[id.Name] = true
				}
			}
		}
		return true
	})
	return out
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
		if id, ok := a.(*ast.Ident); ok && (t.tracked[id.Name] || t.globalTracked[id.Name]) {
			t.noteUnsupported(s, "identity propagation through call result assigned to "+lhs+" not tracked (argument "+id.Name+")")
			return
		}
	}
}

// indexPlan selects this file's plan entries by allocation line.
func (t *transformer) indexPlan() {
	t.planByAlloc = map[int][]PlannedRelease{}
	t.planDone = map[PlannedRelease]bool{}
	t.planGapSeen = map[PlannedRelease]bool{}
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
			st, en := t.fset.Position(span.Pos()), t.fset.Position(span.End())
			if en.Line == st.Line && (p.AllocCol < st.Column || p.AllocCol >= en.Column) {
				continue // another allocation statement on the same line
			}
		}
		if p.AllocFunc != "" && p.ReleaseFunc != "" && p.AllocFunc != p.ReleaseFunc {
			t.planGap(p, "release lies in a different function ("+p.ReleaseFunc+") than the allocation")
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
	t.planReport.Unvalidated = append(t.planReport.Unvalidated, p.Site)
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
	}
	start := t.fset.Position(stmt.Pos()).Line
	end := t.fset.Position(stmt.End()).Line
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
			t.planReport.Released = append(t.planReport.Released, p.Site)
			rel := &ast.ExprStmt{X: t.trackerCall("ReleaseValue", []ast.Expr{
				t.ident(v), t.stringLiteral(t.positionString(stmt.Pos())),
			})}
			if t.opts.PlanMutate == "before" {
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

// plannedSlot finds the slot plan for an assignment's line.
func (t *transformer) plannedSlot(s *ast.AssignStmt) *PlannedSlot {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil
	}
	if _, ok := s.Lhs[0].(*ast.IndexExpr); !ok {
		return nil
	}
	line := t.fset.Position(s.Pos()).Line
	for i := range t.opts.Slots {
		if p := &t.opts.Slots[i]; p.File == t.opts.Filename && p.Line == line {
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
