// Package allocid is the canonical static allocation identity for Alloy.
//
// One allocation site is identified by its package import path, source
// file, line and column, allocation kind, and — when the SSA layer knows
// them — the function and the allocation's ordinal within that function.
// The function and ordinal are the disambiguator: two allocations on one
// source line, or one generic function instantiated several times at one
// source position, have the same (package, file, line, column) but are
// different static sites.
//
// This package is deliberately stdlib-only, so every layer that joins on
// allocation identity — load, flow, lifetime, reclaim, reuse, the model
// checker and native instrumentation — can use it without an import
// cycle. Joins go through Lookup, which fails closed: an AST-only
// consumer that sees two static sites at one position gets Ambiguous,
// never a silently selected first match, and never a line-only fallback.
//
// A static site is not a dynamic allocation instance and is not a
// storage generation. DynamicInstance and Generation name those distinct
// concepts; code that needs one must not substitute another.
package allocid

import (
	"fmt"
	"go/token"
	pathpkg "path"
	"runtime"
	"strconv"
	"strings"
)

// Kinds of implicit allocation operations (issue #147). Their ordinals
// count within their own kind, separately from allocation instructions, so
// String names the kind instead of "alloc".
const (
	KindClosure          = "closure"
	KindBoxing           = "boxing"
	KindAppendGrowth     = "append_growth"
	KindStringConcat     = "string_concat"
	KindStringConversion = "string_conversion"
	KindMapGrowth        = "map_growth"
	KindGoroutineClosure = "goroutine_closure"
	KindDeferRecord      = "defer_record"
)

// ordinalLabel is the word preceding the ordinal in String.
func ordinalLabel(kind string) string {
	switch kind {
	case KindClosure, KindBoxing, KindAppendGrowth, KindStringConcat,
		KindStringConversion, KindMapGrowth, KindGoroutineClosure, KindDeferRecord:
		return kind
	}
	return "alloc"
}

// ID is one static allocation site.
type ID struct {
	// Package is the import path of the package containing the site.
	Package string `json:"package,omitempty"`
	// File is the source file as reported by the FileSet, normalised to
	// slash separators. It may be absolute; use RelativeTo to normalise
	// against a worktree root before publishing it in a report.
	File string `json:"file,omitempty"`
	// Line and Column are 1-based source positions. Line 0 (with an
	// empty File) marks a synthetic site: an SSA instruction with no
	// source position, which no source join may claim.
	Line   int `json:"line,omitempty"`
	Column int `json:"column,omitempty"`
	// Kind is the allocation kind at the layer that produced the ID:
	// an SSA kind (make_slice, alloc, make_map, make_chan) from the
	// analyser, or the source spelling (make, new) from an AST
	// consumer. An empty Kind means unknown and matches any kind in a
	// join; a non-empty Kind must match exactly.
	Kind string `json:"kind,omitempty"`
	// Function is the SSA function's String() when known.
	Function string `json:"function,omitempty"`
	// Ordinal is the 1-based index of this allocation among the
	// allocation instructions of Function, in block order. Zero when
	// unknown (all AST-side IDs).
	Ordinal int `json:"ordinal,omitempty"`
}

// DynamicInstance is one runtime allocation of a static site. The
// instance number is a per-run tracker stamp, not a source property;
// two runs of the same program number instances independently.
type DynamicInstance struct {
	Site     ID  `json:"site"`
	Instance int `json:"instance"`
}

// String renders a dynamic instance as "<site>#instance<N>".
func (d DynamicInstance) String() string {
	return fmt.Sprintf("%s#instance%d", d.Site.String(), d.Instance)
}

// Generation is one storage generation of a static site: the storage
// backing the site's slice before an append or growth rewrite replaces
// it. Generations are ordered by execution, not by source position.
type Generation struct {
	Site       ID  `json:"site"`
	Generation int `json:"generation"`
}

