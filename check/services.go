package check

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
	"github.com/anicoll/alloy/types"
)

// A function of std that gives access to a service (service.All) says so in its
// Doc, in a line "Uses: files, net". Methods of an open file or connection
// don't: whoever has the value was given the access. TestServices checks that no
// line is missing.

// owner is where a function comes from. A func literal has no decl. Functions
// that the compiler writes have no owner.
type owner struct {
	pkg  *pkg
	decl *ast.FuncDecl
	recv *types.Type   // of a method
	args []*types.Type // what its type parameters are, and those of the function around it
}

func newOwner(p *pkg, decl *ast.FuncDecl, h *hir.Func, env map[string]*types.Type) owner {
	o := owner{pkg: p, decl: decl}
	if decl != nil && decl.Recv != nil && len(h.Params) > 0 {
		for o.recv = h.Params[0].Type; o.recv.Kind == types.Ref || o.recv.Kind == types.Box; {
			o.recv = o.recv.Elem
		}
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		o.args = append(o.args, env[name])
	}
	return o
}

// boxing is where a value of the type t becomes an interface value.
type boxing struct{ t, iface *types.Type }

// usesNote returns the services on the "Uses:" line of a Doc. "Uses: nothing"
// is for a function of std that reaches a service without giving its caller
// access to it.
func usesNote(doc string) (services []string, ok bool) {
	for _, line := range strings.Split(doc, "\n") {
		if rest, found := strings.CutPrefix(line, "Uses:"); found {
			for _, s := range strings.Split(strings.TrimSuffix(strings.TrimSpace(rest), "."), ",") {
				if s = strings.TrimSpace(s); s != "nothing" {
					services = append(services, s)
				}
			}
			return services, true
		}
	}
	return nil, false
}

// Use is how a module reaches a service.
type Use struct {
	Module, Service string
	Pos             ast.Pos  // of the function of the module that the chain starts at
	Chain           []string // functions, from one of the module to one of std
}

// uses finds what the functions of each dependency reach, called or not: what a
// project has to allow then depends on the versions it uses, and not on which
// functions it calls. A generic function that nothing instantiates has no code,
// and isn't looked at.
//
// A module answers for what the modules it imports do for it. Otherwise one
// that isn't allowed something could have another do it.
//
// It doesn't answer for the methods of what the program hands it. An interface
// value has no dependencies here, but an interface parameter is a type parameter
// in disguise, so the methods of the types that the program chose for those of a
// function are left out (handed).
func (c *checker) uses() []Use {
	type key struct{ module, service string }
	best := map[key]Use{}
	var order []key
	own := c.ownTypes()
	for _, p := range c.pkgList {
		module := c.in.Modules[p.path]
		if p.kind != pkgUser || module == "" {
			continue
		}
		imported := c.importedBy(p)
		// Functions with the same types handed to them are walked together.
		type group struct {
			handed map[*types.Type]bool
			roots  []*hir.Func
		}
		groups := map[string]*group{}
		var names []string
		for _, h := range c.funcs {
			o := c.owners[h]
			if o.pkg != p {
				continue
			}
			g := &group{handed: map[*types.Type]bool{}}
			for _, t := range o.args {
				eachType(t, func(t *types.Type) {
					if !own[t] {
						g.handed[t] = true
					}
				})
			}
			var ids []int
			for t := range g.handed {
				ids = append(ids, t.ID())
			}
			slices.Sort(ids)
			name := fmt.Sprint(ids)
			if groups[name] == nil {
				groups[name] = g
				names = append(names, name)
			}
			groups[name].roots = append(groups[name].roots, h)
		}
		for _, name := range names {
			g := groups[name]
			c.reached(g.roots, imported, g.handed, func(services, chain []string, pos ast.Pos) {
				for _, sv := range services {
					k := key{module, sv}
					if old, ok := best[k]; !ok {
						order = append(order, k)
					} else if len(old.Chain) <= len(chain) {
						continue
					}
					best[k] = Use{module, sv, pos, chain}
				}
			})
		}
	}
	var out []Use
	for _, k := range order {
		out = append(out, best[k])
	}
	slices.SortStableFunc(out, func(a, b Use) int {
		if d := strings.Compare(a.Module, b.Module); d != 0 {
			return d
		}
		return slices.Index(service.All, a.Service) - slices.Index(service.All, b.Service)
	})
	return out
}

