package lsp

import (
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/doc"
	"github.com/anicoll/alloy/driver"
	"github.com/anicoll/alloy/parser"
)

// spot is the place of a name token; line and col count from 1, col in bytes.
type spot struct {
	file      string
	line, col int
}

// symbol is one declared thing.
type symbol struct {
	name   string
	def    spot
	kind   check.RefKind
	detail string
	decl   ast.Decl // of functions, types and constants
}

type occurrence struct {
	at   spot
	sym  spot // the symbol's definition
	decl bool
}

// index is an analysis arranged for looking things up by position.
type index struct {
	a       *driver.Analysis
	tokens  map[string][]parser.Token
	lines   map[string][]string
	symbols map[spot]*symbol
	occs    []occurrence
	at      map[spot]int // occurrence by place
}

func newIndex(path string, overlay map[string][]byte) *index {
	x := &index{a: driver.Analyze(path, overlay), tokens: map[string][]parser.Token{}, lines: map[string][]string{},
		symbols: map[spot]*symbol{}, at: map[spot]int{}}
	// Declarations of every file, so that hovering over a name of the library
	// finds what it is.
	for _, f := range x.a.Files {
		x.declare(f)
	}
	for _, fs := range x.a.Std {
		for _, f := range fs {
			x.declare(f)
		}
	}
	for _, r := range x.a.Info.Refs {
		at, ok := x.nameAt(r.Pos, r.Name)
		if !ok {
			continue
		}
		def, ok := x.nameAt(r.Def, r.Name)
		if !ok {
			continue
		}
		s := x.symbols[def]
		if s == nil {
			s = &symbol{name: r.Name, def: def, kind: r.Kind}
			x.symbols[def] = s
		}
		if s.detail == "" {
			s.detail = r.Detail
		}
		x.occur(at, def, r.Decl || at == def)
	}
	sort.Slice(x.occs, func(i, j int) bool {
		a, b := x.occs[i].at, x.occs[j].at
		if a.file != b.file {
			return a.file < b.file
		}
		if a.line != b.line {
			return a.line < b.line
		}
		return a.col < b.col
	})
	for i, o := range x.occs {
		x.at[o.at] = i
	}
	return x
}

func (x *index) occur(at, sym spot, decl bool) {
	if _, ok := x.at[at]; ok {
		return
	}
	x.at[at] = len(x.occs)
	x.occs = append(x.occs, occurrence{at, sym, decl})
}

func (x *index) toks(file string) []parser.Token {
	t, ok := x.tokens[file]
	if !ok {
		t = parser.Scan(x.a.Sources[file])
		x.tokens[file] = t
	}
	return t
}

func (x *index) srcLines(file string) []string {
	l, ok := x.lines[file]
	if !ok {
		l = strings.Split(string(x.a.Sources[file]), "\n")
		x.lines[file] = l
	}
	return l
}

// tokenFrom is the index of the first token at or after a position.
func tokenFrom(ts []parser.Token, line, col int) int {
	return sort.Search(len(ts), func(i int) bool {
		return ts[i].Line > line || ts[i].Line == line && ts[i].Col >= col
	})
}

// nameAt finds the token spelt name at or shortly after pos.
func (x *index) nameAt(pos ast.Pos, name string) (spot, bool) {
	ts := x.toks(pos.File)
	for i, n := tokenFrom(ts, pos.Line, pos.Col), 0; i < len(ts) && n < 16 && ts[i].Line <= pos.Line+1; i, n = i+1, n+1 {
		if ts[i].Text == name {
			return spot{pos.File, ts[i].Line, ts[i].Col}, true
		}
	}
	return spot{}, false
}

func (x *index) add(pos ast.Pos, name string, kind check.RefKind, detail string, d ast.Decl) {
	if name == "" || name == "_" {
		return
	}
	at, ok := x.nameAt(pos, name)
	if !ok {
		return
	}
	x.symbols[at] = &symbol{name: name, def: at, kind: kind, detail: detail, decl: d}
	if !strings.HasPrefix(at.file, "std/") {
		x.occur(at, at, true)
	}
}

func (x *index) declare(f *ast.File) {
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			k := check.RefFunc
			if d.Recv != nil {
				k = check.RefMethod
			}
			x.add(d.Pos, d.Name, k, "", d)
		case *ast.ConstDecl:
			x.add(d.Pos, d.Name, check.RefConst, "", d)
		case *ast.TypeDecl:
			x.add(d.Pos, d.Name, check.RefType, "", d)
			switch t := d.Type.(type) {
			case *ast.StructType:
				for _, f := range t.Fields {
					x.add(f.Pos, f.Name, check.RefField, "", nil)
				}
			case *ast.EnumType:
				for _, v := range t.Variants {
					x.add(v.Pos, v.Name, check.RefVariant, "", nil)
				}
			case *ast.InterfaceType:
				for _, m := range t.Methods {
					x.add(m.Pos, m.Name, check.RefMethod, "", m)
				}
			}
		}
	}
}