// String renders a generation as "<site>#generation<N>".
func (g Generation) String() string {
	return fmt.Sprintf("%s#generation%d", g.Site.String(), g.Generation)
}

// JoinKind is the outcome of an identity join. Only Exact authorises a
// correctness-sensitive use of the matched value; every other outcome
// must fail closed.
type JoinKind string

const (
	// JoinExact: exactly one candidate matched.
	JoinExact JoinKind = "exact"
	// JoinAmbiguous: more than one candidate matched. The caller must
	// not pick one.
	JoinAmbiguous JoinKind = "ambiguous"
	// JoinMissing: no candidate matched.
	JoinMissing JoinKind = "missing"
	// JoinUnsupported: the wanted identity is synthetic or otherwise
	// cannot be joined at all.
	JoinUnsupported JoinKind = "unsupported"
)

// PositionKey identifies a static site by source position alone, before
// any function/ordinal disambiguation. It is the key an AST consumer
// (which has a file and a column but no SSA function) can compute.
type PositionKey struct {
	Package string
	File    string
	Line    int
	Column  int
	Kind    string
}

// Synthetic reports whether the ID has no source position. Only the
// line matters: a FileSet position with a line but an empty filename
// still locates the site (its legacy rendering is "line:col").
func (id ID) Synthetic() bool { return id.Line == 0 }

// Disambiguated reports whether the ID carries a function and ordinal
// that distinguish it from other sites at the same source position.
func (id ID) Disambiguated() bool { return id.Function != "" && id.Ordinal > 0 }

// Position renders the ID exactly the way token.Position.String
// does: "file:line:col", "file:line" when the column is unknown (0),
// and "line:col" / "line" when there is no file. It is empty for a
// synthetic ID. (ParsePositionString does not round-trip the
// file-less form: it expects a file, so a legacy ID of a file-less
// position parses the line as a file name. Such positions do not
// occur for real FileSet instructions; synthetic ones have Line 0.)
func (id ID) Position() string {
	if id.Synthetic() {
		return ""
	}
	if id.File == "" {
		if id.Column == 0 {
			return fmt.Sprintf("%d", id.Line)
		}
		return fmt.Sprintf("%d:%d", id.Line, id.Column)
	}
	if id.Column == 0 {
		return fmt.Sprintf("%s:%d", id.File, id.Line)
	}
	return fmt.Sprintf("%s:%d:%d", id.File, id.Line, id.Column)
}

// String renders the ID in the legacy form "function#allocN@file:line:col"
// (implicit kinds use their kind in place of "alloc") when disambiguated, and as its Position otherwise. This preserves the
// AllocSite.ID / Plan.AllocationID spelling for existing consumers.
func (id ID) String() string {
	if id.Disambiguated() {
		return fmt.Sprintf("%s#%s%d@%s", id.Function, ordinalLabel(id.Kind), id.Ordinal, id.Position())
	}
	return id.Position()
}

// PositionKey returns the position-only key of the ID.
func (id ID) PositionKey() PositionKey {
	return PositionKey{Package: id.Package, File: id.File, Line: id.Line, Column: id.Column, Kind: id.Kind}
}

// SameStaticSite reports whether two IDs denote the same source
// position in the same package. An empty Kind or a zero Column on
// either side is unknown (a legacy "file:line" string has no column)
// and matches any value; a known Kind or Column must match exactly.
// Function and ordinal are ignored: two generic instantiations of one
// source position are the same static site position, though they are
// different allocations (see SameAllocation). A line-only want
// therefore matches every allocation on the line, which Lookup turns
// into Ambiguous when there is more than one — never a first match.
func (id ID) SameStaticSite(other ID) bool {
	if id.Synthetic() || other.Synthetic() {
		return false
	}
	if id.Package != other.Package || id.File != other.File || id.Line != other.Line {
		return false
	}
	if id.Column != 0 && other.Column != 0 && id.Column != other.Column {
		return false
	}
	return id.Kind == "" || other.Kind == "" || id.Kind == other.Kind
}