// reached walks from the roots to the functions of std with a "Uses:" line,
// breadth first, so that the chains are the shortest.
func (c *checker) reached(roots []*hir.Func, imported map[*pkg]bool, handed map[*types.Type]bool, found func(services, chain []string, pos ast.Pos)) {
	type step struct {
		h    *hir.Func
		from *step
	}
	var queue []*step
	seen := map[*hir.Func]bool{}
	visit := func(h *hir.Func, from *step) {
		// What the package doesn't import, directly or not, was handed to it.
		if o := c.owners[h]; seen[h] || o.pkg != nil && !imported[o.pkg] || handed[o.recv] {
			return
		}
		seen[h] = true
		queue = append(queue, &step{h, from})
	}
	for _, h := range roots {
		seen[h] = true
		queue = append(queue, &step{h: h})
	}
	for i := 0; i < len(queue); i++ {
		s := queue[i]
		if o := c.owners[s.h]; o.decl != nil && o.pkg.kind != pkgUser {
			if services, ok := usesNote(o.decl.Doc); ok {
				var chain []string
				pos := s.h.Pos
				for t := s; t != nil; t = t.from {
					pos = t.h.Pos
					if name := c.owners[t.h].name(); name != "" && (len(chain) == 0 || chain[0] != name) {
						chain = append([]string{name}, chain...)
					}
				}
				found(services, chain, pos)
				continue
			}
		}
		// A conversion of an interface value refers to the methods of all types
		// that are used as such a value in the program. Whoever made the value
		// answers for them instead: for those of the interface, which are among
		// the deps, and for those of the interfaces that it can be converted to.
		if c.isConv(s.h) {
			continue
		}
		for _, h := range c.deps[s.h] {
			visit(h, s)
		}
		for _, b := range c.boxed[s.h] {
			if handed[b.t] {
				continue
			}
			for _, to := range c.convertible(b.iface) {
				if i, ok := c.vtableIdx[vtableKey{to, b.t}]; ok {
					for _, h := range c.vtables[i].Methods {
						visit(h, s)
					}
				}
			}
		}
	}
}

// convertible lists the interfaces that the program converts values of it to,
// at once or by way of others.
func (c *checker) convertible(it *types.Type) []*types.Type {
	seen := map[*types.Type]bool{it: true}
	queue := []*types.Type{it}
	for i := 0; i < len(queue); i++ {
		for _, cv := range c.convs {
			if cv.from == queue[i] && !seen[cv.to] {
				seen[cv.to] = true
				queue = append(queue, cv.to)
			}
		}
	}
	return queue[1:]
}

// ownTypes are the types that the code of dependencies has values of by itself,
// and not because they were chosen for a type parameter. Such a value may be one
// that the dependency made.
func (c *checker) ownTypes() map[*types.Type]bool {
	own := map[*types.Type]bool{}
	for _, h := range c.funcs {
		o := c.owners[h]
		if o.pkg == nil || c.in.Modules[o.pkg.path] == "" || o.pkg.kind != pkgUser {
			continue
		}
		chosen := map[*types.Type]bool{}
		for _, t := range o.args {
			eachType(t, func(t *types.Type) { chosen[t] = true })
		}
		note := func(t *types.Type) {
			eachType(t, func(t *types.Type) {
				if !chosen[t] {
					own[t] = true
				}
			})
		}
		typesIn(reflect.ValueOf(h), map[any]bool{}, note)
		for _, g := range c.deps[h] {
			for _, t := range c.owners[g].args {
				note(t)
			}
		}
	}
	return own
}

