package check

import (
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
// It answers for the methods of a value the program hands it too, if they are of
// a package it imports. An http.Client gives it the network whoever made it, and
// who did can't be told: the type parameter that the client came for may hold
// one that the module made.
func (c *checker) uses() []Use {
	type key struct{ module, service string }
	best := map[key]Use{}
	var order []key
	for _, p := range c.pkgList {
		module := c.in.Modules[p.path]
		if p.kind != pkgUser || module == "" {
			continue
		}
		imported := c.importedBy(p)
		var roots []*hir.Func
		for _, h := range c.funcs {
			if c.owners[h].pkg == p {
				roots = append(roots, h)
			}
		}
		c.reached(roots, imported, func(services, chain []string, pos ast.Pos) {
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
func (c *checker) reached(roots []*hir.Func, imported map[*pkg]bool, found func(services, chain []string, pos ast.Pos)) {
	type step struct {
		h    *hir.Func
		from *step
	}
	var queue []*step
	seen := map[*hir.Func]bool{}
	visit := func(h *hir.Func, from *step) {
		// What the package doesn't import, directly or not, was handed to it.
		if o := c.owners[h]; seen[h] || o.pkg != nil && !imported[o.pkg] {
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
		for _, h := range c.edges(s.h) {
			visit(h, s)
		}
	}
}

// edges are the functions h can run: what it calls, and the methods of the
// types it boxes as an interface, for the interfaces those values can be
// converted to as well.
func (c *checker) edges(h *hir.Func) []*hir.Func {
	out := append([]*hir.Func{}, c.deps[h]...)
	for _, b := range c.boxed[h] {
		for _, to := range c.convertible(b.iface) {
			if i, ok := c.vtableIdx[vtableKey{to, b.t}]; ok {
				out = append(out, c.vtables[i].Methods...)
			}
		}
	}
	return out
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

// pkgName is how o's package is called in messages. The root package of the
// program is collected under the name "main" whatever its files declare, so
// for it the declared name is the one to use.
func (o owner) pkgName() string {
	if o.pkg != nil && o.pkg.kind == pkgUser && o.pkg.path == "" {
		for _, f := range o.pkg.files {
			if f.ast != nil && f.ast.Package != "" {
				return f.ast.Package
			}
		}
	}
	return o.pkg.name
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
		return o.pkgName() + ", internally"
	}
	name := o.decl.Name
	if o.decl.Recv != nil {
		if _, named := o.decl.Recv.Type.(*ast.NamedType); named {
			t, _, _ := strings.Cut(typeString(o.decl.Recv.Type), "[")
			name = t + "." + name
		} else {
			// A receiver that is not a named type, []T.contains: there is
			// no package to put in front, and cutting at "[" left ".".
			return typeString(o.decl.Recv.Type) + "." + name
		}
	}
	if o.pkg.kind == pkgPrelude {
		return name
	}
	return o.pkgName() + "." + name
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
