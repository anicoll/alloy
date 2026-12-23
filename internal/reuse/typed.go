package reuse

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	goversion "go/version"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/summary"
)

// typedSites rewrites typed allocations in a loop body (issue #78).
//
//	for ... {
//		r := &T{...}          // or new(T), or `var r T`
//		decode(r); use(r)
//	}
//
// becomes
//
//	var alloyRec, alloyZero T
//	for ... {
//		alloyRec = T{...}     // the whole value, every iteration
//		r := &alloyRec
//		decode(r); use(r)
//		alloyRec = alloyZero  // and before every continue of this loop
//	}
//
// The reset is an assignment of the original literal (or the zero value), so
// every field, including every reference, is replaced exactly as a fresh
// allocation would have it; no field of the previous iteration can be seen.
// Slice fields whose only uses are length, range and element access keep
// their backing array, cleared over its whole capacity when the iteration
// ends. `items := make([]T, n)` of a pointer-containing T becomes one
// retained backing array, its used part cleared when the iteration ends and
// capped to length with a full slice expression so capacity stays what make
// would give.
//
// Retention contract (RT-001): between iterations the retained storage holds
// nothing of the previous one. It is cleared at the end of the body and
// before every continue of this loop. break, return, panic and a jump to an
// outer loop need nothing: the hoisted variables are dead on those paths, so
// the collector does not scan them (goto is declined). Within an iteration
// the storage may be kept after its last use, until the iteration ends.
//
// The plan rejects a reference that reaches the next iteration, but not one
// still read after this one: by the post statement, which runs after the
// clear (so only none, ident++ and ident-- are accepted), or after a break,
// where the object must be left as it is (so nothing writes to the storage
// once the loop is over).
//
// The reclamation plan decides lifetime; this function owns only the
// structural conditions and the reset.
func (a *analyzer) typedSites(pkg *packages.Package, fd *ast.FuncDecl, loop ast.Stmt, label string, body *ast.BlockStmt, insertAt int,
	declined string, reentry func() string, fresh func(string) string, text func(ast.Node) string, edits *[]edit) []Site {
	fset, info := pkg.Fset, pkg.TypesInfo
	var out []Site
	var hoist, post strings.Builder
	afterAt := fset.Position(loop.End()).Offset
	canPost := true
	if f, ok := loop.(*ast.ForStmt); ok && f.Cond == nil {
		canPost = false // an infinite loop is a terminating statement: nothing may follow it
	}
	// release holds, per transformed site, the code that drops the
	// iteration's references and the offset after which it applies.
	type release struct {
		after token.Pos
		code  string
	}
	var releases []release
	posOf := func(n ast.Node) string {
		p := fset.Position(n.Pos())
		return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
	}
	for i, st := range body.List {
		var (
			id         *ast.Ident
			from, to   token.Pos
			anchor     token.Pos // where the analyser anchors the allocation
			shape      string
			typeText   string
			lit        string // the literal to assign each iteration
			ptrForm    bool   // the variable is a pointer to the storage
			lengthExpr ast.Expr
			typeExpr   ast.Expr        // the source of typeText
			litSets    map[string]bool // fields the literal sets itself
			positional bool            // the literal lists its values without field names
			elemType   types.Type
			stmtPos    ast.Node
			unknown    string // why this form of allocation is not supported
		)
		switch s := st.(type) {
		case *ast.AssignStmt:
			if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
				continue
			}
			lid, ok := s.Lhs[0].(*ast.Ident)
			if !ok || lid.Name == "_" {
				continue
			}
			id, stmtPos = lid, s
			switch r := s.Rhs[0].(type) {
			case *ast.UnaryExpr:
				cl, ok := r.X.(*ast.CompositeLit)
				if r.Op != token.AND || !ok || cl.Type == nil || !isStruct(info.TypeOf(cl)) {
					continue
				}
				shape, typeText, lit, ptrForm = "record", text(cl.Type), text(cl), true
				typeExpr = cl.Type
				litSets = map[string]bool{}
				for _, el := range cl.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					if !ok {
						positional = true
						continue
					}
					if k, ok := kv.Key.(*ast.Ident); ok {
						litSets[k.Name] = true
					}
				}
				from, to, anchor = r.Pos(), r.End(), cl.Lbrace
			case *ast.CallExpr:
				switch {
				case isBuiltin(info, r.Fun, "new") && len(r.Args) == 1 && isStruct(info.TypeOf(r.Args[0])):
					shape, typeText, ptrForm = "record", text(r.Args[0]), true
					typeExpr = r.Args[0]
					lit = typeText + "{}"
					if !info.Types[r.Args[0]].IsType() {
						unknown = newValueReason
					}
				case isBuiltin(info, r.Fun, "make") && len(r.Args) == 2:
					at, ok := r.Args[0].(*ast.ArrayType)
					if !ok || at.Len != nil {
						continue
					}
					shape, typeText, lengthExpr, elemType = "slice", text(at.Elt), r.Args[1], info.TypeOf(at.Elt)
					typeExpr = at.Elt
				default:
					continue
				}
				from, to, anchor = r.Pos(), r.End(), r.Lparen
			default:
				continue
			}
		case *ast.DeclStmt:
			gd, ok := s.Decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR || len(gd.Specs) != 1 {
				continue
			}
			vs, ok := gd.Specs[0].(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 0 || vs.Type == nil || vs.Names[0].Name == "_" || !isStruct(info.TypeOf(vs.Type)) {
				continue
			}
			id, stmtPos = vs.Names[0], s
			shape, typeText, typeExpr = "record", text(vs.Type), vs.Type
			lit = typeText + "{}"
			from, to, anchor = id.Pos(), id.End(), id.Pos()
		default:
			continue
		}
		obj := info.Defs[id]
		if obj == nil {
			continue
		}
		site := Site{Position: posOf(stmtPos), Function: fd.Name.Name, Var: id.Name, Kind: "typed_" + shape, Engine: "plan"}
		if a.opts.Typed == nil {
			continue
		}
		if why := cmp.Or(declined, unknown); why != "" {
			site.Reason = why
			out = append(out, site)
			continue
		}
		if !postReadsNothing(loop) {
			site.Reason = postStatementReason
			out = append(out, site)
			continue
		}
		if why := hoistableType(pkg.Types, loop, info.TypeOf(id)); why != "" {
			site.Reason = why
			out = append(out, site)
			continue
		}
		shadowed := shape == "record" && declaresAny(info, body, typeExpr)
		if shape == "slice" && !sizeKnown(elemType) || shadowed && !sizeKnown(recordOf(info.TypeOf(id))) {
			site.Reason = unknownSizeReason
			out = append(out, site)
			continue
		}
		if shadowed && types.SizesFor("gc", "amd64").Sizeof(recordOf(info.TypeOf(id))) > maxZeroVar {
			site.Reason = shadowedRecordReason
			out = append(out, site)
			continue
		}
		if why := typeTextHazard(info, loop, typeExpr, id.Name, shape); why != "" {
			site.Reason = why
			out = append(out, site)
			continue
		}
		why, assumed := a.typedEligible(fset, anchor, shape)
		// A plan for the byte-buffer pass is not a lifetime decline, and forcing
		// it here would make both passes rewrite the same make.
		if why != "" && a.opts.TypedSeed == SeedForceLifetime && why != "plan strategy is "+string(reclaim.BufferReuse) {
			why, assumed = "", "SEEDED: lifetime verdict ignored"
		}
		if why != "" && a.opts.FaultSeed == FaultTrustCustomDecoder && strings.Contains(why, "custom_decoder") {
			why, assumed = "", "SEEDED: decoder assumption extended to a custom decoder"
		}
		if why != "" {
			site.Reason = why
			out = append(out, site)
			continue
		}
		if r := reentry(); r != "" {
			site.Reason = r
			out = append(out, site)
			continue
		}
		site.Assumption = assumed
		// A make with a non-constant length is heap allocated above a small
		// size even when the compiler reports that it does not escape, so
		// only records and constant-length makes are judged by the compiler.
		constLen := shape == "record"
		if shape == "slice" {
			if tv, ok := info.Types[lengthExpr]; ok && tv.Value != nil {
				constLen = true
			}
		}
		if constLen && a.opts.StackAllocated != nil && a.opts.StackAllocated(fset.Position(from), fset.Position(to)) {
			site.Assumption = ""
			site.Reason = stackKeptReason
			out = append(out, site)
			continue
		}

		if shape == "slice" {
			if b, ok := basic(info.TypeOf(lengthExpr)); !ok || b.Kind() != types.Int {
				site.Reason = "length expression is not of type int"
				out = append(out, site)
				continue
			}
			if !hasClear(pkg, fd) {
				site.Assumption, site.Reason = "", noClearReason
				out = append(out, site)
				continue
			}
			sizes := types.SizesFor("gc", "amd64")
			per := sizes.Sizeof(elemType)
			if per < 1 {
				per = 1
			}
			maxN := int64(a.opts.MaxRetain) / per
			if maxN < 1 {
				maxN = 1
			}
			buf, used, n := fresh("alloyBuf"), fresh("alloyUsed"), fresh("alloyN")
			fmt.Fprintf(&hoist, "var %s []%s\nvar %s int\n", buf, typeText, used)
			fmt.Fprintf(&post, "\n%s, %s = nil, 0", buf, used)
			var b strings.Builder
			fmt.Fprintf(&b, "%s\n", lengthIntDecl(info, n, lengthExpr, text))
			drop := fmt.Sprintf("clear(%s[:%s])\n%s = 0\n", buf, used, used)
			if a.opts.TypedSeed == SeedNoBufferClear {
				drop = fmt.Sprintf("_ = %s\n%s = 0\n", used, used)
			}
			releases = append(releases, release{stmtPos.End(), drop})
			fmt.Fprintf(&b, "var %s []%s\n", id.Name, typeText)
			reuseIf, bound := fmt.Sprintf("%s > 0 && %s <= cap(%s)", n, n, buf), fmt.Sprintf("%s:%s", n, n)
			if a.opts.TypedSeed == SeedReuseEmpty {
				reuseIf = fmt.Sprintf("%s >= 0 && %s <= cap(%s)", n, n, buf)
			}
			if a.opts.TypedSeed == SeedUncapped {
				bound = n
			}
			fmt.Fprintf(&b, "if %s {\n%s = %s[:%s]\n%s = %s\n} else {\n%s = make([]%s, %s)\n", reuseIf, id.Name, buf, bound, used, n, id.Name, typeText, n)
			fmt.Fprintf(&b, "if %s > 0 && %s <= %d {\n%s, %s = %s, %s\n}\n}", n, n, maxN, buf, used, id.Name, n)
			*edits = append(*edits, edit{fset.Position(stmtPos.Pos()).Offset, fset.Position(stmtPos.End()).Offset, b.String()})
			site.Transformed = true
			out = append(out, site)
			continue
		}

		// Records.
		name := fresh("alloyRec")
		var retained []keptField
		if !positional {
			var sized bool
			if retained, sized = a.retainableFields(pkg, body.List[i+1:], obj, ptrForm, info.TypeOf(id).Underlying(), litSets); !sized {
				site.Assumption, site.Reason = "", unknownSizeReason
				out = append(out, site)
				continue
			}
			// The shared decision must allow it as well, in every instantiation.
			for _, plan := range a.plansAt(a.opts.Typed, fset, anchor) {
				if a.opts.FaultSeed == FaultForceFields {
					break
				}
				retained = slices.DeleteFunc(retained, func(f keptField) bool {
					return plan.Typed == nil || !slices.Contains(plan.Typed.Keepable, f.name)
				})
			}
			if len(retained) > 0 && !hasClear(pkg, fd) {
				site.Assumption, site.Reason = "", noClearReason
				out = append(out, site)
				continue
			}
		}
		fmt.Fprintf(&hoist, "var %s %s\n", name, typeText)
		// b starts the iteration, drop ends it.
		var b, drop strings.Builder
		var keeps []string
		for _, f := range retained {
			k := fresh("alloyKeep")
			keeps = append(keeps, k)
			fmt.Fprintf(&b, "%s := %s.%s\n", k, name, f.name)
			fmt.Fprintf(&drop, "%s := %s.%s\n", k, name, f.name)
			fmt.Fprintf(&drop, "if cap(%s) > %d {\n%s = nil\n}\n", k, f.maxN, k)
			if a.opts.TypedSeed != SeedNoFieldClear {
				fmt.Fprintf(&drop, "clear(%s[:cap(%s)])\n", k, k)
			}
		}
		if a.opts.TypedSeed != SeedNoReset {
			fmt.Fprintf(&b, "%s = %s\n", name, lit)
			// Where a name in the type is declared again in the body, the
			// type cannot be spelled at the end of the iteration: assign a
			// hoisted zero value instead.
			zero := typeText + "{}"
			if declaresAny(info, body, typeExpr) {
				zero = fresh("alloyZero")
				fmt.Fprintf(&hoist, "var %s %s\n", zero, typeText)
			}
			fmt.Fprintf(&drop, "%s = %s\n", name, zero)
		}
		for j, f := range retained {
			fmt.Fprintf(&b, "%s.%s = %s[:0]\n", name, f.name, keeps[j])
			fmt.Fprintf(&drop, "%s.%s = %s[:0]\n", name, f.name, keeps[j])
		}
		if drop.Len() > 0 {
			releases = append(releases, release{stmtPos.End(), "{\n" + drop.String() + "}\n"})
		}
		if ptrForm {
			fmt.Fprintf(&b, "%s := &%s", id.Name, name)
		}
		*edits = append(*edits, edit{fset.Position(stmtPos.Pos()).Offset, fset.Position(stmtPos.End()).Offset, strings.TrimRight(b.String(), "\n")})
		if !ptrForm {
			// `var x T`: every later use of x becomes the retained variable.
			for _, s := range body.List[i+1:] {
				ast.Inspect(s, func(n ast.Node) bool {
					if r, ok := n.(*ast.Ident); ok && info.Uses[r] == obj {
						*edits = append(*edits, edit{fset.Position(r.Pos()).Offset, fset.Position(r.End()).Offset, name})
					}
					return true
				})
			}
		}
		for _, f := range retained {
			site.RetainedFields = append(site.RetainedFields, f.name)
		}
		site.Transformed = true
		out = append(out, site)
	}
	if len(releases) > 0 {
		at := func(p token.Pos, all bool) {
			var b strings.Builder
			for _, r := range releases {
				if all || p > r.after {
					b.WriteString(r.code)
				}
			}
			if b.Len() > 0 {
				off := fset.Position(p).Offset
				*edits = append(*edits, edit{off, off, "\n" + b.String()})
			}
		}
		for _, c := range continuesOf(body, label) {
			at(c.Pos(), false)
		}
		// Always emitted, even after a terminating statement: it is also
		// what uses the bookkeeping variables.
		at(body.Rbrace, true)
	}
	if hoist.Len() > 0 {
		*edits = append(*edits, edit{insertAt, insertAt, hoist.String()})
		if canPost && post.Len() > 0 {
			*edits = append(*edits, edit{afterAt, afterAt, post.String()})
		}
	}
	return out
}

