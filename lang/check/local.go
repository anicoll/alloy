package check

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/types"
)

// Types declared inside functions, and labelled blocks.

type localType struct {
	up  *localType
	obj *typeObj
}

// localKey names a local type of one instantiation of a function. A body is
// checked several times and must get the same type each time.
type localKey struct {
	d  *ast.TypeDecl
	fn string
}

// scope is where the parts of the type's declaration are looked up.
func (o *typeObj) scope(env map[string]*types.Type) *tscope {
	if len(o.env) > 0 {
		all := map[string]*types.Type{}
		for k, v := range o.env {
			all[k] = v
		}
		for k, v := range env {
			all[k] = v
		}
		env = all
	}
	return &tscope{pkg: o.pkg, file: o.file, env: env, local: o.local}
}

// unalias follows type A = B for a named B, so that a type found under another
// name is the same declaration.
func (c *checker) unalias(o *typeObj, use bool) any {
	nt, ok := o.d.Type.(*ast.NamedType)
	if !o.d.Alias || !ok || len(nt.Args) > 0 || o.busy {
		return o
	}
	o.busy = true
	defer func() { o.busy = false }()
	if r := c.lookupType(o.scope(nil), nt, use); r != nil {
		return r
	}
	return o // the error is reported when it is resolved
}

func (f *fn) localType(d *ast.TypeDecl) {
	c := f.c
	if d.Name == "_" {
		return
	}
	for l := f.local; l != f.scope.types; l = l.up {
		if l.obj.d.Name == d.Name {
			f.errf(d.Pos, "%s is declared twice in this block", d.Name)
			return
		}
	}
	if f.hasVar(d.Name) {
		f.errf(d.Pos, "%s is already the name of a variable here", d.Name)
		return
	}
	key := localKey{d, f.top().hf.Sym}
	o := c.localTypes[key]
	if o == nil {
		o = &typeObj{pkg: f.pkg, file: f.file, d: d, sym: key.fn + "." + d.Name + "#" + itoa(len(c.localTypes)), env: f.env}
		c.localTypes[key] = o
		o.local = &localType{f.local, o}
	}
	f.local = &localType{f.local, o}
	if _, iface := d.Type.(*ast.InterfaceType); len(d.TypeParams) == 0 && !iface {
		c.typeInst(o, nil, d.Pos)
	}
}

func (f *fn) labeledBlock(s *ast.LabeledBlock) bool {
	var b *hir.Block
	term := false
	j := &jump{label: s.Label, plain: true, hl: &hir.Label{Name: s.Label}}
	f.jumps = append(f.jumps, j)
	b, term = f.stmtBlock(s.Body)
	f.jumps = f.jumps[:len(f.jumps)-1]
	f.emit(&hir.BlockStmt{Block: b, Label: j.hl})
	return term && !j.broken
}
