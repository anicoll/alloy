package challenge172

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The fault that Mechanical makes: the storage of one site is kept and handed
// out again. It is wrong exactly where the storage must be kept. In a program
// whose storage may be reused, the same edit is the control: a difference there
// would come from the edit and not from the sharing.
const (
	mechanicalReuse   = "mechanical_reuse"
	mechanicalControl = "mechanical_control"
)

// mechanicalHelper goes beside the changed file. Everything it hands out is
// zeroed, and its length and capacity are those of fresh storage, so that only
// the sharing itself can show.
const mechanicalHelper = `package %s

func bad172Make[S ~[]E, E any](keep *S, n int, capacity ...int) S {
	c := n
	if len(capacity) > 0 {
		c = capacity[0]
	}
	if n < 0 || c < n || cap(*keep) < c || *keep == nil {
		*keep = make(S, n, c)
	}
	b := (*keep)[:c:c]
	clear(b)
	return b[:n]
}

func bad172New[E any](keep *E, v E) *E {
	*keep = v
	return keep
}

func bad172Slot[S ~[]E, E any](old S, n int) []E {
	if n < 0 || cap(old) < n || cap(old) == 0 {
		return make([]E, n)
	}
	return old[:n:n]
}
`

type textEdit struct {
	from, to int // byte offsets
	text     string
}

// Mechanical rewrites the site of a case so that its storage is reused, by
// syntax alone: no analyser is asked, and no program is edited by hand.
//
//   - make, new, &T{} and a variable of a struct type: one buffer or record,
//     declared before the innermost loop, serves every round;
//   - a declared slice that grows: each round starts with the slice the last
//     round ended with, cut to length 0;
//   - a slot: the array of the value that is replaced is written again.
//
// The members of a region share one lifetime, so all sites of such a case are
// rewritten, each with storage of its own.
func (r *Runner) Mechanical(c Case) (Fault, error) {
	f := Fault{Case: c.ID, Kind: mechanicalReuse, Strategy: c.Strategy, helper: mechanicalHelper}
	if c.Semantic != "must_retain" {
		f.Kind = mechanicalControl
	}
	sites := []string{c.Site}
	if c.Strategy == "regions" {
		for _, a := range c.Also {
			sites = append(sites, a.Site)
		}
	}
	var edits []textEdit
	for i, site := range sites {
		file, _, _, err := splitSite(site)
		if err != nil {
			return f, err
		}
		if i == 0 {
			f.File = file
			src, err := os.ReadFile(filepath.Join(r.Module, file))
			if err != nil {
				return f, err
			}
			f.source = string(src)
		} else if file != f.File {
			return f, fmt.Errorf("%s is in another file than %s", site, c.Site)
		}
		more, err := reuseEdits(f.source, site, fmt.Sprintf("bad172%d", i), c.Strategy)
		if err != nil {
			return f, fmt.Errorf("%s: %v", site, err)
		}
		edits = append(edits, more...)
	}
	slices.SortStableFunc(edits, func(a, b textEdit) int { return b.from - a.from })
	for _, e := range edits {
		f.source = f.source[:e.from] + e.text + f.source[e.to:]
	}
	return f, nil
}