// eachType calls visit for t and the types it is made of.
func eachType(t *types.Type, visit func(*types.Type)) {
	seen := map[*types.Type]bool{}
	var walk func(t *types.Type)
	walk = func(t *types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		visit(t)
		walk(t.Elem)
		walk(t.Result)
		for _, e := range t.Elems {
			walk(e)
		}
		if n := t.Named; n != nil {
			for _, a := range n.Args {
				walk(a)
			}
			for _, f := range n.Fields {
				walk(f.Type)
			}
			for _, v := range n.Variants {
				for _, e := range v.Types {
					walk(e)
				}
			}
		}
	}
	walk(t)
}

// typesIn finds the types in the body of a function, whatever holds them, and
// leaves out other functions.
func typesIn(v reflect.Value, seen map[any]bool, note func(*types.Type)) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			typesIn(v.Elem(), seen, note)
		}
	case reflect.Pointer:
		if v.IsNil() || !v.CanInterface() || seen[v.Interface()] {
			return
		}
		x := v.Interface()
		if len(seen) > 0 {
			if _, other := x.(*hir.Func); other {
				return
			}
		}
		seen[x] = true
		if t, ok := x.(*types.Type); ok {
			note(t)
			return
		}
		typesIn(v.Elem(), seen, note)
	case reflect.Struct:
		for i := range v.NumField() {
			typesIn(v.Field(i), seen, note)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			typesIn(v.Index(i), seen, note)
		}
	}
}

// name is how a function is called in messages, "os.Open" or "csv.Reader.Read".
// The compiler calls rt_out_write itself where the whole text is known.
func (o owner) name() string {
	switch {
	case o.decl == nil:
		return "" // the function around it is not known
	case o.pkg.kind == pkgPrelude && (strings.HasPrefix(o.decl.Name, "__fmt_std") || o.decl.Name == "rt_out_write"):
		return "fmt.Println or the like"
	case strings.HasPrefix(o.decl.Name, "__"):
		return o.pkg.name + ", internally"
	}
	name := o.decl.Name
	if o.decl.Recv != nil {
		t, _, _ := strings.Cut(typeString(o.decl.Recv.Type), "[")
		name = t + "." + name
	}
	if o.pkg.kind == pkgPrelude {
		return name
	}
	return o.pkg.name + "." + name
}

// isConv reports whether h finds the methods of an interface value for another
// interface.
func (c *checker) isConv(h *hir.Func) bool { return strings.HasPrefix(h.Sym, "vtable$") }

// importedBy is p and what it imports, directly or not, and the prelude.
func (c *checker) importedBy(p *pkg) map[*pkg]bool {
	seen := map[*pkg]bool{c.prelude: true, p: true}
	queue := []*pkg{p}
	for i := 0; i < len(queue); i++ {
		for _, f := range queue[i].files {
			for _, im := range f.imports {
				if !seen[im.pkg] {
					seen[im.pkg] = true
					queue = append(queue, im.pkg)
				}
			}
		}
	}
	return seen
}

// checkServices reports the dependencies that use what they aren't allowed.
func (c *checker) checkServices() {
	if len(c.in.Modules) == 0 {
		return
	}
	uses := c.uses()
	for i := 0; i < len(uses); {
		module := uses[i].Module
		allow := slices.Clone(c.in.Allow[module])
		var refused []Use
		for ; i < len(uses) && uses[i].Module == module; i++ {
			if !slices.Contains(allow, uses[i].Service) {
				refused = append(refused, uses[i])
			}
		}
		if len(refused) == 0 {
			continue
		}
		var names []string
		for _, u := range refused {
			names = append(names, u.Service)
		}
		help := "if you trust it with that, " + map[bool]string{true: "add to alloy.mod", false: "change its line in alloy.mod to"}[len(allow) == 0] +
			":  " + service.AllowLine(module, append(allow, names...))
		for _, u := range refused {
			help += "\n    " + u.String()
		}
		c.errf(refused[0].Pos, "the module %s uses %s, which alloy.mod doesn't allow it", module, service.List(names)).Help = help
	}
}

func (u Use) String() string { return u.Service + ": " + strings.Join(u.Chain, " -> ") }
