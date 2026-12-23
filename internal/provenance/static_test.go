package provenance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

func loadFixture(t *testing.T) *Report {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: "../../testdata/provenance", Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return Static(prog, "test", nil)
}

func site(t *testing.T, rep *Report, fn string) Site {
	t.Helper()
	for _, s := range rep.Sites {
		if s.Function == fn {
			return s
		}
	}
	t.Fatalf("no site in %s", fn)
	return Site{}
}

func field(s Site, path string) *Field {
	for i := range s.Fields {
		if s.Fields[i].Path == path {
			return &s.Fields[i]
		}
	}
	return nil
}

func TestDestinationFieldsAndSinks(t *testing.T) {
	s := site(t, loadFixture(t), "DecodeFresh")
	if !s.Resolved || s.Dest != "provfixture.Post" || s.Kind != "decode" {
		t.Fatalf("site %+v", s)
	}
	want := map[string]string{
		"Post.Title":             SinkStringBytes,
		"Post.Tags":              SinkSliceBacking,
		"Post.Tags[]":            SinkStringBytes,
		"Post.Comments":          SinkSliceBacking,
		"Post.Comments[].Author": SinkStringBytes,
		"Post.Comments[].Score":  SinkNone,
		"Post.Metadata":          SinkMapStorage,
		"Post.Metadata[key]":     SinkStringBytes,
		"Post.Metadata[value]":   SinkStringBytes,
		"Post.Parent":            SinkPointerTarget,
		"Post.Extra":             SinkDynamic,
	}
	for path, sink := range want {
		f := field(s, path)
		if f == nil || f.Sink != sink {
			t.Errorf("%s: %+v, want sink %s", path, f, sink)
		}
	}
	for _, p := range []string{"Post.Skipped", "Post.hidden", "Post.Comments[].note"} {
		if f := field(s, p); f == nil || !f.Omitted || f.Sink != SinkNone {
			t.Errorf("%s must be omitted: %+v", p, f)
		}
	}
	if f := field(s, "Post.Parent*.Title"); f != nil && !f.Optional && f.Sink == "" {
		t.Errorf("optional pointer content: %+v", f)
	}
}

func TestCallerProvidedAndUnknownDestinations(t *testing.T) {
	rep := loadFixture(t)
	if s := site(t, rep, "DecodeInto"); !s.Resolved || s.Dest != "provfixture.Post" {
		t.Errorf("a *Post parameter is a known destination: %+v", s)
	}
	s := site(t, rep, "DecodeUnknown")
	if s.Resolved || s.Why == "" || len(s.Fields) != 0 {
		t.Errorf("an interface destination must stay unresolved with a reason: %+v", s)
	}
}

func TestCustomUnmarshalerIsDynamic(t *testing.T) {
	s := site(t, loadFixture(t), "DecodeCustom")
	f := field(s, "WithCustom.C")
	if f == nil || f.Kind != KindCustom || f.Sink != SinkDynamic || f.Why == "" {
		t.Errorf("custom unmarshaler must be conservative: %+v", f)
	}
	if field(s, "WithCustom.C.Raw") != nil {
		t.Error("the walk must not look inside a custom unmarshaler")
	}
}

func TestReflectionCreation(t *testing.T) {
	rep := loadFixture(t)
	c := site(t, rep, "Create")
	if !c.Resolved || c.Kind != "reflect_create" || c.Dest != "provfixture.Post" {
		t.Errorf("reflect.New(reflect.TypeOf(Post{})) is statically known: %+v", c)
	}
	s := site(t, rep, "CreateSlice")
	if s.Resolved || s.Why == "" {
		t.Errorf("a reflect.Type parameter is not statically known: %+v", s)
	}
}

// A type that leads back to itself through elements or values is cut the second
// time, and the fields after it are still listed.
func TestRecursiveDestinationIsCut(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", "package p\ntype L []L\ntype M map[string]M\ntype T struct { A L; B M; C string }\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range tree(pkg.Scope().Lookup("T").Type()) {
		got = append(got, f.Path)
	}
	want := []string{"T.A", "T.A[]", "T.B", "T.B[key]", "T.B[value]", "T.C"}
	if !slices.Equal(got, want) {
		t.Errorf("fields %v, want %v", got, want)
	}
}
