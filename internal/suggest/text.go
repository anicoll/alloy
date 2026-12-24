package suggest

import (
	"fmt"
	"io"
	"strings"
)

// WriteText renders a suggest report for humans. Numbers are printed in
// full (bytes/objects) so text and JSON always agree.
func WriteText(w io.Writer, rep *Report) {
	fmt.Fprintf(w, "alloy suggest  fingerprint %s\n", rep.Fingerprint)
	fmt.Fprintf(w, "go %s  %s/%s  patterns %s\n", rep.Build.GoVersion, rep.Build.GOOS, rep.Build.GOARCH, strings.Join(rep.Patterns, " "))
	fmt.Fprintf(w, "ranked by    %s\n", rep.RankBy)
	if rep.Profile != nil {
		p := rep.Profile
		fmt.Fprintf(w, "profile      %s (%d samples) types=%s period=%s %d confidence=%s\n",
			p.Path, p.Samples, sampleTypes(p), periodDesc(p), p.Period, rep.ProfileConfidence)
		if p.BuildID != "" {
			fmt.Fprintf(w, "             mapping %s build_id=%s\n", p.MappingFilename, short(p.BuildID))
		}
	} else {
		fmt.Fprintln(w, "profile      none (static-only report: no observed allocation cost)")
	}
	for _, wn := range rep.Warnings {
		fmt.Fprintf(w, "warning      %s: %s\n", wn.Code, wn.Detail)
	}
	t := rep.Totals
	fmt.Fprintln(w, "\ntotals (profile cost is kept whole; nothing is dropped)")
	fmt.Fprintf(w, "  profile total       %d objects, %d bytes\n", t.Profile.Objects, t.Profile.Bytes)
	fmt.Fprintf(w, "  attributed          %d objects, %d bytes\n", t.Attributed.Objects, t.Attributed.Bytes)
	fmt.Fprintf(w, "  eligible            %d objects, %d bytes (attributed and eligible without assumptions)\n", t.Eligible.Objects, t.Eligible.Bytes)
	fmt.Fprintf(w, "  eligible conditional %d objects, %d bytes (attributed, assumptions required)\n", t.EligibleCond.Objects, t.EligibleCond.Bytes)
	fmt.Fprintf(w, "  implicit            %d objects, %d bytes (closures, boxing, append growth and others; never eligible)\n", t.Implicit.Objects, t.Implicit.Bytes)
	fmt.Fprintf(w, "  ambiguous           %d objects, %d bytes (counted for no site)\n", t.Ambiguous.Objects, t.Ambiguous.Bytes)
	fmt.Fprintf(w, "  unmatched           %d objects, %d bytes (see unmatched groups below)\n", t.Unmatched.Objects, t.Unmatched.Bytes)
	fmt.Fprintf(w, "  measured savings    %d objects, %d bytes (not measured here; see notes)\n", t.MeasuredSavings.Objects, t.MeasuredSavings.Bytes)
	fmt.Fprintf(w, "  sites               %d static, %d heap ranked, %d stack (not heap work)\n", t.StaticSites, t.HeapSites, t.StackSites)
	if t.Omitted > 0 {
		fmt.Fprintf(w, "  (%d further suggestions omitted by -top; totals are unaffected)\n", t.Omitted)
	}
	for _, n := range rep.Notes {
		fmt.Fprintf(w, "note         %s\n", n)
	}
	fmt.Fprintln(w, "\nsuggestions")
	if len(rep.Suggestions) == 0 {
		fmt.Fprintln(w, "  none (no heap allocation sites in scope)")
	}
	for _, s := range rep.Suggestions {
		preview := "no rewrite preview"
		if s.Preview.Applies {
			preview = "rewrite preview applies (see alloy explain/diff)"
		} else if s.Preview.Reason != "" {
			preview = "declined: " + s.Preview.Reason
		}
		fmt.Fprintf(w, "\n#%d %s\n", s.Rank, s.SiteID)
		fmt.Fprintf(w, "  cost        %d objects, %d bytes attribution=%s\n", s.Cost.Objects, s.Cost.Bytes, s.Attribution)
		fmt.Fprintf(w, "  position    %s in %s (%s, %s)\n", s.Position, s.Function, s.Object, s.Kind)
		if s.ProfileLine != 0 {
			fmt.Fprintf(w, "  profiled at line %d\n", s.ProfileLine)
		}
		fmt.Fprintf(w, "  eligibility %s: %s\n", s.Eligibility, s.EligibilityReason)
		fmt.Fprintf(w, "  preview     %s\n", preview)
		if s.RetentionRoot != "" {
			fmt.Fprintf(w, "  retention   %s\n", s.RetentionRoot)
		}
		if len(s.RetentionPath) > 0 {
			fmt.Fprintf(w, "  path        %s\n", strings.Join(s.RetentionPath, " -> "))
		}
		if len(s.Aliases) > 0 {
			fmt.Fprintf(w, "  aliases     %s\n", strings.Join(s.Aliases, "; "))
		}
		if len(s.Obligations) > 0 {
			var parts []string
			for _, o := range s.Obligations {
				parts = append(parts, o.Code+"="+o.Status)
			}
			fmt.Fprintf(w, "  obligations %s\n", strings.Join(parts, ", "))
		}
		if len(s.Assumptions) > 0 {
			var parts []string
			for _, a := range s.Assumptions {
				parts = append(parts, a.Code)
			}
			fmt.Fprintf(w, "  assumptions %s (trusted, conditional)\n", strings.Join(parts, ", "))
		}
		if len(s.Declines) > 0 && s.Eligibility == Declined {
			fmt.Fprintf(w, "  declines    %s\n", strings.Join(s.Declines, "; "))
		}
		if s.Inlined {
			fmt.Fprintf(w, "  inlined     %d bytes via %s (inline frames flagged, not hidden)\n", s.InlinedBytes, strings.Join(s.InlineCallers, ", "))
		}
	}
	if len(rep.Implicit) > 0 {
		fmt.Fprintln(w, "\nimplicit allocations with observed cost (not analysed, never eligible)")
		for _, s := range rep.Implicit {
			fmt.Fprintf(w, "  %-18s %d objects, %d bytes  escape=%s %s\n", s.Class, s.Cost.Objects, s.Cost.Bytes, s.Escape, s.SiteID)
		}
	}
	if len(rep.Unmatched) > 0 {
		fmt.Fprintln(w, "\nunmatched profile cost (not attributed to any analysed site)")
		for _, g := range rep.Unmatched {
			fmt.Fprintf(w, "  %-18s %d objects, %d bytes  %s (%s)\n", g.Kind, g.Cost.Objects, g.Cost.Bytes, g.Function, g.Location)
		}
	}
	fmt.Fprintln(w, "\nsuggest is read-only: profiles never grant eligibility. Run `alloy explain -site=<id>` for one site, `alloy diff` for proposed source changes.")
}