// newValueReason declines new(v), which Go 1.26 allows: the rewrite needs the
// type of the record in the source, and here there is only a value.
const newValueReason = "new_of_value: new is given a value, not a type that the rewrite can spell"

// noClearReason declines a rewrite that would call the builtin clear in a file
// of a language version without it.
const noClearReason = "go_version_without_clear: the rewrite uses the builtin clear, and the file is compiled as a Go version before 1.21"

// hasClear reports whether the file of fd is compiled as Go 1.21 or later. An
// unknown version counts as the toolchain's own.
func hasClear(pkg *packages.Package, fd *ast.FuncDecl) bool {
	for _, f := range pkg.Syntax {
		if f.FileStart <= fd.Pos() && fd.Pos() < f.FileEnd {
			v := pkg.TypesInfo.FileVersions[f]
			return v == "" || goversion.Compare(v, "go1.21") >= 0
		}
	}
	return false
}

// shadowedTypeReason declines a slice whose new variable has the name of
// something its element type mentions: the rewrite declares the variable
// first and spells the element type after it.
const shadowedTypeReason = "shadowed_element_type: the variable name also appears in the element type, which the rewrite spells after declaring the variable"

// typeTextHazard checks the names in the copied type expression, which the
// rewrite spells elsewhere than the source did. Every name must be declared
// outside the loop body (an array length may be a local constant), and for a
// slice none may be the allocated variable's. Records spell the type only
// before the variable's declaration.
func typeTextHazard(info *types.Info, loop ast.Node, typeExpr ast.Expr, name, shape string) string {
	why := ""
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			ast.Inspect(n.X, visit) // the selected name is not looked up in scope
			return false
		case *ast.Ident:
			obj := info.Uses[n]
			if obj == nil {
				break
			}
			if shape == "slice" && n.Name == name {
				why = shadowedTypeReason
			}
			if sc := obj.Parent(); sc != nil && obj.Pkg() != nil && sc != obj.Pkg().Scope() && (loop.Pos() < sc.Pos() || sc.End() < loop.End()) {
				why = localTypeReason
			}
		}
		return why == ""
	}
	ast.Inspect(typeExpr, visit)
	return why
}

