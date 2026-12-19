package provenance

import (
	"bytes"
	"encoding/json"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/pkg/ownership"
)

type tComment struct {
	Author string
	Score  int
	Text   string
}

type tPost struct {
	ID       int
	Title    string
	Tags     []string
	Comments []tComment
	Metadata map[string]string
}

var tSink *tPost

func decodeOnce(data []byte) *tPost {
	var p tPost
	if err := json.Unmarshal(data, &p); err != nil {
		panic(err)
	}
	return &p
}

func fixtureData() []byte {
	p := tPost{ID: 3, Title: "bounded ownership", Tags: []string{"a", "b", "c"}, Metadata: map[string]string{"lane": "eval", "kind": "decode"}}
	for i := 0; i < 50; i++ {
		p.Comments = append(p.Comments, tComment{Author: strings.Repeat("u", 1+i%17), Score: i, Text: "deterministic payload"})
	}
	b, _ := json.Marshal(p)
	return b
}

// exactProfile runs ops decodes at MemProfileRate=1 and returns the parsed
// allocation profile and the last decoded value.
func exactProfile(t *testing.T, ops int) (*profile.Profile, *tPost) {
	t.Helper()
	data := fixtureData()
	old := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = old }()
	runtime.GC()
	var last *tPost
	for i := 0; i < ops; i++ {
		last = decodeOnce(data)
	}
	tSink = last
	runtime.GC()
	var buf bytes.Buffer
	if err := pprof.Lookup("allocs").WriteTo(&buf, 0); err != nil {
		t.Fatal(err)
	}
	p, err := profile.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return p, last
}

func opts(last *tPost, ops int, ver string) ProfileOptions {
	return ProfileOptions{
		GoVersion:   ver,
		AppPackages: []string{"github.com/anicoll/alloy/internal/provenance"},
		Sites:       []Site{{ID: "decodeOnce@x", Function: "decodeOnce", Entry: "encoding/json.Unmarshal"}},
		Ops:         ops,
		Tree:        ownership.Measure(last),
	}
}

// Every sample lands in exactly one row, mechanisms are recognised under the
// running toolchain, and the heap walk shows the slice backing storage was
// allocated more than once (growth) while the destination holds the last.
func TestJoinAttributesDecodeAllocations(t *testing.T) {
	const ops = 40
	p, last := exactProfile(t, ops)
	rep, err := Join(p, opts(last, ops, runtime.Version()))
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, r := range rep.Rows {
		sum += r.Bytes
	}
	if sum != rep.TotalBytes || rep.TotalBytes == 0 {
		t.Fatalf("rows sum %d, total %d: samples must not be dropped or double counted", sum, rep.TotalBytes)
	}
	var growth, joined bool
	for _, r := range rep.Rows {
		if r.Mechanism == MechSliceGrowth && r.Sink == SinkSliceBacking && r.Verified {
			growth = true
		}
		if r.Site == "decodeOnce@x" {
			joined = true
		}
	}
	if !growth {
		t.Errorf("no slice growth row: %+v", rep.Rows)
	}
	if !joined {
		t.Error("no row was joined to the decode site by its application frame")
	}
	if rep.AttributedBytes == 0 || rep.AttributedBytes+rep.UnknownBytes > rep.TotalBytes+rep.TotalBytes {
		t.Errorf("attributed %d unknown %d total %d", rep.AttributedBytes, rep.UnknownBytes, rep.TotalBytes)
	}
	var cls int64
	for _, b := range rep.Classes {
		cls += b
	}
	if cls != rep.TotalBytes {
		t.Errorf("classes sum %d, total %d", cls, rep.TotalBytes)
	}
	if rep.Classes[OwnCallerField] == 0 || rep.Classes[OwnDependencyTemporary] == 0 {
		t.Errorf("with a heap walk the candidates split into field and temporary: %v", rep.Classes)
	}
	if rep.Classes[OwnCallerCandidate] != 0 {
		t.Errorf("no candidate may remain when every sink was walked: %v", rep.Classes)
	}
	var sl *SinkRow
	for i := range rep.Sinks {
		if rep.Sinks[i].Sink == SinkSliceBacking {
			sl = &rep.Sinks[i]
		}
	}
	if sl == nil || sl.RetainedPerOp <= 0 {
		t.Fatalf("slice sink: %+v", rep.Sinks)
	}
	if sl.ObjectsPerOp <= 4 {
		t.Errorf("a decode grows several slices through several generations: %+v", sl)
	}
	if sl.AllocatedPerOp <= sl.RetainedPerOp || sl.SupersededPerOp <= 0 || sl.GrowthFactor <= 1 {
		t.Errorf("reflection growth allocates superseded backing arrays: %+v", sl)
	}
	var comments bool
	for _, f := range rep.Fields {
		if f.Path == "tPost.Comments" && f.BytesPerOp >= 50*float64(24+8+16) {
			comments = true
		}
	}
	if !comments {
		t.Errorf("tPost.Comments must hold at least its elements: %+v", rep.Fields)
	}
}

