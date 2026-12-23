package reuse

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/slotgen"
)

// slotSites rewrites fresh values stored into persistent container slots
// (issue #76).
//
//	d := make([]byte, N)
//	copy(d, in)            // or other statements that only touch d
//	c.slots[i] = d
//
// becomes, when the slot analysis finds the store eligible,
//
//	alloyN := N
//	var d []byte
//	{
//		var alloyOld []byte
//		if c != nil && uint(i) < uint(len(c.slots)) { alloyOld = c.slots[i] }
//		if alloyN >= 0 && cap(alloyOld) > 0 && alloyN <= cap(alloyOld) && cap(alloyOld) <= Max {
//			d = alloyOld[:alloyN:alloyN]   // the slot's previous storage, capacity as a fresh make
//			clear(d)                // unless every byte is overwritten by the copy
//		} else {
//			d = make([]byte, alloyN)
//		}
//	}
//
// The bounds check and the nil guards keep the original panic order: an
// index or container that would panic at the store still panics there,
// after the statements in between. The statements in between must not be
// able to panic themselves, because the previous storage is already
// overwritten when they run and a recovered panic would leave the slot
// corrupt; the capacity is cut to the length so a reader that reslices
// past len panics as it did with a fresh make. The
// previous value is dead by the analysis (no reader returns, retains,
// publishes or still uses it, nothing runs concurrently, capacity is never
// observed), so writing into it is invisible.
func (a *analyzer) slotSites(pkg *packages.Package, fd *ast.FuncDecl, fresh func(string) string, constName string,
	text func(ast.Node) string, edits *[]edit, needConst *bool) []Site {
	fset, info := pkg.Fset, pkg.TypesInfo
	var out []Site
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		blk, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for si, st := range blk.List {
			as, ok := st.(*ast.AssignStmt)
			if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
				continue
			}
			ie, ok := as.Lhs[0].(*ast.IndexExpr)
			if !ok {
				continue
			}
			site, plan := a.slotPlanFor(fset, as)
			if plan == nil && site.Reason == "" {
				continue // not a store the analysis reported
			}
			rid, ok := as.Rhs[0].(*ast.Ident)
			site.Function = fd.Name.Name
			if sw := a.opts.Slots.Switch; sw == nil || sw.State != slotgen.StateUnsafe {
				if ok {
					site.Var = rid.Name
				}
				site.Reason = slotgen.StrategyDisabled + ": slot reuse is switched off"
				if sw != nil {
					site.Reason += ", see " + sw.See
				}
				out = append(out, site)
				continue
			}
			if !ok {
				site.Reason = "the stored value is not a plain variable"
				out = append(out, site)
				continue
			}
			site.Var = rid.Name
			if site.Reason != "" {
				out = append(out, site)
				continue
			}
			obj := info.Uses[rid]
			// The fresh allocation is declared earlier in the same block.
			mi := -1
			for j := si - 1; j >= 0; j-- {
				if d, ok := blk.List[j].(*ast.AssignStmt); ok && d.Tok == token.DEFINE && len(d.Lhs) == 1 {
					if id, ok := d.Lhs[0].(*ast.Ident); ok && info.Defs[id] == obj {
						mi = j
						break
					}
				}
			}
			if mi < 0 {
				site.Reason = "the stored value is not allocated by a make in the same block"
				out = append(out, site)
				continue
			}
			mk := blk.List[mi].(*ast.AssignStmt)
			call, ok := mk.Rhs[0].(*ast.CallExpr)
			if !ok || !isBuiltin(info, call.Fun, "make") || len(call.Args) != 2 || !isPlainByteSlice(info.TypeOf(call)) {
				site.Reason = "the allocation is not make([]byte, n)"
				out = append(out, site)
				continue
			}
			pos := fset.Position(call.Lparen)
			site.Position = fmt.Sprintf("%s:%d:%d", pos.Filename, pos.Line, pos.Column)
			if b, ok := basic(info.TypeOf(call.Args[1])); !ok || !retainableLengthKind(b.Kind()) {
				site.Reason = "length expression is not of type int, int32, int64, uint, uint32 or uint64"
				out = append(out, site)
				continue
			}
			if !simpleExpr(call.Args[1]) {
				site.Reason = "length expression is not a side-effect-free variable, constant or len of one"
				out = append(out, site)
				continue
			}
			idx, ok := ie.Index.(*ast.Ident)
			if lit, isLit := ie.Index.(*ast.BasicLit); !ok && !(isLit && lit.Kind == token.INT) {
				site.Reason = "the slot index is not a variable or constant"
				out = append(out, site)
				continue
			}
			if ok {
				if v, isVar := info.Uses[idx].(*types.Var); !isVar || v.IsField() || v.Parent() == nil || v.Parent() == types.Universe || v.Parent() == pkg.Types.Scope() {
					site.Reason = "the slot index is not a local variable"
					out = append(out, site)
					continue
				}
			}
			if !simpleContainer(ie.X) {
				site.Reason = "the container expression is not a plain selector chain"
				out = append(out, site)
				continue
			}
			container := text(ie.X)
			fullOverwrite, why := a.slotBetween(pkg, blk.List[mi+1:si], obj, call.Args[1], container, text)
			if why != "" {
				site.Reason = why
				out = append(out, site)
				continue
			}

			if a.stackKept(info, fset, call.Pos(), call.End(), call.Args[1]) {
				site.Reason = stackKeptReason
				out = append(out, site)
				continue
			}

			if !fullOverwrite && !hasClear(pkg, fd) {
				site.Reason = noClearReason
				out = append(out, site)
				continue
			}

			nName, oldName := fresh("alloyN"), fresh("alloyOld")
			var b strings.Builder
			// The length is evaluated before the new variable is declared: it may
			// name an outer variable that the new one shadows.
			fmt.Fprintf(&b, "%s\nvar %s []byte\n{\nvar %s []byte\n", lengthDecl(info, nName, call.Args[1], text), rid.Name, oldName)
			// The peek must not panic where the store would panic later:
			// a nil link of the container chain is left to the store.
			guard := ""
			for _, g := range nilGuards(info, ie.X, text) {
				guard += g + " && "
			}
			fmt.Fprintf(&b, "if %suint(%s) < uint(len(%s)) {\n%s = %s[%s]\n}\n", guard, text(ie.Index), container, oldName, container, text(ie.Index))
			fmt.Fprintf(&b, "if %s >= 0 && cap(%s) > 0 && %s <= cap(%s) && cap(%s) <= %s {\n%s = %s[:%s:%s]\n", nName, oldName, nName, oldName, oldName, constName, rid.Name, oldName, nName, nName)
			if !fullOverwrite && a.opts.FaultSeed != FaultNoZero {
				fmt.Fprintf(&b, "clear(%s)\n", rid.Name)
			} else {
				site.ClearElided = true
			}
			fmt.Fprintf(&b, "} else {\n%s = make([]byte, %s)\n}\n}", rid.Name, nName)
			*edits = append(*edits, edit{fset.Position(mk.Pos()).Offset, fset.Position(mk.End()).Offset, b.String()})
			*needConst = true
			site.Transformed = true
			out = append(out, site)
		}
		return true
	})
	return out
}