// maxZeroVar is the largest record given a hoisted zero variable. A much
// larger one would be allocated on the heap, doubling what the site costs.
const maxZeroVar = 64 << 10

const shadowedRecordReason = "shadowed_record_type: the loop body declares a name the record type mentions, and the record is too large to reset from a zero variable"

// declaresAny reports whether body declares a name that typeExpr mentions.
func declaresAny(info *types.Info, body *ast.BlockStmt, typeExpr ast.Expr) bool {
	names := map[string]bool{}
	ast.Inspect(typeExpr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			names[id.Name] = true
		}
		return true
	})
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			found = found || info.Defs[n] != nil && names[n.Name]
		case *ast.TypeSwitchStmt:
			// The switch variable has no Defs entry.
			if as, ok := n.Assign.(*ast.AssignStmt); ok {
				id, ok := as.Lhs[0].(*ast.Ident)
				found = found || ok && names[id.Name]
			}
		}
		return !found
	})
	return found
}

// recordOf is the record type behind a variable's type: itself, or what the
// pointer points to.
func recordOf(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// unknownSizeReason declines an allocation in a generic function when the size
// of what it holds depends on the type arguments: the retention bound is
// computed from the size, once for the source that every instance shares.
const unknownSizeReason = "generic_element_size: the size of the allocated type, or of the elements of one of its slices, depends on a type parameter"

// sizeKnown reports whether t has one size, whatever the type arguments of the
// enclosing function are.
func sizeKnown(t types.Type) bool {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return false
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		return sizeKnown(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if !sizeKnown(f.Type()) {
				return false
			}
		}
	}
	return true
}

