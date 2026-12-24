// Package suggest ranks actionable optimisation suggestions from static
// analysis and, optionally, a Go allocation (pprof) profile (issue #132).
//
// It is read-only advice: it never edits source, never grants eligibility
// and never discharges an ownership obligation. Eligibility, obligations,
// assumptions and decline reasons come only from the existing lifetime
// analyser, reclamation plans and plan-engine reuse transform; a profile
// contributes cost weights and attribution evidence only. Where the
// profile evidence is ambiguous, inlined, stale, empty or of unverifiable
// or mismatched build provenance, the report says so and confidence drops
// instead of presenting a confident attribution.
//
// Attribution joins samples to heap sites exactly as internal/coverage
// does (normalised function, file base name, line; heap sites only), so
// suggest and coverage agree on costs. Operations that allocate without
// being analysed sites (closures, boxing, append growth and others) are
// listed apart and never eligible. Every profiled byte lands in exactly one
// of attributed, implicit, ambiguous or unmatched, and all four stay
// visible in the totals.
package suggest

import (
	"debug/buildinfo"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/reuse"
)

// SchemaVersion is the versioned JSON schema for suggest/explain reports.
const SchemaVersion = 1

// Warning codes. A warning never changes a safety decision; it only
// downgrades confidence in profile attribution.
const (
	WarnStaleProfile           = "stale_profile"
	WarnBuildMismatch          = "profile_build_mismatch"
	WarnProvenanceUnverifiable = "profile_provenance_unverifiable"
	WarnAmbiguousSites         = "ambiguous_sites"
	WarnInlinedFrames          = "inlined_frames"
	WarnEmptyProfile           = "empty_profile"
	WarnSampledProfile         = "sampled_profile"
	WarnUnmatchedPresent       = "unmatched_present"
	WarnResolverUnavailable    = "resolver_unavailable"
	ConfidenceVerified         = "verified"
	ConfidenceUnverifiable     = "unverifiable"
	ConfidenceLow              = "low"
	ConfidenceNotSupplied      = "not_supplied"
	ProfileNote                = "profiles never grant eligibility or discharge an ownership obligation"
	MeasuredSavingsNote        = "measured savings are not measured here: a baseline allocation profile is not an A/B measurement (#119 owns saved-byte measurement)"
)

// Attribution states for one suggestion.
const (
	AttrExact     = "exact"
	AttrAmbiguous = "ambiguous"
	AttrNone      = "none"
	AttrStatic    = "static_only"
)

// Eligibility states. These come from the static analyses only.
const (
	Eligible            = "eligible"
	EligibleConditional = "conditional"
	Declined            = "declined"
	StackOnly           = "stack"
	NotAnalysed         = "not_analysed"
)

// Cost is an object/byte pair. Objects and bytes are never converted
// into each other.
type Cost struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (c *Cost) add(o, b int64) { c.Objects += o; c.Bytes += b }

// SampleType is one pprof sample type with its unit.
type SampleType struct {
	Type string `json:"type"`
	Unit string `json:"unit"`
}

// ProfileMeta records what the profile is and where it came from.
type ProfileMeta struct {
	Path              string       `json:"path"`
	Samples           int          `json:"samples"`
	SampleTypes       []SampleType `json:"sample_types"`
	DefaultSampleType string       `json:"default_sample_type,omitempty"`
	PeriodType        string       `json:"period_type,omitempty"`
	PeriodUnit        string       `json:"period_unit,omitempty"`
	Period            int64        `json:"period,omitempty"`
	Mappings          int          `json:"mappings"`
	MappingFilename   string       `json:"mapping_filename,omitempty"`
	BuildID           string       `json:"build_id,omitempty"`
}

// Warning is a non-fatal evidence problem.
type Warning struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Obligation is one outstanding or discharged obligation for a site.
type Obligation struct {
	Code   string `json:"code"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// AssumptionOut is one trusted assumption a site rests on.
type AssumptionOut struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	Source string `json:"source"`
}

// Preview describes the existing rewrite, when one applies.
type Preview struct {
	Applies bool   `json:"applies"`
	Reason  string `json:"reason,omitempty"`
	File    string `json:"file,omitempty"`
	Diff    string `json:"diff,omitempty"`
}

// Suggestion is one ranked heap allocation site with its evidence.
type Suggestion struct {
	Rank              int             `json:"rank"`
	SiteID            string          `json:"site_id"`
	Position          string          `json:"position,omitempty"`
	ProfileLine       int             `json:"profile_line,omitempty"` // where a profile shows the cost, if not at Position
	Function          string          `json:"function"`
	Object            string          `json:"object,omitempty"`
	Kind              string          `json:"kind,omitempty"`
	Category          string          `json:"category,omitempty"`
	Cost              Cost            `json:"cost"`
	Share             float64         `json:"share_of_profile_bytes,omitempty"`
	Attribution       string          `json:"attribution"`
	Inlined           bool            `json:"inlined,omitempty"`
	InlinedBytes      int64           `json:"inlined_bytes,omitempty"`
	InlineCallers     []string        `json:"inline_callers,omitempty"`
	Eligibility       string          `json:"eligibility"`
	EligibilityReason string          `json:"eligibility_reason,omitempty"`
	Conditional       bool            `json:"conditional,omitempty"`
	RetentionPath     []string        `json:"retention_path,omitempty"`
	RetentionRoot     string          `json:"retention_root,omitempty"`
	Aliases           []string        `json:"aliases,omitempty"`
	Obligations       []Obligation    `json:"obligations,omitempty"`
	Assumptions       []AssumptionOut `json:"assumptions,omitempty"`
	Declines          []string        `json:"declines,omitempty"`
	AnalyserDecision  string          `json:"analyser_decision,omitempty"`
	Strategy          string          `json:"strategy,omitempty"`
	Preview           Preview         `json:"preview"`
}

// UnmatchedGroup is allocation cost that joined no heap site, grouped by
// allocating location. Dependency, runtime and compiler-generated cost
// stays visible here instead of vanishing from the denominator.
type UnmatchedGroup struct {
	Function string `json:"function"`
	Package  string `json:"package,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int64  `json:"line,omitempty"`
	Location string `json:"location"`
	Kind     string `json:"kind"`
	Cost     Cost   `json:"cost"`
	Inlined  bool   `json:"inlined,omitempty"`
}