// SameAllocation reports whether two IDs denote the same allocation:
// same static site, and — when both sides are disambiguated — the same
// function and ordinal. When only one side is disambiguated, this is
// only a static-site match: a disambiguated want can match an
// undisambiguated candidate at the same position. Lookup's guarantee
// is therefore the candidate count, not SameAllocation alone: an
// undisambiguated want is Exact only when exactly one candidate is
// present at the position. SSA-produced candidates are always
// disambiguated, so a disambiguated want against SSA candidates is
// separated by function and ordinal as well as by count.
func (id ID) SameAllocation(other ID) bool {
	if !id.SameStaticSite(other) {
		return false
	}
	if id.Disambiguated() && other.Disambiguated() {
		return id.Function == other.Function && id.Ordinal == other.Ordinal
	}
	return true
}

// NormalizeFile cleans path and, where a backslash separates directories,
// writes slashes instead. That is so on Windows, and in a path that starts with
// a drive on any system. Elsewhere a backslash is part of the name: "a\b.go" and
// "a/b.go" are two files, and one must not get the plan of the other.
func NormalizeFile(path string) string {
	if path == "" {
		return ""
	}
	if runtime.GOOS == "windows" || hasDrive(path) {
		path = strings.ReplaceAll(path, "\\", "/")
	}
	return pathpkg.Clean(path)
}

func hasDrive(p string) bool {
	return len(p) >= 3 && p[1] == ':' && (p[2] == '/' || p[2] == '\\') &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}

// RelativeTo returns the ID with File made relative to root when both
// are absolute and File lies under root. Files outside root, relative
// files, and relative roots are unchanged. All comparisons are done
// on slash-normalised paths, so a root given with backslashes (or a
// file already normalised by NormalizeFile) behaves the same on
// every platform. This normalises site identity across worktree
// locations without losing the package identity.
func (id ID) RelativeTo(root string) ID {
	if root == "" || id.File == "" {
		return id
	}
	if strings.HasPrefix(root, "\\") { // no absolute path but on Windows
		root = strings.ReplaceAll(root, "\\", "/")
	}
	rootSlash := NormalizeFile(root)
	if !isAbsSlash(rootSlash) || !isAbsSlash(id.File) {
		return id
	}
	rel, ok := relSlash(rootSlash, id.File)
	if !ok {
		return id
	}
	id.File = rel
	return id
}

// isAbsSlash reports whether a slash-normalised path is absolute: a
// leading slash, or a Windows drive prefix such as "C:/". path.IsAbs
// only knows the former, which would treat every Windows path as
// relative on every platform.
func isAbsSlash(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	return len(p) >= 3 && p[1] == ':' && p[2] == '/' &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z'))
}

// relSlash computes file relative to root, both absolute in slash
// form. It returns false when file is not under root (different
// drive, or would need ".."). Unlike filepath.Rel it works for
// Windows drive paths on any platform.
func relSlash(root, file string) (string, bool) {
	drive := func(p string) string {
		if len(p) >= 2 && p[1] == ':' {
			return p[:2]
		}
		return ""
	}
	if !strings.EqualFold(drive(root), drive(file)) {
		return "", false
	}
	split := func(p string) []string {
		p = strings.TrimPrefix(p, drive(p))
		p = strings.TrimPrefix(p, "/")
		if p == "" {
			return nil
		}
		return strings.Split(p, "/")
	}
	r, f := split(root), split(file)
	i := 0
	for i < len(r) && i < len(f) && r[i] == f[i] {
		i++
	}
	if i < len(r) {
		return "", false // file is not under root
	}
	rest := f[i:]
	if len(rest) == 0 {
		return "", false // file is the root itself
	}
	return strings.Join(rest, "/"), true
}

