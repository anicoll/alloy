package doc

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/std"
)

// Symbol is one exported declaration of a package.
type Symbol struct {
	Name string // "Split", or "Builder.Write" for a method
	Recv string // the type of a method
	Kind string // "const", "func", "method" or "type"
	Sig  string
	Doc  string
	File string
	Line int
	Col  int
	// Lends says what the result borrows and what is kept of the arguments.
	// Whoever makes the package fills it in: it takes a compiler.
	Lends []string
	// Uses are the services the function was found to reach, in the order
	// of service.All; Via is, for each of them, the chain by which it is
	// reached, and Unknown says it may reach more than Uses. Whoever makes
	// the package fills these in, as for Lends.
	Uses    []string
	Via     map[string]string
	Unknown bool
}

// Package is what there is to say about a package.
type Package struct {
	Name string
	Dir  string // "" for a standard package
	Doc  string
	// Hidden are the public methods of private types, which others can still
	// call: on what a function returns, or through a type that embeds one.
	Hidden  []Symbol
	Symbols []Symbol // types with their methods after them, then the rest by kind
}

// StdPackages lists the standard packages by import path, "prelude" among them.
// A directory that only holds other packages, such as "container", is not one.
func StdPackages() []string {
	found := map[string]bool{"fmt": true}
	fs.WalkDir(std.FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && isSource(e.Name()) && path.Dir(p) != "." {
			found[path.Dir(p)] = true
		}
		return nil
	})
	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

type source struct {
	name string
	src  []byte
}