// A toolchain outside every verified range, or not a release version at all,
// gets unknown attribution: no row is claimed.
func TestUnverifiedToolchainIsUnknown(t *testing.T) {
	p, last := exactProfile(t, 5)
	for _, ver := range []string{"go1.17.3", "devel +abc", "", "go2.0"} {
		rep, err := Join(p, opts(last, 5, ver))
		if err != nil {
			t.Fatal(err)
		}
		if rep.Supported || rep.AttributedBytes != 0 {
			t.Errorf("%q: supported=%v attributed=%d", ver, rep.Supported, rep.AttributedBytes)
		}
		if len(rep.Sinks) != 0 && rep.Sinks[0].AllocatedPerOp != 0 {
			t.Errorf("%q: no sink may be fed from unverified rows: %+v", ver, rep.Sinks)
		}
		var named bool
		for _, r := range rep.Rows {
			if r.Helper == "reflect.growslice" && strings.Contains(r.Why, "outside its verified versions") {
				named = true
			}
		}
		if !named {
			t.Errorf("%q: a known helper name under an unverified toolchain must say so", ver)
		}
	}
}

func TestLookupVersionRanges(t *testing.T) {
	if _, ok := Lookup("reflect.mapassign_faststr0", "go1.19.1"); ok {
		t.Error("the faststr0 name is verified from 1.20")
	}
	if h, ok := Lookup("reflect.mapassign_faststr0", "go1.27.5"); !ok || h.Sink != SinkMapStorage {
		t.Error("faststr0 under 1.27")
	}
	if _, ok := Lookup("reflect.growslice", "go1.30"); ok {
		t.Error("a version above the verified range must be unknown")
	}
	if h, ok := Lookup("reflect.MakeSlice", "go1.27.5"); !ok || h.Sink != SinkSliceBacking {
		t.Error("reflect.MakeSlice is the leaf allocating frame of a created slice")
	}
	if _, ok := Lookup("reflect.nosuch", "go1.27"); ok {
		t.Error("an unfamiliar name must be unknown")
	}
}

func TestJoinRejectsProfileWithoutAllocTypes(t *testing.T) {
	p := &profile.Profile{SampleType: []*profile.ValueType{{Type: "cpu", Unit: "ns"}}}
	if _, err := Join(p, ProfileOptions{GoVersion: "go1.27"}); err == nil {
		t.Error("expected an error")
	}
}

// Without a heap walk a profile cannot establish ownership: the helper
// bytes stay candidates, and rows outside a decode entry join to no site.
func TestProfileAloneEstablishesNoOwnership(t *testing.T) {
	p, _ := exactProfile(t, 10)
	o := opts(nil, 10, runtime.Version())
	o.Tree = nil
	rep, err := Join(p, o)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Classes[OwnCallerField] != 0 || rep.Classes[OwnCallerCandidate] == 0 || len(rep.Sinks) != 0 {
		t.Errorf("classes %v sinks %v", rep.Classes, rep.Sinks)
	}
	o.Sites = []Site{{ID: "decodeOnce@x", Function: "decodeOnce", Entry: "encoding/json.NoSuchEntry"}}
	rep, _ = Join(p, o)
	for _, r := range rep.Rows {
		if r.Site != "" {
			t.Errorf("a stack that never passes the entry must not join a site: %+v", r)
		}
	}
}