// slotPlanFor matches a store statement against the slot analysis. It
// returns the site (with its rejection reason when the analysis declined)
// and the eligible analysis site, or neither when the statement is not a
// reported store. The join anchor is the index bracket, not the
// assignment: slotgen reports f.g.Position(*ssa.Store), whose Pos is the
// IndexAddr position, i.e. ast.IndexExpr.Lbrack. The position as text is not
// enough: a //line directive can give a store that the analysis never saw the
// position of one that it accepts. So the instruction must come from this very
// bracket.
func (a *analyzer) slotPlanFor(fset *token.FileSet, as *ast.AssignStmt) (Site, *slotgen.Site) {
	p := fset.Position(as.Pos())
	site := Site{Position: fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column), Kind: "slot", Engine: "plan"}
	anchor := as.Pos()
	if ie, ok := as.Lhs[0].(*ast.IndexExpr); ok {
		anchor = ie.Lbrack
	}
	want := allocid.FromTokenPosition(fset.Position(anchor), "", "", "", 0)
	var matched []*slotgen.Site
	unseen := false
	for i := range a.opts.Slots.Sites {
		s := &a.opts.Slots.Sites[i]
		if s.Op != "replace" {
			continue
		}
		// A site without a column cannot be told apart from
		// another store on the line: it does not match.
		if id, ok := allocid.ParsePositionString(s.Position); ok && id.Column != 0 && want.SameStaticSite(id) {
			if s.Store == nil || s.Store.Pos() != anchor {
				unseen = true
				continue
			}
			matched = append(matched, s)
		}
	}
	switch len(matched) {
	case 0:
		if unseen {
			site.Reason = "store_not_analysed: the analysis reports another store at this position"
		}
		return site, nil
	case 1:
	default:
		site.Reason = "several slot stores on one line"
		return site, nil
	}
	s := matched[0]
	site.PlanID = s.ID
	for _, e := range s.Eligible {
		if e == slotgen.SlotReuse {
			return site, s
		}
	}
	if a.opts.FaultSeed == FaultForceSlot {
		return site, s
	}
	code := "not eligible"
	if len(s.Blockers) > 0 {
		var codes []string
		for _, b := range s.Blockers {
			codes = append(codes, b.Code)
		}
		code = strings.Join(codes, ", ")
	}
	site.Reason = "slot analysis declines per-slot reuse: " + code
	return site, nil
}

