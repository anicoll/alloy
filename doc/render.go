package doc

import (
	"fmt"
	"slices"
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
		for _, l := range s.Lends {
			b.WriteString("    (" + l + ")\n")
		}
		for _, l := range strings.Split(s.Doc, "\n") {
			if l != "" {
				b.WriteString("    " + l + "\n")
			}
		}
		if line := s.UsesLine(); line != "" {
			b.WriteString("    Uses (found): " + line + "\n")
		}
	}
	return b.String()
}

const usesMore = "; more may be used through a function value, an interface, or C code"

// UsesText is the wording for what a function was found to use, without the
// "Uses (found): " in front of it: one service is "files, through x", more
// are "files (through x), net (through y)". With no services it is "unknown"
// when unknown is set, and "" when it is not.
func UsesText(services []string, via map[string]string, unknown bool) string {
	return formatUses(services, via, unknown, true)
}

func formatUses(services []string, via map[string]string, unknown, commaSingle bool) string {
	var entries []string
	for _, s := range services {
		if commaSingle && len(services) == 1 && via[s] != "" {
			entries = append(entries, s+", through "+via[s])
		} else if via[s] != "" {
			entries = append(entries, s+" (through "+via[s]+")")
		} else {
			entries = append(entries, s)
		}
	}
	text := strings.Join(entries, ", ")
	if text == "" && unknown {
		text = "unknown"
	}
	if unknown {
		text += usesMore
	}
	return text
}

// UsesLine is what follows "Uses (found): " for s, or "" when nothing was
// found and nothing may be used besides.
func (s Symbol) UsesLine() string {
	if len(s.Uses) == 0 && !s.Unknown {
		return ""
	}
	return UsesText(s.Uses, s.Via, s.Unknown)
}

// UsesListing is a line for each symbol found to use a service, or not known
// to use only what is listed, in the order of their names.
func (p *Package) UsesListing() string {
	var out []string
	for _, s := range slices.Concat(p.Symbols, p.Hidden) {
		if len(s.Uses) > 0 || s.Unknown {
			out = append(out, s.Name+": "+formatUses(s.Uses, s.Via, s.Unknown, false)+"\n")
		}
	}
	slices.Sort(out)
	return strings.Join(out, "")
}

// Borrowing is a line for each symbol with something in Lends, in the order of
// their names: "Parser.next: borrows what p borrows".
func (p *Package) Borrowing() string {
	var out []string
	for _, s := range slices.Concat(p.Symbols, p.Hidden) {
		if len(s.Lends) > 0 {
			out = append(out, s.Name+": "+strings.Join(s.Lends, "; ")+"\n")
		}
	}
	slices.Sort(out)
	return strings.Join(out, "")
}

// Page is the Markdown reference for one standard package, written to
// docs/std/<import path>.md (container/deque goes in a subdirectory).
// Generated from the comments in std/ by UPDATE=1 go test ./doc; don't
// edit. The same information is printed by alloyc doc <package>.
func Page(name string) (string, error) {
	p, err := Std(name)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	desc := firstLine(p.Doc)
	if desc == "" {
		desc = "Standard package " + name + "."
	}
	fmt.Fprintf(&b, "---\ntitle: %q\ndescription: %q\n---\n\n# Package %s\n", "Package "+name, desc, name)
	if p.Doc != "" {
		b.WriteString("\n" + renderDoc(p.Doc) + "\n")
	}
	// p.Symbols is sorted: constants, functions, then each type with
	// its methods. Methods on types this package does not declare
	// (string, []T) come last; group those by receiver below.
	var consts, funcs, types []Symbol
	methods := map[string][]Symbol{}
	var recvOrder []string
	for _, s := range p.Symbols {
		switch s.Kind {
		case "const":
			consts = append(consts, s)
		case "func":
			funcs = append(funcs, s)
		case "type":
			types = append(types, s)
		case "method":
			if _, seen := methods[s.Recv]; !seen {
				recvOrder = append(recvOrder, s.Recv)
			}
			methods[s.Recv] = append(methods[s.Recv], s)
		}
	}
	writeSection := func(heading string, syms []Symbol) {
		if len(syms) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n## %s\n", heading)
		for _, s := range syms {
			writeSymbol(&b, s)
		}
	}
	writeSection("Constants", consts)
	writeSection("Functions", funcs)
	if len(types) > 0 {
		b.WriteString("\n## Types\n")
		for _, t := range types {
			fmt.Fprintf(&b, "\n### %s\n", t.Name)
			writeSymbol(&b, t)
			for _, m := range methods[t.Name] {
				writeSymbol(&b, m)
			}
			delete(methods, t.Name)
		}
	}
	// Methods left are on receivers declared elsewhere (string, []T).
	for _, recv := range recvOrder {
		if ms, ok := methods[recv]; ok && len(ms) > 0 {
			fmt.Fprintf(&b, "\n## Methods on %s\n", recv)
			for _, m := range ms {
				writeSymbol(&b, m)
			}
		}
	}
	return b.String(), nil
}

// StdIndex is the Markdown index of the standard library packages,
// docs/std/_index.md. The site lists the generated package pages from
// it; this file only carries the introduction.
func StdIndex() (string, error) {
	return `---
title: "Standard library"
description: "Every standard package, generated from the comments in std/."
---

# Standard library

Generated from the comments in ` + "`std/`" + ` by ` + "`UPDATE=1 go test ./doc`" + `; don't edit.
The same information is printed by ` + "`alloyc doc <package>[.<symbol>]`" + `.

Packages are a subset of Go's, under the same names where they exist.
`, nil
}

func writeSymbol(b *strings.Builder, s Symbol) {
	fmt.Fprintf(b, "\n```\n%s\n```\n", s.Sig)
	if s.Doc != "" {
		b.WriteString("\n" + renderDoc(s.Doc) + "\n")
	}
}

// renderDoc returns a doc comment as Markdown. A run of tab-indented
// lines is an example: fence it as Alloy code, dropping the tab.
func renderDoc(doc string) string {
	doc = strings.Replace(doc, "\nUses: ", "\n\nUses: ", 1) // a paragraph of its own
	var b strings.Builder
	var code []string
	flush := func() {
		if len(code) > 0 {
			b.WriteString("\n```go\n" + strings.Join(code, "\n") + "\n```\n")
			code = nil
		}
	}
	for _, l := range strings.Split(doc, "\n") {
		if rest, ok := strings.CutPrefix(l, "\t"); ok {
			code = append(code, rest)
			continue
		}
		flush()
		b.WriteString(l + "\n")
	}
	flush()
	return strings.TrimRight(b.String(), "\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
