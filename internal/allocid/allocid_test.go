package allocid_test

import (
	"go/token"
	"runtime"
	"testing"

	"github.com/anicoll/alloy/internal/allocid"
)

func TestParsePositionString(t *testing.T) {
	cases := []struct {
		in   string
		want allocid.ID
		ok   bool
	}{
		{"/home/u/pkg/main.go:30:11", allocid.ID{File: "/home/u/pkg/main.go", Line: 30, Column: 11}, true},
		{"main.go:30", allocid.ID{File: "main.go", Line: 30}, true},
		{"a/b/main.go:30:0", allocid.ID{File: "a/b/main.go", Line: 30}, true},
		{"C:\\proj\\main.go:3:5", allocid.ID{File: "C:/proj/main.go", Line: 3, Column: 5}, true},
		{"main.go", allocid.ID{}, false},
		{"main.go:abc", allocid.ID{}, false},
		{"main.go:0:1", allocid.ID{}, false},
		{":30:11", allocid.ID{}, false},
		{":30", allocid.ID{}, false},
		{"", allocid.ID{}, false},
	}
	for _, c := range cases {
		got, ok := allocid.ParsePositionString(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("ParsePositionString(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// Only on Windows, or after a drive, does a backslash separate directories.
func TestNormalizeFileKeepsNamesApart(t *testing.T) {
	windows := runtime.GOOS == "windows"
	for in, want := range map[string]string{
		`C:\p\a.go`: "C:/p/a.go", "/p//x/../a.go": "/p/a.go", "": "",
	} {
		if got := allocid.NormalizeFile(in); got != want {
			t.Errorf("NormalizeFile(%q) = %q, want %q", in, got, want)
		}
	}
	a, _ := allocid.ParsePositionString(`/p/a\b.go:3:4`)
	b, _ := allocid.ParsePositionString("/p/a/b.go:3:4")
	if a.SameStaticSite(b) != windows || (a.PositionKey() == b.PositionKey()) != windows {
		t.Errorf("%v and %v are one site: want %v", a, b, windows)
	}
	if got := a.RelativeTo("/p").File; !windows && got != `a\b.go` {
		t.Errorf("relative to /p: %q", got)
	}
}

func TestStringRoundTrip(t *testing.T) {
	id := allocid.ID{Package: "example.com/m/pkg", File: "/home/u/pkg/main.go", Line: 30, Column: 11, Kind: "make_slice", Function: "example.com/m/pkg.build", Ordinal: 2}
	if got := id.String(); got != "example.com/m/pkg.build#alloc2@/home/u/pkg/main.go:30:11" {
		t.Fatalf("String() = %q", got)
	}
	back, ok := allocid.ParseLegacyID(id.String())
	if !ok || back.Package != "" || back.File != id.File || back.Line != id.Line || back.Column != id.Column || back.Function != id.Function || back.Ordinal != id.Ordinal {
		t.Fatalf("ParseLegacyID round trip = %v, %v; want file/line/column/function/ordinal of %v", back, ok, id)
	}
	plain := allocid.ID{File: "main.go", Line: 7, Column: 3}
	if plain.String() != "main.go:7:3" || plain.Position() != "main.go:7:3" {
		t.Fatalf("plain String/Position = %q %q", plain.String(), plain.Position())
	}
	// Unknown column renders as file:line, matching token.Position.
	if got := (allocid.ID{File: "main.go", Line: 7}).Position(); got != "main.go:7" {
		t.Fatalf("Position with unknown column = %q, want main.go:7", got)
	}
	// File-less positions render as line:col / line, matching
	// token.Position.String, so Key.String() stays the legacy ID.
	if got := (allocid.ID{Line: 9, Column: 2}).Position(); got != "9:2" {
		t.Fatalf("Position file-less = %q, want 9:2", got)
	}
	if got := (allocid.ID{Line: 9}).Position(); got != "9" {
		t.Fatalf("Position file-less no column = %q, want 9", got)
	}
	fileless := allocid.FromTokenPosition(token.Position{Line: 9, Column: 2}, "p", "p.f", "alloc", 1)
	if fileless.Synthetic() || fileless.String() != "p.f#alloc1@9:2" {
		t.Fatalf("FromTokenPosition file-less = %v (%q), want non-synthetic p.f#alloc1@9:2", fileless, fileless.String())
	}
	// A file name containing "@" still parses, anchored on "#alloc".
	weird, ok := allocid.ParseLegacyID("p.f#alloc1@/wt/we@ird.go:4:9")
	if !ok || weird.File != "/wt/we@ird.go" || weird.Line != 4 || weird.Column != 9 || weird.Function != "p.f" || weird.Ordinal != 1 {
		t.Fatalf("ParseLegacyID with @ in file = %v, %v", weird, ok)
	}
	// A file:line legacy ID parses with unknown column.
	if got, ok := allocid.ParseLegacyID("p.f#alloc1@main.go:4"); !ok || got.Line != 4 || got.Column != 0 {
		t.Fatalf("ParseLegacyID file:line = %v, %v", got, ok)
	}
	if !(allocid.ID{}).Synthetic() || (allocid.ID{}).Position() != "" {
		t.Fatal("zero ID must be synthetic with empty Position")
	}
}

func TestFromTokenPositionSynthetic(t *testing.T) {
	id := allocid.FromTokenPosition(token.Position{}, "example.com/m/p", "p.f", "alloc", 1)
	if !id.Synthetic() || id.Package != "example.com/m/p" || id.Ordinal != 1 {
		t.Fatalf("invalid position = %v, want synthetic with package/ordinal retained", id)
	}
	id = allocid.FromTokenPosition(token.Position{Filename: "/x/main.go", Line: 9, Column: 2}, "example.com/m/p", "p.f", "make_slice", 3)
	if id.Synthetic() || id.File != "/x/main.go" || !id.Disambiguated() {
		t.Fatalf("valid position = %v", id)
	}
}

func TestRelativeTo(t *testing.T) {
	id := allocid.ID{File: "/home/u/wt/pkg/main.go", Line: 1, Column: 1}
	if got := id.RelativeTo("/home/u/wt").File; got != "pkg/main.go" {
		t.Fatalf("RelativeTo = %q, want pkg/main.go", got)
	}
	if got := id.RelativeTo("relative/root").File; got != "/home/u/wt/pkg/main.go" {
		t.Fatalf("RelativeTo relative root = %q, want unchanged", got)
	}
	if got := id.RelativeTo(`\home\u\wt`).File; got != "pkg/main.go" {
		t.Fatalf("RelativeTo backslash root = %q, want pkg/main.go", got)
	}
	// Windows drive-absolute paths relativise on any platform.
	win := allocid.ID{File: "C:/wt/pkg/main.go", Line: 1, Column: 1}
	if got := win.RelativeTo(`C:\wt`).File; got != "pkg/main.go" {
		t.Fatalf("RelativeTo Windows drive = %q, want pkg/main.go", got)
	}
	if got := win.RelativeTo("D:/wt").File; got != "C:/wt/pkg/main.go" {
		t.Fatalf("RelativeTo different drive = %q, want unchanged", got)
	}
	if got := win.RelativeTo("c:/wt").File; got != "pkg/main.go" {
		t.Fatalf("RelativeTo drive letter case-insensitive = %q, want pkg/main.go", got)
	}
	if got := win.RelativeTo("/wt").File; got != "C:/wt/pkg/main.go" {
		t.Fatalf("RelativeTo drive vs unix root = %q, want unchanged", got)
	}
	if got := id.RelativeTo("/other").File; got != "/home/u/wt/pkg/main.go" {
		t.Fatalf("RelativeTo outside root = %q, want unchanged", got)
	}
	if got := id.RelativeTo("").File; got != "/home/u/wt/pkg/main.go" {
		t.Fatalf("RelativeTo empty root = %q, want unchanged", got)
	}
	rel := allocid.ID{File: "pkg/main.go", Line: 1, Column: 1}
	if got := rel.RelativeTo("/home/u/wt").File; got != "pkg/main.go" {
		t.Fatalf("RelativeTo relative file = %q, want unchanged", got)
	}
}

// TestLookupTwoAllocationsOnOneLine is the regression case for B7: an
// AST-only consumer must not be handed the first of two allocations on
// one line, while a disambiguated SSA consumer still resolves exactly.
func TestLookupTwoAllocationsOnOneLine(t *testing.T) {
	type site struct{ id allocid.ID }
	of := func(s site) allocid.ID { return s.id }
	base := allocid.ID{Package: "example.com/m/p", File: "/wt/p/main.go", Line: 12, Column: 11, Kind: "make_slice"}
	cands := []site{
		{id: allocid.ID{Package: base.Package, File: base.File, Line: 12, Column: 11, Kind: "make_slice", Function: "p.f", Ordinal: 1}},
		{id: allocid.ID{Package: base.Package, File: base.File, Line: 12, Column: 30, Kind: "make_slice", Function: "p.f", Ordinal: 2}},
	}
	// Same line, different column: a column-aware want resolves exactly.
	if _, kind := allocid.Lookup(base, cands, of); kind != allocid.JoinExact {
		t.Fatalf("Lookup by column = %s, want exact", kind)
	}
	// A want that knows only the line (column 0, the old file:line join)
	// matches both columns and must fail closed.
	lineOnly := base
	lineOnly.Column = 0
	if _, kind := allocid.Lookup(lineOnly, cands, of); kind != allocid.JoinAmbiguous {
		t.Fatalf("Lookup by line only = %s, want ambiguous", kind)
	}
	// Disambiguated want for the second allocation resolves exactly even
	// though a line-only join could not.
	second := cands[1].id
	if got, kind := allocid.Lookup(second, cands, of); kind != allocid.JoinExact || got.id != second {
		t.Fatalf("Lookup disambiguated = %v, %s; want %v, exact", got, kind, second)
	}
	// Same line and column in a different function (generic
	// instantiations share one source position) is ambiguous for an
	// undisambiguated want.
	generic := []site{
		{id: allocid.ID{Package: base.Package, File: base.File, Line: 12, Column: 11, Kind: "make_slice", Function: "p.F[int]", Ordinal: 1}},
		{id: allocid.ID{Package: base.Package, File: base.File, Line: 12, Column: 11, Kind: "make_slice", Function: "p.F[string]", Ordinal: 1}},
	}
	if _, kind := allocid.Lookup(base, generic, of); kind != allocid.JoinAmbiguous {
		t.Fatalf("Lookup generic instantiations = %s, want ambiguous", kind)
	}
	if _, kind := allocid.Lookup(generic[0].id, generic, of); kind != allocid.JoinExact {
		t.Fatalf("Lookup generic instantiation disambiguated = %s, want exact", kind)
	}
}

func TestLookupMissingUnsupportedKind(t *testing.T) {
	type site struct{ id allocid.ID }
	of := func(s site) allocid.ID { return s.id }
	cands := []site{{id: allocid.ID{Package: "example.com/m/p", File: "main.go", Line: 5, Column: 1, Kind: "alloc"}}}
	// Same filename, different package: must not match.
	if _, kind := allocid.Lookup(allocid.ID{Package: "example.com/other/p", File: "main.go", Line: 5, Column: 1}, cands, of); kind != allocid.JoinMissing {
		t.Fatalf("different package = %s, want missing", kind)
	}
	// Kind mismatch is not a match; empty kind is unknown and matches.
	if _, kind := allocid.Lookup(allocid.ID{Package: "example.com/m/p", File: "main.go", Line: 5, Column: 1, Kind: "make_slice"}, cands, of); kind != allocid.JoinMissing {
		t.Fatalf("kind mismatch = %s, want missing", kind)
	}
	if _, kind := allocid.Lookup(allocid.ID{Package: "example.com/m/p", File: "main.go", Line: 5, Column: 1}, cands, of); kind != allocid.JoinExact {
		t.Fatalf("unknown kind = %s, want exact", kind)
	}
	// Synthetic want cannot join at all.
	if _, kind := allocid.Lookup(allocid.ID{Package: "example.com/m/p"}, cands, of); kind != allocid.JoinUnsupported {
		t.Fatalf("synthetic want = %s, want unsupported", kind)
	}
}

func TestIndexByPositionSkipsSynthetic(t *testing.T) {
	type site struct{ id allocid.ID }
	items := []site{
		{id: allocid.ID{Package: "p", File: "main.go", Line: 4, Column: 1}},
		{id: allocid.ID{Package: "p", File: "main.go", Line: 4, Column: 9}},
		{id: allocid.ID{Package: "p"}},
	}
	idx := allocid.IndexByPosition(items, func(s site) allocid.ID { return s.id })
	if len(idx) != 2 {
		t.Fatalf("IndexByPosition groups = %d, want 2 (synthetic skipped)", len(idx))
	}
}

func TestDistinctIdentities(t *testing.T) {
	site := allocid.ID{File: "main.go", Line: 2, Column: 1}
	if got := (allocid.DynamicInstance{Site: site, Instance: 3}).String(); got != "main.go:2:1#instance3" {
		t.Fatalf("DynamicInstance = %q", got)
	}
	if got := (allocid.Generation{Site: site, Generation: 2}).String(); got != "main.go:2:1#generation2" {
		t.Fatalf("Generation = %q", got)
	}
}
