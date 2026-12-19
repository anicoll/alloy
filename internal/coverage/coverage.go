// Package coverage reports allocation-weighted ownership coverage by
// combining the analyser's static, site-level decisions with a Go
// allocation (pprof) profile. Static site coverage, dynamic object
// coverage, allocated-byte coverage and checked-byte coverage are kept
// separate. Profile samples that match zero or multiple heap sites are
// preserved as unmatched or ambiguous rather than dropped.
package coverage

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/google/pprof/profile"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

// Classification categories. checked is deliberately separate from
// candidate: v1 candidates carry pending checks, so checked counts are
// normally zero until a candidate has been fully discharged.
const (
	CategoryCandidate = "candidate"
	CategoryChecked   = "checked"
	CategoryRegion    = "region_candidate"
	CategoryUnknown   = "unknown"
)

var categories = []string{CategoryCandidate, CategoryChecked, CategoryRegion, CategoryUnknown}

// ProfileInfo describes the allocation profile used for dynamic and
// byte weighting. AllocObjects/AllocBytes are the profile totals
// across all samples, including ambiguous and unmatched samples.
type ProfileInfo struct {
	Path         string `json:"path"`
	Samples      int    `json:"samples"`
	AllocObjects int64  `json:"alloc_objects"`
	AllocBytes   int64  `json:"alloc_bytes"`
}

// PatternRank ranks one unsupported reason by attributed allocation
// cost (bytes first when a profile is supplied, then sites).
type PatternRank struct {
	Reason    string   `json:"reason"`
	Sites     int      `json:"sites"`
	Objects   int64    `json:"objects"`
	Bytes     int64    `json:"bytes"`
	ByteShare *float64 `json:"byte_share,omitempty"`
}

// SiteAttribution records the profile attribution for one static site.
type SiteAttribution struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Position string `json:"position,omitempty"`
	Decision string `json:"decision"`
	Category string `json:"category"`
	Heap     bool   `json:"heap"`
	Objects  int64  `json:"objects"`
	Bytes    int64  `json:"bytes"`
	// EscapeDiagnostics are compiler `-gcflags=-m` messages matched
	// to this site by exact file:line:col (empty without -escape).
	EscapeDiagnostics []string `json:"escape_diagnostics,omitempty"`
}

// Report is the machine-readable coverage report (schema v1).
type Report struct {
	Tool          string         `json:"tool"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"fingerprint"`
	Build         load.BuildInfo `json:"build"`
	Profile       *ProfileInfo   `json:"profile,omitempty"`
	EscapeInfo    *EscapeInfo    `json:"escape_info,omitempty"`

	StaticSites          int `json:"static_sites"`
	HeapSites            int `json:"heap_sites"`
	ExcludedNonHeapSites int `json:"excluded_non_heap_sites"`

	SitesByCategory   map[string]int   `json:"sites_by_category"`
	ObjectsByCategory map[string]int64 `json:"objects_by_category"`
	BytesByCategory   map[string]int64 `json:"bytes_by_category"`

	AmbiguousObjects int64 `json:"ambiguous_objects"`
	AmbiguousBytes   int64 `json:"ambiguous_bytes"`
	UnmatchedObjects int64 `json:"unmatched_objects"`
	UnmatchedBytes   int64 `json:"unmatched_bytes"`

	CandidateSiteCoverage *float64 `json:"candidate_site_coverage,omitempty"`
	DynamicObjectCoverage *float64 `json:"dynamic_object_coverage,omitempty"`
	AllocatedByteCoverage *float64 `json:"allocated_byte_coverage,omitempty"`
	CheckedByteCoverage   *float64 `json:"checked_byte_coverage,omitempty"`

	UnsupportedPatterns []PatternRank     `json:"unsupported_patterns,omitempty"`
	SiteAttributions    []SiteAttribution `json:"site_attributions,omitempty"`
}

// Options selects the optional dynamic evidence fused into a
// coverage report: an allocation profile and/or compiler escape
// diagnostics (a captured -gcflags=-m file, or "auto" to run the
// compiler).
type Options struct {
	ProfilePath string
	EscapePath  string
}

// Build runs the lifetime analyser over prog and, when profilePath is
// non-empty, attributes that allocation profile to its heap sites.
func Build(prog *load.Program, version, profilePath string) (*Report, error) {
	return BuildWithOptions(prog, version, Options{ProfilePath: profilePath})
}