const postStatementReason = "post_statement_after_release: the loop's post statement runs after the iteration's storage is cleared and may read it; only i++ or i-- is accepted"

// postReadsNothing reports whether the loop's post statement, if any, cannot
// read an iteration's object: it only steps a variable.
func postReadsNothing(loop ast.Stmt) bool {
	f, ok := loop.(*ast.ForStmt)
	if !ok || f.Post == nil {
		return true
	}
	step, ok := f.Post.(*ast.IncDecStmt)
	if !ok {
		return false
	}
	_, ok = step.X.(*ast.Ident)
	return ok
}

// continuesOf returns the continue statements that end an iteration of the
// loop with this body and label ("" when unlabeled).
func continuesOf(body *ast.BlockStmt, label string) []*ast.BranchStmt {
	var out []*ast.BranchStmt
	var walk func(n ast.Node, nested bool)
	walk = func(root ast.Node, nested bool) {
		ast.Inspect(root, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ForStmt:
				walk(n.Body, true)
				return false
			case *ast.RangeStmt:
				walk(n.Body, true)
				return false
			case *ast.BranchStmt:
				if n.Tok == token.CONTINUE && (n.Label == nil && !nested || n.Label != nil && n.Label.Name == label) {
					out = append(out, n)
				}
			}
			return true
		})
	}
	walk(body, false)
	return out
}

