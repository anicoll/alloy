package check

import (
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/service"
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
		// Breadth first from all functions of the package, so that the chains
		// are the shortest.
		type step struct {
			h    *hir.Func
			from *step
		}
		var queue []*step
		seen := map[*hir.Func]bool{}
		for _, h := range c.funcs {
			if c.owners[h].pkg == p && !seen[h] {
				seen[h] = true
				queue = append(queue, &step{h: h})
			}
		}
		for i := 0; i < len(queue); i++ {
			s := queue[i]
			o := c.owners[s.h]
			if o.decl != nil && o.pkg.kind != pkgUser {
				if services, ok := usesNote(o.decl.Doc); ok {
					var chain []string
					var first *hir.Func
					for t := s; t != nil; t = t.from {
						if t.from == nil {
							first = t.h
						}
						if name := c.owners[t.h].name(); name != "" && (len(chain) == 0 || chain[0] != name) {
							chain = append([]string{name}, chain...)
						}
					}
					for _, sv := range services {
						k := key{module, sv}
						if old, ok := best[k]; !ok {
							order = append(order, k)
						} else if len(old.Chain) <= len(chain) {
							continue
						}
						best[k] = Use{module, sv, first.Pos, chain}
					}
					continue
				}
			}
			for _, g := range c.deps[s.h] {
				// What p doesn't import, directly or not, was handed to it: a
				// type argument of its generic function, for example.
				if q := c.owners[g].pkg; seen[g] || c.isConv(g) || q != nil && !imported[q] {
					continue
				}
				seen[g] = true
				queue = append(queue, &step{g, s})
			}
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
// interface. It refers to those of every type that is used as the first one
// anywhere in the program; whoever made the value answers for them.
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
