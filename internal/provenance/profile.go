package provenance

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/pkg/ownership"
)

// Row is one allocating mechanism under one decode site. Every profile
// sample lands in exactly one row, so rows never double count.
type Row struct {
	Site      string  `json:"site,omitempty"`
	Helper    string  `json:"helper"`
	Via       string  `json:"via,omitempty"`
	Mechanism string  `json:"mechanism"`
	Sink      string  `json:"sink"`
	Ownership string  `json:"ownership"`
	Evidence  string  `json:"evidence"`
	Verified  bool    `json:"version_verified"`
	Bytes     int64   `json:"bytes"`
	Objects   int64   `json:"objects"`
	Share     float64 `json:"share"`
	Note      string  `json:"note,omitempty"`
	// Why is set on rows whose attribution is unknown.
	Why string `json:"why,omitempty"`
}

// SinkRow compares, for one sink, what the profile says was allocated with
// what a heap walk says the destination holds afterwards.
type SinkRow struct {
	Sink string `json:"sink"`
	// AllocatedPerOp is profile bytes of mechanisms feeding this sink.
	AllocatedPerOp float64 `json:"allocated_per_op"`
	// ObjectsPerOp is the number of allocations the profile counts for the
	// sink: for slice backing, the growth generations (one per backing
	// array allocated), of which the result keeps at most one per field.
	ObjectsPerOp float64 `json:"objects_per_op"`
	// RetainedPerOp is the storage the final object graph holds in this
	// sink kind (heap walk).
	RetainedPerOp float64 `json:"retained_per_op"`
	// SupersededPerOp is allocated minus retained, floored at zero: storage
	// allocated for the sink that the result does not hold, such as
	// growth steps superseded by a larger backing array.
	SupersededPerOp float64 `json:"superseded_per_op"`
	// GrowthFactor is allocated over retained: how many times the final
	// storage was allocated in total.
	GrowthFactor float64 `json:"growth_factor,omitempty"`
	Evidence     string  `json:"evidence"`
}

// FieldRow is the retained storage of one destination field.
type FieldRow struct {
	Path        string  `json:"path"`
	Kind        string  `json:"kind"`
	Sink        string  `json:"sink"`
	BytesPerOp  float64 `json:"bytes_per_op"`
	SharedBytes int64   `json:"shared_bytes,omitempty"`
	Evidence    string  `json:"evidence"`
}

// ProfileReport is the dynamic half.
type ProfileReport struct {
	SchemaVersion int    `json:"schema_version"`
	GoVersion     string `json:"go_version"`
	// Supported is false when the toolchain is outside every verified
	// range: every row is then unknown.
	Supported  bool       `json:"toolchain_supported"`
	Ops        int        `json:"ops"`
	TotalBytes int64      `json:"total_bytes"`
	Rows       []Row      `json:"rows"`
	Sinks      []SinkRow  `json:"sinks,omitempty"`
	Fields     []FieldRow `json:"fields,omitempty"`
	// Classes splits TotalBytes by ownership class. With a heap walk the
	// retained part of each sink is caller_owned_field and the superseded
	// part dependency_temporary; without one the profile can only say
	// caller_owned_candidate.
	Classes map[string]int64 `json:"ownership_classes"`
	// Unknown is the byte total of rows whose attribution is unknown.
	UnknownBytes int64 `json:"unknown_bytes"`
	// Attributed is the byte total of rows with a recognised helper.
	AttributedBytes int64 `json:"attributed_bytes"`
}

// ProfileOptions configure Join.
type ProfileOptions struct {
	GoVersion string
	// AppPackages are package names of application code; the first frame in
	// one is the application frame a row is joined to a site by. Default
	// {"main"}.
	AppPackages []string
	Sites       []Site
	Ops         int
	Tree        *ownership.Tree
}

// LoadProfile reads a pprof allocation profile.
func LoadProfile(path string) (*profile.Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return profile.Parse(f)
}

func sampleIndex(p *profile.Profile, name string) int {
	for i, st := range p.SampleType {
		if st.Type == name {
			return i
		}
	}
	return -1
}

// frames lists the function names of a sample, innermost first, expanding
// inlined calls.
func frames(s *profile.Sample) []string {
	var out []string
	for _, loc := range s.Location {
		for _, l := range loc.Line {
			if l.Function != nil {
				out = append(out, l.Function.Name)
			}
		}
	}
	return out
}

