package depclass

import (
	"fmt"
	"io"
	"sort"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/coverage"
)

// Cost is an object/byte pair. Objects and bytes are always reported
// separately and never converted into each other.
type Cost struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (c *Cost) add(o, b int64) { c.Objects += o; c.Bytes += b }

// Ladder rungs for allocations attributed to a static site. They partition
// the attributed allocation, highest rung first: an allocation is counted
// at the highest rung it reaches.
const (
	RungTransformed = "automatically_transformed"
	RungEligible    = "transformation_eligible"
	RungLifetime    = "lifetime_inferred"
	RungContract    = "explicit_contract_required"
	RungUnsupported = "unsupported"
)

// Rungs lists the rungs in report order.
var Rungs = []string{RungTransformed, RungEligible, RungLifetime, RungContract, RungUnsupported}

// Report is the practical-coverage evaluation of one workload (issue #45 §9).
type Report struct {
	Total Cost `json:"total"`
	// Origin splits every profiled allocation by who allocated it. Runtime
	// and Unresolved (compiler-generated or unplaceable) are never source
	// opportunities.
	Origin map[string]Cost `json:"by_origin"`
	// Attributed is the allocation matched to a static site inside the scope.
	Attributed Cost `json:"attributed"`
	// Unmatched is source-level allocation the scope could not match to a
	// site (outside the scope, ambiguous, or no site).
	Unmatched Cost `json:"unmatched"`
	// Ladder partitions Attributed.
	Ladder map[string]Cost `json:"ladder"`
	// ByClass splits Attributed by where a transformation would live.
	ByClass map[string]Cost `json:"by_class"`
	// ByClassSites counts static sites per class (not weighted).
	ByClassSites map[string]int `json:"by_class_sites"`
	Sites        []SiteWeight   `json:"sites,omitempty"`
}

// SiteWeight is one attributed site with its class, rung and cost.
type SiteWeight struct {
	SiteClass
	Category string `json:"category"`
	Rung     string `json:"rung"`
	Objects  int64  `json:"objects"`
	Bytes    int64  `json:"bytes"`
}

// BuildReport joins an attribution report (who allocated), a coverage
// report (which sites matched, and their analyser category) and the site
// classes (where a transformation would live).
func BuildReport(attr *attribution.Report, cov *coverage.Report, classes []SiteClass, top int) *Report {
	r := &Report{
		Total:        Cost{attr.Total.Objects, attr.Total.Bytes},
		Origin:       map[string]Cost{},
		Ladder:       map[string]Cost{},
		ByClass:      map[string]Cost{},
		ByClassSites: map[string]int{},
	}
	for _, g := range attr.ByClass {
		r.Origin[g.Key] = Cost{g.Objects, g.Bytes}
	}
	for _, rung := range Rungs {
		r.Ladder[rung] = Cost{}
	}
	for _, c := range Classes {
		r.ByClass[c] = Cost{}
	}
	byID := map[string]SiteClass{}
	for _, c := range classes {
		byID[c.ID] = c
		r.ByClassSites[c.Class]++
	}
	for _, a := range cov.SiteAttributions {
		if a.Objects == 0 && a.Bytes == 0 {
			continue
		}
		sc, ok := byID[a.ID]
		if !ok {
			continue
		}
		rung := rungOf(a.Category, sc)
		w := SiteWeight{SiteClass: sc, Category: a.Category, Rung: rung, Objects: a.Objects, Bytes: a.Bytes}
		r.Sites = append(r.Sites, w)
		r.Attributed.add(a.Objects, a.Bytes)
		l, c := r.Ladder[rung], r.ByClass[sc.Class]
		l.add(a.Objects, a.Bytes)
		c.add(a.Objects, a.Bytes)
		r.Ladder[rung], r.ByClass[sc.Class] = l, c
	}
	// Source-level allocation (everything but runtime/compiler/unresolved)
	// that no scoped site claimed.
	source := r.Origin[attribution.ClassApplication].Bytes + r.Origin[attribution.ClassStdlib].Bytes + r.Origin[attribution.ClassThirdParty].Bytes
	sourceObjs := r.Origin[attribution.ClassApplication].Objects + r.Origin[attribution.ClassStdlib].Objects + r.Origin[attribution.ClassThirdParty].Objects
	r.Unmatched = Cost{Objects: max(sourceObjs-r.Attributed.Objects, 0), Bytes: max(source-r.Attributed.Bytes, 0)}
	sort.Slice(r.Sites, func(i, j int) bool {
		if r.Sites[i].Bytes != r.Sites[j].Bytes {
			return r.Sites[i].Bytes > r.Sites[j].Bytes
		}
		return r.Sites[i].ID < r.Sites[j].ID
	})
	if top > 0 && len(r.Sites) > top {
		r.Sites = r.Sites[:top]
	}
	return r
}

func rungOf(category string, sc SiteClass) string {
	switch {
	case category == coverage.CategoryTransformed:
		return RungTransformed
	case len(sc.ConditionalOn) > 0 && category != coverage.CategoryTransformed:
		// Rests on an explicit contract: reported as such, never as unconditional eligibility.
		return RungContract
	case category == coverage.CategoryCandidate, category == coverage.CategoryChecked, category == coverage.CategoryRegion, sc.CheckerAccepted:
		return RungEligible
	case sc.Class == ContractDependent:
		return RungContract
	case sc.Bounded:
		return RungLifetime
	}
	return RungUnsupported
}

// WriteText renders the report as the two trees of issue #45 §9.
func WriteText(w io.Writer, r *Report) {
	pct := func(c Cost) float64 {
		if r.Total.Bytes == 0 {
			return 0
		}
		return 100 * float64(c.Bytes) / float64(r.Total.Bytes)
	}
	row := func(name string, c Cost) {
		fmt.Fprintf(w, "  %-30s %14d bytes %6.2f%%  %12d objects\n", name, c.Bytes, pct(c), c.Objects)
	}
	fmt.Fprintf(w, "Total allocated                  %d bytes, %d objects\n", r.Total.Bytes, r.Total.Objects)
	for _, k := range attribution.Classes {
		row(k, r.Origin[k])
	}
	fmt.Fprintf(w, "\nAttributed to a static site     %d bytes (%.2f%%), %d objects\n", r.Attributed.Bytes, pct(r.Attributed), r.Attributed.Objects)
	fmt.Fprintf(w, "Source allocation not matched   %d bytes (%.2f%%), %d objects (outside the scope, ambiguous or no site)\n", r.Unmatched.Bytes, pct(r.Unmatched), r.Unmatched.Objects)
	fmt.Fprintln(w, "\nAttributed allocation by highest rung reached")
	for _, k := range Rungs {
		row(k, r.Ladder[k])
	}
	fmt.Fprintln(w, "\nAttributed allocation by where a transformation would live")
	for _, k := range Classes {
		row(k, r.ByClass[k])
	}
	fmt.Fprintln(w, "\nStatic sites by class")
	for _, k := range Classes {
		fmt.Fprintf(w, "  %-30s %d\n", k, r.ByClassSites[k])
	}
	if len(r.Sites) > 0 {
		fmt.Fprintln(w, "\nHeaviest attributed sites")
		for _, s := range r.Sites {
			fmt.Fprintf(w, "  %12d bytes  %-26s %-26s %s (%s)\n", s.Bytes, s.Class, s.Rung, s.Function, s.Origin)
		}
	}
}
