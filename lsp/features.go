package lsp

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
	"github.com/anicoll/alloy/std"
)

func (s *server) hover(path string, p position) (any, error) {
	x := s.index(path)
	o, sym, ok := x.lookup(path, p)
	if !ok {
		return nil, nil
	}
	sig, note := x.describe(sym)
	text := "```alloy\n" + sig + "\n```"
	if note != "" {
		text += "\n\n" + note
	}
	return map[string]any{
		"contents": map[string]any{"kind": "markdown", "value": text},
		"range":    x.rangeAt(o.at, sym.name),
	}, nil
}

// fileURI is where an editor can read a source file; std files are written out
// of the compiler first.
func (s *server) fileURI(file string) (string, error) {
	rest, isStd := strings.CutPrefix(file, "std/")
	if !isStd {
		return uriOf(file), nil
	}
	if s.stdDir == "" {
		root, err := os.UserCacheDir()
		if err != nil {
			root = os.TempDir()
		}
		s.stdDir = filepath.Join(root, "alloyc", "std-src")
	}
	b, err := fs.ReadFile(std.FS, rest)
	if err != nil {
		return "", err
	}
	out := filepath.Join(s.stdDir, filepath.FromSlash(rest))
	if old, err := os.ReadFile(out); err != nil || string(old) != string(b) {
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return "", err
		}
	}
	return uriOf(out), nil
}

func (s *server) definition(path string, p position) (any, error) {
	x := s.index(path)
	_, sym, ok := x.lookup(path, p)
	if !ok {
		return nil, nil
	}
	uri, err := s.fileURI(sym.def.file)
	if err != nil {
		return nil, err
	}
	return location{uri, x.rangeAt(sym.def, sym.name)}, nil
}

func (s *server) references(path string, p position, withDecl bool) (any, error) {
	x := s.index(path)
	_, sym, ok := x.lookup(path, p)
	out := []location{}
	if !ok {
		return out, nil
	}
	for _, o := range x.occs {
		if o.sym != sym.def || o.decl && !withDecl || strings.HasPrefix(o.at.file, "std/") {
			continue
		}
		out = append(out, location{uriOf(o.at.file), x.rangeAt(o.at, sym.name)})
	}
	return out, nil
}

// ---- rename ----

func failed(msg string) error { return &rpcError{codeRequestFailed, msg} }

func (s *server) renamable(path string, p position) (*index, occurrence, *symbol, error) {
	x := s.index(path)
	o, sym, ok := x.lookup(path, p)
	switch {
	case !ok:
		return nil, o, nil, failed("there is nothing to rename here")
	case strings.HasPrefix(sym.def.file, "std/"):
		return nil, o, nil, failed(sym.name + " belongs to the standard library")
	case x.a.Downloaded(sym.def.file):
		return nil, o, nil, failed(sym.name + " belongs to a downloaded module")
	}
	return x, o, sym, nil
}

func (s *server) prepareRename(path string, p position) (any, error) {
	x, o, sym, err := s.renamable(path, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"range": x.rangeAt(o.at, sym.name), "placeholder": sym.name}, nil
}

type textEdit struct {
	Range   textRange `json:"range"`
	NewText string    `json:"newText"`
}