func pkgOf(fn string) string {
	i := strings.LastIndex(fn, "/")
	rest := fn[i+1:]
	j := strings.Index(rest, ".")
	if j < 0 {
		return fn
	}
	return fn[:i+1+j]
}

// entryName converts a types.Func full name to the profile's spelling:
// "encoding/json.Unmarshal" stays, "(*encoding/json.Decoder).Decode"
// becomes "encoding/json.(*Decoder).Decode".
func entryName(full string) string {
	if strings.HasPrefix(full, "(*") {
		if i := strings.Index(full, ")."); i > 0 {
			recv := full[2:i]
			j := strings.LastIndex(recv, ".")
			if j >= 0 {
				return recv[:j] + ".(*" + recv[j+1:] + ")" + full[i+1:]
			}
		}
	}
	return full
}

func throughEntry(fr []string, sites []Site) bool {
	for _, s := range sites {
		e := entryName(s.Entry)
		for _, f := range fr {
			if f == e {
				return true
			}
		}
	}
	return false
}

// siteFor joins an application function name to a site by the function the
// site was found in. Closures join to their enclosing function.
func siteFor(appFn string, sites []Site) string {
	name := strings.TrimPrefix(strings.TrimPrefix(appFn, pkgOf(appFn)), ".")
	if i := strings.Index(name, ".func"); i >= 0 {
		name = name[:i]
	}
	var hit []string
	for _, s := range sites {
		if s.Function == name {
			hit = append(hit, s.ID)
		}
	}
	if len(hit) == 1 {
		return hit[0]
	}
	if len(hit) > 1 {
		return "ambiguous"
	}
	return ""
}

// Join classifies every sample of an allocation profile.
func Join(p *profile.Profile, opts ProfileOptions) (*ProfileReport, error) {
	bi, oi := sampleIndex(p, "alloc_space"), sampleIndex(p, "alloc_objects")
	if bi < 0 || oi < 0 {
		return nil, fmt.Errorf("the profile has no alloc_space and alloc_objects sample types")
	}
	app := map[string]bool{}
	for _, a := range opts.AppPackages {
		app[a] = true
	}
	if len(app) == 0 {
		app["main"] = true
	}
	supported := Supported(opts.GoVersion)
	rep := &ProfileReport{SchemaVersion: SchemaVersion, GoVersion: opts.GoVersion, Supported: supported, Ops: opts.Ops}
	type key struct{ site, helper, via string }
	rows := map[key]*Row{}
	for _, s := range p.Sample {
		bytes, objs := s.Value[bi], s.Value[oi]
		fr := frames(s)
		if len(fr) == 0 {
			continue
		}
		leaf := fr[0]
		via := ""
		if len(fr) > 1 {
			via = fr[1]
		}
		appFn := ""
		for _, f := range fr {
			if app[pkgOf(f)] {
				appFn = f
				break
			}
		}
		// A row joins to a site only when its stack passes through a
		// library entry the static pass recognised: the application frame
		// alone says nothing about decoding.
		site := ""
		if appFn != "" && throughEntry(fr, opts.Sites) {
			site = siteFor(appFn, opts.Sites)
		}
		k := key{site, leaf, via}
		r := rows[k]
		if r == nil {
			r = &Row{Site: site, Helper: leaf, Via: via, Evidence: EvidenceProfile}
			h, ok := Lookup(leaf, opts.GoVersion)
			switch {
			case ok:
				r.Mechanism, r.Sink, r.Ownership, r.Verified, r.Note = h.Mechanism, h.Sink, h.Ownership, true, h.Note
			case app[pkgOf(leaf)]:
				r.Mechanism, r.Sink, r.Ownership = "application_allocation", SinkNone, OwnUnknown
				r.Why = "allocated by application code: the existing source-level analyses own this"
			case pkgOf(leaf) == "runtime" || strings.HasPrefix(pkgOf(leaf), "runtime/"):
				r.Mechanism, r.Sink, r.Ownership = MechRuntime, SinkNone, OwnRuntimeInternal
			default:
				r.Mechanism, r.Sink, r.Ownership = MechUnknown, SinkNone, OwnUnknown
				if KnownName(leaf) {
					r.Why = "known helper name, but the toolchain " + fmt.Sprintf("%q", opts.GoVersion) + " is outside its verified versions"
				} else {
					r.Why = "unfamiliar allocation helper"
				}
			}
			rows[k] = r
		}
		r.Bytes += bytes
		r.Objects += objs
		rep.TotalBytes += bytes
	}
	for _, r := range rows {
		rep.Rows = append(rep.Rows, *r)
	}
	sort.Slice(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Helper+a.Via < b.Helper+b.Via
	})
	for i := range rep.Rows {
		r := &rep.Rows[i]
		if rep.TotalBytes > 0 {
			r.Share = float64(r.Bytes) / float64(rep.TotalBytes)
		}
		if r.Mechanism == MechUnknown || r.Ownership == OwnUnknown {
			rep.UnknownBytes += r.Bytes
		}
		if r.Verified {
			rep.AttributedBytes += r.Bytes
		}
	}
	if opts.Tree != nil && opts.Ops > 0 {
		compare(rep, opts)
	}
	rep.Classes = classes(rep, opts)
	return rep, nil
}