// ImplicitInput is one implicit allocation operation (see
// flow.ImplicitSite) with its compiler escape status.
type ImplicitInput struct {
	ID       string
	Class    string
	Function string
	Position string
	Escape   string // heap, stack or unverified
	Main     bool   // declared in a main package, which profiles call "main"
}

// ImplicitSuggestion is one implicit allocation operation with observed
// cost. No analysis covers it, so it carries no eligibility or preview.
type ImplicitSuggestion struct {
	SiteID   string  `json:"site_id"`
	Class    string  `json:"class"`
	Function string  `json:"function"`
	Position string  `json:"position,omitempty"`
	Escape   string  `json:"escape"`
	Cost     Cost    `json:"cost"`
	Share    float64 `json:"share_of_profile_bytes,omitempty"`
}

// Totals keep attributed, eligible, conditional, ambiguous, unmatched
// and profile cost apart. MeasuredSavings is always zero here (see
// MeasuredSavingsNote): this report measures baseline cost, not savings.
type Totals struct {
	Profile         Cost `json:"profile"`
	Attributed      Cost `json:"attributed"`
	Implicit        Cost `json:"implicit"`
	Eligible        Cost `json:"eligible"`
	EligibleCond    Cost `json:"eligible_conditional"`
	Ambiguous       Cost `json:"ambiguous"`
	Unmatched       Cost `json:"unmatched"`
	MeasuredSavings Cost `json:"measured_savings"`
	StaticSites     int  `json:"static_sites"`
	HeapSites       int  `json:"heap_sites"`
	StackSites      int  `json:"stack_sites"`
	ImplicitSites   int  `json:"implicit_sites"` // not kept off the heap
	Omitted         int  `json:"suggestions_omitted,omitempty"`
}

// Report is the versioned suggest report.
type Report struct {
	// ModuleRoot lets selectors match in their published, module-relative
	// form. It is not itself published.
	ModuleRoot string `json:"-"`

	Tool              string         `json:"tool"`
	Command           string         `json:"command"`
	SchemaVersion     int            `json:"schema_version"`
	Version           string         `json:"version"`
	Fingerprint       string         `json:"fingerprint"`
	Build             load.BuildInfo `json:"build"`
	Patterns          []string       `json:"patterns"`
	RankBy            string         `json:"rank_by"`
	Profile           *ProfileMeta   `json:"profile,omitempty"`
	ProfileConfidence string         `json:"profile_confidence"`
	Warnings          []Warning      `json:"warnings,omitempty"`
	Totals            Totals         `json:"totals"`
	Suggestions       []Suggestion   `json:"suggestions"`
	// Implicit lists the implicit operations with profile cost, heaviest
	// first; -top limits it like Suggestions.
	Implicit  []ImplicitSuggestion `json:"implicit,omitempty"`
	Unmatched []UnmatchedGroup     `json:"unmatched,omitempty"`
	Notes     []string             `json:"notes"`
}

// ExplainReport is the versioned single-site explain report.
type ExplainReport struct {
	Tool              string         `json:"tool"`
	Command           string         `json:"command"`
	SchemaVersion     int            `json:"schema_version"`
	Version           string         `json:"version"`
	Fingerprint       string         `json:"fingerprint"`
	Build             load.BuildInfo `json:"build"`
	Profile           *ProfileMeta   `json:"profile,omitempty"`
	ProfileConfidence string         `json:"profile_confidence"`
	Warnings          []Warning      `json:"warnings,omitempty"`
	Suggestion        Suggestion     `json:"suggestion"`
	Diff              string         `json:"diff,omitempty"`
	Notes             []string       `json:"notes"`
}

// SiteInput joins the three static views of one allocation site. Heap is
// the compiler/stack classification (see coverage.isHeapSite semantics);
// Reuse is nil when the site is not a reuse-transform candidate.
type SiteInput struct {
	Site lifetime.SiteReport
	// Plan comes from the graph that the report covers, and Rewrite from the
	// smaller one that rewrites are limited to. Rewrite is nil for a site in a
	// function that only the report covers. A site is eligible only if both
	// plans are.
	Plan    *reclaim.Plan
	Rewrite *reclaim.Plan
	Heap    bool
	Reuse   *reuse.Site
	// NoCost marks a site that is never allocated at run time (see
	// flow.AppendScratch), so no profile sample is joined to it.
	NoCost bool
	// ProfileLine is the line whose samples belong to the site, or 0 for the
	// line of its position (see flow.AllocSite).
	ProfileLine int
}