// FromTokenPosition builds an ID from a token.Position, as reported by
// a FileSet for an SSA instruction or an AST node.
func FromTokenPosition(pos token.Position, pkg, function, kind string, ordinal int) ID {
	if !pos.IsValid() || pos.Line == 0 {
		return ID{Package: pkg, Kind: kind, Function: function, Ordinal: ordinal}
	}
	return ID{
		Package:  pkg,
		File:     NormalizeFile(pos.Filename),
		Line:     pos.Line,
		Column:   pos.Column,
		Kind:     kind,
		Function: function,
		Ordinal:  ordinal,
	}
}

// ParsePositionString parses "file:line:col" or "file:line" into an ID.
// The file part is kept verbatim (it may itself contain colons, e.g. a
// drive letter); only the last one or two colon-separated numeric
// suffixes are treated as line and column. A bare file name, or a
// string whose suffixes are not numeric, is not a position.
func ParsePositionString(s string) (ID, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return ID{}, false
	}
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return ID{}, false
	}
	last, err := strconv.Atoi(s[i+1:])
	if err != nil || last < 0 {
		return ID{}, false
	}
	j := strings.LastIndex(s[:i], ":")
	if j < 0 {
		// "file:line": the lone suffix is the line; column is unknown.
		if last <= 0 || s[:i] == "" {
			return ID{}, false
		}
		return ID{File: NormalizeFile(s[:i]), Line: last}, true
	}
	line, err := strconv.Atoi(s[j+1 : i])
	if err != nil || line <= 0 || last < 0 || s[:j] == "" {
		return ID{}, false
	}
	return ID{File: NormalizeFile(s[:j]), Line: line, Column: last}, true
}

// ParseLegacyID parses the legacy "function#allocN@file:line:col"
// spelling produced by ID.String for disambiguated IDs. It returns
// false for plain position strings. The split is anchored on
// "#alloc" rather than on "@", so a file name containing "@" still
// parses. The legacy spelling carries no package or kind; those
// fields are left empty.
func ParseLegacyID(s string) (ID, bool) {
	anchor := strings.Index(s, "#alloc")
	if anchor < 0 {
		return ID{}, false
	}
	rest := s[anchor+len("#alloc"):]
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits >= len(rest) || rest[digits] != '@' {
		return ID{}, false
	}
	n, err := strconv.Atoi(rest[:digits])
	if err != nil || n <= 0 {
		return ID{}, false
	}
	pos, ok := ParsePositionString(rest[digits+1:])
	if !ok {
		return ID{}, false
	}
	pos.Function = s[:anchor]
	pos.Ordinal = n
	return pos, true
}

// Lookup finds the candidate matching want. It returns JoinExact with
// the candidate only when exactly one candidate matches; JoinAmbiguous
// (with the zero value, so the caller cannot use a picked match),
// JoinMissing, or JoinUnsupported for a synthetic want. A match
// requires SameAllocation, so when both sides are disambiguated a
// different function or ordinal does not match, while an
// undisambiguated want matches every disambiguated candidate at the
// position and is therefore Ambiguous when there are several.
func Lookup[T any](want ID, candidates []T, of func(T) ID) (T, JoinKind) {
	var zero T
	if want.Synthetic() {
		return zero, JoinUnsupported
	}
	var found T
	count := 0
	for _, c := range candidates {
		if want.SameAllocation(of(c)) {
			found = c
			count++
		}
	}
	switch {
	case count == 1:
		return found, JoinExact
	case count > 1:
		return zero, JoinAmbiguous
	default:
		return zero, JoinMissing
	}
}

// IndexByPosition groups items by their position-only key, preserving
// input order within each group. Synthetic IDs are skipped: they have
// no source position to index by.
func IndexByPosition[T any](items []T, of func(T) ID) map[PositionKey][]T {
	out := map[PositionKey][]T{}
	for _, item := range items {
		id := of(item)
		if id.Synthetic() {
			continue
		}
		key := id.PositionKey()
		out[key] = append(out[key], item)
	}
	return out
}