func sinkOfKind(kind string) string {
	switch kind {
	case "slice":
		return SinkSliceBacking
	case "string":
		return SinkStringBytes
	case "map":
		return SinkMapStorage
	case "pointer":
		return SinkPointerTarget
	}
	return SinkNone
}

// compare joins allocated bytes to retained bytes per sink and lists the
// retained storage of each destination field.
func compare(rep *ProfileReport, opts ProfileOptions) {
	ops := float64(opts.Ops)
	alloc := map[string]float64{}
	objs := map[string]float64{}
	for _, r := range rep.Rows {
		if r.Verified && r.Sink != SinkNone {
			alloc[r.Sink] += float64(r.Bytes) / ops
			objs[r.Sink] += float64(r.Objects) / ops
		}
	}
	retained := map[string]float64{}
	for _, n := range opts.Tree.Flat() {
		sink := sinkOfKind(n.Kind)
		if sink == SinkNone || n.Bytes == 0 {
			continue
		}
		retained[sink] += float64(n.Bytes)
		rep.Fields = append(rep.Fields, FieldRow{Path: n.Path, Kind: n.Kind, Sink: sink, BytesPerOp: float64(n.Bytes), SharedBytes: n.SharedBytes, Evidence: EvidenceHeapWalk})
	}
	sort.Slice(rep.Fields, func(i, j int) bool {
		if rep.Fields[i].BytesPerOp != rep.Fields[j].BytesPerOp {
			return rep.Fields[i].BytesPerOp > rep.Fields[j].BytesPerOp
		}
		return rep.Fields[i].Path < rep.Fields[j].Path
	})
	seen := map[string]bool{}
	for s := range alloc {
		seen[s] = true
	}
	for s := range retained {
		seen[s] = true
	}
	var sinks []string
	for s := range seen {
		sinks = append(sinks, s)
	}
	sort.Strings(sinks)
	for _, s := range sinks {
		sr := SinkRow{Sink: s, ObjectsPerOp: objs[s], AllocatedPerOp: alloc[s], RetainedPerOp: retained[s], Evidence: EvidenceHeapWalk}
		if sr.AllocatedPerOp > sr.RetainedPerOp {
			sr.SupersededPerOp = sr.AllocatedPerOp - sr.RetainedPerOp
		}
		if sr.RetainedPerOp > 0 {
			sr.GrowthFactor = sr.AllocatedPerOp / sr.RetainedPerOp
		}
		rep.Sinks = append(rep.Sinks, sr)
	}
}

// classes splits the profile's bytes by ownership class.
func classes(rep *ProfileReport, opts ProfileOptions) map[string]int64 {
	out := map[string]int64{}
	bySink := map[string]SinkRow{}
	for _, s := range rep.Sinks {
		bySink[s.Sink] = s
	}
	// Candidate bytes per sink, to be split by the heap walk.
	cand := map[string]int64{}
	for _, r := range rep.Rows {
		if r.Ownership == OwnCallerCandidate {
			cand[r.Sink] += r.Bytes
			continue
		}
		out[r.Ownership] += r.Bytes
	}
	for sink, b := range cand {
		sr, ok := bySink[sink]
		if !ok || opts.Tree == nil || opts.Ops == 0 || sr.AllocatedPerOp == 0 {
			out[OwnCallerCandidate] += b
			continue
		}
		keep := sr.RetainedPerOp / sr.AllocatedPerOp
		if keep > 1 {
			keep = 1
		}
		field := int64(float64(b) * keep)
		out[OwnCallerField] += field
		out[OwnDependencyTemporary] += b - field
	}
	return out
}
