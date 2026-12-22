package attribution

import (
	"fmt"
	"io"
)

// WriteText renders the report as aligned tables.
func WriteText(w io.Writer, rep *Report) {
	fmt.Fprintf(w, "Allocation attribution\nProfile  %s (%d samples)\nTotal    %d objects, %s\n", rep.Profile, rep.Samples, rep.Total.Objects, human(rep.Total.Bytes))
	if rep.SamplingWarning != "" {
		fmt.Fprintf(w, "WARNING  %s\n", rep.SamplingWarning)
	}
	fmt.Fprintln(w, "\nBy class")
	for _, g := range rep.ByClass {
		fmt.Fprintf(w, "  %-20s %12s %7.2f%%\n", g.Key, human(g.Bytes), g.Share*100)
	}
	if sc := rep.Scope; sc != nil {
		fmt.Fprintf(w, "\nAnalysis scope\n  analysed packages     %12s %7.2f%%\n  unanalysed packages   %12s %7.2f%%\n  runtime/generated/unresolved %s %7.2f%%\n",
			human(sc.Analysed.Bytes), share(sc.Analysed.Bytes, rep.Total.Bytes)*100,
			human(sc.Unanalysed.Bytes), share(sc.Unanalysed.Bytes, rep.Total.Bytes)*100,
			human(sc.NotSource.Bytes), share(sc.NotSource.Bytes, rep.Total.Bytes)*100)
	}
	for _, d := range GroupDimensions {
		rows, ok := rep.Groups[d]
		if !ok || d == ByClass {
			continue
		}
		fmt.Fprintf(w, "\nBy %s\n", d)
		for _, g := range rows {
			label := g.Key
			if g.Version != "" && d == ByModule {
				label += "@" + g.Version
			}
			cls := g.Class
			if g.InScope != nil && !*g.InScope {
				cls += " (not analysed)"
			}
			fmt.Fprintf(w, "  %-60s %12s %7.2f%%  %s\n", tail(label, 60), human(g.Bytes), g.Share*100, cls)
			if g.InlinedBytes > 0 {
				fmt.Fprintf(w, "      inlined into: %v (%s)\n", g.InlinedInto, human(g.InlinedBytes))
			}
			for _, c := range g.Callers[:min(len(g.Callers), 2)] {
				fmt.Fprintf(w, "      via %s (%s)\n", c.Function, human(c.Bytes))
			}
		}
		if n := rep.Omitted[d]; n > 0 {
			fmt.Fprintf(w, "  (%d further rows folded into \"other\")\n", n)
		}
	}
}

func human(b int64) string {
	const k = 1024
	switch {
	case b >= k*k*k:
		return fmt.Sprintf("%.1f GiB", float64(b)/(k*k*k))
	case b >= k*k:
		return fmt.Sprintf("%.1f MiB", float64(b)/(k*k))
	case b >= k:
		return fmt.Sprintf("%.1f KiB", float64(b)/k)
	}
	return fmt.Sprintf("%d B", b)
}

// tail keeps the right-hand end of s: the informative part of a path.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n+1:]
}
