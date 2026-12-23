package reuse

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

// Issue #120: a seeded fault in each trusted assumption. Each program breaks
// the assumption (a Write that keeps the buffer, a decoder method that keeps
// the destination). Unseeded, the transformer declines it; seeded, it
// rewrites the site, and running the program against the original exposes
// the fault without consulting the analyser.

const trustIOFaultProgram = `package main

import (
	"fmt"
	"io"
)

type sink struct{ kept [][]byte }

func (s *sink) Write(p []byte) (int, error) { s.kept = append(s.kept, p); return len(p), nil }

func emit(w io.Writer, msgs []string) {
	for _, m := range msgs {
		var buf []byte
		buf = append(buf, m...)
		w.Write(buf)
	}
}

func main() {
	s := &sink{}
	emit(s, []string{"aa", "bb", "cc"})
	for _, k := range s.kept {
		fmt.Println(string(k))
	}
}
`

const trustDecoderFaultProgram = `package main

import (
	"encoding/json"
	"fmt"
)

type Rec struct {
	N    int
	Tags []string
}

var seen []*Rec

func (r *Rec) UnmarshalJSON(b []byte) error {
	r.N = len(b)
	seen = append(seen, r)
	return nil
}

func Decode(inputs [][]byte) {
	for _, in := range inputs {
		r := &Rec{}
		json.Unmarshal(in, r)
	}
}

func main() {
	Decode([][]byte{[]byte("1"), []byte("22"), []byte("333")})
	for _, r := range seen {
		fmt.Println(r.N)
	}
}
`

func trustIOFault(t *testing.T, dir, seed string) *Result {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	// Admit every append so the transformer's own trust handling decides.
	appends := appendgen.Analyse(prog, "test")
	for i := range appends.Sites {
		appends.Sites[i].Eligible = []appendgen.Strategy{appendgen.GrowthReuse}
	}
	res, err := Transform(prog.Packages, Options{Growth: true, Appends: appends, TrustIOContract: true,
		AcceptAssumptions: []string{"io_no_retain"}, assumeNoReentry: true, FaultSeed: seed})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func trustDecoderFault(t *testing.T, dir, seed string) *Result {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	set := reclaim.Build(prog, "test")
	res, err := Transform(prog.Packages, Options{Typed: set, Plans: set, MaxRetain: 1 << 20,
		AcceptAssumptions: []string{"decoder_no_retain"}, assumeNoReentry: true, FaultSeed: seed})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSeededTrustFaultsAreDetected(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	cases := []struct {
		seed, src, fn, kind string
		rewrite             func(*testing.T, string, string) *Result
	}{
		{FaultTrustIOImplementers, trustIOFaultProgram, "emit", "growth", trustIOFault},
		{FaultTrustCustomDecoder, trustDecoderFaultProgram, "Decode", "typed_record", trustDecoderFault},
	}
	for _, c := range cases {
		dir := writeModule(t, c.src)
		original := runProgram(t, dir, "")
		find := func(res *Result) *Site {
			for i := range res.Sites {
				if res.Sites[i].Function == c.fn && res.Sites[i].Kind == c.kind {
					return &res.Sites[i]
				}
			}
			return nil
		}
		clean := c.rewrite(t, dir, "")
		if s := find(clean); s == nil || s.Transformed {
			t.Fatalf("%s: unseeded, the violating program must be declined: %+v", c.seed, s)
		}
		seeded := c.rewrite(t, dir, c.seed)
		s := find(seeded)
		if s == nil || !s.Transformed || !strings.Contains(s.Assumption, "SEEDED") && c.seed == FaultTrustCustomDecoder {
			t.Fatalf("%s: the seed must rewrite the site: %+v", c.seed, s)
		}
		if out := runProgram(t, dir, overlayFor(t, seeded)); out == original {
			t.Errorf("%s went undetected: output %q is unchanged", c.seed, original)
		}
	}
}

// fieldFaultProgram fills a record's slice field with a decoder, the only way
// to fill a field whose array the rewrite may keep, and stores the field.
const fieldFaultProgram = `package main

import (
	"encoding/json"
	"fmt"
)

type Rec struct {
	N    int
	Tags []string
}

var held [][]string

func Decode(inputs [][]byte) {
	for _, in := range inputs {
		var r Rec
		json.Unmarshal(in, &r)
		held = append(held, r.Tags)
	}
}

func main() {
	Decode([][]byte{[]byte("{\"Tags\":[\"a\",\"b\"]}"), []byte("{\"Tags\":[\"c\"]}"), []byte("{\"Tags\":[\"d\",\"e\"]}")})
	for _, h := range held {
		fmt.Println(h)
	}
}
`

// TestSeededFieldFaultIsDetected: the rewrite may reuse the record but not the
// array of a field that is stored. The re-entry guard declines this loop from
// the command line, so the test runs in-process (trustDecoderFault).
func TestSeededFieldFaultIsDetected(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	dir := writeModule(t, fieldFaultProgram)
	original := runProgram(t, dir, "")
	for _, seed := range []string{"", FaultForceFields} {
		res := trustDecoderFault(t, dir, seed)
		s := typedSite(res, "Decode", "record")
		if s == nil || !s.Transformed || (len(s.RetainedFields) == 1) != (seed != "") || strings.Contains(s.Assumption, "SEEDED") != (seed != "") {
			t.Fatalf("seed %q: %+v", seed, s)
		}
		if out := runProgram(t, dir, overlayFor(t, res)); (out != original) != (seed != "") {
			t.Errorf("seed %q: original output %q, rewritten %q", seed, original, out)
		}
	}
}

// TestParenthesisedElementAddressIsNotKept: &(r.Tags[0]) keeps the field's
// array as &r.Tags[0] does. The field rule of this package takes the first for
// an element read (fieldUseOK), so only the shared ownership decision stops the
// rewrite from keeping the array.
func TestParenthesisedElementAddressIsNotKept(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	for _, c := range []struct {
		use  string
		kept int
	}{
		{"held = append(held, (&r.Tags[0]))", 0},
		{"held = append(held, &(r.Tags[0]))", 0},
		{"s := r.Tags[0]\n\t\theld = append(held, &s)", 1}, // the positive control: a copy
	} {
		src := strings.NewReplacer("held [][]string", "held []*string", "held = append(held, r.Tags)", c.use, "Println(h)", "Println(*h)").Replace(fieldFaultProgram)
		dir := writeModule(t, src)
		res := trustDecoderFault(t, dir, "")
		if s := typedSite(res, "Decode", "record"); s == nil || !s.Transformed || len(s.RetainedFields) != c.kept {
			t.Errorf("%s: %+v, want the record rewritten and %d fields kept", c.use, s, c.kept)
		}
		if want, got := runProgram(t, dir, ""), runProgram(t, dir, overlayFor(t, res)); got != want {
			t.Errorf("%s: original output %q, rewritten %q", c.use, want, got)
		}
	}
}