func (s *server) rename(path string, p position, name string) (any, error) {
	x, _, sym, err := s.renamable(path, p)
	if err != nil {
		return nil, err
	}
	t := parser.Scan([]byte(name))
	if len(t) != 1 || t[0].Kind != parser.TokIdent || t[0].Text != name || name == "_" {
		return nil, failed("\"" + name + "\" is not a name")
	}
	// Nothing inside a generic function that is never used has been looked at,
	// nor inside a shape pattern's arm that no type takes, so an occurrence
	// there would be missed.
	for _, fn := range x.a.Info.Unchecked {
		if x.mentions(fn.Pos, sym.name) {
			return nil, failed("can't rename safely: the generic function " + fn.Name + " is never used, so it can't be checked whether its " + sym.name + " is this one")
		}
	}
	for _, pos := range x.a.Info.Skipped {
		if x.mentions(pos, sym.name) {
			return nil, failed(fmt.Sprintf("can't rename safely: no type takes the arm at %s:%d, so it can't be checked whether its %s is this one", filepath.Base(pos.File), pos.Line, sym.name))
		}
	}
	edits := map[string][]textEdit{}
	changed := map[string][]byte{}
	spots := map[string][]spot{}
	for _, o := range x.occs {
		if o.sym == sym.def {
			edits[uriOf(o.at.file)] = append(edits[uriOf(o.at.file)], textEdit{x.rangeAt(o.at, sym.name), name})
			spots[o.at.file] = append(spots[o.at.file], o.at)
		}
	}
	// Try it: a rename that brings new errors (a clash, a missed use, a name
	// that is no longer exported) is refused.
	for f, ss := range spots {
		lines := append([]string(nil), x.srcLines(f)...)
		for i := len(ss) - 1; i >= 0; i-- { // occs are in order
			l := lines[ss[i].line-1]
			lines[ss[i].line-1] = l[:ss[i].col-1] + name + l[ss[i].col-1+len(sym.name):]
		}
		changed[f] = []byte(strings.Join(lines, "\n"))
	}
	overlay := map[string][]byte{}
	for f, b := range s.docs {
		overlay[f] = b
	}
	for f, b := range changed {
		overlay[f] = b
	}
	after := newIndex(path, overlay)
	if msg := newErrors(x.a.Diags, after.a.Diags, sym.name, name); msg != "" {
		return nil, failed("renaming " + sym.name + " to " + name + " would break the program: " + msg)
	}
	return map[string]any{"changes": edits}, nil
}

// mentions reports whether name is written in what starts at pos: a function,
// an arm of a match or a block. It ends where its first braces close, or at the
// "," or the bracket that ends an arm.
func (x *index) mentions(pos ast.Pos, name string) bool {
	ts := x.toks(pos.File)
	depth := 0
	for i := tokenFrom(ts, pos.Line, pos.Col); i < len(ts); i++ {
		switch ts[i].Text {
		case "{", "(", "[":
			depth++
		case "}", ")", "]":
			depth--
			if depth < 0 || depth == 0 && ts[i].Text == "}" {
				return false
			}
		case ",":
			if depth == 0 {
				return false
			}
		case name:
			return true
		}
	}
	return false
}

// newErrors reports an error of after that before didn't have.
func newErrors(before, after []diag.Diag, old, new string) string {
	count := map[string]int{}
	for _, d := range before {
		count[strings.ReplaceAll(d.Msg, old, new)]++
	}
	for _, d := range after {
		if count[d.Msg] == 0 {
			return d.Msg
		}
		count[d.Msg]--
	}
	return ""
}

// ---- formatting ----

func (s *server) formatting(path string) (any, error) {
	src, err := s.text(path)
	if err != nil {
		return nil, err
	}
	var d diag.List
	out, err := parser.Format(path, src, &d)
	if err != nil || string(out) == string(src) {
		return []textEdit{}, nil // nothing can be done with a syntax error
	}
	lines := strings.Split(string(src), "\n")
	end := position{len(lines) - 1, column(lines[len(lines)-1], len(lines[len(lines)-1])+1)}
	return []textEdit{{textRange{position{}, end}, string(out)}}, nil
}

// ---- document symbols ----

type documentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail,omitempty"`
	Kind           int              `json:"kind"`
	Range          textRange        `json:"range"`
	SelectionRange textRange        `json:"selectionRange"`
	Children       []documentSymbol `json:"children,omitempty"`
}