// reuseEdits gives the changes that make one site reuse the storage in the
// variable kept.
func reuseEdits(src, site, kept, strategy string) ([]textEdit, error) {
	file, line, col, err := splitSite(site)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return nil, err
	}
	path := pathTo(tree, func(n ast.Node) bool {
		p := fset.Position(n.Pos())
		if p.Line != line || p.Column != col {
			return false
		}
		switch n := n.(type) {
		case *ast.CallExpr:
			id, ok := n.Fun.(*ast.Ident)
			return ok && (id.Name == "make" || id.Name == "new")
		case *ast.UnaryExpr:
			_, ok := n.X.(*ast.CompositeLit)
			return ok && n.Op == token.AND
		case *ast.ValueSpec:
			return true
		}
		return false
	})
	if path == nil { // the second name of a declaration
		path = pathTo(tree, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			return ok && slices.ContainsFunc(spec.Names, func(id *ast.Ident) bool {
				p := fset.Position(id.Pos())
				return p.Line == line && p.Column == col
			})
		})
	}
	if path == nil {
		return nil, errors.New("no make, new, &T{} or declaration there")
	}
	at := func(p token.Pos) int { return fset.Position(p).Offset }
	text := func(n ast.Node) string { return src[at(n.Pos()):at(n.End())] }
	replace := func(n ast.Node, s string) textEdit { return textEdit{at(n.Pos()), at(n.End()), s} }
	after := func(n ast.Node, s string) textEdit { return textEdit{at(n.End()), at(n.End()), s} }

	var edits []textEdit
	keep := func(decl string) error {
		if loop := loopStart(path); loop != nil {
			edits = append(edits, textEdit{at(loop.Pos()), at(loop.Pos()), decl + "; "})
			return nil
		}
		fn, ok := path[1].(*ast.FuncDecl)
		if !ok || fn.Type.TypeParams != nil || fn.Recv != nil && slices.ContainsFunc(fn.Recv.List, func(x *ast.Field) bool { return strings.Contains(text(x.Type), "[") }) {
			return errors.New("no loop around the site, and its type may depend on the function")
		}
		edits = append(edits, textEdit{at(fn.Pos()), at(fn.Pos()), decl + "\n\n"})
		return nil
	}
	switch n := path[len(path)-1].(type) {
	case *ast.CallExpr:
		if n.Fun.(*ast.Ident).Name == "new" {
			edits = append(edits, replace(n, "bad172New(&"+kept+", *"+text(n)+")"))
			err = keep("var " + kept + " " + text(n.Args[0]))
			break
		}
		if len(n.Args) < 2 {
			return nil, errors.New("make without a length")
		}
		if strategy == "slots" {
			var slot ast.Expr
			if slot, err = slotOf(path); err == nil {
				edits = append(edits, replace(n, fmt.Sprintf("bad172Slot(%s, int(%s))", text(slot), text(n.Args[1]))))
			}
			break
		}
		call := fmt.Sprintf("bad172Make(&%s, int(%s)", kept, text(n.Args[1]))
		if len(n.Args) > 2 {
			call += ", int(" + text(n.Args[2]) + ")"
		}
		edits = append(edits, replace(n, call+")"))
		if strategy == "regions" { // a slab with room for every round
			err = keep(kept + " := make(" + text(n.Args[0]) + ", 0, 256)")
			break
		}
		err = keep("var " + kept + " " + text(n.Args[0]))
	case *ast.UnaryExpr:
		lit := n.X.(*ast.CompositeLit)
		edits = append(edits, replace(n, "bad172New(&"+kept+", "+text(lit)+")"))
		err = keep("var " + kept + " " + text(lit.Type))
	case *ast.ValueSpec:
		decl, ok := path[len(path)-3].(*ast.DeclStmt)
		if !ok || len(n.Values) > 0 || n.Type == nil {
			return nil, errors.New("not a local variable without a value")
		}
		name := ""
		for _, id := range n.Names {
			if p := fset.Position(id.Pos()); p.Line == line && p.Column == col {
				name = id.Name
			}
		}
		if t, ok := n.Type.(*ast.ArrayType); !ok || t.Len != nil {
			if len(n.Names) > 1 {
				return nil, errors.New("several records in one declaration")
			}
			edits = append(edits, replace(decl, name+" = *new("+text(n.Type)+")"))
			err = keep("var " + name + " " + text(n.Type))
			break
		}
		edits = append(edits, after(decl, "; "+name+" = "+kept+"[:0]"))
		for _, st := range assignmentsTo(enclosingBody(path), name) {
			edits = append(edits, after(st, "; "+kept+" = "+name))
		}
		err = keep("var " + kept + " " + text(n.Type))
	}
	return edits, err
}

// pathTo gives the nodes from the file down to the first one that is wanted.
func pathTo(tree ast.Node, wanted func(ast.Node) bool) []ast.Node {
	var path, found []ast.Node
	ast.Inspect(tree, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		if found == nil && wanted(n) {
			found = slices.Clone(path)
		}
		return true
	})
	return found
}

func isFunc(n ast.Node) bool {
	switch n.(type) {
	case *ast.FuncDecl, *ast.FuncLit:
		return true
	}
	return false
}

// loopStart is the innermost loop around the end of path in the same function,
// with its labels.
func loopStart(path []ast.Node) ast.Node {
	for i := len(path) - 1; i >= 0 && !isFunc(path[i]); i-- {
		switch path[i].(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			for ; i > 0; i-- {
				if _, ok := path[i-1].(*ast.LabeledStmt); !ok {
					break
				}
			}
			return path[i]
		}
	}
	return nil
}

func enclosingBody(path []ast.Node) ast.Node {
	for i := len(path) - 1; i >= 0; i-- {
		if isFunc(path[i]) {
			return path[i]
		}
	}
	return path[0]
}

// slotOf is the element that the allocated variable is stored in.
func slotOf(path []ast.Node) (slot ast.Expr, err error) {
	def, ok := path[len(path)-2].(*ast.AssignStmt)
	if !ok || len(def.Lhs) != 1 {
		return nil, errors.New("the slot value is not a variable of its own")
	}
	v, ok := def.Lhs[0].(*ast.Ident)
	if !ok {
		return nil, errors.New("the slot value is not a variable")
	}
	ast.Inspect(enclosingBody(path), func(n ast.Node) bool {
		st, ok := n.(*ast.AssignStmt)
		if !ok || slot != nil || len(st.Lhs) != 1 || len(st.Rhs) != 1 {
			return true
		}
		_, element := st.Lhs[0].(*ast.IndexExpr)
		if from, ok := st.Rhs[0].(*ast.Ident); ok && element && from.Name == v.Name {
			slot = st.Lhs[0]
		}
		return true
	})
	if slot == nil {
		return nil, fmt.Errorf("%s is not stored in an element", v.Name)
	}
	return slot, nil
}

// assignmentsTo lists the statements of a block that assign to a variable.
func assignmentsTo(body ast.Node, name string) []ast.Stmt {
	var out []ast.Stmt
	list := func(stmts []ast.Stmt) {
		for _, s := range stmts {
			if a, ok := s.(*ast.AssignStmt); ok && a.Tok == token.ASSIGN && slices.ContainsFunc(a.Lhs, func(e ast.Expr) bool {
				id, ok := e.(*ast.Ident)
				return ok && id.Name == name
			}) {
				out = append(out, s)
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt:
			list(n.List)
		case *ast.CaseClause:
			list(n.Body)
		case *ast.CommClause:
			list(n.Body)
		}
		return true
	})
	return out
}