// WriteExplainText renders one explained site.
func WriteExplainText(w io.Writer, rep *ExplainReport) {
	s := rep.Suggestion
	fmt.Fprintf(w, "alloy explain  fingerprint %s\n", rep.Fingerprint)
	fmt.Fprintf(w, "site          %s\n", s.SiteID)
	fmt.Fprintf(w, "position      %s in %s (%s, %s)\n", s.Position, s.Function, s.Object, s.Kind)
	if s.ProfileLine != 0 {
		fmt.Fprintf(w, "profile line  %d (where a profile shows the cost)\n", s.ProfileLine)
	}
	fmt.Fprintf(w, "cost          %d objects, %d bytes attribution=%s\n", s.Cost.Objects, s.Cost.Bytes, s.Attribution)
	if s.Inlined {
		fmt.Fprintf(w, "inlined       %d bytes via %s\n", s.InlinedBytes, strings.Join(s.InlineCallers, ", "))
	}
	fmt.Fprintf(w, "eligibility   %s: %s\n", s.Eligibility, s.EligibilityReason)
	fmt.Fprintf(w, "analyser      decision=%s strategy=%s category=%s\n", s.AnalyserDecision, s.Strategy, s.Category)
	if s.RetentionRoot != "" {
		fmt.Fprintf(w, "retention     root: %s\n", s.RetentionRoot)
	}
	if len(s.RetentionPath) > 0 {
		fmt.Fprintf(w, "path          %s\n", strings.Join(s.RetentionPath, " -> "))
	}
	if len(s.Aliases) > 0 {
		fmt.Fprintf(w, "aliases       %s\n", strings.Join(s.Aliases, "; "))
	}
	if len(s.Obligations) > 0 {
		fmt.Fprintln(w, "obligations")
		for _, o := range s.Obligations {
			line := "  " + o.Code + " = " + o.Status
			if o.Detail != "" {
				line += ": " + o.Detail
			}
			fmt.Fprintln(w, line)
		}
	}
	if len(s.Assumptions) > 0 {
		fmt.Fprintln(w, "assumptions (trusted, not proved; they discharge nothing by themselves)")
		for _, a := range s.Assumptions {
			fmt.Fprintf(w, "  %s [%s]\n", a.Code, a.Source)
		}
	}
	if len(s.Declines) > 0 {
		fmt.Fprintln(w, "declines")
		for _, d := range s.Declines {
			fmt.Fprintf(w, "  %s\n", d)
		}
	}
	for _, wn := range rep.Warnings {
		fmt.Fprintf(w, "warning       %s: %s\n", wn.Code, wn.Detail)
	}
	if s.Preview.Applies {
		fmt.Fprintln(w, "\nproposed rewrite preview (file diff; `alloy diff` shows every file):")
		if rep.Diff != "" {
			fmt.Fprint(w, rep.Diff)
		} else {
			fmt.Fprintln(w, "  (applies, but no diff text was captured)")
		}
	} else {
		reason := s.Preview.Reason
		if reason == "" {
			reason = "no existing rewrite applies to this site"
		}
		fmt.Fprintf(w, "\npreview       none: %s\n", reason)
	}
	for _, n := range rep.Notes {
		fmt.Fprintf(w, "note          %s\n", n)
	}
}

func sampleTypes(p *ProfileMeta) string {
	var parts []string
	for _, st := range p.SampleTypes {
		parts = append(parts, st.Type+"("+st.Unit+")")
	}
	return strings.Join(parts, ",")
}

func periodDesc(p *ProfileMeta) string {
	if p.PeriodType == "" {
		return "-"
	}
	return p.PeriodType + "/" + p.PeriodUnit
}

func short(s string) string {
	if len(s) > 24 {
		return s[:24] + "…"
	}
	return s
}