func (si SiteInput) eligible(assumptions bool) bool {
	return si.Plan != nil && si.Rewrite != nil && si.Plan.Eligible(assumptions) && si.Rewrite.Eligible(assumptions)
}

// Input controls Build.
type Input struct {
	Version     string
	Fingerprint string
	Build       load.BuildInfo
	Patterns    []string

	Sites      []SiteInput
	Implicit   []ImplicitInput
	DiffByFile map[string]string // source file path (as in Position) -> unified diff

	ProfilePath string
	RankBy      string // "", "bytes", "objects" (default: bytes with a profile, static without)
	Top         int    // 0 = all suggestions

	Resolver         *attribution.Resolver
	ResolverWarning  string // shown as a warning when set (resolver unavailable)
	AnalysedPackages map[string]bool
	SourceFiles      []string // analysed source files, for the stale-profile check
}

// Build reads the profile named by Input.ProfilePath (when set) and
// ranks the sites.
func Build(in Input) (*Report, error) {
	var prof *profile.Profile
	var profMod time.Time
	if in.ProfilePath != "" {
		f, err := os.Open(in.ProfilePath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		parsed, err := profile.Parse(f)
		if err != nil {
			return nil, fmt.Errorf("parse allocation profile: %w", err)
		}
		prof = parsed
		if st, err := os.Stat(in.ProfilePath); err == nil {
			profMod = st.ModTime()
		}
	}
	return build(in, prof, in.ProfilePath, profMod)
}

// BuildProfile ranks sites against an already-parsed profile (tests).
// The profile is treated as supplied; staleness is not checked because
// an in-memory profile has no file time.
func BuildProfile(prof *profile.Profile, in Input) (*Report, error) {
	return build(in, prof, in.ProfilePath, time.Time{})
}

func build(in Input, prof *profile.Profile, profileName string, profMod time.Time) (*Report, error) {
	rankBy := in.RankBy
	switch rankBy {
	case "":
		if prof != nil {
			rankBy = "bytes"
		} else {
			rankBy = "static"
		}
	case "bytes", "objects":
		if prof == nil {
			return nil, fmt.Errorf("-rank=%s requires -profile (no observed cost without one; omit -rank for the static report)", rankBy)
		}
	case "static":
	default:
		return nil, fmt.Errorf("unknown -rank=%q (want bytes, objects or static)", rankBy)
	}
	if in.Top < 0 {
		return nil, fmt.Errorf("-top must be >= 0, got %d", in.Top)
	}

	rep := &Report{
		Tool: "alloy", Command: "suggest", SchemaVersion: SchemaVersion,
		Version: in.Version, Fingerprint: in.Fingerprint, Build: in.Build,
		Patterns: in.Patterns, RankBy: rankBy,
		ProfileConfidence: ConfidenceNotSupplied,
		Notes:             []string{ProfileNote, MeasuredSavingsNote},
	}
	if in.ResolverWarning != "" {
		rep.Warnings = append(rep.Warnings, Warning{Code: WarnResolverUnavailable, Detail: in.ResolverWarning})
	}

	// Index heap sites by the coverage join key (function|basename|line).
	type heapSite struct {
		in   SiteInput
		sugg *Suggestion
	}
	var heaps []*heapSite
	index := map[string][]int{}
	for _, si := range in.Sites {
		rep.Totals.StaticSites++
		if !si.Heap {
			rep.Totals.StackSites++
			continue
		}
		rep.Totals.HeapSites++
		idx := len(heaps)
		heaps = append(heaps, &heapSite{in: si})
		if si.NoCost {
			continue
		}
		// Index under the SSA name and the profile's "main" name.
		for _, name := range []string{si.Site.Function, profileNameOf(si.Site.Function)} {
			if key, ok := siteKey(name, si.Site.Position, si.ProfileLine); ok {
				if lst := index[key]; len(lst) == 0 || lst[len(lst)-1] != idx {
					index[key] = append(index[key], idx)
				}
			}
		}
	}
	// Implicit operations follow the heap sites in the index, so a line
	// holding both is ambiguous. One the compiler keeps off the heap
	// cannot have allocated and is left out.
	var implicit []*ImplicitSuggestion
	for _, im := range in.Implicit {
		if im.Escape == "stack" {
			continue
		}
		rep.Totals.ImplicitSites++
		n := len(heaps) + len(implicit)
		implicit = append(implicit, &ImplicitSuggestion{SiteID: im.ID, Class: im.Class, Function: im.Function, Position: im.Position, Escape: im.Escape})
		names := []string{im.Function}
		if im.Main {
			names = append(names, profileNameOf(im.Function))
		}
		for _, name := range names {
			if key, ok := siteKey(name, im.Position, 0); ok {
				if lst := index[key]; len(lst) == 0 || lst[len(lst)-1] != n {
					index[key] = append(index[key], n)
				}
			}
		}
	}
	for _, h := range heaps {
		h.sugg = suggestionFor(h.in, in.DiffByFile)
		if prof == nil {
			h.sugg.Attribution = AttrStatic
		} else {
			h.sugg.Attribution = AttrNone
		}
	}

	if prof != nil {
		meta, objIdx, bytesIdx, err := profileMeta(prof, profileName)
		if err != nil {
			return nil, err
		}
		rep.Profile = meta
		rep.ProfileConfidence = ConfidenceUnverifiable
		rep.addProfileWarnings(in, prof, profMod)
		if w := attribution.SamplingWarning(prof); w != "" {
			rep.addWarning(WarnSampledProfile, w)
		}

		unmatchedGroups := map[string]*UnmatchedGroup{}
		var groupOrder []string
		ambiguousWarned, inlinedWarned := false, false
		for _, s := range prof.Sample {
			if objIdx >= len(s.Value) || bytesIdx >= len(s.Value) {
				continue
			}
			objects, byt := s.Value[objIdx], s.Value[bytesIdx]
			rep.Totals.Profile.add(objects, byt)
			fr, ok := leafFrame(s)
			var matches []int
			if ok {
				matches = index[keyOf(fr.function, path.Base(fr.file), fr.line)]
			}
			switch {
			case !ok || len(matches) == 0:
				rep.Totals.Unmatched.add(objects, byt)
				g := unmatchedGroup(in, fr, ok)
				key := g.Location
				existing, seen := unmatchedGroups[key]
				if !seen {
					unmatchedGroups[key] = &g
					groupOrder = append(groupOrder, key)
					existing = &g
				}
				existing.Cost.add(objects, byt)
				if fr.inlined {
					existing.Inlined = true
				}
			case len(matches) == 1 && matches[0] >= len(heaps):
				implicit[matches[0]-len(heaps)].Cost.add(objects, byt)
				rep.Totals.Implicit.add(objects, byt)
				inlinedWarned = inlinedWarned || fr.inlined
			case len(matches) == 1:
				sg := heaps[matches[0]].sugg
				sg.Cost.add(objects, byt)
				sg.Attribution = AttrExact
				rep.Totals.Attributed.add(objects, byt)
				if fr.inlined {
					sg.Inlined = true
					sg.InlinedBytes += byt
					sg.InlineCallers = mergeSorted(sg.InlineCallers, fr.inlinedInto)
					inlinedWarned = true
				}
				switch sg.Eligibility {
				case Eligible:
					rep.Totals.Eligible.add(objects, byt)
				case EligibleConditional:
					rep.Totals.EligibleCond.add(objects, byt)
				}
			default:
				rep.Totals.Ambiguous.add(objects, byt)
				for _, m := range matches {
					if m < len(heaps) && heaps[m].sugg.Attribution == AttrNone {
						heaps[m].sugg.Attribution = AttrAmbiguous
					}
				}
				ambiguousWarned = true
			}
		}
		if rep.Totals.Ambiguous.Bytes > 0 || rep.Totals.Ambiguous.Objects > 0 {
			rep.Warnings = append(rep.Warnings, Warning{Code: WarnAmbiguousSites, Detail: "some profile samples match several heap sites at one function/file/line; their cost is counted as ambiguous in totals and attributed to no site"})
			_ = ambiguousWarned
		}
		if inlinedWarned {
			rep.Warnings = append(rep.Warnings, Warning{Code: WarnInlinedFrames, Detail: "some samples carry inlined frames; the allocating frame is used and the inline chain is reported per suggestion"})
		}
		if len(unmatchedGroups) > 0 {
			rep.Warnings = append(rep.Warnings, Warning{Code: WarnUnmatchedPresent, Detail: "some profile cost matched no analysed heap site; it is kept visible in totals and the unmatched groups, not dropped"})
		}
		if rep.Totals.Profile.Bytes == 0 && rep.Totals.Profile.Objects == 0 {
			rep.addWarning(WarnEmptyProfile, "profile contains no allocation samples or zero totals; ranking carries no observed cost")
			rep.ProfileConfidence = ConfidenceLow
		}
		// Deterministic unmatched order: cost desc, then location.
		keys := append([]string{}, groupOrder...)
		sort.Slice(keys, func(i, j int) bool {
			a, b := unmatchedGroups[keys[i]], unmatchedGroups[keys[j]]
			if a.Cost.Bytes != b.Cost.Bytes {
				return a.Cost.Bytes > b.Cost.Bytes
			}
			if a.Cost.Objects != b.Cost.Objects {
				return a.Cost.Objects > b.Cost.Objects
			}
			return a.Location < b.Location
		})
		for _, k := range keys {
			rep.Unmatched = append(rep.Unmatched, *unmatchedGroups[k])
		}
		total := rep.Totals.Profile.Bytes
		for _, im := range implicit {
			if im.Cost == (Cost{}) {
				continue
			}
			if total > 0 {
				im.Share = float64(im.Cost.Bytes) / float64(total)
			}
			rep.Implicit = append(rep.Implicit, *im)
		}
		sort.Slice(rep.Implicit, func(i, j int) bool {
			a, b := rep.Implicit[i], rep.Implicit[j]
			if rankBy == "objects" && a.Cost.Objects != b.Cost.Objects {
				return a.Cost.Objects > b.Cost.Objects
			}
			if a.Cost.Bytes != b.Cost.Bytes {
				return a.Cost.Bytes > b.Cost.Bytes
			}
			return a.SiteID < b.SiteID
		})
		if in.Top > 0 && len(rep.Implicit) > in.Top {
			rep.Implicit = rep.Implicit[:in.Top]
		}
		for _, h := range heaps {
			if total > 0 {
				h.sugg.Share = float64(h.sugg.Cost.Bytes) / float64(total)
			}
		}
	}

	// Ranking never touches eligibility: it orders the same suggestions.
	suggs := make([]Suggestion, 0, len(heaps))
	for _, h := range heaps {
		suggs = append(suggs, *h.sugg)
	}
	sortSuggestions(suggs, rankBy)
	for i := range suggs {
		suggs[i].Rank = i + 1
	}
	if in.Top > 0 && len(suggs) > in.Top {
		rep.Totals.Omitted = len(suggs) - in.Top
		suggs = suggs[:in.Top]
	}
	rep.Suggestions = suggs
	if rep.Suggestions == nil {
		rep.Suggestions = []Suggestion{}
	}
	sortWarnings(rep.Warnings)
	return rep, nil
}

func (r *Report) addWarning(code, detail string) {
	for _, w := range r.Warnings {
		if w.Code == code {
			return
		}
	}
	r.Warnings = append(r.Warnings, Warning{Code: code, Detail: detail})
}

func sortWarnings(ws []Warning) {
	sort.SliceStable(ws, func(i, j int) bool { return ws[i].Code < ws[j].Code })
}

// addProfileWarnings records stale/mismatched/unverifiable provenance.
// Provenance is verified only against a mapping binary still on disk
// whose Go version matches the analysed build; anything else is
// unverifiable, never silently trusted.
func (r *Report) addProfileWarnings(in Input, prof *profile.Profile, profMod time.Time) {
	// Stale: an analysed source file changed after the profile was taken.
	if !profMod.IsZero() {
		for _, src := range in.SourceFiles {
			if st, err := os.Stat(src); err == nil && st.ModTime().After(profMod) {
				r.addWarning(WarnStaleProfile, fmt.Sprintf("analysed source %s changed after the profile was written (%s); the profile may describe an older build and its attribution is not trusted", src, profMod.Format(time.RFC3339)))
				r.ProfileConfidence = ConfidenceLow
				break
			}
		}
	}
	if len(prof.Mapping) == 0 || prof.Mapping[0] == nil || prof.Mapping[0].File == "" {
		r.addWarning(WarnProvenanceUnverifiable, "profile carries no mapping filename/build ID; build provenance cannot be verified against the analysed program")
		return
	}
	m := prof.Mapping[0]
	bi, err := buildinfo.ReadFile(m.File)
	if err != nil {
		r.addWarning(WarnProvenanceUnverifiable, fmt.Sprintf("profile mapping binary %s is unavailable or unreadable (%v); build provenance cannot be verified -- keep the profiled binary and re-run", m.File, err))
		return
	}
	if in.Build.GoVersion != "" && bi.GoVersion != "" && bi.GoVersion != in.Build.GoVersion {
		r.addWarning(WarnBuildMismatch, fmt.Sprintf("profile was built with %s but the analysed program uses %s; do not trust its attribution to these sites", bi.GoVersion, in.Build.GoVersion))
		r.ProfileConfidence = ConfidenceLow
		return
	}
	if r.ProfileConfidence != ConfidenceLow {
		r.ProfileConfidence = ConfidenceVerified
	}
}

// Explain selects one suggestion from a built report by exact site ID or
// exact position. Ambiguous selectors (several sites at one position)
// fail closed and name the candidates.
func Explain(rep *Report, selector string) (*ExplainReport, error) {
	if rep == nil {
		return nil, fmt.Errorf("explain: no report")
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil, fmt.Errorf("explain requires a site selector: pass -site=<exact site ID or position> (run `alloy suggest` to list IDs)")
	}
	// Selectors may be module-relative, as published in JSON, or absolute.
	relative := publish.Relative(selector, rep.ModuleRoot)
	var found []Suggestion
	for _, s := range rep.Suggestions {
		if publish.Relative(s.SiteID, rep.ModuleRoot) == relative || publish.Relative(s.Position, rep.ModuleRoot) == relative {
			found = append(found, s)
		}
	}
	// A column-less "file:line" selector matches every site on that
	// line, also one that a profile shows there: exactly one is an exact explanation, several are ambiguous
	// (fail closed, naming the exact IDs to retry with).
	if len(found) == 0 {
		if want, ok := allocid.ParsePositionString(relative); ok && want.Column == 0 {
			for _, s := range rep.Suggestions {
				pos, pok := allocid.ParsePositionString(publish.Relative(s.Position, rep.ModuleRoot))
				if pok && pos.File == want.File && (pos.Line == want.Line || s.ProfileLine == want.Line) {
					found = append(found, s)
				}
			}
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("explain: no suggestion matches site %q (run `alloy suggest` to list exact site IDs)", selector)
	case 1:
		out := &ExplainReport{
			Tool: "alloy", Command: "explain", SchemaVersion: SchemaVersion,
			Version: rep.Version, Fingerprint: rep.Fingerprint, Build: rep.Build,
			Profile: rep.Profile, ProfileConfidence: rep.ProfileConfidence,
			Warnings: rep.Warnings, Suggestion: found[0],
			Diff:  found[0].Preview.Diff,
			Notes: rep.Notes,
		}
		return out, nil
	default:
		ids := make([]string, 0, len(found))
		for _, s := range found {
			ids = append(ids, s.SiteID)
		}
		return nil, fmt.Errorf("explain: ambiguous site %q matches %d sites (%s); pass an exact site ID", selector, len(found), strings.Join(ids, ", "))
	}
}

func sortSuggestions(suggs []Suggestion, rankBy string) {
	prio := func(s Suggestion) int {
		switch s.Eligibility {
		case Eligible:
			return 0
		case EligibleConditional:
			return 1
		case Declined:
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(suggs, func(i, j int) bool {
		a, b := suggs[i], suggs[j]
		switch rankBy {
		case "bytes":
			if a.Cost.Bytes != b.Cost.Bytes {
				return a.Cost.Bytes > b.Cost.Bytes
			}
			if a.Cost.Objects != b.Cost.Objects {
				return a.Cost.Objects > b.Cost.Objects
			}
		case "objects":
			if a.Cost.Objects != b.Cost.Objects {
				return a.Cost.Objects > b.Cost.Objects
			}
			if a.Cost.Bytes != b.Cost.Bytes {
				return a.Cost.Bytes > b.Cost.Bytes
			}
		default: // static
			if prio(a) != prio(b) {
				return prio(a) < prio(b)
			}
		}
		if a.Position != b.Position {
			return a.Position < b.Position
		}
		return a.SiteID < b.SiteID
	})
}

func suggestionFor(si SiteInput, diffByFile map[string]string) *Suggestion {
	s := &Suggestion{
		SiteID: si.Site.ID, Position: si.Site.Position, ProfileLine: si.ProfileLine, Function: si.Site.Function,
		Object: si.Site.Object, Kind: si.Site.Kind,
		AnalyserDecision: si.Site.Decision, Strategy: si.Site.Strategy,
		RetentionRoot: si.Site.RetentionRoot,
	}
	if len(si.Site.Path) > 0 {
		s.RetentionPath = append([]string{}, si.Site.Path...)
	} else if si.Site.EscapePath != "" {
		s.RetentionPath = []string{si.Site.EscapePath}
	}
	// Category mirrors coverage categories where cheap to derive.
	switch si.Site.Decision {
	case lifetime.DecisionCandidate:
		if len(si.Site.PendingChecks) == 0 {
			s.Category = "checked"
		} else {
			s.Category = "candidate"
		}
	case lifetime.DecisionRegionCandidate:
		s.Category = "region_candidate"
	case lifetime.DecisionIterationCandidate:
		s.Category = "iteration_candidate"
	default:
		s.Category = "unknown"
	}

	// Obligations: plan obligations first, then analyser pending checks.
	seenObl := map[string]bool{}
	addObl := func(code, status, detail string) {
		if code == "" || seenObl[code] {
			return
		}
		seenObl[code] = true
		s.Obligations = append(s.Obligations, Obligation{Code: code, Status: status, Detail: detail})
	}
	if si.Plan != nil {
		for _, o := range si.Plan.Obligations {
			addObl(o.Code, o.Status, o.Detail)
		}
		for _, d := range si.Plan.Declines {
			line := d.Category + "/" + d.Code
			if d.Detail != "" {
				line += ": " + d.Detail
			}
			s.Declines = append(s.Declines, line)
		}
		for _, a := range si.Plan.Aliases {
			line := a.Kind + " " + a.Value
			if a.Position != "" {
				line += " @" + a.Position
			}
			s.Aliases = append(s.Aliases, line)
		}
		for _, a := range si.Plan.Assumptions {
			s.Assumptions = append(s.Assumptions, AssumptionOut{Code: a.Code, Detail: a.Detail, Source: "reclamation plan"})
		}
	}
	if si.Site.Iteration != nil && si.Plan == nil {
		for _, o := range si.Site.Iteration.Obligations {
			addObl(o.Code, o.Status, o.Detail)
		}
		for _, a := range si.Site.Iteration.Aliases {
			line := a.Kind + " " + a.Value
			if a.Position != "" {
				line += " @" + a.Position
			}
			s.Aliases = append(s.Aliases, line)
		}
		for _, a := range si.Site.Iteration.Assumptions {
			s.Assumptions = append(s.Assumptions, AssumptionOut{Code: a.Code, Detail: a.Detail, Source: "iteration analysis"})
		}
	}
	for _, p := range si.Site.PendingChecks {
		addObl(p, "pending", "")
	}
	if len(si.Site.ConditionalOn) > 0 {
		for _, c := range si.Site.ConditionalOn {
			s.Assumptions = append(s.Assumptions, AssumptionOut{Code: c, Source: "lifetime analyser contract"})
		}
	}
	seenDecl := map[string]bool{}
	for _, r := range si.Site.Reasons {
		line := r.Code
		if r.Detail != "" {
			line += ": " + r.Detail
		}
		if r.Position != "" {
			line += " @" + r.Position
		}
		if !seenDecl[line] {
			seenDecl[line] = true
			s.Declines = append(s.Declines, line)
		}
	}

	// Eligibility and preview, from the static analyses only. A profile
	// weight never appears in this block.
	file := fileOf(si.Site.Position)
	switch {
	case si.Reuse != nil && si.Reuse.Transformed && si.Reuse.Assumption == "":
		s.Eligibility = Eligible
		s.EligibilityReason = "plan-engine reuse transform proposes this site (see preview)"
		s.Preview = Preview{Applies: true, File: file, Diff: diffByFile[file]}
		s.Category = "transformed"
	case si.Reuse != nil && si.Reuse.Transformed:
		s.Eligibility = EligibleConditional
		s.Conditional = true
		s.EligibilityReason = "plan-engine reuse transform proposes this site only under trusted assumption " + si.Reuse.Assumption
		s.Assumptions = append(s.Assumptions, AssumptionOut{Code: si.Reuse.Assumption, Source: "reuse transform"})
		s.Preview = Preview{Applies: true, File: file, Diff: diffByFile[file]}
		s.Category = "transformed"
	case si.eligible(false):
		s.Eligibility = Eligible
		s.EligibilityReason = "reclamation plan is transformation-eligible without assumptions"
		if si.Reuse != nil {
			s.Preview = Preview{Applies: false, Reason: si.Reuse.Reason, File: file}
		}
	case si.eligible(true):
		s.Eligibility = EligibleConditional
		s.Conditional = true
		s.EligibilityReason = "transformation-eligible only under the plan's listed assumptions"
	default:
		s.Eligibility = Declined
		switch {
		case si.Reuse != nil && si.Reuse.Reason != "":
			s.EligibilityReason = si.Reuse.Reason
			s.Preview = Preview{Applies: false, Reason: si.Reuse.Reason, File: file}
		case len(s.Declines) > 0:
			s.EligibilityReason = s.Declines[0]
		case si.Rewrite == nil && si.Plan != nil && si.Plan.Eligible(true):
			s.EligibilityReason = "no static call in the analysed packages reaches this function, and rewrites are limited to functions that one does"
		default:
			s.EligibilityReason = "no transformation proposed by the plan engine"
		}
	}
	if si.Reuse != nil && si.Reuse.Assumption != "" && s.Eligibility == EligibleConditional {
		// Already recorded above; keep a single entry per code.
	}
	// Deduplicate assumptions by code+source stability.
	seenAsm := map[string]bool{}
	var dedup []AssumptionOut
	for _, a := range s.Assumptions {
		k := a.Code + "|" + a.Source
		if !seenAsm[k] {
			seenAsm[k] = true
			dedup = append(dedup, a)
		}
	}
	s.Assumptions = dedup
	return s
}

// --- profile handling -------------------------------------------------------

func profileMeta(prof *profile.Profile, name string) (*ProfileMeta, int, int, error) {
	objIdx, bytesIdx := -1, -1
	meta := &ProfileMeta{Path: name, Samples: len(prof.Sample), DefaultSampleType: prof.DefaultSampleType}
	for i, st := range prof.SampleType {
		if st == nil {
			continue
		}
		meta.SampleTypes = append(meta.SampleTypes, SampleType{Type: st.Type, Unit: st.Unit})
		switch st.Type {
		case "alloc_objects":
			objIdx = i
		case "alloc_space":
			bytesIdx = i
		}
	}
	if objIdx < 0 || bytesIdx < 0 {
		return nil, -1, -1, fmt.Errorf("allocation profile needs alloc_objects and alloc_space sample types (got %v)", meta.SampleTypes)
	}
	if prof.PeriodType != nil {
		meta.PeriodType = prof.PeriodType.Type
		meta.PeriodUnit = prof.PeriodType.Unit
	}
	meta.Period = prof.Period
	meta.Mappings = len(prof.Mapping)
	for _, m := range prof.Mapping {
		if m == nil {
			continue
		}
		if meta.MappingFilename == "" {
			meta.MappingFilename = m.File
			meta.BuildID = m.BuildID
		}
	}
	return meta, objIdx, bytesIdx, nil
}

type leafInfo struct {
	function    string
	file        string
	line        int64
	inlined     bool
	inlinedInto []string
	valid       bool
}

// leafFrame returns the allocating frame: the innermost frame of the
// first non-runtime location. Runtime-only samples keep their runtime
// leaf so they group as runtime cost instead of being attributed.
func leafFrame(s *profile.Sample) (leafInfo, bool) {
	var runtimeLeaf leafInfo
	haveRuntime := false
	for _, loc := range s.Location {
		if loc == nil || len(loc.Line) == 0 {
			continue
		}
		fn := loc.Line[0].Function
		if fn == nil {
			continue
		}
		fr := leafInfo{function: fn.Name, file: fn.Filename, line: loc.Line[0].Line, valid: true}
		for _, l := range loc.Line[1:] {
			if l.Function != nil {
				fr.inlinedInto = append(fr.inlinedInto, l.Function.Name)
				fr.inlined = true
			}
		}
		if isRuntimeFunc(fn.Name) {
			if !haveRuntime {
				runtimeLeaf, haveRuntime = fr, true
			}
			continue
		}
		return fr, true
	}
	if haveRuntime {
		return runtimeLeaf, true
	}
	return leafInfo{}, false
}

func isRuntimeFunc(name string) bool {
	pkg := attribution.PackageOf(name)
	return pkg == "runtime" || strings.HasPrefix(pkg, "runtime/") || strings.HasPrefix(pkg, "internal/runtime")
}

func unmatchedGroup(in Input, fr leafInfo, ok bool) UnmatchedGroup {
	g := UnmatchedGroup{Kind: "unresolved"}
	if !ok || !fr.valid {
		g.Function = "(unknown)"
		g.Location = "(no location)"
		return g
	}
	g.Function = fr.function
	g.File = fr.file
	g.Line = fr.line
	g.Package = attribution.PackageOf(fr.function)
	g.Location = fmt.Sprintf("%s:%d", fr.file, fr.line)
	g.Inlined = fr.inlined
	g.Kind = classifyUnmatched(in, fr)
	return g
}

func classifyUnmatched(in Input, fr leafInfo) string {
	name := fr.function
	switch {
	case fr.file == "<autogenerated>", strings.HasSuffix(name, "-fm"),
		strings.Contains(name, ".gowrap"), strings.Contains(name, ".deferwrap"):
		return "compiler_generated"
	case isRuntimeFunc(name):
		return "runtime"
	}
	pkg := gPackage(name)
	if in.Resolver != nil {
		if in.Resolver.Std[pkg] {
			return "stdlib"
		}
		if m, known := in.Resolver.Packages[pkg]; known {
			if in.Resolver.MainModules[m.Path] {
				return "application_unmatched"
			}
			return "dependency"
		}
	}
	switch {
	case in.AnalysedPackages != nil && in.AnalysedPackages[pkg]:
		return "application_unmatched"
	case pkg == "main" && in.AnalysedPackages != nil && in.AnalysedPackages["main"]:
		return "application_unmatched"
	case pkg != "" && strings.Contains(strings.SplitN(pkg, "/", 2)[0], "."):
		return "dependency"
	case pkg != "":
		// No-dot package outside the analysed set: stdlib-shaped
		// (or a main package we cannot place). Never guess a module.
		if in.Resolver != nil {
			return "unresolved"
		}
		return "stdlib"
	default:
		return "unresolved"
	}
}

func gPackage(fn string) string { return attribution.PackageOf(fn) }

// --- join keys (mirrors internal/coverage attribution semantics) ----------

var positionRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)

// fileOf extracts the file part of an "file:line:col" position (empty
// when the position has no file). Legacy plan IDs are not positions.
func fileOf(position string) string {
	m := positionRe.FindStringSubmatch(position)
	if m == nil {
		return ""
	}
	return m[1]
}

// siteKey is the join key of a site at position whose samples are charged to
// profileLine, or to the line of position if that is 0.
func siteKey(function, position string, profileLine int) (string, bool) {
	m := positionRe.FindStringSubmatch(position)
	if m == nil || m[1] == "" || function == "" {
		return "", false
	}
	line, err := strconv.Atoi(m[2])
	if err != nil {
		return "", false
	}
	if profileLine != 0 {
		line = profileLine
	}
	return keyOf(function, filepath.Base(m[1]), int64(line)), true
}

func keyOf(function, file string, line int64) string {
	return normalizeFunction(function) + "|" + file + "|" + strconv.FormatInt(line, 10)
}

// profileNameOf rewrites a package-path function name to the "main."
// form a runtime profile uses for a main package.
func profileNameOf(function string) string {
	pkg := attribution.PackageOf(function)
	if pkg == "" || pkg == "main" {
		return function
	}
	return "main" + strings.TrimPrefix(function, pkg)
}

var closureSuffix = regexp.MustCompile(`(\$[0-9]+)+`)

func closureName(suffix string) string {
	parts := strings.Split(strings.TrimPrefix(suffix, "$"), "$")
	var sb strings.Builder
	for i, p := range parts {
		if i == 0 {
			sb.WriteString(".func" + p)
		} else {
			sb.WriteString("." + p)
		}
	}
	return sb.String()
}

// normalizeFunction mirrors coverage.normalizeFunction so suggest and
// coverage join samples identically.
func normalizeFunction(name string) string {
	name = attribution.StripTypeArgs(strings.TrimSpace(name))
	name = closureSuffix.ReplaceAllStringFunc(name, closureName)
	// The pointer marker goes first: SSA writes "(*pkg.T).M" and pprof
	// "pkg.(*T).M".
	name = strings.ReplaceAll(name, "(*", "(")
	name = strings.ReplaceAll(name, ").", ".")
	name = strings.TrimPrefix(name, "(")
	name = strings.ReplaceAll(name, "(", "")
	name = strings.ReplaceAll(name, ")", "")
	return name
}

func mergeSorted(a, b []string) []string {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if !seen[x] {
			seen[x] = true
			a = append(a, x)
		}
	}
	sort.Strings(a)
	return a
}

// LocationOf renders an unmatched location's file base for display.
func LocationOf(file string, line int64) string {
	if file == "" {
		return fmt.Sprintf("%d", line)
	}
	return fmt.Sprintf("%s:%d", path.Base(file), line)
}