func (s *server) symbols(path string) (any, error) {
	x := s.index(path)
	out := []documentSymbol{}
	var file *ast.File
	for _, f := range x.a.Files {
		if f.Path == path {
			file = f
		}
	}
	if file == nil {
		return out, nil
	}
	lines := x.srcLines(path)
	one := func(pos ast.Pos, name string, kind, endLine int) (documentSymbol, bool) {
		at, ok := x.nameAt(pos, name)
		if !ok || name == "_" {
			return documentSymbol{}, false
		}
		sel := x.rangeAt(at, name)
		endLine = max(endLine, at.line)
		l := lineOf(lines, endLine)
		return documentSymbol{Name: name, Kind: kind, SelectionRange: sel,
			Range: textRange{position{pos.Line - 1, 0}, position{endLine - 1, column(l, len(l)+1)}}}, true
	}
	// A declaration runs to the line before the next one, less its comment.
	endOf := func(i int) int {
		end := len(lines)
		if i+1 < len(file.Decls) {
			end = declPos(file.Decls[i+1]).Line - 1
		}
		for end > 1 {
			t := strings.TrimSpace(lineOf(lines, end))
			if t != "" && !strings.HasPrefix(t, "//") {
				break
			}
			end--
		}
		return end
	}
	for i, d := range file.Decls {
		var sym documentSymbol
		var ok bool
		switch d := d.(type) {
		case *ast.FuncDecl:
			kind := 12
			name := d.Name
			if d.Recv != nil {
				kind = 6
			}
			if sym, ok = one(d.Pos, name, kind, endOf(i)); ok && d.Recv != nil {
				if nt, is := d.Recv.Type.(*ast.NamedType); is {
					sym.Name = "(" + nt.Name + ") " + name
				}
			}
		case *ast.ConstDecl:
			sym, ok = one(d.Pos, d.Name, 14, d.Pos.Line)
		case *ast.TypeDecl:
			kind := 5
			switch d.Type.(type) {
			case *ast.StructType:
				kind = 23
			case *ast.EnumType:
				kind = 10
			case *ast.InterfaceType:
				kind = 11
			}
			sym, ok = one(d.Pos, d.Name, kind, endOf(i))
			child := func(pos ast.Pos, name string, kind int) {
				if c, ok := one(pos, name, kind, pos.Line); ok {
					sym.Children = append(sym.Children, c)
				}
			}
			switch t := d.Type.(type) {
			case *ast.StructType:
				for _, f := range t.Fields {
					child(f.Pos, f.Name, 8)
				}
			case *ast.EnumType:
				for _, v := range t.Variants {
					child(v.Pos, v.Name, 22)
				}
			case *ast.InterfaceType:
				for _, m := range t.Methods {
					child(m.Pos, m.Name, 6)
				}
			}
		}
		if ok {
			out = append(out, sym)
		}
	}
	return out, nil
}

func declPos(d ast.Decl) ast.Pos {
	switch d := d.(type) {
	case *ast.FuncDecl:
		return d.Pos
	case *ast.TypeDecl:
		return d.Pos
	case *ast.ConstDecl:
		return d.Pos
	}
	return ast.Pos{}
}

// ---- completion ----