// slotBetween validates the statements between the make and the store: they
// may only be the full overwriting copy or calls that touch the new value
// through basic-typed arguments and cannot read the container. It reports
// whether the new value is completely overwritten (so zeroing is elided).
func (a *analyzer) slotBetween(pkg *packages.Package, stmts []ast.Stmt, obj types.Object, length ast.Expr, container string, text func(ast.Node) string) (bool, string) {
	info := pkg.TypesInfo
	full := false
	other := false
	for _, s := range stmts {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			return false, "a statement between the allocation and the store is not a call"
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok {
			return false, "a statement between the allocation and the store is not a call"
		}
		// Only the builtin copy between plain variables is known not to
		// panic. The previous storage is already overwritten when the
		// statement runs, so a call that may panic (and be recovered)
		// would leave the slot corrupt; every other call declines.
		if isBuiltin(info, call.Fun, "copy") && len(call.Args) == 2 {
			plain := true
			for _, arg := range call.Args {
				if _, isIdent := arg.(*ast.Ident); !isIdent {
					plain = false
				}
			}
			if dst, _ := call.Args[0].(*ast.Ident); plain && info.Uses[dst] != obj {
				// The rewrite looks the slot up at the allocation. A copy into
				// anything else can change which one the store names.
				return false, "slot_may_move: a copy between the allocation and the store writes to something other than the new value"
			}
			if plain {
				if overwritesAll(info, s, obj, length) {
					full = true
				} else {
					other = true
				}
				continue
			}
		}
		if strings.Contains(text(call), container) {
			return false, "a statement between the allocation and the store reads the container"
		}
		if fn := calleeFunc(info, call.Fun); fn != nil && a.mayReadContainer(fn, container, map[*types.Func]bool{}) {
			return false, "a callee between the allocation and the store may read the container"
		}
		return false, "a statement between the allocation and the store may panic (only copy between variables is accepted), and the previous value would already be overwritten"
	}
	if other {
		full = false
	}
	return full, ""
}

// mayReadContainer reports whether fn (or anything it calls with a known
// body) mentions the container's last selector, so it might read the
// previous value of a slot while the new one is being filled.
func (a *analyzer) mayReadContainer(fn *types.Func, container string, seen map[*types.Func]bool) bool {
	if seen[fn] {
		return false
	}
	seen[fn] = true
	d := a.decls[fn]
	if d == nil {
		return true // no body: unknown
	}
	field := container
	if i := strings.LastIndex(container, "."); i >= 0 {
		field = container[i+1:]
	}
	found := false
	ast.Inspect(d.decl.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if x.Name == field {
				found = true
			}
		case *ast.CallExpr:
			if callee := calleeFunc(d.pkg.TypesInfo, x.Fun); callee != nil && a.mayReadContainer(callee, container, seen) {
				found = true
			}
		}
		return !found
	})
	return found
}

func simpleExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.CallExpr:
		id, ok := x.Fun.(*ast.Ident)
		return ok && id.Name == "len" && len(x.Args) == 1 && simpleExpr(x.Args[0])
	case *ast.BinaryExpr:
		return simpleExpr(x.X) && simpleExpr(x.Y)
	case *ast.ParenExpr:
		return simpleExpr(x.X)
	}
	return false
}

func simpleContainer(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return simpleContainer(x.X)
	case *ast.StarExpr:
		return simpleContainer(x.X)
	case *ast.ParenExpr:
		return simpleContainer(x.X)
	}
	return false
}

// nilGuards returns, for each pointer dereferenced while evaluating the
// container expression, a condition that holds when the dereference is safe.
func nilGuards(info *types.Info, e ast.Expr, text func(ast.Node) string) []string {
	var out []string
	isPtr := func(x ast.Expr) bool {
		_, ok := info.TypeOf(x).Underlying().(*types.Pointer)
		return ok
	}
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			walk(x.X)
			if isPtr(x.X) {
				out = append(out, text(x.X)+" != nil")
			}
			// Promoted fields through embedded pointers dereference each
			// pointer on the way: guard every link of the path.
			if sel, ok := info.Selections[x]; ok && len(sel.Index()) > 1 {
				t := sel.Recv()
				expr := text(x.X)
				for _, ix := range sel.Index()[:len(sel.Index())-1] {
					if pt, ok := t.Underlying().(*types.Pointer); ok {
						t = pt.Elem()
					}
					st, ok := t.Underlying().(*types.Struct)
					if !ok {
						break
					}
					f := st.Field(ix)
					expr += "." + f.Name()
					t = f.Type()
					if _, isPtr := t.Underlying().(*types.Pointer); isPtr {
						out = append(out, expr+" != nil")
					}
				}
			}
		case *ast.StarExpr:
			walk(x.X)
			out = append(out, text(x.X)+" != nil")
		case *ast.ParenExpr:
			walk(x.X)
		}
	}
	walk(e)
	return out
}
