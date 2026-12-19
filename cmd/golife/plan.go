package main

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/nativetransform"
)

// nativePlan selects where native instrumentation places logical releases.
type nativePlan struct {
	mode   string // "analyser": the analyser's proposed plan; "scope": scope exit and nil assignment only
	mutate string // "" or "before": seeded incorrect plan
}

func (p nativePlan) valid() bool {
	return (p.mode == "analyser" || p.mode == "scope") && (p.mutate == "" || p.mutate == "before")
}

// buildReleasePlan runs the analyser and returns its proposed releases for
// candidate sites. Sites with no proposed release, or no decision, are not in
// the plan: they stay on the scope-exit policy and are not counted as
// validating the analyser.
func buildReleasePlan(prog *load.Program) []nativetransform.PlannedRelease {
	rep := lifetime.Analyse(prog, toolVersion)
	var plan []nativetransform.PlannedRelease
	for _, s := range rep.Sites {
		if s.Decision != lifetime.DecisionCandidate {
			continue
		}
		file, line, ok := splitPos(s.Position)
		if !ok {
			continue
		}
		releases := s.Releases
		if len(releases) == 0 && s.Release != nil {
			releases = []lifetime.ReleaseReport{*s.Release}
		}
		seen := map[int]bool{}
		for _, r := range releases {
			rfile, rline, ok := splitPos(r.Position)
			if !ok || rfile != file || seen[rline] {
				continue
			}
			seen[rline] = true
			plan = append(plan, nativetransform.PlannedRelease{
				File: file, AllocLine: line, ReleaseLine: rline,
				AllocFunc: s.Function, ReleaseFunc: r.Function, Site: s.ID, Rule: ruleOf(s),
			})
		}
	}
	return plan
}

// splitPos parses "/abs/file.go:line:col" into (base file, line).
func splitPos(pos string) (string, int, bool) {
	parts := strings.Split(pos, ":")
	if len(parts) < 3 {
		return "", 0, false
	}
	line, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil {
		return "", 0, false
	}
	return filepath.Base(strings.Join(parts[:len(parts)-2], ":")), line, true
}

// ruleOf names the candidate rule: the strategy and the analyser conditions
// that held for the site.
func ruleOf(s lifetime.SiteReport) string {
	var ok []string
	for _, c := range s.Conditions {
		if c.OK {
			ok = append(ok, c.Code)
		}
	}
	return s.Strategy + " [" + strings.Join(ok, ", ") + "]"
}
