package appendgen

import (
	"sort"
	"strings"

	"github.com/google/pprof/profile"
)

// WeightedSite is one append site and the allocated bytes its growth caused.
type WeightedSite struct {
	Position string     `json:"position"`
	Function string     `json:"function"`
	Bytes    int64      `json:"bytes"`
	Class    Class      `json:"class"`
	Facts    []string   `json:"facts"`
	Eligible []Strategy `json:"eligible_strategies"`
}

// Unmatched is growth the profile attributes to code with no analysed append
// site at that line (a helper such as slices.Grow, a method, or code outside
// the analysed scope).
type Unmatched struct {
	Function string `json:"function"`
	Position string `json:"position"`
	Bytes    int64  `json:"bytes"`
}

// Weighted is the allocation-weighted view of a report: how much of the
// allocated bytes come from slice growth and what the analysis knows about
// the append sites responsible.
type Weighted struct {
	SampleType string `json:"sample_type"`
	TotalBytes int64  `json:"total_bytes"`
	// GrowthBytes were allocated by runtime.growslice (append growth).
	GrowthBytes    int64 `json:"growth_bytes"`
	MatchedBytes   int64 `json:"matched_bytes"`
	UnmatchedBytes int64 `json:"unmatched_bytes"`
	// Bytes at matched sites by what the analysis established.
	ReplacingBytes       int64 `json:"replacing_bytes"`
	PreviousDeadBytes    int64 `json:"previous_dead_bytes"`
	PreviousRetainedByte int64 `json:"previous_retained_or_escaped_bytes"`
	ResultEscapesBytes   int64 `json:"result_escapes_bytes"`
	CapObservableBytes   int64 `json:"capacity_observable_bytes"`
	// EligibleBytes is the growth bytes at sites where each strategy is
	// eligible; a site can be eligible for several, so they overlap.
	EligibleBytes map[Strategy]int64 `json:"eligible_bytes"`
	Sites         []WeightedSite     `json:"sites"`
	TopUnmatched  []Unmatched        `json:"top_unmatched,omitempty"`
}

var growFrames = map[string]bool{"runtime.growslice": true, "reflect.growslice": true}

// growHelpers allocate through append growth on the caller's behalf; their
// bytes are growth the analysis has no site for.
var growHelpers = map[string]bool{"slices.Grow": true, "slices.Insert": true, "slices.Concat": true, "slices.Replace": true, "slices.AppendSeq": true}

type posKey struct {
	file string
	line int64
}

func splitSitePosition(pos string) (string, int64, bool) {
	// file:line:col
	i := strings.LastIndex(pos, ":")
	if i < 0 {
		return "", 0, false
	}
	j := strings.LastIndex(pos[:i], ":")
	if j < 0 {
		return "", 0, false
	}
	var line int64
	for _, c := range pos[j+1 : i] {
		if c < '0' || c > '9' {
			return "", 0, false
		}
		line = line*10 + int64(c-'0')
	}
	return pos[:j], line, true
}

// Weigh joins an allocation profile with a report. Bytes are attributed to
// the leaf frame when its line holds an analysed append (a make on the same
// line would be miscounted), and to named growth helpers as unattributed.
// Growth by other helpers is invisible to it. It never converts objects into
// bytes.
func Weigh(rep *Report, prof *profile.Profile) *Weighted {
	idx := len(prof.SampleType) - 1
	for i, st := range prof.SampleType {
		if st.Type == "alloc_space" {
			idx = i
		}
	}
	w := &Weighted{EligibleBytes: map[Strategy]int64{}}
	if idx >= 0 && idx < len(prof.SampleType) {
		w.SampleType = prof.SampleType[idx].Type
	}
	byPos := map[posKey][]*Site{}
	for i := range rep.Sites {
		s := &rep.Sites[i]
		if file, line, ok := splitSitePosition(s.Position); ok {
			byPos[posKey{file, line}] = append(byPos[posKey{file, line}], s)
		}
	}
	siteBytes := map[*Site]int64{}
	unmatched := map[posKey]*Unmatched{}
	for _, smp := range prof.Sample {
		if idx < 0 || idx >= len(smp.Value) {
			continue
		}
		v := smp.Value[idx]
		w.TotalBytes += v
		type frame struct {
			fn, file string
			line     int64
		}
		var frames []frame
		for _, loc := range smp.Location {
			for _, ln := range loc.Line {
				if ln.Function != nil {
					frames = append(frames, frame{ln.Function.Name, ln.Function.Filename, ln.Line})
				}
			}
		}
		// The runtime trims runtime.growslice from allocation stacks, so
		// the append statement is the leaf frame. Profiles that keep an
		// explicit growslice frame (reflect.growslice, hand-built stacks)
		// attribute to its caller instead.
		if len(frames) == 0 {
			continue
		}
		at := 0
		explicit := false
		if growFrames[frames[0].fn] && len(frames) > 1 {
			at, explicit = 1, true
		}
		caller := frames[at]
		key := posKey{caller.file, caller.line}
		sites := byPos[key]
		if !explicit && len(sites) == 0 && !growHelpers[caller.fn] {
			continue // not growth we can recognise
		}
		w.GrowthBytes += v
		if len(sites) == 0 {
			u := unmatched[key]
			if u == nil {
				u = &Unmatched{Function: caller.fn, Position: caller.file + ":" + itoa(caller.line)}
				unmatched[key] = u
			}
			u.Bytes += v
			w.UnmatchedBytes += v
			continue
		}
		w.MatchedBytes += v
		// Several appends on one line share the bytes equally.
		share := v / int64(len(sites))
		for _, s := range sites {
			siteBytes[s] += share
		}
	}
	for s, b := range siteBytes {
		w.Sites = append(w.Sites, WeightedSite{Position: s.Position, Function: s.Function, Bytes: b, Class: s.Class, Facts: s.Facts, Eligible: s.Eligible})
		if s.Class != AppendInPlace {
			w.ReplacingBytes += b
		}
		has := func(code string) bool {
			for _, f := range s.Facts {
				if f == code {
					return true
				}
			}
			return false
		}
		switch {
		case has(PreviousDead):
			w.PreviousDeadBytes += b
		case has(PreviousRetained) || has(PreviousEscaped):
			w.PreviousRetainedByte += b
		}
		if has(ResultEscapes) {
			w.ResultEscapesBytes += b
		}
		if has(CapObservable) {
			w.CapObservableBytes += b
		}
		for _, st := range s.Eligible {
			w.EligibleBytes[st] += b
		}
	}
	sort.Slice(w.Sites, func(i, j int) bool {
		if w.Sites[i].Bytes != w.Sites[j].Bytes {
			return w.Sites[i].Bytes > w.Sites[j].Bytes
		}
		return w.Sites[i].Position < w.Sites[j].Position
	})
	for _, u := range unmatched {
		w.TopUnmatched = append(w.TopUnmatched, *u)
	}
	sort.Slice(w.TopUnmatched, func(i, j int) bool {
		if w.TopUnmatched[i].Bytes != w.TopUnmatched[j].Bytes {
			return w.TopUnmatched[i].Bytes > w.TopUnmatched[j].Bytes
		}
		return w.TopUnmatched[i].Position < w.TopUnmatched[j].Position
	})
	if len(w.TopUnmatched) > 10 {
		w.TopUnmatched = w.TopUnmatched[:10]
	}
	return w
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
