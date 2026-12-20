package reuse

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"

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
//	var d []byte
//	{
//		alloyN := N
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
			if !ok || !isBuiltin(info, call.Fun, "make") || len(call.Args) != 2 || !isByteSlice(info.TypeOf(call)) {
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

			nName, oldName := fresh("alloyN"), fresh("alloyOld")
			var b strings.Builder
			fmt.Fprintf(&b, "var %s []byte\n{\n%s := %s\nvar %s []byte\n", rid.Name, nName, text(call.Args[1]), oldName)
			// The peek must not panic where the store would panic later:
			// a nil link of the container chain is left to the store.
			guard := ""
			for _, g := range nilGuards(info, ie.X, text) {
				guard += g + " && "
			}
			fmt.Fprintf(&b, "if %suint(%s) < uint(len(%s)) {\n%s = %s[%s]\n}\n", guard, text(ie.Index), container, oldName, container, text(ie.Index))
			fmt.Fprintf(&b, "if %s >= 0 && cap(%s) > 0 && %s <= cap(%s) && cap(%s) <= %s {\n%s = %s[:%s:%s]\n", nName, oldName, nName, oldName, oldName, constName, rid.Name, oldName, nName, nName)
			if !fullOverwrite {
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
// reported store.
func (a *analyzer) slotPlanFor(fset *token.FileSet, as *ast.AssignStmt) (Site, *slotgen.Site) {
	p := fset.Position(as.Pos())
	site := Site{Position: fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column), Kind: "slot", Engine: "plan"}
	var matched []*slotgen.Site
	for i := range a.opts.Slots.Sites {
		s := &a.opts.Slots.Sites[i]
		if file, line, _, ok := splitPosition(s.Position); ok && file == p.Filename && line == p.Line && s.Op == "replace" {
			matched = append(matched, s)
		}
	}
	switch len(matched) {
	case 0:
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
		if overwritesAll(info, s, obj, length, text) {
			full = true
			continue
		}
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			return false, "a statement between the allocation and the store is not a call"
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok {
			return false, "a statement between the allocation and the store is not a call"
		}
		if strings.Contains(text(call), container) {
			return false, "a statement between the allocation and the store reads the container"
		}
		for _, arg := range call.Args {
			if id, ok := arg.(*ast.Ident); ok && info.Uses[id] == obj {
				continue
			}
			if t, ok := basic(info.TypeOf(arg)); ok && t.Info()&types.IsString == 0 {
				if _, isIdent := arg.(*ast.Ident); isIdent || info.Types[arg].Value != nil {
					continue // evaluating a variable or constant cannot panic
				}
				if lc, isCall := arg.(*ast.CallExpr); isCall && len(lc.Args) == 1 && (isBuiltin(info, lc.Fun, "len") || isBuiltin(info, lc.Fun, "cap")) {
					if id, isID := lc.Args[0].(*ast.Ident); isID && info.Uses[id] != nil {
						continue // len of a variable cannot panic
					}
				}
			}
			return false, "a call between the allocation and the store passes something other than the new value or a number"
		}
		if fn := calleeFunc(info, call.Fun); fn != nil {
			if a.mayReadContainer(fn, container, map[*types.Func]bool{}) {
				return false, "a callee between the allocation and the store may read the container"
			}
			if !a.cannotPanic(fn, map[*types.Func]bool{}) {
				return false, "a callee between the allocation and the store may panic, and the previous value would already be overwritten"
			}
		} else if !isBuiltin(info, call.Fun, "copy") {
			return false, "a call between the allocation and the store has no known callee"
		}
		other = true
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

// cannotPanic reports whether fn, and everything it calls, can be shown by
// its syntax to run without a Go panic: no indexing other than the key of
// a range over the same variable, no slicing, dereference, type assertion,
// division, shift, conversion to an array, closure or call to code without a
// body. Everything else is assumed to be able to panic.
func (a *analyzer) cannotPanic(fn *types.Func, seen map[*types.Func]bool) bool {
	if seen[fn] {
		return true
	}
	seen[fn] = true
	d := a.decls[fn]
	if d == nil || d.decl.Body == nil {
		return false
	}
	info := d.pkg.TypesInfo
	ok := true
	// rangeKeys holds the (slice, key) object pairs of the enclosing range
	// statements whose key and ranged variable are plain variables.
	type pair struct{ x, k types.Object }
	var rangeKeys []pair
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if !ok || n == nil {
			return false
		}
		switch x := n.(type) {
		case *ast.RangeStmt:
			xi, _ := x.X.(*ast.Ident)
			ki, _ := x.Key.(*ast.Ident)
			switch info.TypeOf(x.X).Underlying().(type) {
			case *types.Slice, *types.Array, *types.Basic:
			default:
				ok = false // map, channel, function or pointer range
				return false
			}
			assigned := false
			if xi != nil && ki != nil && x.Tok == token.DEFINE {
				ast.Inspect(x.Body, func(m ast.Node) bool {
					switch y := m.(type) {
					case *ast.AssignStmt:
						for _, l := range y.Lhs {
							if id, isID := l.(*ast.Ident); isID && (info.Uses[id] == info.Uses[xi] || info.Uses[id] == info.Defs[ki]) {
								assigned = true
							}
						}
					case *ast.IncDecStmt:
						if id, isID := y.X.(*ast.Ident); isID && (info.Uses[id] == info.Uses[xi] || info.Uses[id] == info.Defs[ki]) {
							assigned = true
						}
					case *ast.UnaryExpr:
						if y.Op == token.AND {
							assigned = true
						}
					}
					return true
				})
			}
			ast.Inspect(x.X, visit)
			if x.Key != nil {
				ast.Inspect(x.Key, visit)
			}
			if x.Value != nil {
				ast.Inspect(x.Value, visit)
			}
			pushed := false
			if xi != nil && ki != nil && x.Tok == token.DEFINE && !assigned {
				if _, isStr := info.TypeOf(x.X).Underlying().(*types.Basic); !isStr {
					rangeKeys = append(rangeKeys, pair{info.Uses[xi], info.Defs[ki]})
					pushed = true
				}
			}
			ast.Inspect(x.Body, visit)
			if pushed {
				rangeKeys = rangeKeys[:len(rangeKeys)-1]
			}
			return false
		case *ast.ForStmt:
			// for i := <constant >= 0>; ... && i < len(x) && ...; i++ { x[i] }
			var xo, ko types.Object
			init, _ := x.Init.(*ast.AssignStmt)
			post, _ := x.Post.(*ast.IncDecStmt)
			if init != nil && init.Tok == token.DEFINE && len(init.Lhs) == 1 && len(init.Rhs) == 1 && post != nil && post.Tok == token.INC {
				ki, _ := init.Lhs[0].(*ast.Ident)
				pi, _ := post.X.(*ast.Ident)
				tv := info.Types[init.Rhs[0]]
				if ki != nil && pi != nil && info.Defs[ki] != nil && info.Defs[ki] == info.Uses[pi] && tv.Value != nil && constant.Sign(tv.Value) >= 0 {
					var conj func(e ast.Expr)
					conj = func(e ast.Expr) {
						switch c := e.(type) {
						case *ast.ParenExpr:
							conj(c.X)
						case *ast.BinaryExpr:
							if c.Op == token.LAND {
								conj(c.X)
								conj(c.Y)
							} else if c.Op == token.LSS {
								l, _ := c.X.(*ast.Ident)
								lc, _ := c.Y.(*ast.CallExpr)
								if l != nil && lc != nil && info.Uses[l] == info.Defs[ki] && len(lc.Args) == 1 && isBuiltin(info, lc.Fun, "len") {
									if xi, _ := lc.Args[0].(*ast.Ident); xi != nil {
										if _, isSlice := info.TypeOf(xi).Underlying().(*types.Slice); isSlice {
											xo, ko = info.Uses[xi], info.Defs[ki]
										}
									}
								}
							}
						}
					}
					if x.Cond != nil {
						conj(x.Cond)
					}
				}
			}
			assigned := false
			if xo != nil {
				ast.Inspect(x.Body, func(m ast.Node) bool {
					switch y := m.(type) {
					case *ast.AssignStmt:
						for _, l := range y.Lhs {
							if id, isID := l.(*ast.Ident); isID && (info.Uses[id] == xo || info.Uses[id] == ko) {
								assigned = true
							}
						}
					case *ast.IncDecStmt:
						if id, isID := y.X.(*ast.Ident); isID && (info.Uses[id] == xo || info.Uses[id] == ko) {
							assigned = true
						}
					case *ast.UnaryExpr:
						if y.Op == token.AND {
							assigned = true
						}
					case *ast.FuncLit:
						assigned = true
					}
					return true
				})
			}
			for _, part := range []ast.Node{x.Init, x.Cond, x.Post} {
				if part != nil {
					ast.Inspect(part, visit)
				}
			}
			pushed := xo != nil && !assigned
			if pushed {
				rangeKeys = append(rangeKeys, pair{xo, ko})
			}
			ast.Inspect(x.Body, visit)
			if pushed {
				rangeKeys = rangeKeys[:len(rangeKeys)-1]
			}
			return false
		case *ast.IndexExpr:
			xi, _ := x.X.(*ast.Ident)
			ki, _ := x.Index.(*ast.Ident)
			safe := false
			if xi != nil && ki != nil {
				for _, p := range rangeKeys {
					if p.x == info.Uses[xi] && p.k == info.Uses[ki] {
						safe = true
					}
				}
			}
			if !safe {
				ok = false
			}
		case *ast.SliceExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.FuncLit, *ast.GoStmt, *ast.DeferStmt, *ast.SendStmt, *ast.SelectStmt, *ast.IndexListExpr:
			ok = false
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				ok = false
			}
		case *ast.SelectorExpr:
			if sel, isSel := info.Selections[x]; isSel {
				if _, isPtr := info.TypeOf(x.X).Underlying().(*types.Pointer); isPtr && sel.Kind() == types.FieldVal {
					ok = false // a nil pointer would panic
				}
			}
		case *ast.BinaryExpr:
			switch x.Op {
			case token.QUO, token.REM, token.SHL, token.SHR:
				if tv := info.Types[x.Y]; tv.Value == nil || constant.Sign(tv.Value) <= 0 {
					if x.Op == token.QUO || x.Op == token.REM || tv.Value == nil {
						ok = false
					}
				}
			}
		case *ast.AssignStmt:
			if x.Tok == token.QUO_ASSIGN || x.Tok == token.REM_ASSIGN || x.Tok == token.SHL_ASSIGN || x.Tok == token.SHR_ASSIGN {
				if tv := info.Types[x.Rhs[0]]; tv.Value == nil || constant.Sign(tv.Value) <= 0 {
					ok = false
				}
			}
		case *ast.CallExpr:
			if tv, isType := info.Types[x.Fun]; isType && tv.IsType() {
				switch tv.Type.Underlying().(type) {
				case *types.Array, *types.Pointer:
					ok = false
				}
				break
			}
			if id, isID := x.Fun.(*ast.Ident); isID {
				if _, isB := info.Uses[id].(*types.Builtin); isB {
					switch id.Name {
					case "len", "cap", "copy", "min", "max":
					default:
						ok = false
					}
					break
				}
			}
			callee := calleeFunc(info, x.Fun)
			if callee == nil || !a.cannotPanic(callee, seen) {
				ok = false
			}
		}
		return ok
	}
	ast.Inspect(d.decl.Body, visit)
	return ok
}
