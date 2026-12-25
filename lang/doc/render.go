package doc

import (
	"fmt"
	"strings"
)

// Lookup returns the symbols called name: a function, constant or type (with
// its methods), or a method written Type.Method.
func (p *Package) Lookup(name string) []Symbol {
	var out []Symbol
	for _, s := range p.Symbols {
		if s.Name == name || s.Recv == name || strings.TrimPrefix(s.Name, "[]T.") == name {
			out = append(out, s)
		}
	}
	return out
}

// Text is what "alloyc doc" prints: the whole package, or only the given symbols.
func (p *Package) Text(symbols []Symbol) string {
	var b strings.Builder
	if symbols == nil {
		fmt.Fprintf(&b, "package %s\n", p.Name)
		if p.Doc != "" {
			b.WriteString("\n" + p.Doc + "\n")
		}
		symbols = p.Symbols
	}
	for _, s := range symbols {
		b.WriteString("\n" + s.Sig + "\n")
		for _, l := range strings.Split(s.Doc, "\n") {
			if l != "" {
				b.WriteString("    " + l + "\n")
			}
		}
	}
	return b.String()
}

// Index is the Markdown reference of the standard library, docs/STD.md.
func Index() (string, error) {
	var b, body strings.Builder
	b.WriteString("# Standard library\n\nGenerated from the comments in `std/` by `UPDATE=1 go test ./doc`; don't edit.\nThe same text is printed by `alloyc doc <package>[.<symbol>]`.\n\n")
	for _, name := range StdPackages() {
		p, err := Std(name)
		if err != nil {
			return "", err
		}
		// A heading's anchor has no slashes.
		fmt.Fprintf(&b, "- [%s](#package-%s)\n", name, strings.ReplaceAll(name, "/", ""))
		fmt.Fprintf(&body, "\n## package %s\n", name)
		if p.Doc != "" {
			// The examples in a package comment are indented by a tab.
			body.WriteString("\n" + p.Doc + "\n")
		}
		for _, s := range p.Symbols {
			fmt.Fprintf(&body, "\n```\n%s\n```\n", s.Sig)
			if s.Doc != "" {
				body.WriteString("\n" + s.Doc + "\n")
			}
		}
	}
	return b.String() + body.String(), nil
}