// Std describes a standard package.
func Std(name string) (*Package, error) {
	if name == "fmt" {
		return fmtPackage(), nil
	}
	entries, err := fs.ReadDir(std.FS, name)
	if err != nil {
		return nil, fmt.Errorf("there is no standard package %q", name)
	}
	var files []source
	for _, e := range entries {
		if isSource(e.Name()) {
			p := path.Join(name, e.Name())
			b, err := fs.ReadFile(std.FS, p)
			if err != nil {
				return nil, err
			}
			files = append(files, source{"std/" + p, b})
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("there is no standard package %q", name)
	}
	p, err := load(files, name == "prelude")
	if err != nil {
		return nil, err
	}
	if more := expanded(name); more != nil {
		p.Symbols = append(p.Symbols, more...)
		p.sort()
	}
	if name == "prelude" {
		p.Name = "prelude"
		p.Doc = "The prelude is what every file has without an import: the built-in functions\nand the methods of lists, strings, maps, options and results."
		p.Symbols = append(builtins(), p.Symbols...)
	}
	return p, nil
}

// Dir describes the package in a directory.
func Dir(dir string) (*Package, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []source
	for _, e := range entries {
		if !e.IsDir() && isSource(e.Name()) {
			name := filepath.Join(dir, e.Name())
			b, err := os.ReadFile(name)
			if err != nil {
				return nil, err
			}
			files = append(files, source{name, b})
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no .alloy files", dir)
	}
	p, err := load(files, false)
	if p != nil {
		p.Dir = dir
	}
	return p, err
}

func isSource(name string) bool {
	return strings.HasSuffix(name, ".alloy") && !strings.HasSuffix(name, "_test.alloy")
}

func exportedName(n string) bool { return n != "" && n[0] >= 'A' && n[0] <= 'Z' }

// receiver is the name of the type a method is on.
func receiver(t ast.TypeExpr) string {
	switch t := t.(type) {
	case *ast.NamedType:
		return t.Name
	case *ast.ListType:
		return "[]" + receiver(t.Elem)
	case *ast.BoxType:
		return receiver(t.Elem)
	case *ast.RefType:
		return receiver(t.Elem)
	}
	return ""
}

func load(files []source, prelude bool) (*Package, error) {
	// In the prelude, everything not marked as internal can be used; elsewhere
	// what is capitalised.
	public := exportedName
	if prelude {
		public = func(n string) bool { return n != "" && !strings.HasPrefix(n, "__") }
	}
	p := &Package{}
	for _, f := range files {
		var d diag.List
		tree := parser.ParseFile(f.name, f.src, &d)
		if d.HasErrors() {
			return nil, fmt.Errorf("%s: %s", d.Diags[0].Pos, d.Diags[0].Msg)
		}
		lines := strings.Split(string(f.src), "\n")
		if p.Name == "" {
			p.Name = tree.Package
		}
		for i, l := range lines {
			if strings.HasPrefix(l, "package ") {
				if c := CommentLines(lines, i+1); c != "" && len(c) > len(p.Doc) {
					p.Doc = c
				}
				break
			}
		}
		add := func(s Symbol, pos ast.Pos) {
			s.File, s.Line, s.Col, s.Doc = pos.File, pos.Line, pos.Col, CommentLines(lines, pos.Line)
			p.Symbols = append(p.Symbols, s)
		}
		for _, decl := range tree.Decls {
			switch x := decl.(type) {
			case *ast.FuncDecl:
				if x.Extern || !public(x.Name) || (x.Recv != nil && x.Name == "drop") {
					continue
				}
				if x.Recv == nil {
					add(Symbol{Name: x.Name, Kind: "func", Sig: Signature(x)}, x.Pos)
					continue
				}
				r := receiver(x.Recv.Type)
				s := Symbol{Name: r + "." + x.Name, Recv: r, Kind: "method", Sig: Signature(x)}
				if strings.HasPrefix(r, "[]") || public(r) || r == "string" || r == "error" {
					add(s, x.Pos)
				} else {
					s.File, s.Line, s.Col = x.Pos.File, x.Pos.Line, x.Pos.Col
					p.Hidden = append(p.Hidden, s)
				}
			case *ast.ConstDecl:
				if public(x.Name) {
					add(Symbol{Name: x.Name, Kind: "const", Sig: Signature(x)}, x.Pos)
				}
			case *ast.TypeDecl:
				if public(x.Name) {
					add(Symbol{Name: x.Name, Kind: "type", Sig: typeSignature(x, public)}, x.Pos)
				}
			}
		}
	}
	p.sort()
	return p, nil
}

// typeSignature is a type declaration with only what others can reach.
func typeSignature(d *ast.TypeDecl, public func(string) bool) string {
	st, ok := d.Type.(*ast.StructType)
	if !ok {
		return Signature(d)
	}
	c, s := *d, *st
	s.Fields = nil
	for _, f := range st.Fields {
		if public(f.Name) {
			s.Fields = append(s.Fields, f)
		}
	}
	c.Type = &s
	out := Signature(&c)
	if len(s.Fields) < len(st.Fields) {
		out = strings.TrimRight(out, " {}\n")
		if len(s.Fields) == 0 {
			return out + " { /* unexported fields */ }"
		}
		return out + "\n\t// unexported fields\n}"
	}
	return out
}

// sort puts constants first, then functions, then each type with its methods.
func (p *Package) sort() {
	types := map[string]bool{}
	for _, s := range p.Symbols {
		if s.Kind == "type" {
			types[s.Name] = true
		}
	}
	key := func(s Symbol) string {
		switch {
		case s.Kind == "const":
			return "0"
		case s.Kind == "func":
			return "1" + s.Name
		case s.Kind == "type":
			return "2" + s.Name
		case types[s.Recv]:
			return "2" + s.Recv + "." + s.Name
		}
		return "3" + s.Name
	}
	sort.SliceStable(p.Symbols, func(i, j int) bool { return key(p.Symbols[i]) < key(p.Symbols[j]) })
}

// fmt and the built-in functions are part of the compiler, so they are
// described here rather than in a source file.
func fmtPackage() *Package {
	p := &Package{Name: "fmt", Doc: "Package fmt formats text. The calls are expanded by the compiler, which checks\nthe verbs against the arguments, so no values are boxed at run time.\nVerbs: %v %d %s %q %f %e %g %x %X %o %b %c %t %T, with width, precision and flags."}
	for _, f := range [][2]string{
		{"func Eprint(args ...any)", "Eprint writes its arguments to standard error."},
		{"func Eprintf(format string, args ...any)", "Eprintf writes formatted text to standard error."},
		{"func Eprintln(args ...any)", "Eprintln writes its arguments with spaces between them and a newline to\nstandard error."},
		{"func Errorf(format string, args ...any) error", "Errorf makes an error with the formatted message."},
		{"func Fprint(w, args ...any)", "Fprint writes its arguments to a writer."},
		{"func Fprintf(w, format string, args ...any)", "Fprintf writes formatted text to a writer."},
		{"func Fprintln(w, args ...any)", "Fprintln writes its arguments with spaces between them and a newline."},
		{"func Print(args ...any)", "Print writes its arguments to standard output."},
		{"func Printf(format string, args ...any)", "Printf writes formatted text to standard output."},
		{"func Println(args ...any)", "Println writes its arguments with spaces between them and a newline."},
		{"func Sprint(args ...any) string", "Sprint returns what Print would write."},
		{"func Sprintf(format string, args ...any) string", "Sprintf returns the formatted text."},
		{"func Sprintln(args ...any) string", "Sprintln returns what Println would write."},
	} {
		name, _, _ := strings.Cut(strings.TrimPrefix(f[0], "func "), "(")
		p.Symbols = append(p.Symbols, Symbol{Name: name, Kind: "func", Sig: f[0], Doc: f[1]})
	}
	return p
}

func builtins() []Symbol {
	var out []Symbol
	for _, f := range [][3]string{
		{"append", "func append(xs []T, more ...T) []T", "append adds values to a list, which it takes over and gives back: xs = append(xs, v)."},
		{"box", "func box(v T) *T", "box moves a value to the heap."},
		{"cap", "func cap(x) int", "cap is how many elements a list or channel holds without growing."},
		{"close", "func close(ch chan T)", "close ends a channel: receivers get what is left and then None."},
		{"copy", "func copy(dst mut []T, src []T) int", "copy copies as many elements as fit and returns how many."},
		{"delete", "func delete(m mut map[K]V, key K)", "delete removes a key from a map."},
		{"len", "func len(x) int", "len is the length of a string (in bytes), list, array, map or channel."},
		{"make", "func make(T, size ...int) T", "make creates a list, map or channel: make([]T, n), make(map[K]V), make(chan T, n)."},
		{"max", "func max(a, b T, more ...T) T", "max is the greatest of its arguments."},
		{"min", "func min(a, b T, more ...T) T", "min is the least of its arguments."},
		{"move", "func move(v T) T", "move gives a value away explicitly."},
		{"panic", "func panic(msg string)", "panic stops the program with a message and a stack trace."},
		{"replace", "func replace(place mut T, v T) T", "replace puts v in a place and returns what was there."},
		{"swap", "func swap(a mut T, b mut T)", "swap exchanges two places."},
	} {
		out = append(out, Symbol{Name: f[0], Kind: "func", Sig: f[1], Doc: f[2]})
	}
	return out
}