// BuildWithOptions is Build with optional escape-diagnostic fusion.
func BuildWithOptions(prog *load.Program, version string, opts Options) (*Report, error) {
	profilePath := opts.ProfilePath
	analysis := lifetime.Analyse(prog, version)
	graph := flow.Build(prog)
	allocByID := map[string]*flow.AllocSite{}
	for _, site := range graph.AllocSites() {
		allocByID[site.ID] = site
	}

	rep := &Report{
		Tool:              "golife",
		SchemaVersion:     1,
		Version:           version,
		Fingerprint:       prog.Fingerprint,
		Build:             prog.Build,
		SitesByCategory:   map[string]int{},
		ObjectsByCategory: map[string]int64{},
		BytesByCategory:   map[string]int64{},
	}
	for _, c := range categories {
		rep.SitesByCategory[c] = 0
		rep.ObjectsByCategory[c] = 0
		rep.BytesByCategory[c] = 0
	}

	attributions := make([]SiteAttribution, 0, len(analysis.Sites))
	patterns := map[string]*PatternRank{}
	for _, site := range analysis.Sites {
		rep.StaticSites++
		heap := isHeapSite(allocByID[site.ID])
		category := categoryOf(site)
		attr := SiteAttribution{
			ID: site.ID, Function: site.Function, Position: site.Position,
			Decision: site.Decision, Category: category, Heap: heap,
		}
		attributions = append(attributions, attr)
		if !heap {
			rep.ExcludedNonHeapSites++
			continue
		}
		rep.HeapSites++
		rep.SitesByCategory[category]++
		if category == CategoryUnknown {
			reason := dominantReason(site)
			pr := patterns[reason]
			if pr == nil {
				pr = &PatternRank{Reason: reason}
				patterns[reason] = pr
			}
			pr.Sites++
		}
	}

	if profilePath != "" {
		if err := rep.attributeProfile(profilePath, analysis.Sites, attributions, patterns); err != nil {
			return nil, err
		}
	}

	if opts.EscapePath != "" {
		diags, source, err := loadEscapeDiagnostics(prog, opts.EscapePath)
		if err != nil {
			return nil, err
		}
		rep.attributeEscapeDiagnostics(source, diags, analysis.Sites, attributions)
	}

	// Copy profile object/byte totals from attributions into categories.
	for i := range attributions {
		attr := &attributions[i]
		if !attr.Heap {
			continue
		}
		rep.ObjectsByCategory[attr.Category] += attr.Objects
		rep.BytesByCategory[attr.Category] += attr.Bytes
	}
	rep.SiteAttributions = attributions

	if rep.HeapSites > 0 {
		cand := float64(rep.SitesByCategory[CategoryCandidate]+rep.SitesByCategory[CategoryChecked]) / float64(rep.HeapSites)
		rep.CandidateSiteCoverage = &cand
	}
	if rep.Profile != nil {
		if rep.Profile.AllocObjects > 0 {
			v := float64(rep.ObjectsByCategory[CategoryCandidate]+rep.ObjectsByCategory[CategoryChecked]) / float64(rep.Profile.AllocObjects)
			rep.DynamicObjectCoverage = &v
		}
		if rep.Profile.AllocBytes > 0 {
			v := float64(rep.BytesByCategory[CategoryCandidate]+rep.BytesByCategory[CategoryChecked]) / float64(rep.Profile.AllocBytes)
			rep.AllocatedByteCoverage = &v
			cv := float64(rep.BytesByCategory[CategoryChecked]) / float64(rep.Profile.AllocBytes)
			rep.CheckedByteCoverage = &cv
		}
	}

	ranks := make([]PatternRank, 0, len(patterns))
	for _, pr := range patterns {
		if rep.Profile != nil && rep.Profile.AllocBytes > 0 {
			share := float64(pr.Bytes) / float64(rep.Profile.AllocBytes)
			pr.ByteShare = &share
		}
		ranks = append(ranks, *pr)
	}
	sort.Slice(ranks, func(i, j int) bool {
		if ranks[i].Bytes != ranks[j].Bytes {
			return ranks[i].Bytes > ranks[j].Bytes
		}
		if ranks[i].Sites != ranks[j].Sites {
			return ranks[i].Sites > ranks[j].Sites
		}
		return ranks[i].Reason < ranks[j].Reason
	})
	rep.UnsupportedPatterns = ranks
	return rep, nil
}

func categoryOf(site lifetime.SiteReport) string {
	switch site.Decision {
	case lifetime.DecisionCandidate:
		if len(site.PendingChecks) == 0 {
			return CategoryChecked
		}
		return CategoryCandidate
	case lifetime.DecisionRegionCandidate:
		return CategoryRegion
	default:
		return CategoryUnknown
	}
}

func isHeapSite(site *flow.AllocSite) bool {
	if site == nil || site.Value == nil {
		return false
	}
	switch v := site.Value.(type) {
	case *ssa.Alloc:
		return v.Heap
	case *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		return true
	default:
		return false
	}
}

