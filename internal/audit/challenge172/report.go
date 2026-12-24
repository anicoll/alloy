package challenge172

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// The two tool reports are read strictly. A renamed or missing field would
// otherwise read as "nothing was rewritten", which looks like a safe decline.

type reuseReport struct {
	Transformed, Rejected *int
	Sites                 *json.RawMessage
	Overlay               string
	Compiled              *string
	CompileError          string  `json:"compile_error"`
	Seeded                *Seeded `json:"seeded_fault"`
}

// Seeded is what golife reuse says about a fault that it was asked to put into
// its analysis, compared with its own run without the fault.
type Seeded struct {
	Fault     string   `json:"fault"`
	Functions []string `json:"functions,omitempty"`
	Hidden    int      `json:"hidden_values,omitempty"`
	Changed   string   `json:"changed"` // sites, records or nothing
}

type analyseReport struct {
	Tool     string
	Patterns []string
	Summary  *struct {
		Proposed, Declined *int
		FilesChanged       *int `json:"files_changed"`
	}
	Sites *json.RawMessage
	Files *[]analysedFile
}

type analysedFile struct {
	Path, Diff string
	After      string `json:"sha256_rewritten"`
}

type reportedSite struct {
	Position    string
	Transformed *bool // golife reuse
	Proposed    *bool // alloy analyse
	Reason      string
	Kind        string // "growth", "slot", ... or empty
	Region      string
	PlanID      string `json:"plan_id"`
	SiteID      string `json:"site_id"`
}

func parseReuse(stdout string) (*reuseReport, []toolSite, error) {
	var rep reuseReport
	if err := unmarshalObject(stdout, &rep); err != nil {
		return nil, nil, err
	}
	switch {
	case rep.Compiled == nil:
		return nil, nil, fmt.Errorf(`the report has no "compiled"`)
	case rep.Transformed == nil || rep.Rejected == nil:
		return nil, nil, fmt.Errorf(`the report has no "transformed" and "rejected" counts`)
	}
	sites, err := parseSites(rep.Sites, *rep.Transformed, *rep.Rejected, func(s reportedSite) (*bool, string) { return s.Transformed, s.PlanID })
	return &rep, sites, err
}

func parseAnalyse(stdout string, patterns []string) (*analyseReport, []toolSite, error) {
	var rep analyseReport
	if err := unmarshalObject(stdout, &rep); err != nil {
		return nil, nil, err
	}
	switch {
	case rep.Tool != "alloy":
		return nil, nil, fmt.Errorf(`the report says tool %q, not "alloy"`, rep.Tool)
	case strings.Join(rep.Patterns, " ") != strings.Join(patterns, " "):
		return nil, nil, fmt.Errorf("the report is about %v, not %v", rep.Patterns, patterns)
	case rep.Summary == nil || rep.Summary.Proposed == nil || rep.Summary.Declined == nil || rep.Summary.FilesChanged == nil:
		return nil, nil, fmt.Errorf(`the report has no complete "summary"`)
	case rep.Files == nil:
		return nil, nil, fmt.Errorf(`the report has no "files"`)
	case len(*rep.Files) != *rep.Summary.FilesChanged:
		return nil, nil, fmt.Errorf("the report counts %d changed files and lists %d", *rep.Summary.FilesChanged, len(*rep.Files))
	}
	for _, f := range *rep.Files {
		if f.Path == "" || f.Diff == "" {
			return nil, nil, fmt.Errorf("the report lists a changed file without its path or diff")
		}
	}
	sites, err := parseSites(rep.Sites, *rep.Summary.Proposed, *rep.Summary.Declined, func(s reportedSite) (*bool, string) { return s.Proposed, s.SiteID })
	return &rep, sites, err
}

func unmarshalObject(s string, into any) error {
	if t := strings.TrimSpace(s); !strings.HasPrefix(t, "{") || t == "{}" {
		return fmt.Errorf("the report is empty or not a JSON object: %q", clip(s, 200))
	}
	return json.Unmarshal([]byte(s), into)
}

// parseSites also compares the list with the report's own totals.
func parseSites(raw *json.RawMessage, rewritten, declined int, decision func(reportedSite) (*bool, string)) ([]toolSite, error) {
	// A tool with nothing to report prints null or [], and both totals are 0.
	var sites []reportedSite
	if raw != nil && !bytes.Equal(*raw, []byte("null")) {
		if err := json.Unmarshal(*raw, &sites); err != nil {
			return nil, fmt.Errorf("sites: %v", err)
		}
	}
	var out []toolSite
	yes, no := 0, 0
	for _, s := range sites {
		did, id := decision(s)
		if did == nil {
			return nil, fmt.Errorf("the site at %q has no decision", s.Position)
		}
		if _, _, _, err := splitSite(s.Position); err != nil {
			return nil, err
		}
		if *did {
			yes++
		} else {
			no++
			if s.Reason == "" {
				return nil, fmt.Errorf("the site at %s is declined without a reason", s.Position)
			}
		}
		out = append(out, toolSite{Position: s.Position, Rewritten: *did, Reason: s.Reason, ID: id, Strategy: s.strategy()})
	}
	if yes != rewritten || no != declined {
		return nil, fmt.Errorf("the report counts %d rewritten and %d declined sites and lists %d and %d", rewritten, declined, yes, no)
	}
	return out, nil
}

// strategy names what the tool says it applied.
func (s reportedSite) strategy() string {
	switch {
	case s.Region != "":
		return "regions"
	case s.Kind == "slot":
		return "slots"
	case strings.HasPrefix(s.Kind, "typed"), strings.HasPrefix(s.Kind, "keep-field-array"):
		return "typed"
	case s.Kind != "":
		return s.Kind
	}
	return "bytes"
}

// applyDiff applies a unified diff strictly: every context and removed line
// must be where the diff says it is.
func applyDiff(src, diff string) (string, error) {
	in := strings.SplitAfter(src, "\n")
	if in[len(in)-1] == "" {
		in = in[:len(in)-1]
	}
	var out strings.Builder
	at := 0 // lines of in already copied
	lines := strings.SplitAfter(diff, "\n")
	hunks := 0
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "@@ ") {
			var start, count int
			head := strings.Fields(l)
			if len(head) < 3 {
				return "", fmt.Errorf("bad hunk %q", l)
			}
			if n, _ := fmt.Sscanf(head[1], "-%d,%d", &start, &count); n == 1 {
				count = 1
			} else if n == 0 {
				return "", fmt.Errorf("bad hunk %q", l)
			}
			if count > 0 {
				start-- // an empty old range names the line before it
			}
			if start < at || start > len(in) {
				return "", fmt.Errorf("hunk %q is out of order", strings.TrimSpace(l))
			}
			for ; at < start; at++ {
				out.WriteString(in[at])
			}
			hunks++
			continue
		}
		if hunks == 0 || l == "" {
			continue // file header, or the end
		}
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], `\`) { // no newline at end of file
			l = strings.TrimSuffix(l, "\n")
		}
		switch l[0] {
		case ' ', '-':
			if at >= len(in) || in[at] != l[1:] {
				return "", fmt.Errorf("the diff does not apply at line %d", at+1)
			}
			if l[0] == ' ' {
				out.WriteString(in[at])
			}
			at++
		case '+':
			out.WriteString(l[1:])
		case '\\':
		default:
			return "", fmt.Errorf("bad diff line %q", l)
		}
	}
	if hunks == 0 {
		return "", fmt.Errorf("the diff has no hunk")
	}
	for ; at < len(in); at++ {
		out.WriteString(in[at])
	}
	return out.String(), nil
}
