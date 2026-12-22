package reuse

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
)

func trustedGrowth(t *testing.T, src string, noReentry bool) *Result {
	t.Helper()
	dir := writeModule(t, src)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	// The append analysis declines these calls first; admit every site so the
	// transformer's own trust handling is what is tested.
	appends := appendgen.Analyse(prog, "test")
	for i := range appends.Sites {
		appends.Sites[i].Eligible = []appendgen.Strategy{appendgen.GrowthReuse}
	}
	res, err := Transform(prog.Packages, Options{Growth: true, Appends: appends,
		TrustIOContract: true, AcceptAssumptions: []string{"io_no_retain"}, assumeNoReentry: noReentry})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

const growthTrustTail = `
func emit(w io.Writer, msgs []string) {
	for _, m := range msgs {
		var buf []byte
		buf = append(buf, m...)
		w.Write(buf)
	}
}

func main() { emit(&sink{}, []string{"aa", "bb"}) }
`

const trustHead = "package main\n\nimport \"io\"\n\n"

// #121: a growth rewrite that rests on the io contract says so.
func TestGrowthRecordsTheAssumption(t *testing.T) {
	res := trustedGrowth(t, trustHead+`type sink struct{ n int }

func (s *sink) Write(p []byte) (int, error) { s.n += len(p); return len(p), nil }
`+growthTrustTail, true)
	s := growthSite(res, "emit")
	if s == nil || !s.Transformed || !strings.Contains(s.Assumption, "io.Writer") {
		t.Fatalf("want a transformed site naming its assumption: %+v", s)
	}
}

// #121: the flag does not override an implementation that keeps the slice.
func TestGrowthDeclinesViolatingImplementer(t *testing.T) {
	const impl = `type sink struct{ last []byte }

func (s *sink) Write(p []byte) (int, error) { s.last = p; return len(p), nil }
`
	res := trustedGrowth(t, trustHead+impl+growthTrustTail, true)
	if s := growthSite(res, "emit"); s == nil || s.Transformed {
		t.Errorf("interface call with a retaining implementer: %+v", s)
	}
	// A concrete receiver, with every other check in force.
	res = trustedGrowth(t, trustHead+impl+strings.Replace(growthTrustTail, "w io.Writer, ", "w *sink, ", 1)+"\nvar _ io.Writer\n", false)
	if s := growthSite(res, "emit"); s == nil || s.Transformed {
		t.Errorf("concrete retaining Write: %+v", s)
	}
}

// A generic receiver's body is as readable as any other (#158 review).
func TestGrowthDeclinesGenericRetainingWrite(t *testing.T) {
	res := trustedGrowth(t, `package main

type sink[T any] struct{ last []byte }

func (s *sink[T]) Write(p []byte) (int, error) { s.last = p; return len(p), nil }

func emit(w *sink[int], msgs []string) {
	for _, m := range msgs {
		var buf []byte
		buf = append(buf, m...)
		w.Write(buf)
	}
}

func main() { emit(&sink[int]{}, []string{"aa", "bb"}) }
`, false)
	if s := growthSite(res, "emit"); s == nil || s.Transformed {
		t.Errorf("concrete generic retaining Write: %+v", s)
	}
}

func TestGrowthDeclinesRetainingWriteBehindRead(t *testing.T) {
	res := trustedGrowth(t, trustHead+`type keeper struct{ last []byte }

func (k *keeper) Write(p []byte) (int, error) { k.last = p; return len(p), nil }

func emit(r io.Reader, msgs []string) {
	for _, m := range msgs {
		var buf []byte
		buf = append(buf, m...)
		r.Read(buf)
	}
}

func main() { emit(nil, nil); var _ io.Writer = &keeper{} }
`, true)
	if s := growthSite(res, "emit"); s == nil || s.Transformed {
		t.Errorf("a retaining Write must decline a Read: %+v", s)
	}
}