type completionItem struct {
	Label  string `json:"label"`
	Kind   int    `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Doc    string `json:"documentation,omitempty"`
}

var completionKinds = map[check.RefKind]int{check.RefLocal: 6, check.RefParam: 6, check.RefConst: 21,
	check.RefFunc: 3, check.RefMethod: 2, check.RefField: 5, check.RefType: 22, check.RefVariant: 20}

func exported(n string) bool { return n != "" && n[0] >= 'A' && n[0] <= 'Z' }

func (x *index) item(name string, def ast.Pos, kind int) completionItem {
	it := completionItem{Label: name, Kind: kind}
	if at, ok := x.nameAt(def, name); ok {
		if s := x.symbols[at]; s != nil {
			it.Detail, it.Doc = x.describe(s)
		}
	}
	return it
}

func (x *index) declItem(d ast.Decl) (completionItem, bool) {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			return x.item(d.Name, d.Pos, 3), true
		}
	case *ast.ConstDecl:
		return x.item(d.Name, d.Pos, 21), true
	case *ast.TypeDecl:
		return x.item(d.Name, d.Pos, 22), true
	}
	return completionItem{}, false
}

// imported maps the local names of a file's imports to the package's files.
func (x *index) imported(path string) map[string][]*ast.File {
	out := map[string][]*ast.File{}
	for _, f := range x.a.Files {
		if f.Path != path {
			continue
		}
		for _, im := range f.Imports {
			name, files := im.Name, x.a.Std[im.Path]
			base := im.Path[strings.LastIndexByte(im.Path, '/')+1:]
			if strings.HasPrefix(im.Path, ".") {
				dir := filepath.Join(filepath.Dir(path), filepath.FromSlash(im.Path))
				files = nil
				for _, g := range x.a.Files {
					if filepath.Dir(g.Path) == dir {
						files = append(files, g)
						if g.Package != "" {
							base = g.Package
						}
					}
				}
			}
			if dir := x.a.PackageDir(filepath.Dir(path), im.Path); dir != "" {
				for _, g := range x.a.Files {
					if filepath.Dir(g.Path) == dir {
						files = append(files, g)
						if g.Package != "" {
							base = g.Package
						}
					}
				}
			}
			if name == "" {
				name = base
			}
			out[name] = files
		}
	}
	return out
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

var builtinNames = []string{"append", "box", "cap", "close", "copy", "delete", "len", "make", "max", "min", "move", "panic", "print", "println", "replace", "swap"}

var typeNames = []string{"bool", "byte", "error", "float32", "float64", "int", "int16", "int32", "int64", "int8", "rune", "string", "uint", "uint16", "uint32", "uint64", "uint8"}

func (s *server) completion(path string, p position) (any, error) {
	src, err := s.text(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(src), "\n")
	if p.Line < 0 || p.Line >= len(lines) {
		return []completionItem{}, nil
	}
	line := lines[p.Line]
	col := byteColumn(line, p.Character) - 1
	start := col
	for start > 0 && isWord(line[start-1]) {
		start--
	}
	var out []completionItem
	if start > 0 && line[start-1] == '.' {
		out = s.memberCompletion(path, lines, p.Line, start, col)
	} else {
		out = s.nameCompletion(path, p.Line+1, start+1)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	if out == nil {
		out = []completionItem{}
	}
	return out, nil
}

// memberCompletion completes after "x.", where the name being typed is
// line[start:col].
func (s *server) memberCompletion(path string, lines []string, n, start, col int) []completionItem {
	line := lines[n]
	// The text being typed rarely parses, so put a name where the cursor is.
	probe := append([]string(nil), lines...)
	end := col
	for end < len(line) && isWord(line[end]) {
		end++
	}
	probe[n] = line[:start] + "__c" + line[end:]
	overlay := map[string][]byte{}
	for f, b := range s.docs {
		overlay[f] = b
	}
	overlay[path] = []byte(strings.Join(probe, "\n"))
	x := newIndex(path, overlay)

	j := start - 1
	for j > 0 && isWord(line[j-1]) {
		j--
	}
	word := line[j : start-1]
	var out []completionItem
	if files, ok := x.imported(path)[word]; ok && (j == 0 || line[j-1] != '.') {
		for _, f := range files {
			for _, d := range f.Decls {
				if it, ok := x.declItem(d); ok && exported(it.Label) {
					out = append(out, it)
				}
			}
		}
		if word == "fmt" {
			for _, name := range []string{"Errorf", "Fprint", "Fprintf", "Fprintln", "Print", "Printf", "Println", "Sprint", "Sprintf", "Sprintln"} {
				out = append(out, completionItem{Label: name, Kind: 3})
			}
		}
		return out
	}
	// Enum.
	for _, f := range x.a.Files {
		for _, d := range f.Decls {
			if t, ok := d.(*ast.TypeDecl); ok && t.Name == word {
				if en, ok := t.Type.(*ast.EnumType); ok {
					for _, v := range en.Variants {
						out = append(out, x.item(v.Name, v.Pos, 20))
					}
					return out
				}
			}
		}
	}
	t := x.a.Info.Dots[ast.Pos{File: path, Line: n + 1, Col: start}]
	for _, m := range x.a.Info.Members(t) {
		if strings.HasPrefix(m.Def.File, "std/") && m.Field && !exported(m.Name) {
			continue
		}
		kind := 2
		if m.Field {
			kind = 5
		}
		it := x.item(m.Name, m.Def, kind)
		if m.Detail != "" {
			it.Detail = m.Name + " " + m.Detail
		}
		out = append(out, it)
	}
	return out
}

// nameCompletion offers what can be written at line:col without a ".".
func (s *server) nameCompletion(path string, line, col int) []completionItem {
	x := s.index(path)
	var out []completionItem
	have := map[string]bool{}
	add := func(it completionItem) {
		if it.Label != "" && it.Label != "_" && !have[it.Label] && !strings.HasPrefix(it.Label, "__") {
			have[it.Label] = true
			out = append(out, it)
		}
	}
	// Locals: declared above, in this function, in a block not yet closed.
	ts := x.toks(path)
	cursor := tokenFrom(ts, line, col)
	top := cursor - 1
	for top >= 0 && !(ts[top].Col == 1 && (ts[top].Text == "func" || ts[top].Text == "type")) {
		top--
	}
	if top >= 0 {
		for i := len(x.occs) - 1; i >= 0; i-- { // the nearest declaration wins
			o := x.occs[i]
			sym := x.symbols[o.sym]
			if !o.decl || o.at.file != path || sym == nil || sym.kind != check.RefLocal && sym.kind != check.RefParam {
				continue
			}
			k := tokenFrom(ts, o.at.line, o.at.col)
			if k < top || k >= cursor {
				continue
			}
			depth, low := 0, 0
			for _, t := range ts[k:cursor] {
				switch t.Text {
				case "{":
					depth++
				case "}":
					depth--
					low = min(low, depth)
				}
			}
			if low == 0 {
				add(completionItem{Label: sym.name, Kind: 6, Detail: sym.detail})
			}
		}
	}
	dir := filepath.Dir(path)
	for _, f := range x.a.Files {
		if filepath.Dir(f.Path) != dir {
			continue
		}
		for _, d := range f.Decls {
			if it, ok := x.declItem(d); ok {
				add(it)
			}
		}
	}
	for name := range x.imported(path) {
		add(completionItem{Label: name, Kind: 9})
	}
	for _, f := range x.a.Std["prelude"] {
		for _, d := range f.Decls {
			if it, ok := x.declItem(d); ok {
				add(it)
			}
		}
	}
	for _, n := range []string{"Some", "None", "Ok", "Err", "true", "false"} {
		add(completionItem{Label: n, Kind: 20})
	}
	for _, n := range builtinNames {
		add(completionItem{Label: n, Kind: 3})
	}
	for _, n := range typeNames {
		add(completionItem{Label: n, Kind: 22})
	}
	for _, n := range parser.Keywords() {
		add(completionItem{Label: n, Kind: 14})
	}
	return out
}

// ---- signature help ----

func (s *server) signatureHelp(file string, p position) (any, error) {
	x := s.index(file)
	line := p.Line + 1
	ts := x.toks(file)
	i := tokenFrom(ts, line, byteColumn(lineOf(x.srcLines(file), line), p.Character)) - 1
	depth, arg := 0, 0
	for ; i >= 0; i-- {
		switch t := ts[i].Text; {
		case t == ")" || t == "]" || t == "}":
			depth++
		case (t == "(" || t == "[" || t == "{") && depth > 0:
			depth--
		case t == "(":
			goto found
		case t == "{":
			return nil, nil
		case t == "," && depth == 0:
			arg++
		}
	}
	return nil, nil
found:
	k := i - 1
	if k >= 0 && ts[k].Text == "]" { // F[int](
		for d := 0; k >= 0; k-- {
			if ts[k].Text == "]" {
				d++
			} else if ts[k].Text == "[" {
				if d--; d == 0 {
					k--
					break
				}
			}
		}
	}
	if k < 0 || ts[k].Kind != parser.TokIdent {
		return nil, nil
	}
	var sym *symbol
	if j, ok := x.at[spot{file, ts[k].Line, ts[k].Col}]; ok {
		sym = x.symbols[x.occs[j].sym]
	}
	if sym == nil || sym.decl == nil {
		// Half-typed calls may not have been checked: go by the name.
		var files []*ast.File
		if k >= 2 && ts[k-1].Text == "." {
			files = x.imported(file)[ts[k-2].Text]
		} else {
			for _, f := range x.a.Files {
				if path.Dir(filepath.ToSlash(f.Path)) == path.Dir(filepath.ToSlash(file)) {
					files = append(files, f)
				}
			}
		}
		for _, f := range files {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name == ts[k].Text {
					if at, ok := x.nameAt(fn.Pos, fn.Name); ok {
						sym = x.symbols[at]
					}
				}
			}
		}
	}
	if sym == nil {
		return nil, nil
	}
	fn, ok := sym.decl.(*ast.FuncDecl)
	if !ok {
		return nil, nil
	}
	sig, note := x.describe(sym)
	// The parameters are the parts of the list that follows the name.
	params := []map[string]any{}
	if at := strings.Index(sig, fn.Name+"("); at >= 0 || len(fn.TypeParams) > 0 {
		if at < 0 {
			at = strings.Index(sig, fn.Name+"[")
			at += strings.Index(sig[at:], "](") + 1
		} else {
			at += len(fn.Name)
		}
		depth, from := 0, at+1
		for j := at; j < len(sig); j++ {
			switch sig[j] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			}
			if depth == 0 || depth == 1 && sig[j] == ',' {
				if part := strings.TrimSpace(sig[from:j]); part != "" {
					params = append(params, map[string]any{"label": part})
				}
				from = j + 1
			}
			if depth == 0 {
				break
			}
		}
	}
	if n := len(fn.Params); n > 0 && fn.Params[n-1].Variadic {
		arg = min(arg, n-1)
	}
	return map[string]any{
		"signatures":      []map[string]any{{"label": sig, "documentation": note, "parameters": params}},
		"activeSignature": 0, "activeParameter": arg,
	}, nil
}