// dominantReason picks the unsupported-pattern reason for a site.
// Concrete provenance blockers (escapes) take precedence over
// aggregate proof-condition failures that merely restate them.
func dominantReason(site lifetime.SiteReport) string {
	blockerCodes := map[string]bool{
		"analysis_limit_exceeded": true, "append_may_replace": true,
		"channel_reference_transfer": true, "closure_capture_escape": true,
		"deferred_use": true, "dynamic_call": true, "interface_box": true,
		"panic_escape": true, "prints_reference": true,
		"returned_to_unknown_caller": true, "select_participation": true,
		"store_escape": true, "store_to_map": true,
		"unmodelled_builtin": true, "unmodelled_callee": true,
		"unmodelled_use": true,
	}
	for _, r := range site.Reasons {
		if blockerCodes[r.Code] {
			return r.Code
		}
	}
	for _, r := range site.Reasons {
		switch r.Code {
		case "", "no_blockers", "not_in_loop", "supported_site_kind", "single_result_transfer":
			continue
		}
		return r.Code
	}
	return "unknown"
}

func (rep *Report) attributeProfile(profilePath string, sites []lifetime.SiteReport, attributions []SiteAttribution, patterns map[string]*PatternRank) error {
	f, err := os.Open(profilePath)
	if err != nil {
		return err
	}
	defer f.Close()
	prof, err := profile.Parse(f)
	if err != nil {
		return fmt.Errorf("parse allocation profile: %w", err)
	}
	objectsIdx, err := sampleIndex(prof, "alloc_objects")
	if err != nil {
		return err
	}
	bytesIdx, err := sampleIndex(prof, "alloc_space")
	if err != nil {
		return err
	}
	rep.Profile = &ProfileInfo{Path: profilePath, Samples: len(prof.Sample)}

	index := map[string][]int{}
	for i, site := range sites {
		if !attributions[i].Heap {
			continue
		}
		key, ok := siteKey(site.Function, site.Position)
		if !ok {
			continue
		}
		index[key] = append(index[key], i)
	}
	patternByReason := patterns

	for _, sample := range prof.Sample {
		if objectsIdx >= len(sample.Value) || bytesIdx >= len(sample.Value) {
			continue
		}
		objects := sample.Value[objectsIdx]
		bytes := sample.Value[bytesIdx]
		rep.Profile.AllocObjects += objects
		rep.Profile.AllocBytes += bytes

		key, ok := sampleKey(sample)
		matches := []int(nil)
		if ok {
			matches = index[key]
		}
		switch len(matches) {
		case 0:
			rep.UnmatchedObjects += objects
			rep.UnmatchedBytes += bytes
		case 1:
			attr := &attributions[matches[0]]
			attr.Objects += objects
			attr.Bytes += bytes
			if attr.Category == CategoryUnknown {
				if pr := patternByReason[dominantReason(sites[matches[0]])]; pr != nil {
					pr.Objects += objects
					pr.Bytes += bytes
				}
			}
		default:
			rep.AmbiguousObjects += objects
			rep.AmbiguousBytes += bytes
		}
	}
	return nil
}

func sampleIndex(prof *profile.Profile, typeName string) (int, error) {
	for i, st := range prof.SampleType {
		if st.Type == typeName {
			return i, nil
		}
	}
	return -1, fmt.Errorf("allocation profile has no %q sample type", typeName)
}

var positionRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)

func siteKey(function, position string) (string, bool) {
	m := positionRe.FindStringSubmatch(position)
	if m == nil || function == "" {
		return "", false
	}
	line, err := strconv.Atoi(m[2])
	if err != nil {
		return "", false
	}
	return keyOf(function, filepath.Base(m[1]), line), true
}

func sampleKey(sample *profile.Sample) (string, bool) {
	for _, loc := range sample.Location {
		for _, line := range loc.Line {
			if line.Function == nil {
				continue
			}
			return keyOf(line.Function.Name, path.Base(line.Function.Filename), int(line.Line)), true
		}
	}
	return "", false
}

func keyOf(function, file string, line int) string {
	return normalizeFunction(function) + "|" + file + "|" + strconv.Itoa(line)
}

// normalizeFunction reconciles SSA Function.String forms such as
// "pkg.T.Method" with pprof names such as "pkg.(*T).Method".
func normalizeFunction(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, ").", ".")
	name = strings.TrimPrefix(name, "(")
	name = strings.ReplaceAll(name, "(*", "(")
	name = strings.ReplaceAll(name, "(", "")
	name = strings.ReplaceAll(name, ")", "")
	return name
}