func isStruct(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Struct)
	return ok
}

// typedEligible decides lifetime eligibility from the typed plans of the
// allocation at anchor (matched by exact position; every plan at that position
// must authorise the reuse, as generic instantiations share the rewrite).
func (a *analyzer) typedEligible(fset *token.FileSet, anchor token.Pos, shape string) (string, string) {
	plans := a.plansAt(a.opts.Typed, fset, anchor)
	if len(plans) == 0 {
		return "no reclamation plan covers this allocation", ""
	}
	var assumed []string
	for _, plan := range plans {
		why, as := a.typedEligibleOne(plan, shape)
		if why != "" {
			if len(plans) > 1 {
				why = fmt.Sprintf("one of %d plans for this allocation (generic instantiations) declines: %s", len(plans), why)
			}
			return why, ""
		}
		if as != "" {
			assumed = append(assumed, as)
		}
	}
	return "", strings.Join(dedupe(assumed), "; ")
}

func (a *analyzer) typedEligibleOne(plan *reclaim.Plan, shape string) (string, string) {
	if plan.Strategy != reclaim.TypedReuse || plan.Typed == nil {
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
	if plan.Typed.Shape != shape {
		return "plan covers a " + plan.Typed.Shape + ", not a " + shape, ""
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

type keptField struct {
	name string
	maxN int64
}

// retainableFields returns the slice fields of the record whose backing
// arrays may be kept across iterations: those whose every use in the rest of
// the loop body is a length, a range or an element access, never a value that
// could be stored, resliced, appended to or compared with nil. The record
// itself may be handed to a decoder, which writes the fields, and to nothing
// else. It returns false if the size of a field's elements depends on a type
// parameter.
func (a *analyzer) retainableFields(pkg *packages.Package, stmts []ast.Stmt, obj types.Object, ptrForm bool, rec types.Type, litSets map[string]bool) ([]keptField, bool) {
	st, ok := rec.(*types.Struct)
	if !ok {
		return nil, true
	}
	if ptrForm {
		if p, ok := rec.(*types.Pointer); ok {
			st, _ = p.Elem().Underlying().(*types.Struct)
		}
	}
	if st == nil {
		return nil, true
	}
	bad := map[string]bool{}
	var body []ast.Node
	for _, s := range stmts {
		body = append(body, s)
	}
	if a.fieldUses(pkg, body, obj, bad, 0) && a.opts.FaultSeed != FaultForceFields {
		return nil, true
	}
	if a.opts.FaultSeed == FaultForceFields {
		clear(bad)
	}
	var out []keptField
	sizes := types.SizesFor("gc", "amd64")
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		sl, ok := f.Type().Underlying().(*types.Slice)
		if !ok || bad[f.Name()] || f.Embedded() || f.Name() == "_" {
			continue // the rewrite could not name a blank field
		}
		if !f.Exported() && f.Pkg() != pkg.Types {
			continue
		}
		if litSets[f.Name()] {
			continue // the literal sets the field itself
		}
		if !sizeKnown(sl.Elem()) {
			return nil, false
		}
		per := sizes.Sizeof(sl.Elem())
		if per < 1 {
			per = 1
		}
		maxN := int64(a.opts.MaxRetain) / per
		if maxN < 1 {
			maxN = 1
		}
		out = append(out, keptField{f.Name(), maxN})
	}
	return out, true
}

// fieldUses classifies every use of the record variable obj under roots,
// following it into statically known callees (to a bounded depth), and
// records in bad each field used in a way that could keep its backing array
// or observe its nil-ness. It returns true when some use is opaque (the
// record is stored, returned, compared, or passed to code that cannot be
// seen), which disables keeping any field.
func (a *analyzer) fieldUses(pkg *packages.Package, roots []ast.Node, obj types.Object, bad map[string]bool, depth int) (opaque bool) {
	info := pkg.TypesInfo
	for _, root := range roots {
		var stack []ast.Node
		ast.Inspect(root, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok || info.Uses[id] != obj {
				return true
			}
			for _, anc := range stack[:len(stack)-1] {
				if _, ok := anc.(*ast.FuncLit); ok {
					opaque = true
					return false
				}
			}
			at := func(k int) ast.Node {
				if len(stack)-1-k < 0 {
					return nil
				}
				return stack[len(stack)-1-k]
			}
			if sel, ok := at(1).(*ast.SelectorExpr); ok && sel.X == id {
				s, ok := info.Selections[sel]
				if !ok || s.Kind() != types.FieldVal || len(s.Index()) != 1 {
					opaque = true // a method value, or a promoted field of an embedded struct
					return true
				}
				if !fieldUseOK(info, stack[:len(stack)-1], a.opts.TypedSeed == SeedKeepNilChecked) {
					bad[sel.Sel.Name] = true
				}
				return true
			}
			if decoderArg(info, id, at) {
				return true
			}
			// Passed to a function whose body is in scope: its uses of the
			// parameter are classified the same way.
			if depth < 3 && a.followCall(pkg, id, at, bad, depth) {
				return true
			}
			opaque = true
			return true
		})
		if opaque {
			return true
		}
	}
	return false
}

// followCall classifies the callee's uses when id is passed, as the record
// pointer (or its address), to a call whose declaration is in scope. It
// reports whether the use was understood.
func (a *analyzer) followCall(pkg *packages.Package, id *ast.Ident, at func(int) ast.Node, bad map[string]bool, depth int) bool {
	info := pkg.TypesInfo
	var arg ast.Expr = id
	k := 1
	if u, ok := at(1).(*ast.UnaryExpr); ok && u.Op == token.AND && u.X == id {
		arg = u
		k = 2
	}
	call, ok := at(k).(*ast.CallExpr)
	if !ok || call.Fun == arg {
		return false
	}
	idx := -1
	for i, x := range call.Args {
		if x == arg {
			idx = i
		}
	}
	fn := calleeFunc(info, call.Fun)
	if idx < 0 || fn == nil {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Variadic() && idx >= sig.Params().Len()-1 {
		return false
	}
	// The callee must take the record by pointer, so it sees the caller's
	// storage and a pointer-typed parameter is what its field uses name.
	if _, ok := sig.Params().At(idx).Type().Underlying().(*types.Pointer); !ok {
		return false
	}
	decl := a.decls[fn]
	if decl == nil || decl.decl.Body == nil {
		return false
	}
	var param *ast.Ident
	n := 0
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
	if param == nil {
		return true // unnamed: never read
	}
	if param.Name == "_" {
		return true
	}
	pobj := decl.pkg.TypesInfo.Defs[param]
	if pobj == nil {
		return false
	}
	return !a.fieldUses(decl.pkg, []ast.Node{decl.decl.Body}, pobj, bad, depth+1)
}

// decoderArg reports whether id is the destination argument of a decoder
// call (directly, or as &id).
func decoderArg(info *types.Info, id *ast.Ident, at func(int) ast.Node) bool {
	var arg ast.Expr = id
	k := 1
	if u, ok := at(1).(*ast.UnaryExpr); ok && u.Op == token.AND && u.X == id {
		arg = u
		k = 2
	}
	call, ok := at(k).(*ast.CallExpr)
	if !ok {
		return false
	}
	idx := -1
	for i, x := range call.Args {
		if x == arg {
			idx = i
		}
	}
	if idx < 0 {
		return false
	}
	fn := calleeFunc(info, call.Fun)
	if fn == nil {
		return false
	}
	_, ok = summary.DecoderTarget(fn.FullName(), idx)
	return ok
}

// fieldUseOK reports whether the selector expression at the top of stack is
// used only as a length, a range operand or the base of an element access
// that is not addressed.
func fieldUseOK(info *types.Info, stack []ast.Node, seedNil bool) bool {
	n := len(stack)
	if n < 2 {
		return false
	}
	sel := stack[n-1]
	switch p := stack[n-2].(type) {
	case *ast.CallExpr:
		if id, ok := p.Fun.(*ast.Ident); ok && len(p.Args) == 1 && p.Args[0] == sel {
			if b, ok := info.Uses[id].(*types.Builtin); ok && b.Name() == "len" {
				return true
			}
		}
		return false
	case *ast.RangeStmt:
		return p.X == sel
	case *ast.BinaryExpr:
		return seedNil && (p.Op == token.EQL || p.Op == token.NEQ)
	case *ast.IndexExpr:
		if p.X != sel {
			return false
		}
		// Walk up the access chain: elem, elem.f, elem.f[j] ... Taking the
		// address of any part, or calling a method on it, can keep the array.
		var cur ast.Node = p
		for k := n - 3; k >= 0; k-- {
			switch q := stack[k].(type) {
			case *ast.ParenExpr:
				cur = q // &(r.F[0]) is &r.F[0]
			case *ast.SelectorExpr:
				if q.X != cur {
					return false
				}
				if s, ok := info.Selections[q]; ok && s.Kind() != types.FieldVal {
					return false
				}
				cur = q
			case *ast.IndexExpr:
				if q.X != cur {
					return false
				}
				cur = q
			case *ast.UnaryExpr:
				return q.Op != token.AND
			case *ast.CallExpr:
				// The element is an argument or the callee of a call.
				return q.Fun != cur
			case *ast.SliceExpr:
				return false
			default:
				return true
			}
		}
		return true
	}
	return false
}

// localTypeReason is the decline reason for an allocation whose type is
// declared where the hoisted declaration cannot name it (TR-004).
const localTypeReason = "local_type_declared_in_loop: the allocated type is declared inside the loop body, where the hoisted declaration cannot name it"

// hoistableType is a positive rule: the retained variable is declared before
// the loop, so every type its declaration mentions must be universe, from
// another package, declared at package level, or declared in a scope that
// encloses the loop. It returns "" when the type is hoistable and
// localTypeReason otherwise (including for any type form it does not know).
func hoistableType(pkg *types.Package, loop ast.Node, t types.Type) string {
	if hoistable(pkg, loop, t, map[types.Type]bool{}) {
		return ""
	}
	return localTypeReason
}

func hoistable(pkg *types.Package, loop ast.Node, t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	if seen[t] {
		return true
	}
	seen[t] = true
	named := func(obj *types.TypeName) bool {
		if obj == nil {
			return false
		}
		if obj.Pkg() == nil || obj.Pkg() != pkg {
			return true // universe or another package: package-level by construction
		}
		sc := obj.Parent()
		if sc == nil {
			return false
		}
		if sc == pkg.Scope() {
			return true
		}
		return sc.Pos() <= loop.Pos() && loop.End() <= sc.End()
	}
	list := func(tl *types.TypeList) bool {
		for i := 0; i < tl.Len(); i++ {
			if !hoistable(pkg, loop, tl.At(i), seen) {
				return false
			}
		}
		return true
	}
	switch t := t.(type) {
	case *types.Basic:
		return true
	case *types.Named:
		return named(t.Obj()) && list(t.TypeArgs())
	case *types.Alias:
		return named(t.Obj()) && list(t.TypeArgs())
	case *types.TypeParam:
		return named(t.Obj())
	case *types.Pointer:
		return hoistable(pkg, loop, t.Elem(), seen)
	case *types.Slice:
		return hoistable(pkg, loop, t.Elem(), seen)
	case *types.Array:
		return hoistable(pkg, loop, t.Elem(), seen)
	case *types.Chan:
		return hoistable(pkg, loop, t.Elem(), seen)
	case *types.Map:
		return hoistable(pkg, loop, t.Key(), seen) && hoistable(pkg, loop, t.Elem(), seen)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if !hoistable(pkg, loop, t.Field(i).Type(), seen) {
				return false
			}
		}
		return true
	case *types.Signature:
		for _, tup := range []*types.Tuple{t.Params(), t.Results()} {
			for i := 0; i < tup.Len(); i++ {
				if !hoistable(pkg, loop, tup.At(i).Type(), seen) {
					return false
				}
			}
		}
		return true
	case *types.Interface:
		for i := 0; i < t.NumEmbeddeds(); i++ {
			if !hoistable(pkg, loop, t.EmbeddedType(i), seen) {
				return false
			}
		}
		for i := 0; i < t.NumExplicitMethods(); i++ {
			if !hoistable(pkg, loop, t.ExplicitMethod(i).Type(), seen) {
				return false
			}
		}
		return true
	}
	return false
}
