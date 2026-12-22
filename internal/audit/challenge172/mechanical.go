package challenge172

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The faults that Mechanical and Stale make: the storage of one site is kept and
// handed out again. Cleared storage is wrong exactly where the storage must be
// kept. In a program whose storage may be reused, the same edit is the control:
// a difference there would come from the edit and not from the sharing. Storage
// with its old contents is the wrong reuse of such a program.
const (
	mechanicalReuse   = "mechanical_reuse"
	mechanicalControl = "mechanical_control"
	mechanicalStale   = "mechanical_stale"
)

// mechanicalHelper is a package of its own below the one with the changed file,
// because a program may give len, clear or int another meaning. Everything it
// hands out is zeroed, and its length and capacity are those of fresh storage,
// so that only the sharing itself can show.
const mechanicalHelper = `package bad172

type integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

func Make[S ~[]E, E any, N integer](keep *S, n N) S { return MakeCap(keep, n, n) }

func MakeCap[S ~[]E, E any, N, C integer](keep *S, length N, capacity C) S {
	n, c := int(length), int(capacity)
	if n < 0 || c < n || cap(*keep) < c || *keep == nil {
		*keep = make(S, n, c)
	}
	b := (*keep)[:c:c]
	clear(b)
	return b[:n]
}

func New[E any](keep *E, v E) *E {
	*keep = v
	return keep
}

func Slot[S ~[]E, E any, N integer](old S, length N) []E {
	n := int(length)
	if n < 0 || cap(old) < n || cap(old) == 0 {
		return make([]E, n)
	}
	return old[:n:n]
}
`

// staleHelper hands the same storage out as it was left.
var staleHelper = strings.NewReplacer("\tclear(b)\n", "", "\t*keep = v\n", "").Replace(mechanicalHelper)

// importPath gives the import path of the package in a directory of a module.
func importPath(dir string) (string, error) {
	for root := dir; ; root = filepath.Dir(root) {
		data, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if errors.Is(err, os.ErrNotExist) && root != filepath.Dir(root) {
			continue
		}
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, dir)
		return path.Join(modfile(data), filepath.ToSlash(rel)), err
	}
}

// modfile gives the module path of a go.mod file.
func modfile(data []byte) string {
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "module" {
			return strings.Trim(f[1], `"`)
		}
	}
	return ""
}

// handOnly names the cases whose recorded wrong output comes from more than old
// contents, so that Stale cannot show it.
var handOnly = map[string]string{
	"nx_copy_exact_safe": "the copy covers the whole buffer; the recorded rewrite also took the length from another name",
}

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
	if c.Semantic != "must_retain" {
		return r.mechanical(c, mechanicalControl)
	}
	return r.mechanical(c, mechanicalReuse)
}

// Stale is Mechanical without the clearing. A case that records the output of
// such a rewrite must show it. A growing slice has two kinds of old contents:
// the rows before its end, and the bytes between length and capacity.
func (r *Runner) Stale(c Case) (Fault, error) { return r.mechanical(c, mechanicalStale) }

func (c Case) notReset() bool { return strings.HasPrefix(c.BadRewrite, "not reset") }

// showsCapacity is a case whose growing slice shows what lies past its length.
// Mechanical leaves that as it was, so its edit is no control there.
func (c Case) showsCapacity() bool {
	return c.Strategy == "growth" && len(c.notCleared()) > 0 && !c.notReset()
}

func (r *Runner) mechanical(c Case, kind string) (Fault, error) {
	f := Fault{Case: c.ID, Kind: kind, Strategy: c.Strategy, helper: mechanicalHelper}
	if kind == mechanicalStale {
		f.helper = staleHelper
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
		more, err := reuseEdits(f.source, site, fmt.Sprintf("bad172%d", i), c.Strategy, kind, c.notReset())
		if err != nil {
			return f, fmt.Errorf("%s: %v", site, err)
		}
		edits = append(edits, more...)
	}
	dir, err := importPath(filepath.Dir(filepath.Join(r.Module, f.File)))
	if err != nil {
		return f, err
	}
	if tree, err := parser.ParseFile(token.NewFileSet(), "", f.source, parser.PackageClauseOnly); err != nil {
		return f, err
	} else if at := int(tree.Name.End()) - 1; slices.ContainsFunc(edits, func(e textEdit) bool { return strings.Contains(e.text, "bad172.") }) {
		// On the line of the package clause, so that no other line moves.
		edits = append(edits, textEdit{at, at, "; import bad172 \"" + dir + "/bad172\""})
	}
	slices.SortStableFunc(edits, func(a, b textEdit) int { return b.from - a.from })
	for _, e := range edits {
		f.source = f.source[:e.from] + e.text + f.source[e.to:]
	}
	return f, nil
}

// reuseEdits gives the changes that make one site reuse the storage in the
// variable kept.
func reuseEdits(src, site, kept, strategy, kind string, notReset bool) ([]textEdit, error) {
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
		p := written(fset, n.Pos())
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
				p := written(fset, id.Pos())
				return p.Line == line && p.Column == col
			})
		})
	}
	if path == nil {
		return nil, errors.New("no make, new, &T{} or declaration there")
	}
	at := func(p token.Pos) int { return written(fset, p).Offset }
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
			edits = append(edits, replace(n, "bad172.New(&"+kept+", *"+text(n)+")"))
			err = keep("var " + kept + " = *" + text(n)) // the argument may be a value
			break
		}
		if len(n.Args) < 2 {
			return nil, errors.New("make without a length")
		}
		if strategy == "slots" {
			var slot ast.Expr
			if slot, err = slotOf(path); err == nil {
				edits = append(edits, replace(n, fmt.Sprintf("bad172.Slot(%s, %s)", text(slot), text(n.Args[1]))))
			}
			break
		}
		call := fmt.Sprintf("bad172.Make(&%s, %s", kept, text(n.Args[1]))
		if len(n.Args) > 2 {
			call = fmt.Sprintf("bad172.MakeCap(&%s, %s, %s", kept, text(n.Args[1]), text(n.Args[2]))
		}
		edits = append(edits, replace(n, call+")"))
		if strategy == "regions" { // a slab with room for every round
			err = keep(kept + " := make(" + text(n.Args[0]) + ", 0, 256)")
			break
		}
		err = keep("var " + kept + " " + text(n.Args[0]))
	case *ast.UnaryExpr:
		lit := n.X.(*ast.CompositeLit)
		edits = append(edits, replace(n, "bad172.New(&"+kept+", "+text(lit)+")"))
		err = keep("var " + kept + " " + text(lit.Type))
	case *ast.ValueSpec:
		decl, ok := path[len(path)-3].(*ast.DeclStmt)
		if !ok || len(n.Values) > 0 || n.Type == nil {
			return nil, errors.New("not a local variable without a value")
		}
		name := ""
		for _, id := range n.Names {
			if p := written(fset, id.Pos()); p.Line == line && p.Column == col {
				name = id.Name
			}
		}
		if t, ok := n.Type.(*ast.ArrayType); !ok || t.Len != nil {
			if len(n.Names) > 1 {
				return nil, errors.New("several records in one declaration")
			}
			fresh := name + " = *new(" + text(n.Type) + ")"
			if kind == mechanicalStale {
				fresh = name + " = " + name
			}
			edits = append(edits, replace(decl, fresh))
			err = keep("var " + name + " " + text(n.Type))
			break
		}
		start := kept + "[:0]"
		if kind == mechanicalStale && notReset {
			start = kept
		}
		edits = append(edits, after(decl, "; "+name+" = "+start))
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