// describe is what hovering over a symbol shows: its source form and comment.
func (x *index) describe(s *symbol) (string, string) {
	sig := s.detail
	if s.decl != nil {
		sig = doc.Signature(s.decl)
	}
	if sig == "" {
		sig = s.name
	}
	note := ""
	if s.kind != check.RefLocal && s.kind != check.RefParam {
		note = doc.CommentLines(x.srcLines(s.def.file), s.def.line)
	}
	if fd, ok := s.decl.(*ast.FuncDecl); ok && x.a.Info != nil && !hasUsesLine(note) {
		if fu, ok := x.a.Info.FuncUses[fd.Pos]; ok && (len(fu.Services) > 0 || fu.Unknown) {
			via := map[string]string{}
			for svc, chain := range fu.Via {
				via[svc] = strings.Join(chain, " -> ")
			}
			note = appendNote(note, "Uses (found): "+doc.UsesText(fu.Services, via, fu.Unknown))
		} else if _, has := x.a.Info.FuncUses[fd.Pos]; !has {
			// A generic function nothing instantiates was never checked,
			// so nothing is known of what it uses.
			for _, u := range x.a.Info.Unchecked {
				if u.Pos == fd.Pos {
					note = appendNote(note, "Uses: unknown — generic function nothing here uses")
					break
				}
			}
		}
	}
	return sig, note
}

// hasUsesLine reports whether a comment already says what a function uses,
// in a "Uses:" line of its own.
func hasUsesLine(note string) bool {
	for _, l := range strings.Split(note, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Uses:") {
			return true
		}
	}
	return false
}

func appendNote(note, line string) string {
	if note != "" {
		return note + "\n\n" + line
	}
	return line
}

// ---- positions ----

func lineOf(lines []string, n int) string {
	if n < 1 || n > len(lines) {
		return ""
	}
	return strings.TrimSuffix(lines[n-1], "\r")
}

// column turns a byte column (from 1) into UTF-16 units (from 0).
func column(line string, col int) int {
	n := 0
	for i, r := range line {
		if i >= col-1 {
			break
		}
		n += utf16.RuneLen(r)
	}
	return n
}

// byteColumn is the inverse of column.
func byteColumn(line string, character int) int {
	n := 0
	for i, r := range line {
		if n >= character {
			return i + 1
		}
		n += utf16.RuneLen(r)
	}
	return len(line) + 1
}

func (x *index) rangeAt(at spot, name string) textRange {
	l := lineOf(x.srcLines(at.file), at.line)
	return textRange{position{at.line - 1, column(l, at.col)}, position{at.line - 1, column(l, at.col+len(name))}}
}

// lookup finds the name under the cursor, or ending at it.
func (x *index) lookup(path string, p position) (occurrence, *symbol, bool) {
	line := p.Line + 1
	col := byteColumn(lineOf(x.srcLines(path), line), p.Character)
	for _, t := range x.toks(path) {
		if t.Line == line && t.Kind == parser.TokIdent && col >= t.Col && col <= t.Col+len(t.Text) {
			if i, ok := x.at[spot{path, t.Line, t.Col}]; ok {
				o := x.occs[i]
				return o, x.symbols[o.sym], x.symbols[o.sym] != nil
			}
		}
	}
	return occurrence{}, nil, false
}

type diagnostic struct {
	Range    textRange `json:"range"`
	Severity int       `json:"severity"`
	Source   string    `json:"source"`
	Message  string    `json:"message"`
}

func (x *index) diagnostics(path string) []diagnostic {
	out := []diagnostic{}
	seen := map[diagnostic]bool{}
	for _, d := range x.a.Diags {
		if d.Pos.File != path {
			continue
		}
		l := lineOf(x.srcLines(path), d.Pos.Line)
		start := min(max(d.Pos.Col, 1), len(l)+1)
		// Underline the token there.
		end := start
		for end <= len(l) {
			r, n := utf8.DecodeRuneInString(l[end-1:])
			if end > start && !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x80) {
				break
			}
			end += n
		}
		msg := d.Msg
		if d.Help != "" {
			msg += "\nhelp: " + d.Help
		}
		v := diagnostic{Range: textRange{position{max(d.Pos.Line-1, 0), column(l, start)}, position{max(d.Pos.Line-1, 0), column(l, end)}},
			Severity: 1, Source: "alloyc", Message: msg}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
