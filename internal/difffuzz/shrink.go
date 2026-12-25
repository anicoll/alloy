package main

// blocks lists every block of the program.
func blocks(x *Node, out *[]*Node, seen map[*Node]bool) {
	if seen[x] {
		return
	}
	seen[x] = true
	if x.Block {
		*out = append(*out, x)
		for _, s := range x.Stmts {
			blocks(s, out, seen)
		}
		return
	}
	for _, k := range x.Kids {
		blocks(k, out, seen)
	}
}

// Shrink deletes statements while the program still fails the same way, at
// most tries times.
func Shrink(p *Program, dir string, c Config, class string, tries int) {
	still := func() bool {
		if tries <= 0 {
			return false
		}
		tries--
		f := Compare(p, dir, c)
		return f != nil && f.Class == class
	}
	if s := p.probe.A; s != "" {
		old := *p.probe
		p.probe.A, p.probe.G, p.probe.Kids = "", "", nil
		if !still() {
			*p.probe = old
		}
	}
	for changed := true; changed && tries > 0; {
		changed = false
		var bs []*Node
		seen := map[*Node]bool{}
		for _, root := range []*Node{p.main, p.decls} {
			blocks(root, &bs, seen)
		}
		for _, b := range bs {
			// Halves first, then ever smaller runs.
			for size := max(len(b.Stmts)/2, 1); size > 0 && tries > 0; size /= 2 {
				for i := 0; i+size <= len(b.Stmts) && tries > 0; {
					old := b.Stmts
					b.Stmts = append(append([]*Node(nil), old[:i]...), old[i+size:]...)
					if still() {
						changed = true
						continue
					}
					b.Stmts = old
					i += size
				}
			}
		}
	}
}
